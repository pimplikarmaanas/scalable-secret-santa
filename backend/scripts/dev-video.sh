#!/usr/bin/env bash
# Runs the local API with the real video pipeline: uploads, the transcoder and the supercut worker, using the
# same ffmpeg build as the Lambdas. That build is Linux-only, so the server runs in an arm64 Linux container.
# Files land in backend/.local/bucket (standing in for S3). Needs Docker.
set -euo pipefail
cd "$(dirname "$0")/.."

FFMPEG_SHA256=f4149bb2b0784e30e99bdda85471c9b5930d3402014e934a5098b41d0f7201b1
FFMPEG_S3=s3://flockmas-build-artifacts-074259854367/ffmpeg/ffmpeg-7.0.2-arm64-static.tar.xz
FFMPEG_URL=https://johnvansickle.com/ffmpeg/releases/ffmpeg-release-arm64-static.tar.xz
port=${PORT:-8080}

mkdir -p .local/ffmpeg .local/bucket
if [ ! -x .local/ffmpeg/ffmpeg ]; then
  tarball=.local/ffmpeg.tar.xz
  aws s3 cp "$FFMPEG_S3" "$tarball" --only-show-errors --region us-east-2 2>/dev/null || curl -fsSL -o "$tarball" "$FFMPEG_URL"
  echo "$FFMPEG_SHA256  $tarball" | shasum -a 256 -c -s || { echo "ffmpeg download doesn't match the pinned checksum" >&2; exit 1; }
  tar -xJf "$tarball" -C .local/ffmpeg --strip-components=1
  rm "$tarball"
fi

name=flockmas-dynamodb-dev
if ! docker ps --format '{{.Names}}' | grep -qx "$name"; then
  docker start "$name" >/dev/null 2>&1 ||
    docker run -d --name "$name" -p 127.0.0.1:8766:8000 amazon/dynamodb-local:latest -jar DynamoDBLocal.jar -sharedDb >/dev/null
fi

exec docker run --rm --init --platform linux/arm64 --name flockmas-dev-video \
  -p "127.0.0.1:$port:8080" \
  -v "$PWD":/src:ro -v "$(go env GOMODCACHE)":/go/pkg/mod:ro -v flockmas-go-build:/root/.cache/go-build \
  -v "$PWD/.local/ffmpeg":/ff:ro -v "$PWD/.local/bucket":/bucket \
  -w /src public.ecr.aws/docker/library/golang:1.27 \
  go run ./cmd/local -addr 0.0.0.0:8080 -public-url "http://127.0.0.1:$port" \
  -dynamodb http://host.docker.internal:8766 -ffmpeg-dir /ff -files /bucket "$@"
