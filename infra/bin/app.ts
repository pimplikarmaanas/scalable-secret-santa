#!/usr/bin/env node
import * as cdk from 'aws-cdk-lib';
import { StaticSiteStack } from '../lib/static-site-stack';
import { BackendStack } from '../lib/backend-stack';
import { GitHubDeployStack } from '../lib/github-deploy-stack';

const app = new cdk.App();

const env = {
  account: process.env.CDK_DEFAULT_ACCOUNT,
  region: process.env.CDK_DEFAULT_REGION,
};

new StaticSiteStack(app, 'SecretSantaStaticSite', {
  env: { ...env, region: 'us-east-2' },
  customDomain: {
    domainNames: ['flockmas.xyz', 'www.flockmas.xyz'],
    certificateArn: 'arn:aws:acm:us-east-1:074259854367:certificate/34e58422-4501-42d8-8d56-2a1ca35c628d',
  },
});

// Pinned: the SSM key, SES identity and API cert exist only in us-east-2.
new BackendStack(app, 'SecretSantaBackend', {
  env: { ...env, region: 'us-east-2' },
  allowedOrigins: ['https://flockmas.xyz', 'https://www.flockmas.xyz', 'http://localhost:5173'],
  googleClientId: app.node.tryGetContext('googleClientId') ?? '',
  siteUrl: 'https://flockmas.xyz',
  emailDomain: 'flockmas.xyz',
  alarmEmail: app.node.tryGetContext('alarmEmail'),
  monthlyBudgetUsd: Number(app.node.tryGetContext('monthlyBudgetUsd') ?? 25),
});

new GitHubDeployStack(app, 'SecretSantaGitHubDeploy', {
  env: { ...env, region: 'us-east-2' },
  repo: 'pimplikarmaanas@101677967/scalable-secret-santa@1452136150',
  branch: 'main',
  existingProviderArn: app.node.tryGetContext('githubOidcProviderArn'),
});
