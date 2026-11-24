#!/usr/bin/env bash
# Runs all Go tests, including the API tests that need DynamoDB, against
# DynamoDB Local in Docker. Usage: scripts/test-dynamodb.sh [go test args]
set -euo pipefail
cd "$(dirname "$0")/.."

port=${DYNAMODB_LOCAL_PORT:-8765}
name=flockmas-dynamodb-test
docker run -d --rm --name "$name" -p "127.0.0.1:$port:8000" amazon/dynamodb-local:latest -jar DynamoDBLocal.jar -inMemory >/dev/null
trap 'docker stop "$name" >/dev/null' EXIT

for _ in $(seq 30); do
  curl -s -o /dev/null "http://127.0.0.1:$port" && break
  sleep 0.5
done

DYNAMODB_ENDPOINT="http://127.0.0.1:$port" AWS_REGION=us-east-2 go test "${@:-./...}"
