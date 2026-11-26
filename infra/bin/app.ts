#!/usr/bin/env node
import * as cdk from 'aws-cdk-lib';
import { StaticSiteStack } from '../lib/static-site-stack';
import { BackendStack } from '../lib/backend-stack';

const app = new cdk.App();

// Deploy to whatever account/region the current AWS CLI login points at.
const env = {
  account: process.env.CDK_DEFAULT_ACCOUNT,
  region: process.env.CDK_DEFAULT_REGION,
};

new StaticSiteStack(app, 'SecretSantaStaticSite', {
  // Pinned to where the live site already runs, so a CLI defaulting to another
  // region can't create a second copy.
  env: { ...env, region: 'us-east-2' },
  // DNS is managed at Namecheap. The certificate was requested by hand in us-east-1
  // (aws acm request-certificate) and validated with CNAME records at Namecheap.
  customDomain: {
    domainNames: ['flockmas.xyz', 'www.flockmas.xyz'],
    certificateArn: 'arn:aws:acm:us-east-1:074259854367:certificate/34e58422-4501-42d8-8d56-2a1ca35c628d',
  },
});

new BackendStack(app, 'SecretSantaBackend', {
  // Pinned: the SSM video-signing key, the SES identity and the API certificate
  // were all created by hand in us-east-2 and don't exist in other regions.
  env: { ...env, region: 'us-east-2' },
  // localhost:5173 lets `npm run dev` use this backend (API calls and video
  // uploads to S3); remove it if you'd rather the deployed API only serve the site.
  allowedOrigins: ['https://flockmas.xyz', 'https://www.flockmas.xyz', 'http://localhost:5173'],
  googleClientId: app.node.tryGetContext('googleClientId') ?? '',
  siteUrl: 'https://flockmas.xyz',
  emailDomain: 'flockmas.xyz',
  // Kept out of the repo: deploy with `-c alarmEmail=you@example.com` to get DLQ alarm emails.
  alarmEmail: app.node.tryGetContext('alarmEmail'),
  // `-c monthlyBudgetUsd=50` to change the cost alert (needs alarmEmail).
  monthlyBudgetUsd: Number(app.node.tryGetContext('monthlyBudgetUsd') ?? 25),
});
