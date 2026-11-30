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
  readonly siteUrl: string;
  readonly emailDomain: string;
  readonly alarmEmail?: string;
  readonly monthlyBudgetUsd?: number;
  readonly backendDir?: string;
  readonly customDomain?: ApiDomain;
}

export interface GitHubDeployStackProps extends cdk.StackProps {
  readonly repo: string;
  readonly branch: string;
  readonly existingProviderArn?: string;
}
