# Data Model (DynamoDB)

One table holds everything (single-table design). The key builders in
`backend/internal/clients/dynamodb_keys.go` are the source of truth. Keep this file in step with them.

## Table
| Setting | Value |
|---|---|
| Keys | `PK` (partition), `SK` (sort), both strings |
| Index `GSI1` | `GSI1PK` / `GSI1SK`, lists a host's events |
| TTL | `ttl` (Unix seconds). Expired tokens delete themselves. |
| Billing | On-demand, capped at 100 read and 100 write units/s |
| Safety | Deletion protection, kept on stack delete, 7-day point-in-time recovery |

## Items
| Item | PK | SK | GSI1PK / GSI1SK | Main attributes |
|---|---|---|---|---|
| Host | `HOST#<hostId>` | `PROFILE` | | `email`, `name`, `provider` (`google` / `email`) |
| Event | `EVENT#<eventId>` | `META` | `HOST#<hostId>` / `EVENT#<createdAt>` | `hostId`, `name`, `date`, `time`, `timeZone`, `location`, `virtual`, `callUrl`, `budget`, `videoRequired`, `notes`, `status`, `assignedAt`, `participantCount`, `version`, `revealedSantees` (string set of santee IDs whose Santa has been revealed), `revealed` (how many), `videosUnlockedAt` |
| Participant | `EVENT#<eventId>` | `PART#<participantId>` | | `name`, `email`, `joined`, `invitedAt`, `tokenHash`, `santeeId`, `santaId` |
| Email guard | `EVENT#<eventId>` | `EMAIL#<lowercase email>` | | `participantId` |
| Token | `TOKEN#<sha256(token)>` | `TOKEN` | | `eventId`, `participantId`, `ttl` (180 days after the event, or after it's sent if that's later, like the videos); email links also have `fromEmail: true` and `inviteHash` (the participant's `tokenHash` when the link was made) |
| Wishlist item | `EVENT#<eventId>` | `WISH#<participantId>#<itemId>` | | `title`, `url`, `price`, `note`, `rank` (0 = favorite; sorted in code) |
| Message | `EVENT#<eventId>` | `MSG#<santaId>#<santeeId>#<sentAt>#<messageId>` | | `fromId`, `body` |
| Video | `EVENT#<eventId>` | `VIDEO#<santaId>#<santeeId>` | | Latest upload: `uploadId`, `status` (`uploading` / `processing` / `ready` / `failed`), `contentType`, `sourceKey`, `error`, `updatedAt`. What plays now: `outputKey`, `outputAt` (when it was made; it expires 180 days later), `durationSec`. `previousKey`: the MP4 it replaced, until deleted. |
| Supercut | `EVENT#<eventId>` | `SUPERCUT` | | Current build: `runId`, `status` (`building` / `ready` / `failed`), `clipsTotal`, `clipsDone`, `clips` (list of `n`, `santaId`, `santeeId`, `key`, `durationSec`), `skipped` (list of `santaId`, `santeeId`, `reason`, `youtubeId`), `failures` (at most 3), `error`, `startedAt`. Once ready: `outputKey`, `readyAt`, `durationSec`. `ttl` (180 days from the start, then from `readyAt`). |
| Sign-in link | `LOGIN#<sha256(token)>` | `LOGIN` | | `email`, `ttl` (15 min). Deleted when used. |
| Host session | `SESSION#<sha256(token)>` | `SESSION` | | `hostId`, `email`, `provider`, `ttl` (30 days) |
| Rate limit | `RATE#signin#<email>` | `RATE` | | `ttl` (1 min): at most one sign-in email per address per minute. `RATE#signin-ip#<ip>#<window>` and `RATE#signin-all#<window>` count (`hits`) sign-in emails per caller (10 per 10 min) and in total (20 per min) |
| Job sent | `JOB#<jobId>` | `SENT` | | `ttl` (15 days): the worker already sent this job |

`hostId` is the first 32 hex characters of `sha256(lowercased email)`, so Google and email sign-in reach the same host. Timestamps are RFC 3339 UTC, so they sort correctly as text. Message `sentAt` has fixed milliseconds (`2006-01-02T15:04:05.000Z`) so same-second messages still sort.

`version` on the event goes up with every change to who's in it: adding or removing someone (before the draw), and the draw itself. The draw only saves if the version is still the one it read, so it can't miss someone added a moment earlier, and two draws at once can't both save. After the draw nobody can be added or removed, so the pairs never change.

## Access patterns
Paths include the `/v1` prefix, as the Lambda routes on the full path. Request and response shapes: [API.md](API.md).

| Endpoint | Reads / writes |
|---|---|
| `POST /v1/auth/email/start` | Count the caller (`429` over the limit), put `RATE#` if missing or expired (else stop, still `202`), count the total (`429`), put `LOGIN#`, queue a sign-in email |
| `POST /v1/auth/email/verify` | Delete `LOGIN#` if it exists (returns the email), put `HOST#`, put `SESSION#` |
| Any host call with `ses_…` | Get `SESSION#<sha256(bearer)>`; missing or expired gives `401` |
| `GET /v1/events` | Query `GSI1`: `GSI1PK = HOST#<hostId>`, newest first |
| `PATCH /v1/events/{id}` | Update `META` on condition it exists and `hostId` matches: SET the fields given, REMOVE the ones cleared. Doesn't touch `status` or `version`, so it can't race a draw. |
| `GET /v1/events/{id}` | Get `META` (another host's event is `404`) + Query `begins_with(SK, "PART#")`. `santeeId` / `santaId` / `tokenHash` never leave the API: the host never sees pairs. |
| `POST /v1/events/{id}/participants` (draft) | Transaction: put `PART#`, put `EMAIL#` if not exists (else `DUPLICATE_EMAIL`), add 1 to `participantCount` if `status = draft` and under 99 |
| `POST /v1/events/{id}/participants` (assigned) | Refused: `409 EVENT_LOCKED`. |
| Worker sends any guest email but the invite | Put a new `TOKEN#` email link for that guest (same lifetime as an invite) and use `/join?token=…` as the email's button, so it signs in on any device. Each email gets its own link. |
| `DELETE …/participants/{pid}` (draft) | Transaction: delete `PART#`, `EMAIL#` and the `TOKEN#` item, subtract 1 from `participantCount` if `status = draft` |
| `DELETE …/participants/{pid}` (assigned) | Refused: `409 EVENT_LOCKED`. |
| `POST /v1/events/{id}/invites` | Per participant: transaction putting the new `TOKEN#`, deleting the old one and updating `tokenHash`. Old link stops working, and so does every email link made before it. Queues one invite email each. |
| `POST /v1/events/{id}/assign` | Transaction: set `santeeId`/`santaId` on every `PART#`, set `status = assigned` if it was `draft` at the same `version`. Queues one draw email each. |
| Any `/v1/me*` call | Get `TOKEN#<sha256(bearer)>`. Missing, `ttl` in the past, or (for an email link) `inviteHash` no longer equal to the participant's `tokenHash`, gives `401`. Check `ttl` in code: DynamoDB deletes expired items late (up to a few days). |
| `GET /v1/me` | Set `joined = true` on my `PART#` the first time |
| `GET /v1/me/santee` | Get my `PART#`, then the santee's `PART#` + Query `WISH#<santeeId>#` |
| `/v1/me/wishlist` | Query / put / update / delete under `WISH#<me>#`. Limit 50, checked by querying the list before a put. A new idea gets the highest `rank` + 1. Reordering sets every item's `rank` in one transaction (50 fits in its 100-item limit). |
| `DELETE /v1/events/{id}/participants/{pid}` | Also deletes their `WISH#<pid>#` items, after the participant is gone. |
| `GET /v1/me/messages?with=santee` | Query `MSG#<me>#<santeeId>#` |
| `GET /v1/me/messages?with=santa` | Query `MSG#<santaId>#<me>#` |
| `POST /v1/me/messages` | Put `MSG#…`, queue a new-message alert to the other person |
| `POST /v1/me/video/upload` | Update `VIDEO#<me>#<santeeId>` with the new attempt (keeps `outputKey`) |
| `PUT /v1/me/video/link` | Put `VIDEO#<me>#<santeeId>` as `ready` with `youtubeId`, replacing the item (returns the old one so its files are deleted) |
| `GET /v1/me/video` | Get `VIDEO#<me>#<santeeId>` |
| `GET /v1/me/video/received` | Get `VIDEO#<santaId>#<me>`, only once `videosUnlockedAt` is set |
| `GET /v1/events/{eventId}/videos` | Query `VIDEO#`, keep current pairs only (checked against `PART#` items) |
| `POST /v1/events/{id}/reveal/{santeeId}` | GetItem the santee, then their santa. `ADD revealedSantees :id, revealed 1` on condition `NOT contains(revealedSantees, :id)`, so a double click counts once. |
| `POST /v1/events/{id}/unlock` | Set `videosUnlockedAt` if not set yet (the emails go out only on that first write) |
| `GET /v1/me/pairs`, `GET /v1/events/{id}/pairs` | Query `PART#` + `VIDEO#`, only once `videosUnlockedAt` is set |
| `POST /v1/events/{id}/supercut` | Query `PART#` + `VIDEO#` to pick the clips, Get `SUPERCUT`: stop if it's `ready`, `building` (under 2 h old) or has 3 failures. A stuck build adds a failure. Then update it on condition it still doesn't exist, or still has the `runId` and `status` just read, so of two presses at once only one wins. Then queues one `supercut.clip` per clip. |
| `GET /v1/events/{id}/supercut` | Get `SUPERCUT` (ignored once its `ttl` has passed) + Query `PART#` for names |
| Transcoder | Update `VIDEO#…` on condition `uploadId` matches, so a late result for a replaced upload is ignored |

## Notes
- **Pairs are fixed after the draw.** Messages and videos are keyed by the Santa→santee pair, and since nobody can join or leave once names are drawn, every pair keeps its thread and video through to the party.
- **Transactions** hold at most 100 items. An event's assign writes one item per participant plus the event, so events are capped at 99 participants (`EVENT_FULL`).
- **Raw tokens are never stored.** Only the SHA-256 hash is used as a key.
- **Error body** for every API error: `{"error": {"code": "VALIDATION_ERROR", "message": "..."}}`.
