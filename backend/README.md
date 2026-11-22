# backend

Go code for the Lambdas. CDK builds and deploys it from `infra/`.

| Path | What |
|---|---|
| `cmd/api` | API Lambda entry point (behind API Gateway) |
| `cmd/draw` | Try the draw by hand: `go run ./cmd/draw -remove Bob -add Erin Alice Bob Carol Dave` |
| `internal/api` | Request routing and handlers |
| `internal/auth` | Who's calling: Google host or invite-token guest |
| `internal/draw` | Santa → santee draw and redraw (no AWS calls) |
| `internal/models` | Shared shapes: API bodies, stored records |
| `internal/store` | DynamoDB key layout (see `docs/DATA_MODEL.md`) |

## Commands
```sh
go test ./...   # unit tests
go vet ./...
```

## Build
You don't build by hand. `cdk synth` / `cdk deploy` (in `infra/`) cross-compiles `cmd/api` to a
Linux arm64 `bootstrap` binary for the `provided.al2023` runtime. It uses your local `go` (1.27+),
or Docker if Go isn't installed.
