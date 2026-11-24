# ffmpeg layer

This folder is the source for the transcode Lambda's ffmpeg layer, but the
binaries aren't kept in git. At synth time `lib/resources/ffmpeg.ts` downloads
the pinned static build, checks its SHA-256, and packages `ffmpeg` and
`ffprobe` into the layer at `/opt/bin`.

To change versions: download the new build, run `TestRealFFmpeg` against it
(see `backend/internal/transcode/ffmpeg_test.go`), then update `FFMPEG` in
`lib/resources/ffmpeg.ts`.
