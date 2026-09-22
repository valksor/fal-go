# Changelog

This SDK tracks the upstream [`fal-client`](https://pypi.org/project/fal-client/)
release line: each version mirrors the fal-client version of the same number.
`Version` (in `client.go`), the latest entry below, and the Git tag must match
exactly — for example, release `1.0.3` with tag `v1.0.3`.

## v1.0.3 (2026-09-22)

- Track upstream `fal-client` 1.0.3 (up from the 0.x baseline). The earlier
  unreleased 0.1.0 line is superseded; the module now adopts fal-client's version
  number, so this is the first entry under the version-line policy.
- Backup-domain failover: on a failed connection (DNS, connection refused, or
  connect timeout) to `fal.run` / `queue.fal.run`, the request is replayed once
  against `falrun.com` / `queue.falrun.com`, with the connect capped at 5s for
  those domains. TLS and HTTP/2 negotiation stay with the stock transport.
  `WithLogger` sets the failover warning logger (defaults to `slog.Default()`).
- `Run` no longer applies a client-side read timeout by default, so long
  generations are unbounded (mirrors the Python `run(timeout=None)` default); bound
  a call with `WithTimeout`.
- `WithMethod` for `Run` — issue a GET inference request, which sends no JSON body
  (mirrors `run(method=...)`).
- `WithHeaders` now also applies to `Stream` (mirrors `stream(headers=...)`).
- `RequestHandle.Get` accepts an optional poll interval (mirrors `get(interval=...)`).

## v1.0.0 (superseded)

The `v1.0.0` Git tag was cut from a `Version = "0.1.0"` source tree before this
version-line policy existed. It is immutable in the Go module proxy but is
superseded by `v1.0.3`; it is not a fal-client-parity release.

Prior 0.x work (unreleased) included: the full client surface with `context.Context`
on every I/O method and package-level delegating functions; queue lifecycle
(submit / subscribe / status / result / cancel) with `RequestHandle`; the sealed
`Status` interface; SSE streaming via `iter.Seq2`; CDN + GCS uploads with a
fallback chain and 100 MB+ multipart; realtime WebSocket connections with msgpack;
retry with exponential backoff + jitter; credential resolution and typed errors;
and the restructuring into focused sub-packages behind a thin `fal` facade.
