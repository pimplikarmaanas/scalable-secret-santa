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
User → UI (static site via CloudFront) → API Gateway (HTTP API) → API Lambda (Go) → {S3, DynamoDB, Amazon API, SQS}

SQS jobs queue → Worker Lambda (Go) → SES (and DynamoDB). See Decision 8.

SQS supercut queue → Supercut Lambda (Go + ffmpeg) → S3 (and DynamoDB). See Decision 9.

The diagram image still shows ECS. It was drawn before Decision 1 was settled in favour of Lambda.

### Components
| Component | Purpose |
|---|---|
| **UI** | Frontend, served as static assets from S3 via CloudFront |
| **S3 (static)** | Hosts the built HTML/JS/CSS for the UI. The bucket is private and readable only by CloudFront (Origin Access Control). No CORS is needed, since CloudFront serves it on the site's own domain. |
| **Repo** | Source of truth; infrastructure managed with **AWS CDK** |
| **API Gateway (HTTP API)** | Public entry point for backend calls (see Decision 1) |
| **API Lambda** | Main backend, **written in Go**. Compiled and uploaded at deploy time, and runs only when a request arrives. Checks who's calling, reads and writes DynamoDB, runs the draw, and queues slow work on SQS. |
| **SQS (jobs + DLQ)** | One message per background job (one email each). Failed jobs retry; after 3 receives they move to the dead-letter queue for 14 days. |
| **Worker Lambda** | Reads the jobs queue in batches and sends each email through SES, so the website never waits on email. |
| **Supercut Lambda** | Makes an event's supercut: converts each clip, then joins them (Decision 9). |
| **S3 (blob)** | Stores uploaded videos, converted MP4s and supercuts |
| **DynamoDB** | Event status; Santa → Santee assignments; hashed participant tokens. Key layout: [DATA_MODEL.md](DATA_MODEL.md) |
| **SES** | Sign-in links, invites, draw emails, new-message alerts. Sent only by the worker. |

## Design Notes / Goals
1. **Easy signups:** Only the host signs in, with Google or an emailed link (Decision 7). Other participants get unique tokens or signed URLs instead of signing up.
2. **Security**
3. **Scalability:** Support up to X users (target TBD)

## Design Decisions & Alternatives
Each decision lists the primary plan first, then fallbacks if it doesn't work out.

### 1. API layer and compute ✅ Decided: API Gateway → Lambda (Go)
A browser can't call ECS directly; something public has to sit in front of it. The app is busy a few weeks a year, so an always-on container isn't worth paying for.
- **Chosen:** API Gateway (HTTP API) → Lambda (Go). Nothing to turn on or off by hand. Lambda starts per request, cold starts add ~0.1–0.3 s after idle periods, and it costs ~$1.20 per million requests (within the free tier at our traffic).
  - **Limits:** API Gateway waits at most **30 s** per request, and Lambda runs at most **15 min**. Keep API calls fast, and send slow work direct to S3 (video) or to a background Lambda (e.g. bulk SES emails). Don't keep state in memory between requests.
- **Rejected:** API Gateway → VPC link → ECS, and ALB → ECS. An always-on container plus a load balancer and possibly a NAT gateway comes to ~$25–60/month, over the $20 spend limit.

### 2. Wishlist integration ✅ Decided: typed in by hand
Amazon has no public wishlist API. The Product Advertising API (PA-API) requires an approved Amazon Associates account with qualifying sales.
- ✅ **Chosen:** Each guest types their ideas by hand: name, plus an optional link (any store), price and note. Up to 50, in the order they like; their santa sees the list on the Santee page.
- **Rejected for now:** fetching the photo, title and price from the pasted link (Open Graph tags). The API Lambda would fetch any URL a guest gives it, which needs guards against reaching internal addresses (SSRF), and many shops, Amazon included, block it anyway.
- **No photos:** a photo link would load from a server the santee picks whenever their santa opens the page, which could tell the santee who their santa is (IP address, time).
- **Alt A:** PA-API for product lookup/search, if an Associates account gets approved.

### 3. Video upload ✅ Built (`backend/internal/clients`, `backend/internal/handler/transcode`)
- ✅ **Decided: Primary.** Browser uploads directly to S3 via a **presigned POST** issued by the backend. Video bytes never pass through Lambda. POST (not PUT) because only a POST policy can enforce a max file size (`content-length-range`).
- **Alt A:** S3 multipart upload with presigned part URLs for large files (>100 MB) or unreliable connections.
- **Alt C (now offered alongside uploads for videos over 5 minutes or 1 GB):** Participants upload their video to YouTube as **Unlisted** and paste the link. The site stores only the URL and shows it in an embedded YouTube player. It costs $0, needs no S3 video bucket or signed URLs, and YouTube handles playback on every device. Trade-offs: anyone with the link can watch, participants need a YouTube account, and the surprise is less private.
- **Constraint:** Enforce max file size and allowed content types (e.g., video/mp4, video/quicktime) when issuing the presigned URL.
- **Built:**
  - `POST /v1/me/video/upload` returns a presigned POST for `uploads/{eventId}/{santaId}/{santeeId}/{uploadId}`: mp4, mov or webm, up to 1 GB (2 minutes of iPhone 4K at 60 fps is about 900 MB). The page refuses clips over 5 minutes; the server cuts at 305 s.
  - Longer or bigger videos: `PUT /v1/me/video/link` takes an Unlisted YouTube link instead (Alt C, kept as an option). Only the 11-character video ID is stored, and it plays in a `youtube-nocookie.com` embed. It replaces any uploaded video; a later upload replaces the link once it's converted.
  - **Conversion:** S3 reports each new object under `uploads/` to the `VideoUploads` SQS queue. The transcode Lambda (Go + an ffmpeg 7.0.2 static arm64 layer, pinned by SHA-256 in `infra/lib/resources/ffmpeg.ts`) converts it to 720p (short side) H.264/AAC MP4 with `+faststart`, tone-maps iPhone HDR (HLG/PQ) to SDR, and writes `videos/{eventId}/{uploadId}.mp4`. 3008 MB memory (this account's Lambda cap; about 1.75 vCPUs), 15 min timeout, 2 GB `/tmp`, one video per run, at most 10 at once (caps how fast a burst of uploads can spend; the account allows 1000 concurrent Lambda runs). Unusable files are marked `failed` with a message and not retried; S3/DynamoDB errors are retried 20 min apart (the queue's visibility timeout), then go to a dead-letter queue with an alarm.
  - **Time limit:** ffmpeg is stopped 90 s before the Lambda's 15-minute deadline and the upload marked `failed` ("took too long to convert"), without a retry, which would only time out again. Otherwise a timed-out Lambda would leave the video at `processing` with nobody told. For the same reason every message stops 30 s before the deadline and a panic becomes an error, so the last try can still mark the video `failed`. Each run logs how long download, conversion and upload took, plus the input's codec, size, frame rate and HDR. Measured: a 1:41 iPhone HDR clip (211.6 MB) converts in about 7 min (`veryfast`; `superfast` was no quicker and made a 2.5x bigger file).
  - **Failure emails:** when an upload fails, the santa (never the santee) gets `email.video_failed` with the reason, and a note if their earlier video still plays. After the unlock it says a new one can't be added instead. Each upload gets at most one of these. Uploads that never arrive (tab closed mid-upload) are caught by `video.upload_check` jobs: queued 15 min after the upload starts, re-queued every 15 min, and after 2 h the upload is marked `failed` and the email sent. The same check catches a video still `processing` 2 h after the transcoder's last try.
  - **Re-uploads never lose a working video.** The item keeps the MP4 that plays now apart from the latest attempt. The old MP4 plays until the new one is ready, then is deleted; a failed or abandoned re-upload leaves it in place.
  - Originals are deleted after conversion; a lifecycle rule removes any left in `uploads/` after 2 days.
  - **Why convert at all:** iPhones record HEVC (often HDR), which Chrome and Firefox only play with hardware support. Every upload becomes one H.264 MP4 that plays everywhere. HLS and multiple resolutions weren't needed for short clips watched by a few people.

### 4. Video playback ✅ Built
- ✅ **Decided: Primary.** Serve MP4 through a separate video CloudFront distribution that only accepts **signed URLs**. Browsers handle range requests natively, so seeking and progressive loading work without extra infrastructure. Videos expire from the bucket after 180 days.
  - **Signing key:** the public key is in `infra/keys/video-signing-public.pem` (CDK uploads it as a CloudFront key group). The private key lives only in SSM Parameter Store as SecureString `/flockmas/video-signing-private-key` (us-east-2), created by hand. `*.pem` is gitignored except public keys. To rotate: generate a new pair, replace the public key file, update the parameter, deploy.
- **Who can watch (videos are a surprise):**
  - **Santa:** their own video, any time (`GET /v1/me/video`).
  - **Host, before the party:** a status board of which santees have a video, with no links or santa names (`GET /v1/events/{eventId}/videos`). The host is usually a guest too, so they can't watch ahead either.
  - **Host, at the party (reveal):** guests take turns opening gifts, in an order chosen at the party. The host picks the guest on the reveal page (`GET …/reveal` lists santees and their videos, with no Santa names) and plays their video. `POST …/reveal/{santeeId}` then shows who the Santa was, only when the host taps Reveal. This covers the video made for the host as well.
  - **Everyone, after the unlock:** the host presses unlock (`POST …/unlock`, immediate). Every guest can then see all pairs and watch or download every video (`GET /v1/me/pairs`), and everyone is emailed. **Only the host unlocks, and only once every Secret Santa is revealed; nothing unlocks by date.** If the host never unlocks, guests never see the full list.
  - **Santee:** nothing before the unlock, not even a hint that a video exists: `GET /v1/me/video/received` is a plain 404 until then. Before the unlock, no email about videos goes to the santee.
  - **Downloads:** a signed link with `response-content-disposition`, which the video distribution's cache policy forwards to S3 (the only query string it forwards), so the file saves as `Secret Santa video from <santa> to <santee>.mp4`.
  - Signed links last 6 hours. MP4 keys hold no participant IDs, so a link can't reveal who made it.
- **Alt A:** Transcode to HLS with AWS Elemental MediaConvert (triggered on S3 upload) for adaptive streaming. Only needed if videos are long/large or playback quality is an issue on mobile.
- **Alt B:** ~~Lightweight transcode-to-MP4 step~~: built as the primary (Lambda + ffmpeg), see Decision 3.
- **Alt C:** Embedded YouTube player for Unlisted links (see Decision 3, Alt C).

### 5. Santa → Santee assignment ✅ Primary built (`backend/internal/draw`)
- **Primary:** Shuffle participants randomly, then assign each person to the next one in the list (last → first), forming a single cycle. Guarantees nobody draws themselves, with no retry loop. With 3+ people, no two people draw each other either.
  - The shuffle uses a ChaCha8 generator seeded from `crypto/rand`, so draws can't be guessed.
  - **No redraw.** Once names are drawn nobody can be added or removed (`409 EVENT_LOCKED`), so the pairs, their notes and videos never change. (A redraw feature existed and was removed on 2026-11-25.)
- **Alt A (with exclusions, e.g. couples or last year's pairs):** Shuffle + validate, retrying up to N times; or model as a constraint/matching problem if exclusions are heavy.
- Store assignments in DynamoDB; make assignment a one-time, host-triggered action that locks the event.

### 6. Participant tokens / signed URLs
- **Primary:** Generate a random token (≥128 bits) per participant per event. Store only its **hash** in DynamoDB. Tokens have an expiry (e.g., event date + buffer) and are scoped to one event and one participant.
- **Alt A:** Signed JWT links (stateless). Simpler lookups, but harder to revoke; would need a revocation list.
- **Alt B:** Email magic links via SES that exchange the token for a short-lived session cookie.

### 7. Host sign-in ✅ Decided: Google or an email link
We don't run passwords. Hosts pick either way to sign in, and both land on the same account.
- **Google:** the frontend signs in with Google Identity Services and sends the **Google ID token** as `Authorization: Bearer <token>`.
  - The API Lambda checks it with `go-oidc`: signature against Google's keys (cached between requests), expiry, audience = our OAuth client ID, issuer, and `email_verified`.
  - `go-oidc` accepts both issuer forms Google uses (`https://accounts.google.com` and `accounts.google.com`).
  - ID tokens last 1 hour. The frontend gets a fresh one from Google.
  - Setup: create an OAuth **Web client** in Google Cloud Console with authorized JavaScript origins `https://flockmas.xyz` and `https://www.flockmas.xyz`, then put its client ID in `infra/cdk.json` as `googleClientId`. The client ID is public, not a secret.
- **Email link:** `POST /v1/auth/email/start` queues a one-time link (`/signin?token=lgn_…`, 15 minutes, at most one email per address per minute, 10 per caller per 10 minutes, and 20 a minute in total). `POST /v1/auth/email/verify` trades it for a 30-day session token (`ses_…`), sent as the bearer from then on.
- **One account per email:** the host ID is a hash of the lowercased email, so Google and email sign-in see the same events.
- **Why there's no API Gateway authorizer:** a JWT authorizer accepts one issuer per route, so it can't take both Google tokens and our session tokens. The Lambda checks sign-in for every route instead, using the route's access level (public, host, participant).
- **Rejected:** Cognito. More setup, and we don't need passwords. A Lambda authorizer: a second Lambda on every request for the same checks.

### 8. Background jobs ✅ Built: SQS → worker Lambda
The API Lambda saves its change, puts one job per email on the jobs queue, and responds right away. The worker sends the emails.
- **Job shape:** `{"v":1,"id":…,"type":"email.invite",…}` (`backend/internal/models/job.go`).
  - Jobs carry IDs, not names or addresses, so a retry uses current data.
  - Sign-in and invite links are the exception. Only their hash is stored, so the job carries the link, as the email body does. The queues are encrypted (SQS-managed).
- **Types:** `email.signin`, `email.invite`, `email.draw`, `email.message_alert`, `email.video_failed`, `email.videos_unlocked`, `email.event_updated`, plus `video.upload_check` (no email; it can re-queue itself with an SQS delay of up to 15 min, so the worker may send to its own queue).
- **Retries:** the worker reports only failed jobs (`ReportBatchItemFailures`), so if Bob's email fails, only Bob's job comes back. After `maxReceiveCount: 3` receives, the job moves to the dead-letter queue and stays 14 days. A CloudWatch alarm fires as soon as the DLQ isn't empty; deploy with `-c alarmEmail=…` to get it by email.
- **Resending from the DLQ:** `aws sqs start-message-move-task --source-arn <DLQ arn>` moves the jobs back to the main queue.
- **Duplicates:** SQS can deliver a message twice. The worker records `JOB#<id>` after sending and skips jobs it has already sent.
- **Dropped, not retried:** jobs that can never work, such as bad JSON or a participant removed since the job was queued.
- **SES rate:** the sandbox allows 1 email/s and 200/day. At most 2 worker copies run at once (the lowest SQS allows), 5 jobs each, 2 s apart. After production access, lower `SEND_GAP_MS` in `infra/lib/backend-stack.ts`.
- **Timeouts:** the worker times out after 60 s and the queue's visibility timeout is 360 s (6x, per AWS guidance).
- **Video uploads** use their own queue (`VideoUploads`) and the transcode Lambda, not this worker: they need minutes, 3 GB and `/tmp`. Its dead-letter alarm shares the same alarm topic.
- **Supercuts** use their own queue (`Supercut`) and Lambda too (Decision 9), with its own dead-letter alarm on the same topic.
- **Not yet:** throttling new-message alerts.

### 9. Supercut ✅ Built (`backend/internal/handler/supercut`)
After the unlock and every reveal, the host can join all uploaded videos into one MP4 that guests can watch and download (`POST /v1/events/{eventId}/supercut`, API.md).
- **Who and when:** host only, events of up to 30 guests, after the unlock and once every Santa is revealed. One build at a time; a finished supercut is final (videos can't change after the unlock); it stops after 3 failed tries. A build still running after 2 hours counts as failed.
- **What goes in:** uploaded videos in santee-name order. YouTube links can't be downloaded and are listed as skipped. Videos 60+ days old have expired and are skipped; one gone by the time its clip runs is skipped as `missing`, and one ffmpeg can't convert (or whose upload failed to convert) as `failed`. It won't start while a video is still uploading or converting (`409 VIDEOS_CONVERTING`): that video would be left out of a final supercut.
- **Why not one Lambda:** no run can pass 15 minutes, and re-encoding 30 five-minute clips takes far longer. So each clip is its own run, then one join run.
  - **Clip step** (`supercut.clip`, one per video): convert to the shared part format: 1280×720, 30 fps, H.264 capped at 2 Mbps with a keyframe every 2 s, AAC 48 kHz stereo. Portrait or square clips sit over a blurred, enlarged copy of themselves; silent clips get a silent track (joining fails otherwise). Parts go to `supercut-parts/{eventId}/{runId}/{n}.mp4`.
  - **Counting:** each clip adds itself to the `SUPERCUT` item's `doneClips` set on condition it isn't there yet, so a repeated SQS delivery counts once. The run that counts the last clip queues `supercut.join`; a repeat may queue it twice, and the second finds the run finished.
  - **Join step** (`supercut.join`): download the parts, join them with ffmpeg's concat demuxer without re-encoding, write `supercuts/{eventId}/{runId}.mp4`, mark it ready, delete the parts.
- **Why faststart in `/tmp`, not streamed to S3:** tested 2026-12-21. A fragmented MP4 streamed while joining seeks fine but opens slowly: browsers read every fragment first (10 min at 2 MB/s: Chrome 2.6 s, WebKit 19.4 s, against 0.4 s for faststart), and it grows with length. faststart rewrites the file in place, so the disk needs about 1× its size. 30 five-minute clips make about 2.5 h and 2.4 GB; the Lambda has 10 GB of `/tmp`.
- **Limits:** 3008 MB, 15 min, 10 GB `/tmp`, 5 runs at once (30 clips take about 6 rounds). ffmpeg stops 90 s before the deadline: a slow clip is skipped, a slow join fails the build.
- **Failures:** a problem with the video itself (gone, no video stream, or ffmpeg can't convert it in time) skips that clip, since trying again wouldn't help. Errors on our side (S3, DynamoDB, ffprobe failing on a file our transcoder made, a panic) are retried, and on a task's 3rd delivery the whole build fails instead of leaving the clip out: a finished supercut is final, and the host can try a failed one again. Failed builds count toward the 3 tries, except a build whose clips couldn't be queued at all. Every task stops 30 s before the Lambda's deadline and a panic becomes an error, so even a stalled transfer on the last delivery fails the build cleanly. The queue's visibility timeout is 20 min (not 6× the timeout like the jobs queue), so 3 tries fit well inside the 2 h after which a build counts as stuck. A failed build emails the host (`email.supercut_failed`, sent by the jobs worker).
- **Expiry:** the supercut gets 180 days from when it's made (the bucket's rule). Parts left behind expire after 2 days.
- **Not yet:** an email to the host when it's ready; title cards (the pinned ffmpeg has no `drawtext`, so cards would be images made in Go).

## Task Breakdown
1. **UI**
   1. Frontend design
   2. Backend connection
      - API layer setup and connection (see Decision 1)
2. **Backend**
   1. **Static asset hosting** (owner: James). ✅ **Done.** Live at https://flockmas.xyz (CloudFront `d1zncbps00mmi4.cloudfront.net`, stack `SecretSantaStaticSite` in us-east-2).
      - ✅ Generate and upload HTML to S3 (`BucketDeployment` uploads the Vite build in `web/dist/` on each deploy)
      - ✅ Private bucket + CloudFront (OAC, HTTPS redirect, fallback to `index.html` for unknown paths). The static bucket needs no CORS. CORS matters for the API and the video upload bucket.
      - ✅ Custom domain `flockmas.xyz` + `www`: ACM certificate issued in us-east-1 and attached in CDK. DNS stays at Namecheap instead of Route 53.
      - ✅ Namecheap DNS: `ALIAS @` and `CNAME www` → `d1zncbps00mmi4.cloudfront.net`. Leave the ACM validation CNAMEs in place for renewals.
   2. **Blob storage for videos + playback for creator and uploader** (owner: Maanas)
      - ✅ Infra: private video bucket (POST CORS, 180-day expiry), signed-URL CloudFront distribution, key group, Lambda grants
      - ✅ Presigned POST upload endpoint (Decision 3)
      - ✅ CloudFront signed-URL playback endpoints for santa, host and santee (Decision 4)
      - ✅ Upload-done event → SQS → transcode Lambda converts and marks the video ready (Decision 3)
      - ✅ Video page in the site (`/me/video`): record or upload with progress, converting/failed/ready, cancel, and the received video after the unlock (replaced the old `video.html` test page)
      - ✅ Party API: host picks a santee, plays their video, then reveals their Santa; host-only unlock (emails everyone), all pairs with download links after the unlock
      - ✅ Host party page and guest "all videos" page
      - Frontend: tell people videos are kept for 180 days after upload (the bucket's expiry rule), e.g. next to the upload and download buttons, so guests download the ones they want to keep
   3. **Main logic** (split between both, depending on what's in progress and what's left). Endpoints: [API.md](API.md)
      - ✅ Host sign-in: Google or email link (Decision 7)
      - ✅ Event creation and details: location, date, budget, notes
      - ✅ Participants: add and remove before the draw; fixed after it
      - ✅ Santee assignment (Decision 5)
      - ✅ Invite tokens for participants (Decision 6)
      - ✅ Messages between santa and santee
   4. ✅ **Wishlist** (Decision 2)
   5. **SES connection** ✅ Worker Lambda sends all email (Decision 8). Still in the SES sandbox: only verified addresses receive mail until production access is approved.
