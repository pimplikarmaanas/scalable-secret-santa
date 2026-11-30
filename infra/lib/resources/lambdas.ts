import { spawnSync } from 'child_process';
import * as path from 'path';
import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as logs from 'aws-cdk-lib/aws-logs';

export interface GoFunctionOptions {
  readonly backendDir: string;
  readonly environment: Record<string, string>;
}

export function createApiFunction(scope: Construct, options: GoFunctionOptions): lambda.Function {
  return goFunction(scope, 'ApiFunction', {
    ...options,
    description: 'Secret Santa API (Go)',
    mainPackage: './cmd/api',
    timeout: cdk.Duration.seconds(10),
  });
}

export const WORKER_TIMEOUT = cdk.Duration.seconds(60);

export function createWorkerFunction(scope: Construct, options: GoFunctionOptions): lambda.Function {
  return goFunction(scope, 'WorkerFunction', {
    ...options,
    description: 'Secret Santa background jobs from SQS (Go)',
    mainPackage: './cmd/worker',
    timeout: WORKER_TIMEOUT,
  });
}

export const TRANSCODE_TIMEOUT = cdk.Duration.minutes(15);

export interface TranscodeFunctionOptions extends GoFunctionOptions {
  readonly ffmpegLayer: lambda.ILayerVersion;
}

// A 2-minute 4K phone video takes a few minutes to convert. This account caps
// Lambda memory at 3008 MB (about 1.75 vCPUs), so the timeout is Lambda's
// 15-minute maximum to leave room. /tmp holds the original (up to 1 GB) and the MP4.
export function createTranscodeFunction(scope: Construct, options: TranscodeFunctionOptions): lambda.Function {
  return goFunction(scope, 'TranscodeFunction', {
    ...options,
    description: 'Converts uploaded videos to H.264 MP4 with ffmpeg (Go)',
    mainPackage: './cmd/transcode',
    timeout: TRANSCODE_TIMEOUT,
    memorySize: 3008,
    ephemeralStorageSize: cdk.Size.gibibytes(2),
    layers: [options.ffmpegLayer],
  });
}

interface GoFunctionProps extends GoFunctionOptions {
  readonly description: string;
  readonly mainPackage: string;
  readonly timeout: cdk.Duration;
  readonly memorySize?: number;
  readonly ephemeralStorageSize?: cdk.Size;
  readonly layers?: lambda.ILayerVersion[];
}

function goFunction(scope: Construct, id: string, props: GoFunctionProps): lambda.Function {
  return new lambda.Function(scope, id, {
    description: props.description,
    runtime: lambda.Runtime.PROVIDED_AL2023,
    architecture: lambda.Architecture.ARM_64,
    handler: 'bootstrap',
    code: goLambdaCode(props.backendDir, props.mainPackage),
    memorySize: props.memorySize ?? 256,
    ephemeralStorageSize: props.ephemeralStorageSize,
    layers: props.layers,
    timeout: props.timeout,
    environment: props.environment,
    logGroup: new logs.LogGroup(scope, `${id}Logs`, {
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
    exclude: ['**/*_test.go', 'scripts'],
    // Both functions build from the same folder. The asset hash includes the
    // bundling command (which names mainPackage), so each still gets its own zip.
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
