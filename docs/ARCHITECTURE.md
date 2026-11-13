# Secret Santa App: Architecture Reference

## Overview
A web app for running Secret Santa gift exchanges. A host creates an event, and participants join through unique links. Participants can see their assigned recipient ("santee"), build wishlists, upload a video for their santee, and send messages.

## User Roles & Features
1. **Creator (host)**
   - Create a Secret Santa event
   - Choose location and date
   - Set budget and other constraints
2. **Participant (user)**
   - Find their assigned secret santee
   - Upload a video for their santee
   - Add wishlist items
   - Send messages to their santee

## Architecture (request flow)
User → UI (static site via CloudFront) → API layer → Backend service on ECS (Go) → {S3, DynamoDB, Amazon API, SES}

### Components
| Component | Purpose |
|---|---|
| **UI** | Frontend, served as static assets from S3 via CloudFront |
| **S3 (static)** | Hosts the built HTML/JS/CSS for the UI |
| **Repo** | Source of truth; infrastructure managed with **AWS CDK** |
| **API layer** | Entry point for backend calls (see Decision 1) |
| **ECS** | Main backend service, **written in Go** |
| **S3 (blob)** | Stores uploaded videos |
| **DynamoDB** | Event status; Santa → Santee assignments; hashed participant tokens |
| **Amazon API** | Wishlist integration (see Decision 2) |
| **SES** | Email updates and notifications |

## Design Notes / Goals
1. **Easy signups:** Only the host creates an account. Other participants get unique tokens or signed URLs instead of signing up.
2. **Security**
3. **Scalability:** Support up to X users (target TBD)

## Design Decisions & Alternatives
Each decision lists the primary plan first, then fallbacks if it doesn't work out.

### 1. API layer in front of the backend
The original diagram connects the UI directly to ECS, while the task list includes API Gateway. Pick one.
- **Primary:** API Gateway (HTTP API) → VPC link → ECS. Provides throttling, request validation, and auth hooks.
- **Alt A:** Application Load Balancer → ECS. Simpler; no API Gateway features, but fewer moving parts.
- **Alt B:** API Gateway → Lambda (Go) instead of ECS. Cheapest and simplest for low/bursty traffic; no containers to manage. Good fit if usage is seasonal (it is — December).

### 2. Wishlist integration
Amazon has no public wishlist API. The Product Advertising API (PA-API) requires an approved Amazon Associates account with qualifying sales.
- **Primary:** Users paste product links (Amazon or any store). Backend stores URL, title, price, and image, entered manually or fetched from page metadata (Open Graph tags).
- **Alt A:** PA-API for product lookup/search, if an Associates account gets approved.
- **Alt B:** Users link to their existing public Amazon wishlist URL (stored as a link only; no data pulled).

### 3. Video upload
- **Primary:** Browser uploads directly to S3 via **presigned PUT URLs** issued by the backend. Video bytes never pass through ECS.
- **Alt A:** S3 multipart upload with presigned part URLs for large files (>100 MB) or unreliable connections.
- **Constraint:** Enforce max file size and allowed content types (e.g., video/mp4, video/quicktime) when issuing the presigned URL.

### 4. Video playback
- **Primary:** Serve MP4 through CloudFront with **signed URLs/cookies**. Browsers handle range requests natively, so seeking and progressive loading work without extra infrastructure.
- **Alt A:** Transcode to HLS with AWS Elemental MediaConvert (triggered on S3 upload) for adaptive streaming. Only needed if videos are long/large or playback quality is an issue on mobile.
- **Alt B:** If iPhone .mov uploads cause playback problems, add a lightweight transcode-to-MP4 step (MediaConvert or a Lambda with ffmpeg).

### 5. Santa → Santee assignment
- **Primary:** Shuffle participants randomly, then assign each person to the next one in the list (last → first), forming a single cycle. Guarantees nobody draws themselves, with no retry loop.
- **Alt A (with exclusions, e.g. couples or last year's pairs):** Shuffle + validate, retrying up to N times; or model as a constraint/matching problem if exclusions are heavy.
- Store assignments in DynamoDB; make assignment a one-time, host-triggered action that locks the event.

### 6. Participant tokens / signed URLs
- **Primary:** Generate a random token (≥128 bits) per participant per event. Store only its **hash** in DynamoDB. Tokens have an expiry (e.g., event date + buffer) and are scoped to one event and one participant.
- **Alt A:** Signed JWT links (stateless). Simpler lookups, but harder to revoke; would need a revocation list.
- **Alt B:** Email magic links via SES that exchange the token for a short-lived session cookie.

## Task Breakdown
1. **UI**
   1. Frontend design
   2. Backend connection
      - API layer setup and connection (see Decision 1)
2. **Backend**
   1. **Static asset hosting** (owner: James)
      - Generate and upload HTML to S3
      - Enable static hosting, CORS, etc., with CloudFront for access
      - (Optional) Route 53 hosted zone with custom domain → CloudFront
   2. **Blob storage for videos + playback for creator and uploader** (owner: Maanas)
      - Presigned PUT uploads direct to S3 (Decision 3)
      - CloudFront signed-URL playback; HLS only if needed (Decision 4)
   3. **Main logic** (split between both, depending on what's in progress and what's left)
      - Event creation
      - Santee assignment (Decision 5)
      - Event details: location, date, constraints, etc.
      - Token / signed URL creation for participants (Decision 6)
   4. **Wishlist integration** (Decision 2)
   5. **SES connection**
