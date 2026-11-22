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
| Host | A Google ID token, or a `ses_…` session token from email sign-in |
| Participant | The `inv_…` token from their invite link |

A missing or bad token gives `401 UNAUTHORIZED`. Another host's event gives `404 NOT_FOUND`, so event IDs can't be probed.

## Error codes
| Status | Code | When |
|---|---|---|
| 400 | `VALIDATION_ERROR` | Bad input, or a draw with fewer than 3 people |
| 401 | `UNAUTHORIZED` | Missing, bad, expired or replaced token |
| 404 | `NOT_FOUND` | No such route, event or participant |
| 409 | `DUPLICATE_EMAIL` | That email is already in the event |
| 409 | `EVENT_FULL` | The event has 99 participants |
| 409 | `EVENT_LOCKED` | Names have already been drawn |
| 409 | `NOT_ASSIGNED` | Names haven't been drawn yet |
| 409 | `CONFLICT` | Someone else changed the event at the same moment. Try again. |
| 500 | `INTERNAL` | Anything else (details are in the Lambda logs) |

## Public
| Endpoint | Body | Response |
|---|---|---|
| `GET /v1/health` | | `200 {"status":"ok"}` |
| `POST /v1/auth/email/start` | `{"email"}` | `202 {"status":"sent"}` always, so it doesn't reveal anything. Emails a link to `https://flockmas.xyz/signin?token=lgn_…`, valid once for 15 minutes, at most once a minute per address. |
| `POST /v1/auth/email/verify` | `{"token"}` (the `lgn_…` from the link) | `200 {"sessionToken","expiresAt","host"}`. The session lasts 30 days. |

## Host
| Endpoint | Body | Response |
|---|---|---|
| `GET /v1/auth/me` | | `200 {"host":{"hostId","email","name","provider"}}`. Call it after Google sign-in to save the profile. |
| `POST /v1/auth/signout` | | `204`. Ends an email session (Google tokens just expire). |
| `GET /v1/events` | | `200 {"events":[…]}`, newest first |
| `POST /v1/events` | `{"name", "date"?: "YYYY-MM-DD", "location"?, "budget"?, "notes"?, "videoRequired"?}` | `201 {"event"}` |
| `GET /v1/events/{eventId}` | | `200 {"event","participants":[{"participantId","name","email","joined","invitedAt"}]}`. Never includes pairs. |
| `POST /v1/events/{eventId}/participants` | `{"name","email"}` | `201 {"participant"}`. After the draw this is a redraw: one santa gets a new santee, and both they and the new person are emailed (`emailsQueued`). The new person also gets their invite link right away. |
| `DELETE /v1/events/{eventId}/participants/{participantId}` | | `200 {"emailsQueued"}`. After the draw, the removed person's santa takes over their santee and is emailed. Can't go below 3. |
| `POST /v1/events/{eventId}/invites` | `{"participantIds"?: [...]}`, everyone if left out | `200 {"invited"}`. Each gets a new link to `https://flockmas.xyz/join?token=inv_…`, and their old link stops working. |
| `POST /v1/events/{eventId}/assign` | | `200 {"event","emailsQueued"}`. Draws names once and emails everyone their santee. |

## Participant
| Endpoint | Body | Response |
|---|---|---|
| `GET /v1/me` | | `200 {"event","me"}`. Marks them as joined. |
| `GET /v1/me/santee` | | `200 {"santee":{"name"},"wishlist":[…]}` |
| `GET /v1/me/messages?with=santee\|santa` | | `200 {"messages":[{"messageId","from":"me"\|"them","body","sentAt"}]}`, oldest first. The santa is never named. |
| `POST /v1/me/messages` | `{"with":"santee"\|"santa","body"}` (up to 2000 characters) | `201 {"message"}`. Emails the other person an alert without the message text. |

## Emails
The API never sends email itself. It queues jobs, and the worker Lambda sends them (ARCHITECTURE.md, Decision 8).

| Job | Sent to | When |
|---|---|---|
| `email.signin` | the host | `POST /v1/auth/email/start` |
| `email.invite` | each invited participant | `POST …/invites` |
| `email.draw` | everyone; later, each person added after the draw | `POST …/assign`, add after the draw |
| `email.redraw` | each santa whose santee changed | add or remove after the draw |
| `email.message_alert` | the other person in the thread | `POST /v1/me/messages` |
