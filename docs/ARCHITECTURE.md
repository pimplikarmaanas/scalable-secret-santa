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

![Architecture diagram](image.png)

## Environment
- **AWS account:** Free plan (Builder ID sign-in, "projects + Team" console) with a **$20/month spend limit**. Avoid always-on costly resources like NAT gateways and load balancers. Activating "advanced features" (IAM, Identity Center, Organizations) can't be undone and removes the spend limit, so don't do it unless a needed service is blocked.
- **Region:** `us-east-2` for the app stacks. The CloudFront certificate is the one exception: it lives in `us-east-1`, because CloudFront requires that.
- **Domain:** `flockmas.xyz` (plus `www`), registered at **Namecheap**, and DNS stays there. There's no Route 53 hosted zone. Records are added by hand at Namecheap.
- **API domain (not set up yet):** `api.flockmas.xyz` needs an ACM certificate in **us-east-2** (not us-east-1), validated by CNAME at Namecheap. Then pass `customDomain` to `BackendStack` in `infra/bin/app.ts` and add `CNAME api → ApiDomainTarget` (stack output).
- **Email (SES, us-east-2):** domain identity `flockmas.xyz` with Easy DKIM (RSA 2048), created with the CLI. Its 3 DKIM CNAMEs and a `_dmarc` TXT record live at Namecheap. The domain is verified (DKIM SUCCESS). The account is in the SES sandbox (200 emails/day, verified recipients only). Production access (transactional) was requested 2026-11-13 and is pending AWS review.
- **Access:** teammates are added through the console's **Team** page. The CLI signs in with `aws login`.

## Architecture (request flow)
User → UI (static site via CloudFront) → API Gateway (HTTP API) → Lambda (Go) → {S3, DynamoDB, Amazon API, SES}

The diagram image still shows ECS. It was drawn before Decision 1 was settled in favour of Lambda.

### Components
| Component | Purpose |
|---|---|
| **UI** | Frontend, served as static assets from S3 via CloudFront |
| **S3 (static)** | Hosts the built HTML/JS/CSS for the UI. The bucket is private and readable only by CloudFront (Origin Access Control). No CORS is needed, since CloudFront serves it on the site's own domain. |
| **Repo** | Source of truth; infrastructure managed with **AWS CDK** |
| **API Gateway (HTTP API)** | Public entry point for backend calls (see Decision 1) |
| **Lambda** | Main backend, **written in Go**. Compiled and uploaded at deploy time, and runs only when a request arrives. |
| **S3 (blob)** | Stores uploaded videos |
| **DynamoDB** | Event status; Santa → Santee assignments; hashed participant tokens. Key layout: [DATA_MODEL.md](DATA_MODEL.md) |
| **Amazon API** | Wishlist integration (see Decision 2) |
| **SES** | Email updates and notifications |

## Design Notes / Goals
1. **Easy signups:** Only the host signs in, with Google (Decision 7). Other participants get unique tokens or signed URLs instead of signing up.
2. **Security**
3. **Scalability:** Support up to X users (target TBD)

## Design Decisions & Alternatives
Each decision lists the primary plan first, then fallbacks if it doesn't work out.

### 1. API layer and compute ✅ Decided: API Gateway → Lambda (Go)
A browser can't call ECS directly; something public has to sit in front of it. The app is busy a few weeks a year, so an always-on container isn't worth paying for.
- **Chosen:** API Gateway (HTTP API) → Lambda (Go). Nothing to turn on or off by hand. Lambda starts per request, cold starts add ~0.1–0.3 s after idle periods, and it costs ~$1.20 per million requests (within the free tier at our traffic).
  - **Limits:** API Gateway waits at most **30 s** per request, and Lambda runs at most **15 min**. Keep API calls fast, and send slow work direct to S3 (video) or to a background Lambda (e.g. bulk SES emails). Don't keep state in memory between requests.
- **Rejected:** API Gateway → VPC link → ECS, and ALB → ECS. An always-on container plus a load balancer and possibly a NAT gateway comes to ~$25–60/month, over the $20 spend limit.

### 2. Wishlist integration
Amazon has no public wishlist API. The Product Advertising API (PA-API) requires an approved Amazon Associates account with qualifying sales.
- **Primary:** Users paste product links (Amazon or any store). Backend stores URL, title, price, and image, entered manually or fetched from page metadata (Open Graph tags).
- **Alt A:** PA-API for product lookup/search, if an Associates account gets approved.
- **Alt B:** Users link to their existing public Amazon wishlist URL (stored as a link only; no data pulled).

### 3. Video upload
- ✅ **Decided: Primary.** Browser uploads directly to S3 via a **presigned POST** issued by the backend. Video bytes never pass through Lambda. POST (not PUT) because only a POST policy can enforce a max file size (`content-length-range`).
- **Alt A:** S3 multipart upload with presigned part URLs for large files (>100 MB) or unreliable connections.
- **Alt C (worst-case fallback; replaces Decisions 3 and 4):** Participants upload their video to YouTube as **Unlisted** and paste the link. The site stores only the URL and shows it in an embedded YouTube player. It costs $0, needs no S3 video bucket or signed URLs, and YouTube handles playback on every device. Trade-offs: anyone with the link can watch, participants need a YouTube account, and the surprise is less private.
- **Constraint:** Enforce max file size and allowed content types (e.g., video/mp4, video/quicktime) when issuing the presigned URL.

### 4. Video playback
- ✅ **Decided: Primary.** Serve MP4 through a separate video CloudFront distribution that only accepts **signed URLs**. Browsers handle range requests natively, so seeking and progressive loading work without extra infrastructure. Videos expire from the bucket after 60 days.
  - **Signing key:** the public key is in `infra/keys/video-signing-public.pem` (CDK uploads it as a CloudFront key group). The private key lives only in SSM Parameter Store as SecureString `/flockmas/video-signing-private-key` (us-east-2), created by hand. `*.pem` is gitignored except public keys. To rotate: generate a new pair, replace the public key file, update the parameter, deploy.
- **Alt A:** Transcode to HLS with AWS Elemental MediaConvert (triggered on S3 upload) for adaptive streaming. Only needed if videos are long/large or playback quality is an issue on mobile.
- **Alt B:** If iPhone .mov uploads cause playback problems, add a lightweight transcode-to-MP4 step (MediaConvert or a Lambda with ffmpeg).
- **Alt C:** Embedded YouTube player for Unlisted links (see Decision 3, Alt C).

### 5. Santa → Santee assignment ✅ Primary built (`backend/internal/draw`)
- **Primary:** Shuffle participants randomly, then assign each person to the next one in the list (last → first), forming a single cycle. Guarantees nobody draws themselves, with no retry loop. With 3+ people, no two people draw each other either.
  - The shuffle uses a ChaCha8 generator seeded from `crypto/rand`, so draws can't be guessed.
  - **Redraw** keeps the cycle and changes as few pairs as possible, so most message threads and videos survive. A removed person's santa takes over their santee (1 pair changes). A new person goes between a random santa and that santa's santee (1 existing pair changes). Fewer than 3 people left → `VALIDATION_ERROR`.
- **Alt A (with exclusions, e.g. couples or last year's pairs):** Shuffle + validate, retrying up to N times; or model as a constraint/matching problem if exclusions are heavy.
- Store assignments in DynamoDB; make assignment a one-time, host-triggered action that locks the event.

### 6. Participant tokens / signed URLs
- **Primary:** Generate a random token (≥128 bits) per participant per event. Store only its **hash** in DynamoDB. Tokens have an expiry (e.g., event date + buffer) and are scoped to one event and one participant.
- **Alt A:** Signed JWT links (stateless). Simpler lookups, but harder to revoke; would need a revocation list.
- **Alt B:** Email magic links via SES that exchange the token for a short-lived session cookie.

### 7. Host sign-in ✅ Decided: Google only
We don't run our own login. Google handles sign-in, passwords and 2FA.
- **Chosen:** The frontend signs in with Google Identity Services and sends the **Google ID token** as `Authorization: Bearer <token>`. API Gateway's JWT authorizer checks it (issuer `https://accounts.google.com`, audience = our OAuth client ID) on `/v1/events` and `/v1/events/*` before the Lambda runs. The host ID is the token's `sub` claim.
  - ID tokens last 1 hour. The frontend gets a fresh one from Google; there's no refresh logic on our side.
  - Setup: create an OAuth **Web client** in Google Cloud Console with authorized JavaScript origins `https://flockmas.xyz` and `https://www.flockmas.xyz`, then put its client ID in `infra/cdk.json` as `googleClientId`. The client ID is public, not a secret.
- **Rejected:** Cognito (Google + email/password). More setup, and we don't need our own accounts.

## Task Breakdown
1. **UI**
   1. Frontend design
   2. Backend connection
      - API layer setup and connection (see Decision 1)
2. **Backend**
   1. **Static asset hosting** (owner: James). ✅ **Done.** Live at https://flockmas.xyz (CloudFront `d1zncbps00mmi4.cloudfront.net`, stack `SecretSantaStaticSite` in us-east-2).
      - ✅ Generate and upload HTML to S3 (`BucketDeployment` uploads `web/` on each deploy)
      - ✅ Private bucket + CloudFront (OAC, HTTPS redirect, fallback to `index.html` for unknown paths). The static bucket needs no CORS. CORS matters for the API and the video upload bucket.
      - ✅ Custom domain `flockmas.xyz` + `www`: ACM certificate issued in us-east-1 and attached in CDK. DNS stays at Namecheap instead of Route 53.
      - ✅ Namecheap DNS: `ALIAS @` and `CNAME www` → `d1zncbps00mmi4.cloudfront.net`. Leave the ACM validation CNAMEs in place for renewals.
   2. **Blob storage for videos + playback for creator and uploader** (owner: Maanas)
      - ✅ Infra: private video bucket (POST CORS, 60-day expiry), signed-URL CloudFront distribution, key group, Lambda grants
      - Presigned POST upload endpoint (Decision 3)
      - CloudFront signed-URL playback endpoint; HLS only if needed (Decision 4)
      - Upload-done event → SQS → worker marks video ready (with step 7)
   3. **Main logic** (split between both, depending on what's in progress and what's left)
      - Event creation
      - Santee assignment (Decision 5)
      - Event details: location, date, constraints, etc.
      - Token / signed URL creation for participants (Decision 6)
   4. **Wishlist integration** (Decision 2)
   5. **SES connection**
