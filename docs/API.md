# API

All paths start with `/v1`. Bodies are JSON. Every error looks like:

```json
{ "error": { "code": "VALIDATION_ERROR", "message": "name is required" } }
```

## Who can call what
Send a token as `Authorization: Bearer <token>`.

| Access | Token |
|---|---|
| Public | none |
| Host | A `ses_…` session token from email or Google sign-in (a Google ID token also works directly, but only lasts an hour) |
| Participant | The `inv_…` token from their invite link. It lasts until 180 days after the event, or after it was sent if that's later |

A missing or bad token gives `401 UNAUTHORIZED`. API Gateway answers `429` (body `{"message":"Too Many Requests"}`, no `error`) when the whole API is over 200 requests a second; that request never reached the API, so it's safe to send again after a short wait. The API itself answers `429 RATE_LIMITED` only for too many sign-in emails. Another host's event gives `404 NOT_FOUND`, so event IDs can't be probed.

## Error codes
| Status | Code | When |
|---|---|---|
| 400 | `VALIDATION_ERROR` | Bad input, or a draw with fewer than 3 people |
| 401 | `UNAUTHORIZED` | Missing, bad, expired or replaced token |
| 404 | `NOT_FOUND` | No such route, event or participant |
| 409 | `DUPLICATE_EMAIL` | That email is already in the event |
| 409 | `EVENT_FULL` | The event has 99 participants |
| 409 | `EVENT_LOCKED` | Names have already been drawn (a second draw, or adding or removing someone after it) |
| 409 | `NOT_ASSIGNED` | Names haven't been drawn yet |
| 409 | `VIDEOS_UNLOCKED` | Adding, replacing or deleting a video after the host unlocked the videos |
| 409 | `VIDEOS_LOCKED` | Starting a supercut before the host unlocked the videos |
| 409 | `REVEAL_NOT_DONE` | Unlocking the videos, or starting a supercut, before every guest's Secret Santa has been revealed |
| 409 | `TOO_MANY_GUESTS` | Starting a supercut for an event of more than 30 guests |
| 409 | `VIDEOS_CONVERTING` | Starting a supercut while a guest's video is still uploading or converting (the message names whose) |
| 409 | `NO_CLIPS` | Starting a supercut when no video can go in it (only YouTube links or expired videos) |
| 409 | `SUPERCUT_BUSY` | Starting a supercut while one is being made |
| 409 | `SUPERCUT_DONE` | Starting a supercut when it's already made |
| 409 | `SUPERCUT_LIMIT` | Starting a supercut after it failed 3 times |
| 409 | `CONFLICT` | Someone else changed the event at the same moment. Try again. |
| 500 | `EMAILS_NOT_SENT` | An event edit was saved, but its emails couldn't be queued. Saving again queues them. |
| 500 | `INTERNAL` | Anything else (details are in the Lambda logs) |
| 503 | `NOT_AVAILABLE` | Starting a supercut before its queue is deployed (`SUPERCUT_QUEUE_URL` unset) |

## Public
| Endpoint | Body | Response |
|---|---|---|
| `GET /v1/health` | | `200 {"status":"ok"}` |
| `POST /v1/auth/email/start` | `{"email"}` | `202 {"status":"sent"}` always, so it doesn't reveal anything. Emails a link to `https://flockmas.xyz/signin?token=lgn_…`, valid once for 15 minutes, at most once a minute per address. `429 RATE_LIMITED` after 10 requests in 10 minutes from one IP address (one /64 for IPv6), or when 20 sign-in emails have been sent in the current minute across everyone. |
| `POST /v1/auth/email/verify` | `{"token"}` (the `lgn_…` from the link) | `200 {"sessionToken","expiresAt","host"}`. The session lasts 30 days. `host.name` is left out if the host hasn't set one yet: ask for it, then `PATCH /v1/auth/me`. |
| `POST /v1/auth/google` | `{"idToken"}` (the credential from Google's sign-in button) | `200 {"sessionToken","expiresAt","host"}`, like email sign-in: a 30-day session, so the page doesn't have to refresh Google's one-hour token. `401` if Google's check fails (bad signature, expired, another app's client ID, unverified email). |

## Host
| Endpoint | Body | Response |
|---|---|---|
| `GET /v1/auth/me` | | `200 {"host":{"hostId","email","name"?,"provider"}}`. Call it after Google sign-in to save the profile. `name` is the one guests see; Google's name fills it in at first. If it's missing, ask the host for one. |
| `PATCH /v1/auth/me` | `{"name"}` (up to 100 characters) | `200 {"host"}`. Sets the name guests see ("hosted by …"). A later Google sign-in doesn't replace it. Also renames the host's own entry in each of their events (matched by email) where it still has the old name; a name chosen for one event stays. |
| `POST /v1/auth/signout` | | `204`. Ends the session (a Google ID token sent directly just expires). |
| `GET /v1/events` | | `200 {"events":[…]}`, newest first |
| `POST /v1/events` | `{"name", "date"?: "YYYY-MM-DD", "time"?: "HH:MM", "timeZone"?, "location"?, "virtual"?, "callUrl"?, "budget"?, "notes"?, "videoRequired"?}` | `201 {"event"}`. `time` is 24-hour local time in `timeZone`, an IANA name like `America/New_York`; it needs a `date` and a `timeZone`, and a `timeZone` needs a `time`. `callUrl` must be an `http(s)` link. `date` can't be in the past (`400`): a date counts as past once it has ended everywhere (UTC-12), since the host's zone isn't known without a time. A `PATCH` may keep an event's own date after it has passed. Invite and draw emails show the time and call link, and say "Online" for a virtual event with no `location`. |
| `GET /v1/events/{eventId}` | | `200 {"event","participants":[{"participantId","name","email","joined","invitedAt"}]}`. Never includes pairs. |
| `PATCH /v1/events/{eventId}` | Any of the `POST /v1/events` fields | `200 {"event","emailsQueued"}`. Fields left out stay as they are; `""` clears one (except `name`). The result is checked as a whole, so clearing `date` under a `time` is `400`; clear all three together. Works before and after the draw and never changes pairs. If `date`, `time`, `timeZone`, `location`, `virtual`, `callUrl` or `budget` actually changed, every participant already sent an invite gets `email.event_updated`. One PATCH sends at most one email per guest, so the host page should send the whole form in a single PATCH when the host presses Save, never a PATCH per field or as they type. Unchanged fields in that PATCH are fine: only real changes trigger the email. If the emails can't be queued the edit is still saved but it returns `500 EMAILS_NOT_SENT`, and the next `PATCH` (even one that changes nothing) queues them; each guest is emailed once per edit. Invite links already sent keep their expiry. |
| `DELETE /v1/events/{eventId}` | | `204`. Deletes the event for good: everyone in it, their links (which stop working at once), notes, pairs and video files. Guests aren't emailed. Emails already queued for it are dropped. Works before and after the draw. |
| `POST /v1/events/{eventId}/participants` | `{"name","email"}` | `201 {"participant"}`. Doesn't email them; send their invite with `POST …/invites`. Before the draw only: after it, `409 EVENT_LOCKED` (the flock is fixed once names are drawn). |
| `DELETE /v1/events/{eventId}/participants/{participantId}` | | `200 {"emailsQueued":0}`. Their link stops working. Before the draw only: after it, `409 EVENT_LOCKED`. |
| `POST /v1/events/{eventId}/invites` | `{"participantIds"?: [...]}`, everyone if left out | `200 {"invited","failed"}`. Each gets a new link to `https://flockmas.xyz/join?token=inv_…`, and their old link stops working. One failing doesn't stop the rest: `invited` is how many were sent, `failed` the participant IDs that weren't (their old link, if any, still works), to try again. An error only if nobody could be sent one. |
| `POST /v1/events/{eventId}/assign` | | `200 {"event","emailsQueued"}`. Draws names once and emails everyone a link to unwrap their santee (the email doesn't name them). If the draw is saved but its emails can't be queued, it returns `500` and the event has `drawEmailsPending: true`; calling it again then only queues the emails (each person is emailed once), without drawing again. Otherwise, once drawn, `409 EVENT_LOCKED`. |
| `GET /v1/events/{eventId}/videos` | | `200 {"videos":[{"santeeName","status","playable","durationSec"?}]}`: a status board of which santees have a video. No links and no santa names, so the host (often a guest too) can't watch ahead or work out pairs. `playable` is true when an MP4 is ready, even while a newer upload is in progress. |

### Party: reveal, then unlock
At the party, each guest opens their gift in turn. The host picks that guest on the reveal page, plays the video made for them, then reveals who their Secret Santa is. After that the host unlocks the videos for everyone. Nothing unlocks on its own: if the host never unlocks, guests never see the full list.

| Endpoint | Body | Response |
|---|---|---|
| `GET /v1/events/{eventId}/reveal` | | `200 {"santees":[{"santeeId","santeeName","santaId"?,"santaName"?,"video":{"url"\|"youtubeId","durationSec"}\|null}],"videosUnlockedAt"?}`, sorted by santee name. `santaId` and `santaName` are there only once that santee's Santa has been revealed, so the host can play a video without seeing who made it. The site uses `santaId` to order a supercut along the gift chain. |
| `POST /v1/events/{eventId}/reveal/{santeeId}` | | `200 {"santeeId","santaName"}`. Reveals that santee's Secret Santa. Safe to repeat. `404` for an unknown santee. |
| `POST /v1/events/{eventId}/unlock` | | `200 {"videosUnlockedAt","emailsQueued"}`. Immediate. Emails every participant (`email.videos_unlocked`) once; pressing it again sends nothing. If the emails can't be queued, the videos are still unlocked but it returns `500` and the event has `unlockEmailsPending: true`; calling it again queues them. `409 REVEAL_NOT_DONE` until every guest's Secret Santa has been revealed (the first time only: pressing again after the unlock still works). Reveals are still accepted after the unlock, so an event unlocked before this rule can finish them. |
| `GET /v1/events/{eventId}/pairs` | | After the unlock: `200 {"pairs":[{"santaName","santeeName","video":{"url","downloadUrl","durationSec"}\|null}],"videosUnlockedAt"}`, sorted by santa. `404` before. |

Reveal and unlock need the names drawn (`409 NOT_ASSIGNED`). Links are signed for 6 hours; `downloadUrl` saves the file as `Secret Santa video from <santa> to <santee>.mp4`.

### Supercut
Once the videos are unlocked and every guest's Secret Santa has been revealed, the host can join every uploaded video into one MP4, in the order they choose (by default by santee name, like the reveal page). The supercut worker makes it in the background (see ARCHITECTURE.md).

| Endpoint | Body | Response |
|---|---|---|
| `POST /v1/events/{eventId}/supercut` | `{"order"?:[santeeId]}` | `202 {"supercut":<view>}`. Starts a build. `order` lists santees in the order their videos play (the site offers A–Z, the gift chain from a chosen first pair, or a custom order); santees it leaves out follow, by name. An ID that isn't a guest of the event, or one listed twice, is `400 VALIDATION_ERROR`. YouTube links can't be downloaded and videos 180+ days old have expired, so both are left out and listed in `skipped`. One build at a time: a second press while one runs, even at the same moment, gets `409 SUPERCUT_BUSY`. A build still running after 2 hours counts as failed (`GET` shows it as `failed`) and can be started again. A finished supercut is final (`409 SUPERCUT_DONE`), since the videos can't change after the unlock. After 3 failures it can't be tried again (`409 SUPERCUT_LIMIT`). `409 VIDEOS_LOCKED` before the unlock, `409 TOO_MANY_GUESTS` for events of more than 30 guests (30 five-minute clips make about 2.5 h, 2.4 GB), `409 REVEAL_NOT_DONE` until every guest's Secret Santa has been revealed, `409 VIDEOS_CONVERTING` while any video is still uploading or converting, since it would be left out of a final supercut (an abandoned upload is marked failed after 2 h). A video whose conversion failed is listed in `skipped` as `failed`; a failed replacement keeps the earlier video, and that one goes in. `409 NO_CLIPS` if nothing can go in. If the clips can't be queued it returns `500`, marks the build failed and doesn't count it as a failure. |
| `GET /v1/events/{eventId}/supercut` | | `200 {"supercut":<view>\|null,"triesLeft"}`. Poll it for progress. |

`<view>` is `{"status":"building"|"ready"|"failed","clipsTotal","clipsDone","triesLeft","error"?,"startedAt","skipped":[{"santaName","santeeName","reason":"youtube"|"expired"|"missing"|"failed","youtubeId"?}],"ready"?:{"url","downloadUrl","durationSec","readyAt","expiresAt"}}`. `triesLeft` is how many more times the host can start it now: 3 minus the failures when the last try failed (or with no supercut yet), otherwise 0. `ready` is there once it's made. It's gone 180 days after `readyAt` (`expiresAt`). `downloadUrl` saves it as `<event name> Secret Santa supercut.mp4`.

## Participant
| Endpoint | Body | Response |
|---|---|---|
| `GET /v1/me` | | `200 {"event","me","host":{"name"?}}`. Marks them as joined. `host` has only the host's name (never their email), and is `{}` if they haven't set one. |
| `GET /v1/me/santee` | | `200 {"santee":{"name"},"wishlist":[…]}`: the santee's wishlist, favorite first, as `GET /v1/me/wishlist`. |
| `GET /v1/me/wishlist` | | `200 {"wishlist":[{"itemId","title","url"?,"price"?,"note"?}]}`, favorite first. Works before the draw too. |
| `POST /v1/me/wishlist` | `{"title","url"?,"price"?,"note"?}` | `201 {"item"}`, added last. `title` is required (up to 120 characters); `url` must be http or https (up to 2000); `price` is free text (up to 30); `note` up to 200. `409 WISHLIST_FULL` at 50 ideas. |
| `PUT /v1/me/wishlist/{itemId}` | as `POST` | `200 {"item"}`. Replaces the idea; a field left out is cleared. `404` if it isn't on this guest's list. |
| `DELETE /v1/me/wishlist/{itemId}` | | `204`. `404` if it isn't on this guest's list. |
| `PUT /v1/me/wishlist/order` | `{"itemIds":[…]}` (every idea on the list, once each) | `200 {"wishlist"}` in the new order. `409 CONFLICT` if the IDs don't match the list (it changed in another tab). |
| `GET /v1/me/messages?with=santee\|santa` | | `200 {"messages":[{"messageId","from":"me"\|"them","body","sentAt"}],"unread"}`, oldest first. The santa is never named. Opening a thread marks it read; `unread` is as `GET /v1/me/unread`, after that. |
| `GET /v1/me/unread` | | `200 {"unread":{"santa":bool,"santee":bool}}`: whether the thread with their santa / santee has notes they haven't opened (for the dots on the Messages tab). Both `false` before the draw. |
| `POST /v1/me/messages` | `{"with":"santee"\|"santa","body"}` (up to 2000 characters) | `201 {"message"}`. Emails the other person an alert without the message text, once per batch: after one alert, more notes in that thread don't email them again until they open it (`GET /v1/me/messages` for that thread). Alerts about the same thread are also at least 30 minutes apart: a note within 30 minutes of the last alert is held until then, and dropped if they've opened the thread by then. Once the note is saved it's `201` even if its alert can't be queued, so the page never sends it twice. |
| `POST /v1/me/video/upload` | `{"contentType": "video/mp4"\|"video/quicktime"\|"video/webm", "size"}` (bytes, up to 1 GB) | `201 {"upload":{"url","fields","maxBytes","expiresAt"},"video"}`. POST `fields` then the file (last) as `multipart/form-data` to `url` within 15 minutes. Replaces the santa's video for their santee once converted. `409 VIDEOS_UNLOCKED` once the host has unlocked the videos, for a first video too; an upload started before that still finishes. |
| `PUT /v1/me/video/link` | `{"url"}`: a YouTube link (`youtube.com/watch?v=`, `youtu.be/`, `/shorts/`, `/embed/`, `/live/`) | `200 {"video":{"status":"ready","youtubeId","updatedAt"}}`. For videos over 5 minutes or 1 GB. Only the video ID is kept. Replaces the santa's video and deletes its files; an upload started later replaces the link once it's converted. `400` if it isn't a YouTube video link; `409 VIDEOS_UNLOCKED` once the host has unlocked the videos. |
| `DELETE /v1/me/video/upload` | | `204`. Cancels the upload in progress (the page's Cancel button), so the server stops waiting for the file and never sends the "didn't finish" email. With an earlier video that plays, it goes back to `ready`; without one, there's no video (`GET /v1/me/video` is `404`). Any part of the file already uploaded is deleted. `409 CONFLICT` once the file has arrived and is converting; `404` with no video. |
| `GET /v1/me/video` | | `200 {"video":{"status","error"?,"durationSec"?,"url"?,"youtubeId"?,"updatedAt"}}`: the santa's own video. `status` is the latest upload's (`uploading`, `processing`, `ready`, `failed`); `url` is the MP4 that plays now, which may be an earlier upload's. `youtubeId` is set instead of `url` for a YouTube link. `expired: true` instead of `url` once the MP4 is 180 days old and has been deleted. `404` if none. |
| `DELETE /v1/me/video` | | `204`. The santa changed their mind: their video for their santee is deleted for good, with its files and any upload in progress (so no "didn't finish" email). The reveal then shows no video for that pair, and the host's board drops it. They can make a new one afterwards. `404` with no video; `409 VIDEOS_UNLOCKED` once the host has unlocked the videos. |
| `GET /v1/me/video/received` | | `200 {"video":{"url","downloadUrl","durationSec"}}` once the host has unlocked the videos, or `{"youtubeId","durationSec":0}` for a YouTube link (no download). Party and pair lists use the same video shape. Before that, or with no video, `404 NOT_FOUND`. |
| `GET /v1/me/pairs` | | Once the host has unlocked the videos, the same as the host's `GET …/pairs`: every pair, with play and download links. Each pair also has `"mine"` (this guest is the santa) and `"forMe"` (this guest is the santee), matched by ID, so guests with the same name aren't mixed up. Once a supercut is ready, there is also `"supercut":{"url","downloadUrl","durationSec","readyAt","expiresAt"}`. `404 NOT_FOUND` before. |

Videos are a surprise: before the unlock, a guest sees only the video they made and gets no hint of one made for them. The only video email before the unlock goes to the santa, when their upload fails. See ARCHITECTURE.md, Decision 4.

## Emails
The API never sends email itself. It queues jobs, and the worker Lambda sends them (ARCHITECTURE.md, Decision 8).

| Job | Sent to | When |
|---|---|---|
| `email.signin` | the host | `POST /v1/auth/email/start` |
| `email.invite` | each invited participant | `POST …/invites` |
| `email.draw` | everyone | `POST …/assign` |
| `email.message_alert` | the other person in the thread | `POST /v1/me/messages`, unless they haven't opened the thread since their last alert; held to 30 minutes after the last one |
| `email.supercut_failed` | the host | the supercut worker marks a build failed. Says why and how many tries are left, with a link to the event's videos page. Not sent if the host has already started another build. |
| `email.video_failed` | the santa, never the santee | the file isn't a video, won't convert, takes too long to convert, or never finishes uploading |
| `email.videos_unlocked` | every participant | `POST …/unlock`, the first time. Doesn't name any pairs. |
| `email.event_updated` | each participant already sent an invite | `PATCH /v1/events/{eventId}` that changes the date, time, location, call link or budget. Shows the details as they are when it's sent, so several quick edits all show the latest. |
| `video.upload_check` (no email) | | `POST /v1/me/video/upload` queues it 15 min later (a cancelled upload is skipped); the worker re-checks every 15 min and, if the file still hasn't arrived 2 h after the upload started, marks it `failed` and queues `email.video_failed`. It does the same for a video still converting 2 h after its last try |
