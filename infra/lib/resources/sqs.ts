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
  // Prefix for the construct IDs: "Jobs" gives JobsQueue, JobsDeadLetterQueue
  // and JobsDeadLetterAlarm. Changing it replaces the queues.
  readonly name: string;
  // Must be at least 6x the consumer Lambda's timeout (AWS guidance for Lambda + SQS),
  // so a message isn't handed out again while a slow run is still working on it.
  readonly visibilityTimeout: cdk.Duration;
  // Notified when a message lands in the dead-letter queue.
  readonly alarmTopic: sns.ITopic;
  readonly alarmDescription: string;
}

export interface JobQueueResources {
  readonly queue: sqs.Queue;
  readonly deadLetterQueue: sqs.Queue;
}

// createAlarmTopic is shared by every queue's dead-letter alarm.
export function createAlarmTopic(scope: Construct, alarmEmail?: string): sns.Topic {
  const topic = new sns.Topic(scope, 'AlarmTopic', { displayName: 'Flockmas alarms' });
  if (alarmEmail) {
    topic.addSubscription(new subscriptions.EmailSubscription(alarmEmail));
  }
  return topic;
}

export function createJobQueue(scope: Construct, options: JobQueueOptions): JobQueueResources {
  const { name } = options;
  // Failed messages stay 14 days (the SQS maximum) so we can see what went wrong and
  // move them back with `aws sqs start-message-move-task`.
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
