import { spawnSync } from 'child_process';
import * as path from 'path';
import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as logs from 'aws-cdk-lib/aws-logs';

export interface ApiFunctionOptions {
  readonly backendDir: string;
  readonly environment: Record<string, string>;
}

export function createApiFunction(scope: Construct, options: ApiFunctionOptions): lambda.Function {
  return new lambda.Function(scope, 'ApiFunction', {
    description: 'Secret Santa API (Go)',
    runtime: lambda.Runtime.PROVIDED_AL2023,
    architecture: lambda.Architecture.ARM_64,
    handler: 'bootstrap',
    code: goLambdaCode(options.backendDir, './cmd/api'),
    memorySize: 256,
    timeout: cdk.Duration.seconds(10),
    environment: options.environment,
    logGroup: new logs.LogGroup(scope, 'ApiFunctionLogs', {
      retention: logs.RetentionDays.TWO_WEEKS,
      removalPolicy: cdk.RemovalPolicy.DESTROY,
    }),
  });
}

function goLambdaCode(moduleDir: string, mainPackage: string): lambda.Code {
  const goEnv = { GOOS: 'linux', GOARCH: 'arm64', CGO_ENABLED: '0' };
  const buildArgs = (output: string) => [
    'build', '-tags', 'lambda.norpc', '-trimpath', '-ldflags=-s -w', '-o', output, mainPackage,
  ];

  return lambda.Code.fromAsset(moduleDir, {
    exclude: ['**/*_test.go'],
    bundling: {
      image: cdk.DockerImage.fromRegistry('public.ecr.aws/docker/library/golang:1.27'),
      environment: { ...goEnv, GOCACHE: '/tmp/go-cache', GOPATH: '/tmp/go' },
      command: ['go', ...buildArgs('/asset-output/bootstrap')],
      local: {
        tryBundle(outputDir: string): boolean {
          if (spawnSync('go', ['version'], { shell: false }).status !== 0) {
            return false;
          }
          const build = spawnSync('go', buildArgs(path.join(outputDir, 'bootstrap')), {
            cwd: moduleDir,
            env: { ...process.env, ...goEnv },
            stdio: 'inherit',
          });
          if (build.status !== 0) {
            throw new Error(`go build ${mainPackage} failed (exit ${build.status})`);
          }
          return true;
        },
      },
    },
  });
}
