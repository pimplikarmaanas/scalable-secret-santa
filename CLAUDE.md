# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project status

This is an early-stage project. No code, build tooling, or tests exist yet. Once they do, add the build, lint, test, and deploy commands (including CDK synth/deploy) here.

## Architecture reference

The full design is in `docs/ARCHITECTURE.md` and is imported below. Treat it as the source of truth for design intent:

- Each design decision lists a **Primary** approach and fallbacks (**Alt A/B**). Implement the Primary unless the user says otherwise. Decision 1 (API Gateway vs. ALB vs. Lambda) is still open, so confirm before building that layer.
- Points that cut across several components:
  - Only the host has an account. Participants authenticate with per-event, per-participant random tokens. Only the token **hash** is stored in DynamoDB.
  - Video bytes never pass through the Go backend. Uploads use presigned S3 PUT URLs, and playback uses CloudFront signed URLs.
  - Assignment is a one-time action the host triggers, and it locks the event.
- Ownership: static hosting belongs to James, and video storage/playback belongs to Maanas. The main logic is shared.

When the implementation moves away from the doc (for example, an Alt option is adopted or a decision is settled), update `docs/ARCHITECTURE.md` to match.

@docs/ARCHITECTURE.md
