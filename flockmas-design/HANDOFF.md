# Flockmas design handoff

The `design/` folder holds the screens from the Flockmas design canvas, one file each (`*.dc.html`). They are **reference designs, not drop-in code**. They run on the design tool's own template runtime:
- `<x-dc>` wraps each screen
- `{{hole}}` placeholders fill in values
- `<sc-if>` / `<sc-for>` handle conditions and loops
- `<dc-import>` embeds another screen
- a small `class Component extends DCLogic` script at the bottom holds sample data and state

Rebuild each screen in the frontend stack. Match the markup, inline styles, copy and states exactly.

## Design tokens (copied in every file's script as `L` / `D`)

| Token | Light | Dark |
|---|---|---|
| bg (paper) | #FBF5EA | #120C0A |
| surface | #FFFDF8 | #1E1612 |
| surface2 | #F3E8D6 | #2A1F19 |
| ink | #2A1E16 | #F5EADB |
| muted | #6B5A4A | #CDBBA5 |
| line | #E6D8C3 | #3D3028 |
| cardBorder | #2A1E16 | #CDBBA5 |
| primary (cranberry / berry) | #A3202A | #B8323B |
| primarySoft / primaryText | #F6DEDB / #A3202A | #3D2220 / #F08A8F |
| gold soft / text / ink | #F8E8C6 / #7A5100 / #4A3200 | #3A2E1C / #E0B252 / #F3DDB0 |
| pine / pineSoft | #2F5D3A / #E3EEDF | #8FBF94 / #23301F |
| night (reveal sky) | #24405F | #1E3350 |

Hand-drawn radii:
- buttons `255px 18px 225px 18px / 18px 225px 18px 255px` (primary) and `18px 255px 18px 225px / 225px 18px 255px 18px` (secondary)
- cards `22px 8px 24px 10px / 10px 24px 8px 22px`
- inputs `14px 6px 16px 8px`

Primary buttons have a `3px 3px 0` ink shadow.

Fonts (Google Fonts):
- Fredoka 600 for headings
- Nunito 400–800 for body
- Caveat 700 for handwritten notes only

The light theme's paper texture is the `.fm-paper` CSS class in each file's `<style>`. The mascot and icons are inline SVG in the files: extract them into components.

`Main.dc.html` is the theme sheet (palette, type, components, mascot poses). `DarkMode.dc.html` shows the dark variants.

## Screens → routes → API (see API.md)

| Design file | Route (suggested) | Who | API calls |
|---|---|---|---|
| Landing | `/` | public | none |
| SignIn (+ SignInSent, SignInExpired) | `/signin`, `/signin?token=lgn_…` | host | Google ID token; `POST /v1/auth/email/start`, `POST /v1/auth/email/verify` |
| Events | `/events` | host | `GET /v1/events`, `POST /v1/auth/signout` |
| CreateEvent | `/events/new` | host | `POST /v1/events`, `POST …/participants`, `POST …/invites` |
| Dashboard (+ DashboardConfirm, DashboardDrawn, DashboardAdd, DashboardRemove) | `/events/:id` | host | `GET /v1/events/{id}`, `POST`/`DELETE …/participants`, `POST …/invites` (resend), `POST …/assign`, `GET …/videos` |
| Party (+ PartyStart, PartyUnlock) | `/events/:id/party` | host | `GET …/reveal`, `POST …/reveal/{santeeId}`, `POST …/unlock` |
| Reveal (participant home) | `/join?token=inv_…` | participant | `GET /v1/me`, `GET /v1/me/santee` |
| Wishlist | `/me/wishlist` | participant | `GET`/`POST /v1/me/wishlist`, `PUT`/`DELETE /v1/me/wishlist/{itemId}`, `PUT /v1/me/wishlist/order` |
| Santee | `/me/santee` | participant | `GET /v1/me/santee` |
| Video (+ VideoReceive, VideoStates) | `/me/video` | participant | `POST /v1/me/video/upload` (presigned POST), `GET /v1/me/video`, `GET /v1/me/video/received` |
| Messages | `/me/notes` | participant | `GET`/`POST /v1/me/messages?with=santee\|santa` |
| AllVideos | `/me/videos` | participant (also host via `GET …/pairs`) | `GET /v1/me/pairs` |
| States | (various) | all | expired link = 401, before draw = `NOT_ASSIGNED`, empty and loading states |

State tweaks in each file's `data-props` (e.g. `mode`, `step`, `dialog`, `drawn`, `locked`) list the states each screen must handle.

## Additions
`design/Additions.html` is plain HTML (open it in a browser) with the screens and states the export is missing: the host name step, time zone and video request on Create event, Edit event, "Not invited" people, the videos board showing only santees with a video, the guest home for online events / other time zones / the host's note, the host's all-pairs page, and error toasts. Same tokens and components as above.

## Not built on purpose
- Wishlist link previews and photos: guests type each idea by hand (ARCHITECTURE.md, Decision 2). The page shows the hand-entry form straight away, with a gift icon in place of a photo.

Event time, time zone, video-call link and editing an event (`PATCH /v1/events/{id}`, before or after the draw) are in the API now.
