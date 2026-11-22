#!/usr/bin/env bash
# Runs the API locally on http://127.0.0.1:8080 for manual testing.
# DynamoDB Local runs in Docker and keeps its data until you remove the container
# (docker rm -f flockmas-dynamodb-dev). Flags go to cmd/local, for example:
#   scripts/dev.sh                # emails are printed in this terminal
#   scripts/dev.sh -email ses     # emails really go out through SES (verified addresses only)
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
