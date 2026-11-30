import { Construct } from 'constructs';
import * as ses from 'aws-cdk-lib/aws-ses';
import * as sns from 'aws-cdk-lib/aws-sns';
import * as subscriptions from 'aws-cdk-lib/aws-sns-subscriptions';

export interface EmailEventsOptions {
  readonly notifyEmail?: string;
}

export interface EmailEventsResources {
  readonly configurationSet: ses.ConfigurationSet;
  readonly topic: sns.Topic;
}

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
