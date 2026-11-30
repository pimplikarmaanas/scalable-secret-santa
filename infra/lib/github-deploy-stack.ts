import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import type { GitHubDeployStackProps } from './models/stack-props';
import { createDeployRole, githubOidcProvider } from './resources/github-oidc';

export class GitHubDeployStack extends cdk.Stack {
  constructor(scope: Construct, id: string, props: GitHubDeployStackProps) {
    super(scope, id, props);

    const provider = githubOidcProvider(this, props.existingProviderArn);
    const role = createDeployRole(this, { provider, repo: props.repo, branch: props.branch });

    new cdk.CfnOutput(this, 'DeployRoleArn', { value: role.roleArn });
  }
}
