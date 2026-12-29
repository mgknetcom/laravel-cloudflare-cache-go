# Purge the Cloudflare cache from Laravel Go (beta)

**English** | [Български](README.bg.md)

[![Latest version](https://img.shields.io/github/v/release/mgknetcom/laravel-cloudflare-cache-go?style=flat-square)](https://github.com/mgknetcom/laravel-cloudflare-cache-go/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/mgknetcom/laravel-cloudflare-cache-go.svg)](https://pkg.go.dev/github.com/mgknetcom/laravel-cloudflare-cache-go)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE.md)

> This package is in beta testing. The API may still change.

Purge the Cloudflare cache of one zone from a [Laravel Go](https://github.com/laravel/go-framework)
application: everything, URLs, cache tags, hosts or prefixes. Purges can be sent now or from the queue;
"purge everything" is debounced, so many triggers in a minute send one request. Responses can carry
cache tags, and a fake makes application tests easy.

It is the Go port of [mgknetcom/laravel-cloudflare-cache](https://github.com/mgknetcom/laravel-cloudflare-cache)
and keeps its behaviour, settings and names. Requests go through the Laravel Go HTTP client, so the
application's settings, tracing and `httpclienttest` fakes apply to them.

## Installation

Requires Go 1.27 or newer and Laravel Go `go.laravel.com v0.7.0` or newer.

```sh
go get github.com/mgknetcom/laravel-cloudflare-cache-go
```

Install the package explicitly in `bootstrap/app.go`:

```go
import (
    cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
    laravel "go.laravel.com"
)

func Options() laravel.Options {
    return laravel.Options{
        Packages: []laravel.Package{cloudflarecache.New()},
    }
}
```

## Configuration

```dotenv
CLOUDFLARE_CACHE_ZONE_ID=your-zone-id
CLOUDFLARE_CACHE_API_TOKEN=your-api-token
```

Nothing is sent to Cloudflare until both are set, so local and test environments need no keys.

| Env | Default | Meaning |
|---|---|---|
| `CLOUDFLARE_CACHE_ENABLED` | `true` | Master switch. Purges are also skipped while the zone or the token is missing. |
| `CLOUDFLARE_CACHE_ZONE_ID` | | Zone ID from the domain overview in the Cloudflare dashboard. |
| `CLOUDFLARE_CACHE_API_TOKEN` | | API token, see below. Never put in jobs, logs or error messages. |
| `CLOUDFLARE_CACHE_BASE_URL` | `https://api.cloudflare.com/client/v4` | API base URL. |
| `CLOUDFLARE_CACHE_TIMEOUT` | `10` | Seconds per HTTP request. |
| `CLOUDFLARE_CACHE_RETRIES` | `2` | Extra attempts on connection errors, 429 and 5xx. A `Retry-After` header is honoured. |
| `CLOUDFLARE_CACHE_RETRY_SLEEP_MS` | `500` | Pause between attempts. |
| `CLOUDFLARE_CACHE_QUEUE_CONNECTION` | app default | Queue connection for queued purges. |
| `CLOUDFLARE_CACHE_QUEUE` | connection default | Queue name. |
| `CLOUDFLARE_CACHE_QUEUE_TRIES` | `5` | Job attempts (backoff 10s, 1m, 5m). |
| `CLOUDFLARE_CACHE_BATCH_SIZE` | `30` | Items per purge request (the limit on most plans). |
| `CLOUDFLARE_CACHE_DEBOUNCE` | `60` | Seconds a queued "purge everything" waits; other calls in that time are merged into it. |

A value that does not parse, a batch size below 1 or a negative retry count stops the application at
startup. Settings can also be changed in code; the callbacks run after the environment is read:

```go
cloudflarecache.New(func(cfg *cloudflarecache.Config) {
    cfg.BatchSize = 500             // Enterprise allows 500 URLs per request
    cfg.TagHeader = "Cache-Tag"     // response header for cache tags
    cfg.TagOnlyCacheable = true     // skip responses with "private" or "no-store"
    cfg.SiteURL = "https://www.example.com" // joined to paths, defaults to APP_URL
})
```

### API token

In the Cloudflare dashboard open My Profile, API Tokens, Create Token, Create Custom Token, and give it:

- Permissions: **Zone > Cache Purge > Purge**, and **Zone > Zone > Read** (used only by `cloudflare-cache:verify`).
- Zone Resources: **Include > Specific zone >** your domain.

Nothing else. Check it with `laravel cloudflare-cache:verify`.

## Usage

`cloudflarecache.From(r)` returns the service in a handler; a job, listener or command passes its `ctx`.

```go
cache := cloudflarecache.From(r)

result, err := cache.PurgeEverything(r)
result, err = cache.PurgeURLs(r, "https://www.example.com/ads", "/ad/15-bike") // a path is joined to APP_URL
result, err = cache.PurgeTags(r, "cat-45", "user-7")
result, err = cache.PurgeHosts(r, "static.example.com")
result, err = cache.PurgePrefixes(r, "www.example.com/blog")
```

URLs are sent as the cache sees them: lower case scheme and host, punycode for international domains,
non ASCII characters and spaces of the path and query percent encoded, no `#fragment` and no user info.
Input is trimmed, checked and de-duplicated (tags without case, like Cloudflare does), and long lists are
split into requests of `BatchSize`. Each call returns a `Result` with `OK`, `Skipped`, `IDs` (Cloudflare
purge IDs), `Messages`, `Requests` and the normalised `Items`. When the package is turned off or the list
is empty nothing is sent and `Skipped` is true. When a later batch fails, the error comes with a `Result`
that holds the batches Cloudflare accepted; sending the purge again sends every batch again.

Errors, all matched with `errors.Is` and `errors.As`:

- `*InvalidTargetError` (`ErrInvalidTarget`): a value Cloudflare would refuse, returned before any request.
- `*APIError` (`ErrAPI`): Cloudflare answered with an error. It has `Status`, `Errors` (code and
  message), `Codes()` and `HasCode()`.
- `*UnreachableError` (`ErrUnreachable`): no answer. A canceled or expired context still matches
  `context.Canceled` or `context.DeadlineExceeded`.
- `ErrNotConfigured`: a request without a zone ID or a token.

The token never appears in an error, in a log line or in `fmt` output of the service.

Purge by tag, host and prefix was Enterprise only for a long time and Cloudflare has since opened it to
more plans. Check that your plan allows it, and its limits, in the
[Cloudflare docs](https://developers.cloudflare.com/cache/how-to/purge-cache/) before you rely on it.

## Queue

```go
queued, err := cloudflarecache.From(r).Queue().PurgeURLs(r, "/ads")
queued, err = cloudflarecache.From(r).Queue().PurgeEverything(r)
```

Each call validates now and dispatches a `PurgeJob`, which holds only the purge type, the list and its
retry settings, never the token or the zone. A list purge is a unique job: the same list is not queued
again while it waits or runs, and the call returns `false`. A queued "purge everything" is a debounced
job: it waits `CLOUDFLARE_CACHE_DEBOUNCE` seconds and the dispatches in that time become one request
(at most one per window, even under constant triggers). A failed job is retried with backoff; the final
failure is logged as a warning without the token. Unique and debounced jobs need a shared cache store
(`database` or `redis`) between dispatchers and workers.

## Commands

```sh
laravel cloudflare-cache:purge --all
laravel cloudflare-cache:purge --url /ads --url /ad/15-bike --tag cat-45 --sync
laravel cloudflare-cache:purge --host static.example.com --prefix www.example.com/blog
laravel cloudflare-cache:verify
```

`purge` queues by default; `--sync` sends now. A wrong combination of options exits with status 2.
`verify` checks that the token is active (`/user/tokens/verify`) and can read the zone (`/zones/{zone}`),
exits with status 1 when either fails, and never prints the token. An account owned token is verified at
a different endpoint, so for one of those only the zone check counts.

## Cache tags

Tag a response while it is built, then purge by tag when the data changes:

```go
// routes
route.Get("/ads", ads.Index).Middleware(cloudflarecache.AddCacheTags{Tags: []string{"ads"}})

// in the handler, or anything it passes r to
if err := cloudflarecache.Tag(r, "cat-45", "user-7"); err != nil {
    return web.Fail(err)
}

// when an ad in category 45 changes
_, err := cloudflarecache.From(ctx).Queue().PurgeTags(ctx, "cat-45")
```

The `AddCacheTags` middleware writes the collected tags and its own `Tags` into the `Cache-Tag` header,
comma separated, de-duplicated and cut to the 16 KB Cloudflare reads. It does this only for successful GET
and HEAD responses that a shared cache may store (no `private` or `no-store`); set `TagOnlyCacheable` to
`false` if a Cloudflare Cache Rule ignores the origin headers. Cloudflare removes the header before the
response reaches the visitor.

## Testing

```go
import "github.com/mgknetcom/laravel-cloudflare-cache-go/cloudflarecachetest"

client := tests.New(t)
purges := cloudflarecachetest.New(t, client)

// ... the code under test ...

purges.AssertPurgedURLs("/ads")
purges.AssertPurgedTags("cat-45")
purges.AssertPurgedHosts("static.example.com")
purges.AssertPurgedPrefixes("www.example.com/blog")
purges.AssertPurgedEverything()
purges.AssertNothingPurged()
```

The fake sends nothing, works without keys, still validates input and records every purge (`Purges()`).
Queued purges are recorded when their job runs, which in tests is at once; use `queuetest` to check the
dispatch itself. `FailWith(err)` makes the next purges fail. To test the HTTP level instead, fake the
Cloudflare API with `httpclienttest`.

## Differences from the PHP package

- No facade or auto-discovery: install the package in `bootstrap/app.go` and use `cloudflarecache.From(ctx)`.
- `purge_on_cache_flush` is not ported: Laravel Go has no event for `cache:clear` or `cache.Flush`. Call
  `cloudflarecache.From(ctx).Queue().PurgeEverything(ctx)` where you flush the cache.
- Tags given to `Tag` outside the `AddCacheTags` middleware are validated and dropped, because there is
  no response to write them to (`WithTags` gives a context that collects them).
- A list purge stays unique while its job runs too, not only while it waits (Laravel Go unique jobs).
- A debounced "purge everything" keeps the latest dispatch of the window instead of the first; the result
  is the same single request.
- A 429 or 503 answer with `Retry-After` waits as long as the header asks, within the timeout.

## A note on the Cloudflare side

Cloudflare does not cache HTML by default. To cache public pages, add a Cache Rule (Caching, Cache
Rules) that marks them eligible for cache, and bypass the cache when a session or login cookie is
present so signed in users never get a shared page. Keep the origin `Cache-Control` short (for example
`public, max-age=60`) and purge on changes with this package.

## Developing the package

Go does not have to be installed: every check runs in Docker.

```sh
git config core.hooksPath .githooks   # once per clone: run `make check` before every push
make check   # gofmt, go vet, go mod tidy -diff, staticcheck, go test -race, govulncheck, no long dashes
make fmt     # format the code
make deps    # newer versions of direct dependencies, and known vulnerabilities
```

GitHub Actions runs only for pull requests, release tags and by hand. A pushed `vX.Y.Z` tag runs the
checks and creates a GitHub Release with the `CHANGELOG.md` section of that version.

## Security

Report a vulnerability privately, not in a public issue: [SECURITY.md](SECURITY.md).

## License

MIT. See [LICENSE.md](LICENSE.md).
