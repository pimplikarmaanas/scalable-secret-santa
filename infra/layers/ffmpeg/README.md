# ffmpeg layer

This folder is the source for the transcode Lambda's ffmpeg layer, but the
binaries aren't kept in git. At synth time `lib/resources/ffmpeg.ts` downloads
the pinned static build, checks its SHA-256, and packages `ffmpeg` and
`ffprobe` into the layer at `/opt/bin`.

It downloads from our own copy first:
`s3://flockmas-build-artifacts-074259854367/ffmpeg/ffmpeg-7.0.2-arm64-static.tar.xz`
(us-east-2, private, versioned, made by hand on 2026-12-22). johnvansickle.com
removed the 7.0.2 download from its old-releases folder, and its "latest" link
will stop matching the hash once a newer version ships. The GitHub deploy role
may read `ffmpeg/*` in that bucket. Without AWS credentials (or `aws` on the
PATH) the build falls back to johnvansickle.com.

To change versions: download the new build, run `TestRealFFmpeg` against it
(see `backend/internal/clients/ffmpeg_test.go`), upload it to the bucket under
`ffmpeg/`, then update `FFMPEG` (sha256, key) in `lib/resources/ffmpeg.ts`.
