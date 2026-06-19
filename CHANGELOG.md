# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/) and the project adheres to
[Semantic Versioning](https://semver.org/).

## [0.1.0] - Unreleased

Initial release: a 1:1 behavioral port of the official fal.ai Python client.

### Added
- `Client` with `context.Context` on every I/O method, plus package-level
  delegating functions (`Run`, `Submit`, `Subscribe`, `Stream`, `StatusOf`,
  `Result`, `Cancel`, `GetHandle`, `Upload`, `UploadFile`, `UploadImage`,
  `Realtime`, `WSConnect`, `Encode`, `EncodeFile`, `EncodeImage`, `As`).
- Queue lifecycle: submit / subscribe / status / result / cancel with a
  `RequestHandle` (`Status`, `IterEvents`, `Get`, `Cancel`).
- Sealed `Status` interface (`Queued`, `InProgress`, `Completed`).
- Server-Sent Events streaming via `iter.Seq2`.
- CDN + GCS uploads with a fallback chain and 100 MB+ multipart upload.
- Realtime WebSocket connections with msgpack encoding.
- Retry with exponential backoff + jitter, including the 504-with-our-timeout
  exception.
- Credential resolution (`FAL_KEY`, `FAL_KEY_ID`/`FAL_KEY_SECRET`, login-token
  file with refresh) and typed errors.

### Internal
- Restructured the single flat package into focused public sub-packages
  (`transport`, `auth`, `option`, `run`, `queue`, `stream`, `upload`, `realtime`,
  and the leaf packages `appid`, `status`, `storage`, `encode`, `errs`) sharing
  one HTTP core. The top-level `fal` package is now a thin facade that re-exports
  every public type and function via aliases, so the import path and the entire
  `fal.*` surface are unchanged. `RequestHandle`, `RealtimeConnection` and
  `RealtimeError` are aliases of `queue.Handle`, `realtime.Connection` and
  `realtime.Error` respectively.
