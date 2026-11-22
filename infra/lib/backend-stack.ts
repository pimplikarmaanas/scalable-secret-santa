import * as fs from 'fs';
import * as path from 'path';
import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as apigwv2 from 'aws-cdk-lib/aws-apigatewayv2';
import * as dynamodb from 'aws-cdk-lib/aws-dynamodb';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as s3 from 'aws-cdk-lib/aws-s3';
import type { BackendStackProps } from './models/stack-props';
import { createHttpApi } from './resources/apigateway';
import { createVideoDistribution } from './resources/cloudfront';
import { createTable } from './resources/dynamodb';
import { createApiFunction } from './resources/lambdas';
import { createVideoBucket } from './resources/s3';
import { importSecureParameter } from './resources/ssm';

export const VIDEO_SIGNING_KEY_PARAMETER = '/flockmas/video-signing-private-key';
const VIDEO_SIGNING_PUBLIC_KEY = path.join(__dirname, '..', 'keys', 'video-signing-public.pem');

export class BackendStack extends cdk.Stack {
  readonly table: dynamodb.TableV2;
  readonly videoBucket: s3.Bucket;
  readonly apiFunction: lambda.Function;
  readonly httpApi: apigwv2.HttpApi;

  constructor(scope: Construct, id: string, props: BackendStackProps) {
    super(scope, id, props);

    if (!props.googleClientId) {
      cdk.Annotations.of(this).addError('Set "googleClientId" in infra/cdk.json context (Google OAuth web client ID).');
    }

    this.table = createTable(this);

    this.videoBucket = createVideoBucket(this, {
      allowedOrigins: props.allowedOrigins,
      expireAfter: cdk.Duration.days(60),
    });
    const video = createVideoDistribution(this, {
      bucket: this.videoBucket,
      signingPublicKeyPem: fs.readFileSync(VIDEO_SIGNING_PUBLIC_KEY, 'utf8'),
    });
    const videoSigningKey = importSecureParameter(this, 'VideoSigningPrivateKey', VIDEO_SIGNING_KEY_PARAMETER);

    this.apiFunction = createApiFunction(this, {
      backendDir: props.backendDir ?? path.join(__dirname, '..', '..', 'backend'),
      environment: {
        TABLE_NAME: this.table.tableName,
        VIDEO_BUCKET: this.videoBucket.bucketName,
        VIDEO_CDN_DOMAIN: video.distribution.distributionDomainName,
        VIDEO_KEY_PAIR_ID: video.signingKey.publicKeyId,
        VIDEO_SIGNING_KEY_PARAM: VIDEO_SIGNING_KEY_PARAMETER,
      },
    });
    this.table.grantReadWriteData(this.apiFunction);
    this.videoBucket.grantPut(this.apiFunction);
    this.videoBucket.grantDelete(this.apiFunction);
    videoSigningKey.grantRead(this.apiFunction);

    const { api, stage, domainName } = createHttpApi(this, {
      handler: this.apiFunction,
      allowedOrigins: props.allowedOrigins,
      googleClientId: props.googleClientId,
      customDomain: props.customDomain,
    });
    this.httpApi = api;

    new cdk.CfnOutput(this, 'ApiUrl', { value: stage.url });
    new cdk.CfnOutput(this, 'TableName', { value: this.table.tableName });
    new cdk.CfnOutput(this, 'VideoBucketName', { value: this.videoBucket.bucketName });
    new cdk.CfnOutput(this, 'VideoCdnDomain', { value: video.distribution.distributionDomainName });
    if (domainName) {
      new cdk.CfnOutput(this, 'ApiDomainTarget', { value: domainName.regionalDomainName });
    }
  }
}
