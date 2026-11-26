import * as cdk from 'aws-cdk-lib';

export interface SiteDomain {
  readonly domainNames: string[];
  // Must be in us-east-1 (CloudFront requirement).
  readonly certificateArn: string;
}

export interface ApiDomain {
  readonly domainName: string;
  // Must be in the backend stack's region, not us-east-1.
  readonly certificateArn: string;
}

export interface StaticSiteStackProps extends cdk.StackProps {
  readonly siteDir?: string;
  readonly customDomain?: SiteDomain;
}

export interface BackendStackProps extends cdk.StackProps {
  readonly allowedOrigins: string[];
  readonly googleClientId: string;
  // The site's address, used for links in emails.
  readonly siteUrl: string;
  // Verified SES domain identity that emails are sent from.
  readonly emailDomain: string;
  // Optional address that gets an email when a background job ends up in the dead-letter queue.
  readonly alarmEmail?: string;
  // Monthly AWS cost (USD) that alarmEmail is warned about: at 80% spent, or a
  // forecast over 100%. Needs alarmEmail. Defaults to 25.
  readonly monthlyBudgetUsd?: number;
  readonly backendDir?: string;
  readonly customDomain?: ApiDomain;
}
