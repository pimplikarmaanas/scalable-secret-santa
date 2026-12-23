import * as fs from 'fs';
import * as path from 'path';
import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as apigwv2 from 'aws-cdk-lib/aws-apigatewayv2';
import * as dynamodb from 'aws-cdk-lib/aws-dynamodb';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import { SqsEventSource } from 'aws-cdk-lib/aws-lambda-event-sources';
import * as s3 from 'aws-cdk-lib/aws-s3';
import * as s3n from 'aws-cdk-lib/aws-s3-notifications';
import * as sqs from 'aws-cdk-lib/aws-sqs';
import type { BackendStackProps } from './models/stack-props';
import { createHttpApi } from './resources/apigateway';
import { createCostBudget } from './resources/budget';
import { createVideoDistribution } from './resources/cloudfront';
import { createTable } from './resources/dynamodb';
import { createFfmpegLayer } from './resources/ffmpeg';
import {
  createApiFunction,
  createSupercutFunction,
  createTranscodeFunction,
  createWorkerFunction,
  SUPERCUT_TIMEOUT,
  TRANSCODE_TIMEOUT,
  WORKER_TIMEOUT,
} from './resources/lambdas';
import {
  createVideoBucket,
  SUPERCUT_PART_PREFIX,
  SUPERCUT_PREFIX,
  VIDEO_OUTPUT_PREFIX,
  VIDEO_UPLOAD_PREFIX,
} from './resources/s3';
import { createEmailEvents } from './resources/ses';
import { createAlarmTopic, createJobQueue } from './resources/sqs';
import { importSecureParameter } from './resources/ssm';

export const VIDEO_SIGNING_KEY_PARAMETER = '/flockmas/video-signing-private-key';
const VIDEO_SIGNING_PUBLIC_KEY = path.join(__dirname, '..', 'keys', 'video-signing-public.pem');

const WORKER_MAX_CONCURRENCY = 2;
const SEND_GAP_MS = 2000;
const WORKER_BATCH_SIZE = 5;
const TRANSCODE_MAX_CONCURRENCY = 10;
// Clips of one supercut convert 5 at a time: 30 clips take about 6 rounds.
const SUPERCUT_MAX_CONCURRENCY = 5;

export class BackendStack extends cdk.Stack {
  readonly table: dynamodb.TableV2;
  readonly videoBucket: s3.Bucket;
  readonly apiFunction: lambda.Function;
  readonly workerFunction: lambda.Function;
  readonly transcodeFunction: lambda.Function;
  readonly supercutFunction: lambda.Function;
  readonly jobsQueue: sqs.Queue;
  readonly httpApi: apigwv2.HttpApi;

  constructor(scope: Construct, id: string, props: BackendStackProps) {
    super(scope, id, props);

    if (!props.googleClientId) {
      cdk.Annotations.of(this).addError('Set "googleClientId" in infra/cdk.json context (Google OAuth web client ID).');
    }

    this.table = createTable(this);

    this.videoBucket = createVideoBucket(this, {
      allowedOrigins: props.allowedOrigins,
      // Keep in step with VideoKeep (backend/internal/models/video.go) and VIDEO_KEEP_DAYS (web/src/lib/format.ts).
      expireAfter: cdk.Duration.days(180),
      uploadsExpireAfter: cdk.Duration.days(2),
      supercutPartsExpireAfter: cdk.Duration.days(2),
    });
    const video = createVideoDistribution(this, {
      bucket: this.videoBucket,
      signingPublicKeyPem: fs.readFileSync(VIDEO_SIGNING_PUBLIC_KEY, 'utf8'),
    });
    const videoSigningKey = importSecureParameter(this, 'VideoSigningPrivateKey', VIDEO_SIGNING_KEY_PARAMETER);
    const backendDir = props.backendDir ?? path.join(__dirname, '..', '..', 'backend');

    const alarmTopic = createAlarmTopic(this, props.alarmEmail);
    if (props.alarmEmail) createCostBudget(this, props.monthlyBudgetUsd ?? 25, props.alarmEmail);
    const jobs = createJobQueue(this, {
      name: 'Jobs',
      visibilityTimeout: cdk.Duration.seconds(WORKER_TIMEOUT.toSeconds() * 6),
      alarmTopic,
      alarmDescription: 'A background job failed 3 times and is in the dead-letter queue.',
    });
    this.jobsQueue = jobs.queue;
    // Not 6x like the others: a failed task comes back after this long, and all 3 tries must fit well inside the
    // 2 hours after which a build counts as stuck (SupercutStaleAfter). The event source's max concurrency keeps
    // it from receiving more than it can run, so tasks aren't throttled and retried early.
    const supercuts = createJobQueue(this, {
      name: 'Supercut',
      visibilityTimeout: SUPERCUT_TIMEOUT.plus(cdk.Duration.minutes(5)),
      alarmTopic,
      alarmDescription: 'A supercut task failed 3 times and is in the dead-letter queue.',
    });

    this.apiFunction = createApiFunction(this, {
      backendDir,
      environment: {
        TABLE_NAME: this.table.tableName,
        JOBS_QUEUE_URL: jobs.queue.queueUrl,
        GOOGLE_CLIENT_ID: props.googleClientId,
        SITE_URL: props.siteUrl,
        VIDEO_BUCKET: this.videoBucket.bucketName,
        VIDEO_CDN_DOMAIN: video.distribution.distributionDomainName,
        VIDEO_KEY_PAIR_ID: video.signingKey.publicKeyId,
        VIDEO_SIGNING_KEY_PARAM: VIDEO_SIGNING_KEY_PARAMETER,
        SUPERCUT_QUEUE_URL: supercuts.queue.queueUrl,
      },
    });
    this.table.grantReadWriteData(this.apiFunction);
    this.videoBucket.grantPut(this.apiFunction);
    this.videoBucket.grantDelete(this.apiFunction);
    videoSigningKey.grantRead(this.apiFunction);
    jobs.queue.grantSendMessages(this.apiFunction);
    supercuts.queue.grantSendMessages(this.apiFunction);

    const emailEvents = createEmailEvents(this, { notifyEmail: props.alarmEmail });

    this.workerFunction = createWorkerFunction(this, {
      backendDir,
      environment: {
        TABLE_NAME: this.table.tableName,
        FROM_ADDRESS: `Flockmas <noreply@${props.emailDomain}>`,
        SITE_URL: props.siteUrl,
        SEND_GAP_MS: String(SEND_GAP_MS),
        SES_CONFIGURATION_SET: emailEvents.configurationSet.configurationSetName,
        JOBS_QUEUE_URL: jobs.queue.queueUrl,
      },
    });
    this.table.grantReadWriteData(this.workerFunction);
    jobs.queue.grantSendMessages(this.workerFunction);
    this.workerFunction.addToRolePolicy(
      new iam.PolicyStatement({
        actions: ['ses:SendEmail'],
        resources: [
          this.formatArn({ service: 'ses', resource: 'identity', resourceName: '*' }),
          this.formatArn({
            service: 'ses',
            resource: 'configuration-set',
            resourceName: emailEvents.configurationSet.configurationSetName,
          }),
        ],
      }),
    );
    this.workerFunction.addEventSource(
      new SqsEventSource(jobs.queue, {
        batchSize: WORKER_BATCH_SIZE,
        maxBatchingWindow: cdk.Duration.seconds(2),
        maxConcurrency: WORKER_MAX_CONCURRENCY,
        reportBatchItemFailures: true,
      }),
    );

    const videoUploads = createJobQueue(this, {
      name: 'VideoUploads',
      // Not 6x, like the supercut queue: a failed try comes back after this long, while the guest waits.
      visibilityTimeout: TRANSCODE_TIMEOUT.plus(cdk.Duration.minutes(5)),
      alarmTopic,
      alarmDescription: 'A video upload failed to convert 3 times and is in the dead-letter queue.',
    });
    this.videoBucket.addEventNotification(
      s3.EventType.OBJECT_CREATED,
      new s3n.SqsDestination(videoUploads.queue),
      { prefix: VIDEO_UPLOAD_PREFIX },
    );

    const ffmpegLayer = createFfmpegLayer(this);
    this.transcodeFunction = createTranscodeFunction(this, {
      backendDir,
      ffmpegLayer,
      environment: {
        TABLE_NAME: this.table.tableName,
        VIDEO_BUCKET: this.videoBucket.bucketName,
        JOBS_QUEUE_URL: jobs.queue.queueUrl,
      },
    });
    this.table.grantReadWriteData(this.transcodeFunction);
    jobs.queue.grantSendMessages(this.transcodeFunction);
    this.videoBucket.grantRead(this.transcodeFunction, `${VIDEO_UPLOAD_PREFIX}*`);
    this.videoBucket.grantPut(this.transcodeFunction, `${VIDEO_OUTPUT_PREFIX}*`);
    this.videoBucket.grantDelete(this.transcodeFunction, `${VIDEO_UPLOAD_PREFIX}*`);
    this.videoBucket.grantDelete(this.transcodeFunction, `${VIDEO_OUTPUT_PREFIX}*`);
    this.transcodeFunction.addEventSource(
      new SqsEventSource(videoUploads.queue, {
        batchSize: 1,
        maxConcurrency: TRANSCODE_MAX_CONCURRENCY,
        reportBatchItemFailures: true,
      }),
    );

    this.supercutFunction = createSupercutFunction(this, {
      backendDir,
      ffmpegLayer,
      environment: {
        TABLE_NAME: this.table.tableName,
        VIDEO_BUCKET: this.videoBucket.bucketName,
        SUPERCUT_QUEUE_URL: supercuts.queue.queueUrl,
        JOBS_QUEUE_URL: jobs.queue.queueUrl,
      },
    });
    this.table.grantReadWriteData(this.supercutFunction);
    supercuts.queue.grantSendMessages(this.supercutFunction);
    jobs.queue.grantSendMessages(this.supercutFunction);
    this.videoBucket.grantRead(this.supercutFunction, `${VIDEO_OUTPUT_PREFIX}*`);
    this.videoBucket.grantReadWrite(this.supercutFunction, `${SUPERCUT_PART_PREFIX}*`);
    this.videoBucket.grantPut(this.supercutFunction, `${SUPERCUT_PREFIX}*`);
    this.videoBucket.grantDelete(this.supercutFunction, `${SUPERCUT_PART_PREFIX}*`);
    this.videoBucket.grantDelete(this.supercutFunction, `${SUPERCUT_PREFIX}*`);
    this.supercutFunction.addEventSource(
      new SqsEventSource(supercuts.queue, {
        batchSize: 1,
        maxConcurrency: SUPERCUT_MAX_CONCURRENCY,
        reportBatchItemFailures: true,
      }),
    );

    const { api, stage, domainName } = createHttpApi(this, {
      handler: this.apiFunction,
      allowedOrigins: props.allowedOrigins,
      customDomain: props.customDomain,
    });
    this.httpApi = api;

    new cdk.CfnOutput(this, 'ApiUrl', { value: stage.url });
    new cdk.CfnOutput(this, 'TableName', { value: this.table.tableName });
    new cdk.CfnOutput(this, 'ApiFunctionName', { value: this.apiFunction.functionName });
    new cdk.CfnOutput(this, 'WorkerFunctionName', { value: this.workerFunction.functionName });
    new cdk.CfnOutput(this, 'JobsQueueUrl', { value: jobs.queue.queueUrl });
    new cdk.CfnOutput(this, 'JobsDeadLetterQueueUrl', { value: jobs.deadLetterQueue.queueUrl });
    new cdk.CfnOutput(this, 'AlarmTopicArn', { value: alarmTopic.topicArn });
    new cdk.CfnOutput(this, 'TranscodeFunctionName', { value: this.transcodeFunction.functionName });
    new cdk.CfnOutput(this, 'VideoUploadsQueueUrl', { value: videoUploads.queue.queueUrl });
    new cdk.CfnOutput(this, 'VideoUploadsDeadLetterQueueUrl', { value: videoUploads.deadLetterQueue.queueUrl });
    new cdk.CfnOutput(this, 'SupercutFunctionName', { value: this.supercutFunction.functionName });
    new cdk.CfnOutput(this, 'SupercutQueueUrl', { value: supercuts.queue.queueUrl });
    new cdk.CfnOutput(this, 'SupercutDeadLetterQueueUrl', { value: supercuts.deadLetterQueue.queueUrl });
    new cdk.CfnOutput(this, 'EmailConfigurationSetName', { value: emailEvents.configurationSet.configurationSetName });
    new cdk.CfnOutput(this, 'EmailEventsTopicArn', { value: emailEvents.topic.topicArn });
    new cdk.CfnOutput(this, 'VideoBucketName', { value: this.videoBucket.bucketName });
    new cdk.CfnOutput(this, 'VideoCdnDomain', { value: video.distribution.distributionDomainName });
    if (domainName) {
      new cdk.CfnOutput(this, 'ApiDomainTarget', { value: domainName.regionalDomainName });
    }
  }
}
