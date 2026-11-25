# Flockmas web

React + TypeScript, built with Vite into `dist/`, which the StaticSiteStack uploads to S3 behind CloudFront. Designs: `../flockmas-design/` (see its HANDOFF.md and `design/Additions.html`).

## Run it
```sh
npm install
npm run dev        # http://localhost:5173
```
`npm run dev` sends `/v1` calls to the local API on port 8080. Start it with
`backend/scripts/dev.sh -site http://localhost:5173` so links in the printed emails open the dev site.
To use the deployed API instead: `VITE_API_URL=https://… npm run dev`.

## Build and deploy
```sh
npm run build      # type-checks, then writes dist/
cd ../infra && npx cdk deploy SecretSantaStaticSite
```
The deploy stops with an error if `dist/` hasn't been built.

`public/config.js` holds the API address for the built site (not bundled, so it can change without a rebuild).
`public/video.html` is the old video test page; it goes once the Video screen is built.
