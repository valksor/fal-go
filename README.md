# fal-go

[![CI](https://github.com/valksor/fal-go/actions/workflows/ci.yml/badge.svg)](https://github.com/valksor/fal-go/actions/workflows/ci.yml)
[![Coverage Status](https://coveralls.io/repos/github/valksor/fal-go/badge.svg?branch=master)](https://coveralls.io/github/valksor/fal-go?branch=master)
[![Go Reference](https://pkg.go.dev/badge/github.com/valksor/fal-go.svg)](https://pkg.go.dev/github.com/valksor/fal-go)
[![Go Report Card](https://goreportcard.com/badge/github.com/valksor/fal-go)](https://goreportcard.com/report/github.com/valksor/fal-go)
[![License](https://img.shields.io/badge/license-BSD--3--Clause-blue.svg)](LICENSE)

A Go client for [fal.ai](https://fal.ai), a 1:1 behavioral port of the official
Python client ([`fal-client`](https://pypi.org/project/fal-client/)). Same wire
protocol, same method surface, idiomatic Go ergonomics: one `*fal.Client`,
`context.Context` on every call, functional options, and `iter.Seq2` iterators.

Requires **Go 1.26+**.

```bash
go get github.com/valksor/fal-go
```

## Getting a key

Create a key in the [fal dashboard](https://fal.ai/dashboard/keys) and expose it
as `FAL_KEY`. Prefer a `.env` file or [direnv](https://direnv.net/) over an inline
`FAL_KEY=… go run …` (which lands in shell history):

```bash
echo 'FAL_KEY=your-key' > .env
```

Credentials are resolved in this order: explicit `WithKey`, `FAL_KEY`,
`FAL_KEY_ID` + `FAL_KEY_SECRET`, then the `~/.fal/auth0_token` login token
(auto-refreshed).

## Quick start

```go
ctx := context.Background()
result, err := fal.Subscribe(ctx, "fal-ai/fast-sdxl",
    map[string]any{"prompt": "a cat riding a bicycle"},
    fal.WithLogs(true),
    fal.OnQueueUpdate(func(s fal.Status) {
        if q, ok := s.(fal.Queued); ok {
            log.Printf("queued at %d", q.Position)
        }
    }),
)
```

The package-level functions (`fal.Subscribe`, `fal.Run`, ...) delegate to a shared
default client. Construct your own with `fal.New(...)` for custom keys, HTTP
clients, or timeouts.

## Result types

API results are dynamic JSON, returned as `any` (mirroring Python). Decode into a
typed struct with the generic helper:

```go
out, err := fal.As[MyResult](result)
```

## Status values

`Status` is a sealed interface; the only cases are `Queued`, `InProgress` and
`Completed`:

```go
switch v := s.(type) {
case fal.Queued:     // v.Position
case fal.InProgress: // v.Logs
case fal.Completed:  // v.Metrics, v.Error
}
```

## Streaming (SSE)

`Stream` returns an `iter.Seq2[map[string]any, error]`. **Break on error** — the
error is yielded as the final pair, and breaking closes the connection:

```go
for event, err := range c.Stream(ctx, "fal-ai/some-app", input) {
    if err != nil {
        log.Printf("stream error: %v", err)
        break
    }
    fmt.Println(event)
}
```

## Uploads

`Upload`, `UploadFile` and `UploadImage` return a public URL. The default backend
chain is the fal CDN (`fal_v3`) with a GCS (`fal`) fallback — i.e.
`["fal_v3", "fal"]`, matching the Python client — and multipart for files over
100 MB. Configure the chain with `WithRepository` / `WithFallbackRepository`
(valid values: `"fal_v3"` CDN, `"fal"` GCS; `"cdn"` is a deprecated alias for
`"fal_v3"`). The next backend is tried on **any** failure of the previous one;
`WithFallbackRepository()` with no arguments disables the default fallback. Large
uploads routed to `fal_v3` go multipart and are returned directly without falling
back.

```go
url, err := c.UploadFile(ctx, "input.png")
```

## Realtime

`Realtime` opens a msgpack WebSocket connection; `WSConnect` is the lower-level
raw-connection escape hatch.

```go
conn, err := c.Realtime(ctx, "fal-ai/some-app")
defer conn.Close()
conn.Send(ctx, map[string]any{"prompt": "hi"})
msg, err := conn.Recv(ctx)
```

> Security note: by default the realtime JWT is placed in the WebSocket URL query
> string (matching the Python client), which intermediaries may log. Use
> `WithJWT(false)` to send it as an `Authorization` header instead.

## Working with handles

`Subscribe` and `Run` are the primary paths. For finer control, `Submit` returns a
`*RequestHandle` you can poll yourself (`handle.Status`, `handle.IterEvents`,
`handle.Get`, `handle.Cancel`). `GetHandle(application, requestID)` reconstructs a
handle for a request you already have an id for. `handle.Get(ctx)` polls at the
default interval; pass an optional override, e.g. `handle.Get(ctx, 500*time.Millisecond)`.

## Reliability & timeouts

`Run` has no client-side read timeout by default, so long-running generations are
not cut off (matching the Python `run(timeout=None)` default). This holds even when
`fal.WithDefaultTimeout` is set — that bounds the other methods, not `Run`. Bound a
single `Run` (or `Stream`) call with `fal.WithTimeout(d)`; when it fires the call
returns a plain `context.DeadlineExceeded` (check `errors.Is(err, context.DeadlineExceeded)`),
unlike `Subscribe`'s `fal.WithClientTimeout`, which returns a typed `*fal.TimeoutError`.
`Run` also accepts `fal.WithMethod("GET")` for GET-style inference (no JSON body).

If a connection to `fal.run` / `queue.fal.run` cannot be established — DNS failure,
connection refused, or connect timeout — the request is retried once against the
backup domains `falrun.com` / `queue.falrun.com`. The full request (including the
`Authorization` header and any `fal.WithHeaders` values) is replayed to the backup
domain, which is also fal-owned. The connect to these domains is capped at 5
seconds; a failover logs a warning via `slog.Default()` (override with
`fal.WithLogger`). Failover applies to the default HTTP client; a client passed via
`fal.WithHTTPClient` uses its own transport.

## Errors

| Type | Meaning |
|---|---|
| `*fal.Error` | generic client error |
| `*fal.HTTPError` | non-2xx API response (`StatusCode`, `ErrorType`; headers redacted) |
| `*fal.TimeoutError` | `Subscribe` exceeded its client timeout |
| `*fal.MissingCredentialsError` | no credentials could be resolved |
| `*fal.RealtimeError` | server error frame on a realtime connection |

Inspect with `errors.As`. `Run`/`Stream` timeouts from `fal.WithTimeout` surface as
`context.DeadlineExceeded` (use `errors.Is`), not `*fal.TimeoutError`.

## Package layout

The top-level `fal` package is the entry point — construct a `*fal.Client` (or use
the package-level functions) and call its flat methods. Everything it returns and
accepts is re-exported here, so **importing `github.com/valksor/fal-go` alone is
enough** for normal use.

The implementation is organized into focused, public sub-packages that share one
HTTP core; import them directly only if you want a narrower dependency:

| Package | Responsibility |
|---|---|
| `transport` | HTTP engine: request building, retry/backoff, CDN token cache |
| `auth` | credential resolution (key, key-id+secret, login-token refresh) |
| `option` | functional options (`WithX`/`OnX`) and the resolved `CallOptions` |
| `run`, `queue`, `stream`, `upload`, `realtime` | the feature operations |
| `appid`, `status`, `storage`, `encode`, `errs` | leaf types and helpers (`errs` is so named to avoid shadowing the stdlib `errors`) |

The `fal.*` names (`fal.Status`, `fal.RequestHandle`, `fal.WithLogs`, …) are
aliases/re-exports of these packages' symbols, so they stay interchangeable —
e.g. `errors.As(err, new(*fal.HTTPError))` matches an error built inside
`transport`.

The stable, supported surface is the top-level `fal` package. The sub-packages
are public for narrower dependencies, but a few of their symbols are plumbing
rather than API: build a client only with `fal.New` (do not construct
`transport.Core` yourself), and treat `option.CallOptions` as an internal
resolution type — configure calls with the `fal.WithX` options, not by building a
`CallOptions` directly.

## Migrating from the Python `fal-client`

| Python | Go |
|---|---|
| `fal_client.run(app, args)` | `fal.Run(ctx, app, args)` |
| `fal_client.run(app, args, method="GET")` | `fal.Run(ctx, app, args, fal.WithMethod("GET"))` |
| `fal_client.submit(app, args)` | `fal.Submit(ctx, app, args)` |
| `fal_client.subscribe(app, args, on_queue_update=fn)` | `fal.Subscribe(ctx, app, args, fal.OnQueueUpdate(fn))` |
| `fal_client.status(app, id, with_logs=True)` | `fal.StatusOf(ctx, app, id, true)` |
| `fal_client.result(app, id)` | `fal.Result(ctx, app, id)` |
| `fal_client.cancel(app, id)` | `fal.Cancel(ctx, app, id)` |
| `fal_client.stream(app, args)` | `for ev, err := range fal.Stream(ctx, app, args)` |
| `fal_client.upload_file(path)` | `fal.UploadFile(ctx, path)` |
| `fal_client.realtime(app)` | `fal.Realtime(ctx, app)` |
| keyword args (`path=`, `hint=`, ...) | options (`fal.WithPath`, `fal.WithHint`, ...) |
| `Queued` / `InProgress` / `Completed` | same, as a sealed `Status` interface |

The module-level `status()` is renamed `StatusOf` in Go because `Status` is also
the result type name.

## Releases

This SDK tracks the upstream [`fal-client`](https://pypi.org/project/fal-client/)
release line 1:1 — this module's `vX.Y.Z` mirrors fal-client `X.Y.Z`. `Version`
(in `client.go`), the latest [CHANGELOG.md](CHANGELOG.md) entry, and the Git tag
must all match exactly — for example, release `1.0.3` with tag `v1.0.3`. A Go test
(`version_test.go`) enforces the `Version`↔changelog match in CI.

The current line is `v1.0.3` (mirroring fal-client 1.0.3). The older `v1.0.0` tag
predates this policy and was cut from a `0.1.0` source tree; it is immutable in the
Go proxy but superseded by `v1.0.3`. Pushing a matching `vX.Y.Z` tag from the
default branch runs the publish workflow, which validates the tag against the
changelog and creates the GitHub Release; the Git tag itself publishes the module
version.
