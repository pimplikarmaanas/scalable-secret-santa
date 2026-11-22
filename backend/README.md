# backend

Go code for the Lambdas. CDK builds and deploys it from `infra/`.

| Path | What |
|---|---|
| `cmd/api` | API Lambda entry point (behind API Gateway) |
| `cmd/worker` | Worker Lambda entry point (reads the SQS jobs queue, sends email) |
| `cmd/draw` | Try the draw by hand: `go run ./cmd/draw -remove Bob -add Erin Alice Bob Carol Dave` |
| `internal/api` | Request routing, sign-in checks and handlers (endpoints: `docs/API.md`) |
| `internal/auth` | Tokens, host IDs and Google ID token checks |
| `internal/jobs` | Background job types, shared by the API (queues them) and the worker (runs them) |
| `internal/worker` | Runs a batch of jobs and reports only the failed ones back to SQS |
| `internal/email` | Email templates (`templates/*.tmpl`) and the SES sender |
| `internal/draw` | Santa → santee draw and redraw (no AWS calls) |
| `internal/models` | Shared shapes: API bodies, stored records |
| `internal/store` | DynamoDB reads and writes; key layout in `docs/DATA_MODEL.md` |

## Commands
```sh
go test ./...                # unit tests; API tests that need DynamoDB are skipped
scripts/test-dynamodb.sh     # all tests, against DynamoDB Local in Docker
go vet ./...
```

## Build
You don't build by hand. `cdk synth` / `cdk deploy` (in `infra/`) cross-compiles `cmd/api` and `cmd/worker` each to a
Linux arm64 `bootstrap` binary for the `provided.al2023` runtime. It uses your local `go` (1.27+),
or Docker if Go isn't installed.
