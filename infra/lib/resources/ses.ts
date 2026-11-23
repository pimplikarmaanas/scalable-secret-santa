import { Construct } from 'constructs';
import * as ses from 'aws-cdk-lib/aws-ses';
import * as sns from 'aws-cdk-lib/aws-sns';
import * as subscriptions from 'aws-cdk-lib/aws-sns-subscriptions';

export interface EmailEventsOptions {
  // Who gets an email for every bounce, complaint or rejected send.
  readonly notifyEmail?: string;
}

export interface EmailEventsResources {
  readonly configurationSet: ses.ConfigurationSet;
  readonly topic: sns.Topic;
}

// Every email the worker sends uses this configuration set. Bounces,
// complaints and rejections are published to an SNS topic so we hear about
// them. The account-level suppression list (bounces and complaints, on by
// default) still stops repeat sends to those addresses.
export function createEmailEvents(scope: Construct, options: EmailEventsOptions): EmailEventsResources {
  const topic = new sns.Topic(scope, 'EmailEventsTopic', { displayName: 'Flockmas email bounces and complaints' });
  if (options.notifyEmail) {
    topic.addSubscription(new subscriptions.EmailSubscription(options.notifyEmail));
  }

  const configurationSet = new ses.ConfigurationSet(scope, 'EmailConfigurationSet', {
    suppressionReasons: ses.SuppressionReasons.BOUNCES_AND_COMPLAINTS,
  });
  configurationSet.addEventDestination('BouncesAndComplaints', {
    destination: ses.EventDestination.snsTopic(topic),
    events: [ses.EmailSendingEvent.BOUNCE, ses.EmailSendingEvent.COMPLAINT, ses.EmailSendingEvent.REJECT],
  });

  return { configurationSet, topic };
}
