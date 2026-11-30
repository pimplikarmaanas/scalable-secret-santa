# Welcome to your CDK TypeScript project

This is a blank project for CDK development with TypeScript.

The `cdk.json` file tells the CDK Toolkit how to execute your app.

## Useful commands

* `npm run build`   type-check the project
* `npm run watch`   watch for changes and type-check
* `npm run test`    perform the jest unit tests
* `npx cdk deploy`  deploy this stack to your default AWS account/region
* `npx cdk diff`    compare deployed stack with current state
* `npx cdk synth`   emits the synthesized CloudFormation template

## Deploy from GitHub

`.github/workflows/deploy.yml` tests every push and PR, then deploys `main` with `cdk deploy`.
It signs in to AWS with GitHub OIDC, so there are no AWS keys in GitHub.

One-time setup:
1. `npx cdk deploy SecretSantaGitHubDeploy --profile secret-santa`. It makes the GitHub OIDC provider and a role only `main` can use.
   If the account already has that provider, add `-c githubOidcProviderArn=arn:aws:iam::<account>:oidc-provider/token.actions.githubusercontent.com`.
2. In GitHub, Settings → Secrets and variables → Actions → Variables, set `AWS_DEPLOY_ROLE_ARN` to the stack's `DeployRoleArn` output.
3. Optional: `ALARM_EMAIL` and `MONTHLY_BUDGET_USD`. Leaving `ALARM_EMAIL` unset removes the alarm email and budget.
