# Data Model (DynamoDB)

One table holds everything (single-table design). The key builders in
`backend/internal/store/keys.go` are the source of truth. Keep this file in step with them.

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
| Event | `EVENT#<eventId>` | `META` | `HOST#<hostId>` / `EVENT#<createdAt>` | `hostId`, `name`, `date`, `time`, `timeZone`, `location`, `virtual`, `callUrl`, `budget`, `videoRequired`, `notes`, `status`, `assignedAt`, `participantCount`, `version`, `revealOrder` (santa IDs, fixed on the first reveal), `revealed` (pairs shown so far), `videosUnlockedAt` |
| Participant | `EVENT#<eventId>` | `PART#<participantId>` | | `name`, `email`, `joined`, `invitedAt`, `tokenHash`, `santeeId`, `santaId` |
| Email guard | `EVENT#<eventId>` | `EMAIL#<lowercase email>` | | `participantId` |
| Token | `TOKEN#<sha256(token)>` | `TOKEN` | | `eventId`, `participantId`, `ttl` |
| Wishlist item | `EVENT#<eventId>` | `WISH#<participantId>#<itemId>` | | `url`, `title`, `price`, `imageUrl` |
| Message | `EVENT#<eventId>` | `MSG#<santaId>#<santeeId>#<sentAt>#<messageId>` | | `fromId`, `body` |
| Video | `EVENT#<eventId>` | `VIDEO#<santaId>#<santeeId>` | | Latest upload: `uploadId`, `status` (`uploading` / `processing` / `ready` / `failed`), `contentType`, `sourceKey`, `error`, `updatedAt`. What plays now: `outputKey`, `durationSec`. `previousKey`: the MP4 it replaced, until deleted. |
| Sign-in link | `LOGIN#<sha256(token)>` | `LOGIN` | | `email`, `ttl` (15 min). Deleted when used. |
| Host session | `SESSION#<sha256(token)>` | `SESSION` | | `hostId`, `email`, `provider`, `ttl` (30 days) |
| Rate limit | `RATE#signin#<email>` | `RATE` | | `ttl` (1 min): at most one sign-in email per address per minute |
| Job sent | `JOB#<jobId>` | `SENT` | | `ttl` (15 days): the worker already sent this job |

`hostId` is the first 32 hex characters of `sha256(lowercased email)`, so Google and email sign-in reach the same host. Timestamps are RFC 3339 UTC, so they sort correctly as text. Message `sentAt` has fixed milliseconds (`2006-01-02T15:04:05.000Z`) so same-second messages still sort.

`version` on the event goes up with every change to who's in it: adding or removing someone, a draw, a redraw. A draw or redraw only saves if the version is still the one it read, so it can't miss someone added a moment earlier, and two at once can't both save.

## Access patterns
Paths include the `/v1` prefix, as the Lambda routes on the full path. Request and response shapes: [API.md](API.md).

| Endpoint | Reads / writes |
|---|---|
| `POST /v1/auth/email/start` | Put `RATE#` if missing or expired (else stop, still `202`), put `LOGIN#`, queue a sign-in email |
| `POST /v1/auth/email/verify` | Delete `LOGIN#` if it exists (returns the email), put `HOST#`, put `SESSION#` |
| Any host call with `ses_…` | Get `SESSION#<sha256(bearer)>`; missing or expired gives `401` |
| `GET /v1/events` | Query `GSI1`: `GSI1PK = HOST#<hostId>`, newest first |
| `PATCH /v1/events/{id}` | Update `META` on condition it exists and `hostId` matches: SET the fields given, REMOVE the ones cleared. Doesn't touch `status` or `version`, so it can't race a draw. |
| `GET /v1/events/{id}` | Get `META` (another host's event is `404`) + Query `begins_with(SK, "PART#")`. `santeeId` / `santaId` / `tokenHash` never leave the API: the host never sees pairs. |
| `POST /v1/events/{id}/participants` (draft) | Transaction: put `PART#`, put `EMAIL#` if not exists (else `DUPLICATE_EMAIL`), add 1 to `participantCount` if `status = draft` and under 99 |
| `POST /v1/events/{id}/participants` (assigned) | Redraw: the new person goes between a random santa and their santee. One transaction: `META` (version check, +1 count), put `PART#` + `EMAIL#`, update the changed `PART#`s. Emails the one santa whose santee changed, and the new person. |
| `DELETE …/participants/{pid}` (draft) | Transaction: delete `PART#`, `EMAIL#` and the `TOKEN#` item, subtract 1 from `participantCount` if `status = draft` |
| `DELETE …/participants/{pid}` (assigned) | Redraw: the removed person's santa takes over their santee. One transaction: `META` (version check, -1 count), delete `PART#` / `EMAIL#` / `TOKEN#`, update the changed `PART#`s. Emails that santa. Fewer than 3 left gives `VALIDATION_ERROR`. |
| `POST /v1/events/{id}/invites` | Per participant: transaction putting the new `TOKEN#`, deleting the old one and updating `tokenHash`. Old link stops working. Queues one invite email each. |
| `POST /v1/events/{id}/assign` | Transaction: set `santeeId`/`santaId` on every `PART#`, set `status = assigned` if it was `draft` at the same `version`. Queues one draw email each. |
| Any `/v1/me*` call | Get `TOKEN#<sha256(bearer)>`. Missing, or `ttl` in the past, gives `401`. Check `ttl` in code: DynamoDB deletes expired items late (up to a few days). |
| `GET /v1/me` | Set `joined = true` on my `PART#` the first time |
| `GET /v1/me/santee` | Get my `PART#`, then the santee's `PART#` + Query `WISH#<santeeId>#` |
| `/v1/me/wishlist` (not built yet) | Query / put / update / delete under `WISH#<me>#`. Limit 50, checked with a count query. |
| `GET /v1/me/messages?with=santee` | Query `MSG#<me>#<santeeId>#` |
| `GET /v1/me/messages?with=santa` | Query `MSG#<santaId>#<me>#` |
| `POST /v1/me/messages` | Put `MSG#…`, queue a new-message alert to the other person |
| `POST /v1/me/video/upload` | Update `VIDEO#<me>#<santeeId>` with the new attempt (keeps `outputKey`) |
| `GET /v1/me/video` | Get `VIDEO#<me>#<santeeId>` |
| `GET /v1/me/video/received` | Get `VIDEO#<santaId>#<me>`, only once `videosUnlockedAt` is set |
| `GET /v1/events/{eventId}/videos` | Query `VIDEO#`, keep current pairs only (checked against `PART#` items) |
| `POST /v1/events/{id}/reveal/next` | First call: set `revealOrder` + `revealed = 1` if `revealOrder` doesn't exist. Later: `revealed + 1` on condition `revealed` is still what was read, so a double click can't skip a pair. Then Query `PART#` + `VIDEO#` for the pair. |
| `POST /v1/events/{id}/unlock` | Set `videosUnlockedAt` if not set yet (the emails go out only on that first write) |
| `GET /v1/me/pairs`, `GET /v1/events/{id}/pairs` | Query `PART#` + `VIDEO#`, only once `videosUnlockedAt` is set |
| Transcoder | Update `VIDEO#…` on condition `uploadId` matches, so a late result for a replaced upload is ignored |

## Notes
- **Redraw:** messages and videos are keyed by the Santa→santee pair. A changed pair starts with an empty thread and no video, as the API spec requires. Old threads stay in the table but can't be reached. Old pairs' videos are hidden from every endpoint and stay in S3 until the 60-day expiry (no clean-up job yet).
- **Transactions** hold at most 100 items. An event's assign writes one item per participant plus the event, so events are capped at 99 participants (`EVENT_FULL`).
- **Raw tokens are never stored.** Only the SHA-256 hash is used as a key.
- **Error body** for every API error: `{"error": {"code": "VALIDATION_ERROR", "message": "..."}}`.
