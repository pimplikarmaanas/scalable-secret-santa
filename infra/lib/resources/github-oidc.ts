import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as iam from 'aws-cdk-lib/aws-iam';
import { FFMPEG, FFMPEG_KEY_PREFIX } from './ffmpeg';

const GITHUB_ISSUER = 'token.actions.githubusercontent.com';

export function githubOidcProvider(scope: Construct, existingArn?: string): iam.IOidcProvider {
  if (existingArn) {
    return iam.OidcProviderNative.fromOidcProviderArn(scope, 'GitHubOidc', existingArn);
  }
  return new iam.OidcProviderNative(scope, 'GitHubOidc', {
    url: `https://${GITHUB_ISSUER}`,
    clientIds: ['sts.amazonaws.com'],
    thumbprints: ['6938fd4d98bab03faadb97b34396831e3780aea1', '1c58a3a8518e8759bf075b76b750d4f2df264fcd'],
  });
}

export interface DeployRoleOptions {
  readonly provider: iam.IOidcProvider;
  readonly repo: string;
  readonly branch: string;
}

export function createDeployRole(scope: Construct, options: DeployRoleOptions): iam.Role {
  const stack = cdk.Stack.of(scope);
  const role = new iam.Role(scope, 'GitHubDeployRole', {
    description: `GitHub Actions deploys from ${options.repo}@${options.branch}`,
    maxSessionDuration: cdk.Duration.hours(1),
    assumedBy: new iam.WebIdentityPrincipal(options.provider.oidcProviderArn, {
      StringEquals: {
        [`${GITHUB_ISSUER}:aud`]: 'sts.amazonaws.com',
        [`${GITHUB_ISSUER}:sub`]: `repo:${options.repo}:ref:refs/heads/${options.branch}`,
      },
    }),
  });
  role.addToPolicy(new iam.PolicyStatement({
    actions: ['sts:AssumeRole'],
    resources: [`arn:${stack.partition}:iam::${stack.account}:role/cdk-hnb659fds-*-${stack.account}-${stack.region}`],
  }));
  // Synth downloads the pinned ffmpeg build from our own bucket.
  role.addToPolicy(new iam.PolicyStatement({
    actions: ['s3:GetObject'],
    resources: [`arn:${stack.partition}:s3:::${FFMPEG.bucket}/${FFMPEG_KEY_PREFIX}*`],
  }));
  return role;
}
