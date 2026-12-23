import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as cloudwatch from 'aws-cdk-lib/aws-cloudwatch';
import * as cwActions from 'aws-cdk-lib/aws-cloudwatch-actions';
import * as sns from 'aws-cdk-lib/aws-sns';
import * as subscriptions from 'aws-cdk-lib/aws-sns-subscriptions';
import * as sqs from 'aws-cdk-lib/aws-sqs';

export const MAX_RECEIVE_COUNT = 3;

export interface JobQueueOptions {
  // Changing the prefix replaces the queues.
  readonly name: string;
  // Longer than the consumer Lambda's timeout; a failed job is retried after this long. AWS suggests 6x.
  readonly visibilityTimeout: cdk.Duration;
  readonly alarmTopic: sns.ITopic;
  readonly alarmDescription: string;
}

export interface JobQueueResources {
  readonly queue: sqs.Queue;
  readonly deadLetterQueue: sqs.Queue;
}

export function createAlarmTopic(scope: Construct, alarmEmail?: string): sns.Topic {
  const topic = new sns.Topic(scope, 'AlarmTopic', { displayName: 'Flockmas alarms' });
  if (alarmEmail) {
    topic.addSubscription(new subscriptions.EmailSubscription(alarmEmail));
  }
  return topic;
}

export function createJobQueue(scope: Construct, options: JobQueueOptions): JobQueueResources {
  const { name } = options;
  const deadLetterQueue = new sqs.Queue(scope, `${name}DeadLetterQueue`, {
    retentionPeriod: cdk.Duration.days(14),
    encryption: sqs.QueueEncryption.SQS_MANAGED,
    enforceSSL: true,
  });

  const queue = new sqs.Queue(scope, `${name}Queue`, {
    visibilityTimeout: options.visibilityTimeout,
    retentionPeriod: cdk.Duration.days(4),
    encryption: sqs.QueueEncryption.SQS_MANAGED,
    enforceSSL: true,
    deadLetterQueue: { queue: deadLetterQueue, maxReceiveCount: MAX_RECEIVE_COUNT },
  });

  const alarm = new cloudwatch.Alarm(scope, `${name}DeadLetterAlarm`, {
    alarmDescription: options.alarmDescription,
    metric: deadLetterQueue.metricApproximateNumberOfMessagesVisible({
      period: cdk.Duration.minutes(5),
      statistic: cloudwatch.Stats.MAXIMUM,
    }),
    threshold: 1,
    evaluationPeriods: 1,
    comparisonOperator: cloudwatch.ComparisonOperator.GREATER_THAN_OR_EQUAL_TO_THRESHOLD,
    treatMissingData: cloudwatch.TreatMissingData.NOT_BREACHING,
  });
  alarm.addAlarmAction(new cwActions.SnsAction(options.alarmTopic));

  return { queue, deadLetterQueue };
}
