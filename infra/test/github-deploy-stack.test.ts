import * as cdk from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { GitHubDeployStack } from '../lib/github-deploy-stack';

const env = { account: '123456789012', region: 'us-east-2' };
const props = { env, repo: 'owner/repo', branch: 'main' };
const template = Template.fromStack(new GitHubDeployStack(new cdk.App(), 'TestGitHubDeploy', props));

test('creates the GitHub OIDC provider for STS', () => {
  template.hasResourceProperties('AWS::IAM::OIDCProvider', {
    Url: 'https://token.actions.githubusercontent.com',
    ClientIdList: ['sts.amazonaws.com'],
  });
});

test('only the main branch of the repo can assume the deploy role', () => {
  template.hasResourceProperties('AWS::IAM::Role', {
    AssumeRolePolicyDocument: {
      Statement: [
        Match.objectLike({
          Action: 'sts:AssumeRoleWithWebIdentity',
          Condition: {
            StringEquals: {
              'token.actions.githubusercontent.com:aud': 'sts.amazonaws.com',
              'token.actions.githubusercontent.com:sub': 'repo:owner/repo:ref:refs/heads/main',
            },
          },
        }),
      ],
    },
  });
});

test('deploy role can only assume the CDK bootstrap roles and read the ffmpeg build', () => {
  const policies = Object.values(template.findResources('AWS::IAM::Policy'));
  expect(policies).toHaveLength(1);
  const statements = policies[0].Properties.PolicyDocument.Statement;
  expect(statements).toHaveLength(2);
  expect(statements[0].Action).toBe('sts:AssumeRole');
  expect(JSON.stringify(statements[0].Resource)).toContain(':iam::123456789012:role/cdk-hnb659fds-*-123456789012-us-east-2');
  expect(statements[1].Action).toBe('s3:GetObject');
  expect(JSON.stringify(statements[1].Resource)).toContain(':s3:::flockmas-build-artifacts-074259854367/ffmpeg/*');
});

test('reuses an existing provider instead of creating one', () => {
  const arn = 'arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com';
  const reused = Template.fromStack(
    new GitHubDeployStack(new cdk.App(), 'TestReuse', { ...props, existingProviderArn: arn }),
  );
  reused.resourceCountIs('AWS::IAM::OIDCProvider', 0);
});
