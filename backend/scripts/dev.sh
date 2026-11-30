#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

name=flockmas-dynamodb-dev
port=8766
if ! docker ps --format '{{.Names}}' | grep -qx "$name"; then
  docker start "$name" >/dev/null 2>&1 ||
    docker run -d --name "$name" -p "127.0.0.1:$port:8000" amazon/dynamodb-local:latest -jar DynamoDBLocal.jar -sharedDb >/dev/null
  for _ in $(seq 30); do
    curl -s -o /dev/null "http://127.0.0.1:$port" && break
    sleep 0.5
  done
fi

go run ./cmd/local -dynamodb "http://127.0.0.1:$port" "$@"
