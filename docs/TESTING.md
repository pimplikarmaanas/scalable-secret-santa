# Testing Flockmas locally

> **Progress (2026-11-26):** local pass (sections 1–13) done, except the 15-minute link (2). Backend deployed, with Delete video. Next: step 3 (real video, including Cancel and Delete video), then step 4 (deploy the site).

A checklist to run before pushing and merging. Copy it into a PR or issue and tick it off, or keep a copy.

## Order: local first, then AWS
Deploying the backend ships every backend change straight to the live API, and tests against it use the **live database** and send **real email**. So:

1. **Test everything except real video locally** (sections 1–13 below, with `scripts/dev.sh`). Make sure these recent backend changes work before they go live:
   - [x] **No redraw:** after the draw, adding or removing someone is refused, and the dashboard hides both (sections 4 and 6).
   - [x] **Delete event:** from Edit event; every guest link dies, and no emails go out (section 12).
   - [ ] **Cancel upload:** the page sends `DELETE /v1/me/video/upload 204`, and no "didn't finish" email (section 9). Test on AWS (step 3): locally the upload fails too fast to cancel.
   - [x] **Host rename:** your "(you)" entry in each event follows your new name. **Restart `scripts/dev.sh` first**, since `go run` builds once at start (section 2).
   - [x] **Automated checks pass:** `backend/scripts/test-dynamodb.sh`, `cd infra && npx jest`, `cd web && npx tsc --noEmit && npm run build`.
   - [x] **Added during the local pass (2026-11-25), re-checked end to end 2026-11-26:**
     - Past event dates refused by the API too (`400`), not just the site; an event's own past date can stay on edit.  ✅ checked 2026-11-25
     - Note emails: one per batch until the recipient opens the thread, at least 30 minutes apart (section 8).  ✅ checked 2026-11-26
     - Unread dots on Messages, from `GET /v1/me/unread` (section 8).  ✅ checked 2026-11-26
     - Re-run the automated checks after these.  ✅ passed 2026-11-26
2. **Deploy the backend** once all of that passes: `cd infra && npx cdk deploy SecretSantaBackend`. Run `npx cdk diff SecretSantaBackend` first to see what changes.
3. **Test real video from your local site against AWS** ("Video, for real" at the end). Expect real emails and live data:
   - Use SES-verified addresses only, while SES is in the sandbox.
   - Use clearly named test events, and delete them afterwards.
4. **Deploy the site** (`cd web && npm run build`, then `cd infra && npx cdk deploy SecretSantaStaticSite`), then repeat a quick pass of the main flow on flockmas.xyz.

## Setup

```sh
# Terminal 1: the API, with emails printed here (no real email needed)
cd backend && scripts/dev.sh -site http://localhost:5173

# Terminal 2: the site
cd web && npm install && npm run dev        # http://localhost:5173

# Before you start, the automated checks
cd backend && scripts/test-dynamodb.sh      # needs Docker
cd web && npx tsc --noEmit && npm run build
```

- **Getting links.** Sign-in and invite links are printed in Terminal 1 (`===== email to …`). Copy them into a browser. Made-up addresses like `maya@example.com` are fine in this mode.
  - For real email: `scripts/dev.sh -site http://localhost:5173 -email ses`. While SES is in the sandbox, only verified addresses receive anything, so stick to print mode when testing with several guests.
- **One browser per guest.** A browser remembers one host *and* one guest at a time. Use Chrome for the host plus guest A, then a private window, a second Chrome profile, Safari or your phone for each other guest.
  - To reach your laptop from your phone, run `npm run dev -- --host` and open the "Network" address it prints.
- **Start fresh** by clearing the site's storage (DevTools → Application → Local Storage), or by using a new private window.

### What local can't do
The local API has no S3 bucket, video converter or CloudFront, so locally:

- **You can test:** the video page's checks, preview, the upload request, Cancel, and every screen around it.
- **You can't test:**
  - the file actually reaching S3: the upload goes to `http://localhost/no-s3-locally` and fails with "Upload stopped… Nothing was sent"
  - converting, "ready", playback
  - the host's video board showing "Ready"
  - the party playing real videos
- **Google sign-in** needs `http://localhost:5173` in the Google client's authorized origins.

Test those on the deployed backend; see "Video, for real" at the end.

## 1. Landing and theme
- [x] `/` loads; "How it works" scrolls; "Create an event" leads to sign-in, then back to Create event.
- [x] The doodles float and the night scene's snowflakes twinkle.
- [x] The theme button switches System, Light and Dark, and the choice is remembered after a refresh. No flash of the wrong theme on load.
- [x] Phone width (DevTools device toolbar, iPhone): one column, no sideways scrolling.
- [x] With **reduce motion** on (DevTools → Rendering → `prefers-reduced-motion: reduce`), nothing moves.

## 2. Host sign-in and name
- [x] Enter an email: "Check your inbox", and the resend button counts down from 60s.
- [ ] Under it: "Don't see it? Check your spam or junk folder, or search your email for noreply@flockmas.xyz."
- [x] Open the printed link: on a first sign-in "What should guests call you?", then My events.
- [x] Open the same link again: "That link has expired".
- [ ] A link older than 15 minutes: expired.
- [x] Sign out: you land on the home page, and `/events` now sends you to sign-in.
- [x] **Continue with Google** (needs `http://localhost:5173` in the Google client's authorized origins): Google's popup, then My events, with your name taken from Google on a first sign-in. Signing in with Google as the same email as an email-link account lands in the same account, with the same events.
- [x] **Change your name** from the header: it updates there straight away, and your "(you)" entry in each event's guest list updates too. A different name you gave yourself in one event, say "Mom", stays as it is.

## 3. Create an event
- [x] With no name, a time but no date, a bad email, a duplicate email, or your own email in a row: a clear message on that field, the cursor moves to it, and nothing is created.
- [x] A virtual event with a bad call link: "Paste the whole link, starting with https://".
- [x] A date before today can't be picked or saved ("Pick today or a later date."). Editing an event whose date has passed keeps that date.
- [x] Budget: a fixed "$", whole numbers only, at most 5 digits; typed symbols are dropped.
- [x] The time zone line shows your zone; "Change" lets you pick another.
- [x] **Save draft** (Include me, plus 3 guests): the dashboard shows "Draft saved", everyone is **Not invited**, and **no emails are printed**.
- [x] **Create event & get links** for a second event: one invite printed per person, and the email shows the date, place or "Online" plus the call link, and the budget.

## 4. Dashboard before the draw
- [x] The gold "N people haven't been sent their link" bar, then **Send N invites**: emails printed, and each label becomes **Invited**.
- [ ] After invites go out (Send invites, Resend, Create event & get links, Draw names), the green notice adds "Can't find it? Ask them to check their spam or junk folder, or search their email for noreply@flockmas.xyz."
- [x] **Resend invite**: a new link is printed, and **the old link shows "This link has expired"**.
- [x] **Add person**: an invite is printed. **Remove**: their link stops working.
- [x] **Draw names** stays disabled until there are 3 people ("Add N more").
- [x] **Edit event** (from the dashboard; back link works):
  - Change only the notes: "Saved", with **no** emails.
  - Change the date or budget: "Saved. N people were emailed", with one "Details changed" email each.
- [x] My events shows the right card for each stage: **Draft**, **Names drawn** or **Videos unlocked**.

## 5. Guests before the draw (one browser each)
- [x] Open an invite link:
  - "Hi {name}! · {event} · hosted by {your name}"
  - the link disappears from the address bar
  - your dashboard now shows them as **Opened link**
- [x] Home shows "Names haven't been drawn yet", the details line, and "a note from {you}".
- [x] The Santee, Messages and Video tabs each say they open after the draw.
- [x] Open `/me` later in the same browser: still signed in.
- [x] A made-up `/join?token=inv_nope`: "This link has expired".
- [ ] **Wishlist** (Home's "Start your wishlist", or the **My list** tab):
  - Empty: "Nothing here yet".
  - Add an idea with only a name; then one with a link typed as `etsy.com/…` (it gets `https://` added and shows "etsy.com"), a price over the budget ("Over budget"), and a note.
  - Saving with no name: "Give it a name".
  - Move ideas up and down; refresh: the order stays.
  - Edit an idea and clear its link: "Open link" goes away.
  - Delete asks first, then the idea is gone.

## 6. The draw
- [x] The draw dialog warns that the guest list is set afterwards. Confirm: "Names drawn", the party card appears, and the board says "No videos yet".
- [x] One draw email per person is printed. It says the santee is ready to unwrap and **doesn't name them**.
- [x] **No "Add person" and no remove buttons** after the draw, and the guest list says why.
- [x] Trying to add someone through the API is refused (`409 EVENT_LOCKED`):
  ```sh
  curl -X POST localhost:8080/v1/events/<id>/participants -H "Authorization: Bearer <ses_…>" -d '{"name":"X","email":"x@example.com"}'
  ```

## 7. Guests after the draw
- [x] Home: the gift wiggles; **Unwrap** lifts the lid and shows "You're buying for {name}".
  - [x] Refresh: still unwrapped.
  - [x] "Hide name again" wraps it back up.
- [x] In a browser that hasn't unwrapped yet:
  - Santee, Messages ("To my santee") and Video ("My video") all ask you to unwrap first.
  - **The name appears nowhere** on those pages. Check with Cmd+F.
- [x] Event details:
  - Times show in your zone. Change your computer's time zone to see "{host time} in {city}" appear.
  - A virtual event shows "Join the call".
- [x] "{Host} asked for a video" shows if the event asks for videos.
- [x] The Santee page shows the budget, the date, and "Ask {name} a question".
- [ ] The Santee page shows the santee's wishlist in their order, with notes and "Open on {store}" (opens a new tab). No edit buttons. With an empty list: "{name} hasn't added anything yet".
- [ ] The santee reorders or edits their list; refresh the santa's Santee page: it matches.

## 8. Messages (two guests side by side)
- [x] Guest A taps an idea chip and sends it. The santee's "From my Santa" shows it as **Your Secret Santa** within about 15 seconds, without a refresh.
- [x] A "New message" email is printed for the santee, with **no message text** in it.
- [x] **One email per batch, 30 minutes apart.** Restart `scripts/dev.sh` first.
  - Send the santee three notes in a row while their "From my Santa" tab is closed: only the first prints a "New message" email.
  - The santee opens "From my Santa", then A sends another note: **no** email yet. It prints 30 minutes after the first one.
  - Do that again, but have the santee open "From my Santa" before the 30 minutes are up: no email at all.
- [x] The santee replies, and it appears for A.
- [x] **Unread dots:** a new note puts a red dot on the santee's **Messages** tab (bottom bar) within about 30 seconds, and on **From my Santa** inside Messages. Opening that tab clears its dot, and the bottom-bar dot once both tabs are read. A's reply works the same on A's **To {name}** tab. **Restart `scripts/dev.sh` first.**
- [x] The santa's name never appears on the santee's side.
- [x] Sending a note scrolls it into view just above the message box, not hidden behind it.

## 9. Video (local parts)
- [x] The Video tab shows "Video for {santee} · a little something for the big reveal…", the "Nobody sees it before the party" note, and Record now / Upload.
- [x] Upload a `.txt` file: "That file isn't a video we can use".
- [ ] Upload a clip over 5 minutes: "Keep it under 5 minutes… or use a YouTube link instead".
- [ ] **Use a YouTube link:** a non-YouTube link says "That doesn't look like a YouTube video link". An Unlisted link saves, shows "Ready for the party!" with the YouTube player, and the host's board says "Ready · YouTube".
- [x] Upload a real clip: the preview plays it, then **Save it for the party**.
  - Locally the upload then stops with "Upload stopped… Nothing was sent", with Retry. That's expected.
- [ ] **Cancel** mid-upload goes back to the preview. Terminal 1 shows `DELETE /v1/me/video/upload 204`, and no "didn't finish" email will come. *(Hard to catch locally, since the upload fails at once: test it on AWS, under "Video, for real".)*
- [x] Record now: the browser asks for the camera, the live timer runs, and Stop shows the preview.
- [x] "From my Santa" before the unlock: "Videos open at the party", with no hint that a video exists.

## 10. Party reveal (host, on a big window)
- [ ] Dashboard → **Start the party reveal**: snow, twinkling stars, then "Who's opening a gift?" and every santee's name.
- [ ] Pick a name: their video plays, and the Secret Santa shows "who could it be?". No Santa name anywhere on the page yet. A santee without a video says "no video for {santee}".
- [ ] **Reveal the Secret Santa** shows the name, and "N of M revealed" goes up. **Pick the next person** goes back to the names, which now say "from {santa}".
- [ ] **Refresh** while a santee is open: it stays on them. **Esc** and **Back to everyone** go back to the names.
- [ ] Party open in two tabs, revealing the same santee in both: counted once, no crash.
- [x] **Unlock videos for everyone**: the dialog, then "Videos unlocked". One "videos unlocked" email per guest, **naming no pairs**.
- [x] On another drawn event, "Skip to unlocking videos" opens the unlock dialog straight away.

## 11. After the unlock
- [x] Guest home shows "The videos are unlocked", which opens **Who had whom** with every pair. Your own pairs are highlighted "made by you" and "made for you".
- [x] "From my Santa": "No video for you this time" (locally there are no converted videos).
- [x] Host: "See every pair" from the event card or the party screen. The back links work.

## 12. Delete and edges
- [x] Edit event → **Delete this event** at the bottom:
  - the dialog lists what's lost, then "Deleted {name}" on My events
  - **every guest link** for it shows "This link has expired"
  - no emails are printed
- [x] A mistyped address like `/whatever`: "We couldn't find that page", with the right way back for a guest, a host, or neither.
- [x] **Offline** (DevTools Network → Offline) on the dashboard, guest home, Messages and Video:
  - each shows "Check your connection" with **Try again**
  - Try again shows loading, then recovers once you're back online
- [x] **Slow 3G** (DevTools): loading states show, and double-clicking buttons doesn't send twice.
- [x] **Stale page after a deploy:** with the site open, stop `npm run dev`, run `npm run build && npm run preview`, then tap to a new page. It reloads itself, or shows "Flockmas was just updated" with Reload.
- [x] **Dark mode** on every page above.
- [x] **Keyboard only** on the dashboard and Create event:
  - Tab, Enter and Escape work through the dialogs
  - the red focus ring is visible
  - focus returns to the button after a dialog closes

## 13. Privacy (do these carefully)
- [x] **Before the unlock,** no guest can see anyone else's pair or their own santa. Check the pages, and **DevTools → Network** for the API responses.
- [x] **The host sees no pairs before the reveal:** the guest list and videos board show no santa names.
- [x] Another host's event address shows "couldn't find". A guest link for one event can't open another.
- [x] Resent, removed and deleted links all stop working.

## Video, for real (on the deployed backend)
These need S3, the converter and CloudFront. Deploy the backend and site, then on flockmas.xyz:

- [ ] Record now on **iPhone Safari** and on **Android Chrome**: the upload, then "Uploaded! Getting it ready…", then "Ready for the party!" playing your video.
- [ ] Upload a phone video: the same.
- [ ] A fake `.mp4`: "We couldn't use that video" with the reason. **Only the santa** is emailed.
- [ ] Cancel mid-upload: the page goes back to the preview; DevTools → Network shows `DELETE /v1/me/video/upload` → `204`; with no earlier video the host's board has no row for that santee (with one, it stays Ready); and **no** "didn't finish" email arrives 2 hours later.
- [ ] **Delete video** (under Replace video on a ready video): the dialog, then "Your video is deleted" and Record / Upload again. The host's board drops that santee, the party shows "Ask {santa} to say a few words instead!" for that pair, and its files are gone from S3. After the unlock the button is gone.
- [ ] Close the tab mid-upload: about 2 hours later the santa (only) gets "didn't finish".
- [ ] Replace a ready video: the old one stays until the new one is ready.
- [ ] A 4–5 minute 1080p clip converts and plays in full (no "took too long to convert").
- [ ] YouTube link over an uploaded video: the old MP4 is gone from S3. Then upload a video: the link keeps playing until the upload is ready.
- [ ] The party and All videos play a YouTube-link pair, with no Download button for it.
- [ ] The host's board shows Ready, Converting… or Didn't work, with santee names only.
- [ ] The party plays each pair's video on a TV.
- [ ] After the unlock, "From my Santa" plays, and **Download** saves "Secret Santa video from X to Y.mp4". All videos plays and downloads every video.
- [ ] Deleting the event removes its video files from S3.

### Running your local site against the deployed backend (step 3)
- `infra/bin/app.ts` already allows `http://localhost:5173` (API and video uploads). It takes effect once the backend is deployed.
- Run: `cd web && VITE_API_URL=https://959vz59txl.execute-api.us-east-2.amazonaws.com npm run dev`. You don't need `scripts/dev.sh` for this.
- **Emailed links point at `https://flockmas.xyz`.** Until the site is deployed there, change the start of each sign-in or invite link to `http://localhost:5173`, keeping the `/signin?token=…` or `/join?token=…` part.
- **This is the live database:** your test events show up for real. Delete them when you're done.
