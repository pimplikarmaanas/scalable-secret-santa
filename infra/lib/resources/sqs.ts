import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as cloudwatch from 'aws-cdk-lib/aws-cloudwatch';
import * as cwActions from 'aws-cdk-lib/aws-cloudwatch-actions';
import * as sns from 'aws-cdk-lib/aws-sns';
import * as subscriptions from 'aws-cdk-lib/aws-sns-subscriptions';
import * as sqs from 'aws-cdk-lib/aws-sqs';

// A job that fails this many receives moves to the dead-letter queue.
export const MAX_RECEIVE_COUNT = 3;

export interface JobQueueOptions {
  // Must be at least 6x the worker's timeout (AWS guidance for Lambda + SQS),
  // so a job isn't handed out again while a slow run is still working on it.
  readonly visibilityTimeout: cdk.Duration;
  // Optional address to email when a job lands in the dead-letter queue.
  readonly alarmEmail?: string;
}

export interface JobQueueResources {
  readonly queue: sqs.Queue;
  readonly deadLetterQueue: sqs.Queue;
  readonly alarmTopic: sns.Topic;
}

export function createJobQueue(scope: Construct, options: JobQueueOptions): JobQueueResources {
  // Failed jobs stay 14 days (the SQS maximum) so we can see what went wrong and
  // move them back with `aws sqs start-message-move-task`.
  const deadLetterQueue = new sqs.Queue(scope, 'JobsDeadLetterQueue', {
    retentionPeriod: cdk.Duration.days(14),
    encryption: sqs.QueueEncryption.SQS_MANAGED,
    enforceSSL: true,
  });

  const queue = new sqs.Queue(scope, 'JobsQueue', {
    visibilityTimeout: options.visibilityTimeout,
    retentionPeriod: cdk.Duration.days(4),
    encryption: sqs.QueueEncryption.SQS_MANAGED,
    enforceSSL: true,
    deadLetterQueue: { queue: deadLetterQueue, maxReceiveCount: MAX_RECEIVE_COUNT },
  });

  const alarmTopic = new sns.Topic(scope, 'AlarmTopic', { displayName: 'Flockmas alarms' });
  if (options.alarmEmail) {
    alarmTopic.addSubscription(new subscriptions.EmailSubscription(options.alarmEmail));
  }

  const alarm = new cloudwatch.Alarm(scope, 'JobsDeadLetterAlarm', {
    alarmDescription: 'A background job failed 3 times and is in the dead-letter queue.',
    metric: deadLetterQueue.metricApproximateNumberOfMessagesVisible({
      period: cdk.Duration.minutes(5),
      statistic: cloudwatch.Stats.MAXIMUM,
    }),
    threshold: 1,
    evaluationPeriods: 1,
    comparisonOperator: cloudwatch.ComparisonOperator.GREATER_THAN_OR_EQUAL_TO_THRESHOLD,
    treatMissingData: cloudwatch.TreatMissingData.NOT_BREACHING,
  });
  alarm.addAlarmAction(new cwActions.SnsAction(alarmTopic));

  return { queue, deadLetterQueue, alarmTopic };
}
