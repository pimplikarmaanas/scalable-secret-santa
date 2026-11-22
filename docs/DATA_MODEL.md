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
| Host | `HOST#<hostId>` | `PROFILE` | | `email`, `name`, `provider` |
| Event | `EVENT#<eventId>` | `META` | `HOST#<hostId>` / `EVENT#<createdAt>` | `name`, `date`, `location`, `budget`, `videoRequired`, `notes`, `status`, `assignedAt`, `participantCount` |
| Participant | `EVENT#<eventId>` | `PART#<participantId>` | | `name`, `email`, `joined`, `tokenHash`, `santeeId`, `santaId` |
| Email guard | `EVENT#<eventId>` | `EMAIL#<lowercase email>` | | `participantId` |
| Token | `TOKEN#<sha256(token)>` | `TOKEN` | | `eventId`, `participantId`, `ttl` |
| Wishlist item | `EVENT#<eventId>` | `WISH#<participantId>#<itemId>` | | `url`, `title`, `price`, `imageUrl` |
| Message | `EVENT#<eventId>` | `MSG#<santaId>#<santeeId>#<sentAt>#<messageId>` | | `fromId`, `body` |
| Video | `EVENT#<eventId>` | `VIDEO#<santaId>#<santeeId>` | | depends on Decision 3 (S3 key or YouTube URL), `status` |

`hostId` is the Google ID token's `sub` claim. Timestamps are RFC 3339 UTC, so they sort correctly as text.

## Access patterns
| Endpoint | Reads / writes |
|---|---|
| `GET /events` | Query `GSI1`: `GSI1PK = HOST#<hostId>`, newest first |
| `GET /events/{id}` | Get `META` + Query `begins_with(SK, "PART#")`. Strip `santeeId` / `santaId`: the host never sees pairs. |
| `POST /events/{id}/participants` | Transaction: put `PART#`, put `EMAIL#` if not exists (else `DUPLICATE_EMAIL`), add 1 to `participantCount`, check `status = draft` (else `EVENT_LOCKED`) |
| `DELETE …/participants/{pid}` | Transaction: delete `PART#`, `EMAIL#` and the `TOKEN#` item, subtract 1 from `participantCount` |
| `POST /events/{id}/invites` | Per participant: put new `TOKEN#`, delete old one, update `tokenHash`. Old link stops working. |
| `POST /events/{id}/assign` | Transaction: set `santeeId`/`santaId` on every `PART#`, set `status = assigned` only if it was `draft` |
| Any `/me/*` call | Get `TOKEN#<sha256(bearer)>`. Missing, or `ttl` in the past, gives `401`. Check `ttl` in code: DynamoDB deletes expired items late (up to a few days). |
| `GET /me/santee` | Get my `PART#`, then the santee's `PART#` + Query `WISH#<santeeId>#` |
| `/me/wishlist` | Query / put / update / delete under `WISH#<me>#`. Limit 50, checked with a count query. |
| `GET /me/messages?with=santee` | Query `MSG#<me>#<santeeId>#` |
| `GET /me/messages?with=santa` | Query `MSG#<santaId>#<me>#` |

## Notes
- **Redraw:** messages and videos are keyed by the Santa→santee pair. A changed pair starts with an empty thread and no video, as the API spec requires, and nothing needs deleting.
- **Transactions** hold at most 100 items. An event's assign writes one item per participant plus the event, so it's fine up to ~99 participants. Past that, split the write.
- **Raw tokens are never stored.** Only the SHA-256 hash is used as a key.
- **Error body** for every API error: `{"error": {"code": "VALIDATION_ERROR", "message": "..."}}`.
