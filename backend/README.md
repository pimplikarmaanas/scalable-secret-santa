# backend

Go code for the Lambdas. CDK builds and deploys it from `infra/`.

| Path | What |
|---|---|
| `cmd/api` | API Lambda entry point (behind API Gateway) |
| `cmd/worker` | Worker Lambda entry point (reads the SQS jobs queue, sends email) |
| `cmd/transcode` | Transcode Lambda entry point (reads S3 upload notifications from SQS) |
| `cmd/supercut` | Supercut Lambda entry point (reads its own SQS queue, joins an event's videos into one) |
| `cmd/local` | The API on your machine for manual testing (`scripts/dev.sh`) |
| `internal/handler/api` | Request routing, sign-in checks and handlers (endpoints: `docs/API.md`) |
| `internal/handler/worker` | Runs a batch of jobs and reports only the failed ones back to SQS |
| `internal/handler/transcode` | Converts uploaded videos to MP4 and records the result |
| `internal/handler/supercut` | Converts an event's clips to one size and joins them |
| `internal/clients` | One file per external system: DynamoDB (key layout in `docs/DATA_MODEL.md`), SQS, SES, S3, CloudFront, SSM, Google, ffmpeg |
| `internal/models` | Shared shapes, job types, errors and the interfaces handlers depend on |
| `internal/auth` | Tokens and host IDs |
| `internal/email` | Email templates (`templates/*.tmpl`) and rendering |
| `internal/draw` | Santa → santee draw (no AWS calls) |

## Commands
```sh
go test ./...                # unit tests; API tests that need DynamoDB are skipped
scripts/test-dynamodb.sh     # all tests, against DynamoDB Local in Docker
go vet ./...
```

`scripts/dev.sh` runs the API locally, and `scripts/dev-video.sh` runs it with the real video pipeline.

## Build
You don't build by hand. `cdk synth` / `cdk deploy` (in `infra/`) cross-compiles `cmd/api`, `cmd/worker`, `cmd/transcode` and `cmd/supercut` each to a
Linux arm64 `bootstrap` binary for the `provided.al2023` runtime. It uses your local `go` (1.27+),
or Docker if Go isn't installed.
