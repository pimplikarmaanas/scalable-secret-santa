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
  env,
  // DNS is managed at Namecheap. The certificate was requested by hand in us-east-1
  // (aws acm request-certificate) and validated with CNAME records at Namecheap.
  customDomain: {
    domainNames: ['flockmas.xyz', 'www.flockmas.xyz'],
    certificateArn: 'arn:aws:acm:us-east-1:074259854367:certificate/34e58422-4501-42d8-8d56-2a1ca35c628d',
  },
});

new BackendStack(app, 'SecretSantaBackend', {
  env,
  allowedOrigins: ['https://flockmas.xyz', 'https://www.flockmas.xyz'],
  googleClientId: app.node.tryGetContext('googleClientId') ?? '',
});
