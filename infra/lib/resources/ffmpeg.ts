import { spawnSync } from 'child_process';
import * as crypto from 'crypto';
import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as lambda from 'aws-cdk-lib/aws-lambda';

export const FFMPEG = {
  version: '7.0.2',
  sha256: 'f4149bb2b0784e30e99bdda85471c9b5930d3402014e934a5098b41d0f7201b1',
  // Our own copy, tried first, so a deploy doesn't depend on johnvansickle.com keeping this build up.
  // The bucket was made by hand (layers/ffmpeg/README.md); the GitHub deploy role may read this prefix.
  bucket: 'flockmas-build-artifacts-074259854367',
  key: 'ffmpeg/ffmpeg-7.0.2-arm64-static.tar.xz',
  // Fallback for builds without AWS credentials (e.g. the Docker path). It serves only the newest release,
  // so it matches the pinned hash only while 7.0.2 is current.
  urls: ['https://johnvansickle.com/ffmpeg/releases/ffmpeg-release-arm64-static.tar.xz'],
};

export const FFMPEG_KEY_PREFIX = 'ffmpeg/';

const LAYER_DIR = path.join(__dirname, '..', '..', 'layers', 'ffmpeg');

export function createFfmpegLayer(scope: Construct): lambda.LayerVersion {
  return new lambda.LayerVersion(scope, 'FfmpegLayer', {
    description: `ffmpeg ${FFMPEG.version} static arm64 (johnvansickle.com, GPLv3)`,
    compatibleArchitectures: [lambda.Architecture.ARM_64],
    compatibleRuntimes: [lambda.Runtime.PROVIDED_AL2023],
    code: lambda.Code.fromAsset(LAYER_DIR, {
      assetHashType: cdk.AssetHashType.CUSTOM,
      assetHash: FFMPEG.sha256,
      bundling: {
        image: cdk.DockerImage.fromRegistry('public.ecr.aws/docker/library/alpine:3.20'),
        command: ['sh', '-euc', dockerScript()],
        local: { tryBundle: (outputDir: string) => bundleLocally(outputDir) },
      },
    }),
  });
}

function dockerScript(): string {
  return [
    'apk add --no-cache xz >/dev/null',
    'ok=0',
    `for u in ${FFMPEG.urls.map((u) => `'${u}'`).join(' ')}; do`,
    `  if wget -q -O /tmp/f.tar.xz "$u" && echo '${FFMPEG.sha256}  /tmp/f.tar.xz' | sha256sum -c -s; then ok=1; break; fi`,
    'done',
    '[ "$ok" = 1 ] || { echo "no ffmpeg download matched the pinned checksum" >&2; exit 1; }',
    'mkdir -p /tmp/x /asset-output/bin',
    'tar -xJf /tmp/f.tar.xz -C /tmp/x --strip-components=1',
    'cp /tmp/x/ffmpeg /tmp/x/ffprobe /asset-output/bin/',
    'cp /tmp/x/GPLv3.txt /tmp/x/readme.txt /asset-output/',
  ].join('\n');
}

function bundleLocally(outputDir: string): boolean {
  for (const tool of ['curl', 'tar']) {
    if (spawnSync(tool, ['--version'], { shell: false }).status !== 0) {
      return false;
    }
  }
  const archive = downloadVerified();
  const work = fs.mkdtempSync(path.join(os.tmpdir(), 'ffmpeg-layer-'));
  try {
    run('tar', ['-xJf', archive, '-C', work, '--strip-components=1']);
    fs.mkdirSync(path.join(outputDir, 'bin'), { recursive: true });
    for (const bin of ['ffmpeg', 'ffprobe']) {
      fs.copyFileSync(path.join(work, bin), path.join(outputDir, 'bin', bin));
      fs.chmodSync(path.join(outputDir, 'bin', bin), 0o755);
    }
    for (const doc of ['GPLv3.txt', 'readme.txt']) {
      fs.copyFileSync(path.join(work, doc), path.join(outputDir, doc));
    }
  } finally {
    fs.rmSync(work, { recursive: true, force: true });
  }
  return true;
}

function downloadVerified(): string {
  const cached = path.join(os.tmpdir(), `ffmpeg-${FFMPEG.version}-arm64-static.tar.xz`);
  if (fs.existsSync(cached) && sha256(cached) === FFMPEG.sha256) {
    return cached;
  }
  const partial = `${cached}.download`;
  const s3Uri = `s3://${FFMPEG.bucket}/${FFMPEG.key}`;
  const sources: [string, string, string[]][] = [
    [s3Uri, 'aws', ['s3', 'cp', s3Uri, partial, '--only-show-errors', '--region', 'us-east-2']],
    ...FFMPEG.urls.map((url): [string, string, string[]] => [url, 'curl', ['-fsSL', '--retry', '2', '-o', partial, url]]),
  ];
  const seen: string[] = [];
  for (const [source, cmd, args] of sources) {
    const res = spawnSync(cmd, args, { shell: false, stdio: 'inherit' });
    if (res.status !== 0) {
      seen.push(`${source}: download failed`);
      continue;
    }
    const got = sha256(partial);
    if (got === FFMPEG.sha256) {
      fs.renameSync(partial, cached);
      return cached;
    }
    seen.push(`${source}: sha256 ${got}`);
  }
  fs.rmSync(partial, { force: true });
  throw new Error(
    `No ffmpeg download matched the pinned sha256 ${FFMPEG.sha256}.\n  ${seen.join('\n  ')}\n` +
      'If a new build was published, test it (TestRealFFmpeg) and update FFMPEG in infra/lib/resources/ffmpeg.ts.',
  );
}

function sha256(file: string): string {
  return crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex');
}

function run(cmd: string, args: string[]): void {
  const res = spawnSync(cmd, args, { shell: false, stdio: 'inherit' });
  if (res.status !== 0) {
    throw new Error(`${cmd} ${args.join(' ')} failed (exit ${res.status})`);
  }
}
