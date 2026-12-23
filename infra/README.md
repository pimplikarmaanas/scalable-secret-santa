# infra

AWS CDK (TypeScript) for Flockmas. Everything is in `us-east-2`, except the site's certificate (`us-east-1`, as CloudFront requires).

| Stack | What |
|---|---|
| `SecretSantaBackend` | API Gateway, the four Go Lambdas, DynamoDB, SQS queues, the video bucket and its CloudFront, SES events, alarms and a budget |
| `SecretSantaStaticSite` | The site's S3 bucket and CloudFront for `flockmas.xyz`. Uploads `web/dist`, so build the site first |
| `SecretSantaGitHubDeploy` | The role GitHub Actions deploys with. Deployed by hand |

| Path | What |
|---|---|
| `bin/app.ts` | The stacks and their settings (domains, emails, budget) |
| `lib/*-stack.ts` | One file per stack |
| `lib/resources/` | One file per AWS service |
| `layers/ffmpeg/` | Where the ffmpeg layer comes from ([README](layers/ffmpeg/README.md)) |
| `test/` | Checks on the generated templates |

## Commands
```sh
npm ci
npm run build                              # type-check
npm test
npx cdk diff SecretSantaBackend            # compare with what's deployed
npx cdk deploy SecretSantaBackend
```

A deploy by hand needs `-c alarmEmail=…` (or `alarmEmail` in `~/.cdk.json`). Without it, the alarm email and budget are removed.

## Deploy from GitHub

`.github/workflows/deploy.yml` tests every push and PR, then deploys the backend and the site when `main` changes.
It signs in to AWS with GitHub OIDC, so there are no AWS keys in GitHub.

One-time setup:
1. `npx cdk deploy SecretSantaGitHubDeploy --profile secret-santa`. It makes the GitHub OIDC provider and a role only `main` can use.
   If the account already has that provider, add `-c githubOidcProviderArn=arn:aws:iam::<account>:oidc-provider/token.actions.githubusercontent.com`.
2. In GitHub, Settings → Secrets and variables → Actions → Variables, set `AWS_DEPLOY_ROLE_ARN` to the stack's `DeployRoleArn` output.
3. Optional: `ALARM_EMAIL` and `MONTHLY_BUDGET_USD`. Leaving `ALARM_EMAIL` unset removes the alarm email and budget.
