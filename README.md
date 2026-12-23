# Flockmas (scalable-secret-santa)

A Secret Santa web app for our friend group, made by yours truly James Wang and Maanas Pimplikar.

A host signs in (Google or an emailed link), creates an event and invites people. Guests don't make accounts; they get their own link. The host runs the draw, everyone learns who their santee is, and they can keep a wishlist, record a video for their santee and send messages. At the party the host reveals the pairs one at a time, then unlocks the videos for everyone and can join them into one supercut.

## Layout

| Path | What |
|---|---|
| `backend/` | Go Lambdas: API, email worker, video transcoder, supercut builder ([README](backend/README.md)) |
| `web/` | React + TypeScript + Vite frontend ([README](web/README.md)) |
| `infra/` | AWS CDK stacks ([README](infra/README.md)) |
| `docs/` | [Architecture](docs/ARCHITECTURE.md), [API](docs/API.md), [data model](docs/DATA_MODEL.md), [testing](docs/TESTING.md) |
| `flockmas-design/` | UI designs the frontend is built from |

## How it runs

Browser → CloudFront (static site from S3) → API Gateway → API Lambda → DynamoDB / S3 / SQS.
Emails go through an SQS queue to a worker Lambda that sends them with SES. Uploaded videos land in S3 and a transcode Lambda converts them to MP4. A supercut Lambda joins an event's videos into one file when the host asks. Videos and supercuts are deleted after 180 days. Everything is in `us-east-2`.

## Run it locally

Needs Go 1.27+, Node 24 and Docker.

```sh
# API on :8080, with DynamoDB Local in Docker; emails are printed to the terminal
backend/scripts/dev.sh -site http://localhost:5173

# In another terminal: the site on :5173
cd web && npm install && npm run dev
```

## Test

```sh
cd backend && go vet ./... && go test ./...   # add scripts/test-dynamodb.sh for the DynamoDB tests
cd web && npm run build                        # type-check and build
cd infra && npm test
```

## Deploy

GitHub Actions (`.github/workflows/deploy.yml`) runs the tests on every push and PR, and deploys the backend and the site when `main` changes, so merging a PR is a deploy. One-time setup is in the [infra README](infra/README.md).
