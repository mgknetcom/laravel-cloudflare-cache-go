# Changelog

All notable changes to this package are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-29

### Added

- First release: the Laravel Go port of `mgknetcom/laravel-cloudflare-cache` 0.1.1.
- `cloudflarecache.New()` package for `bootstrap/app.go`, settings from `CLOUDFLARE_CACHE_*`
  environment variables and configuration callbacks, checked at startup.
- `cloudflarecache.From(ctx)` service: `PurgeEverything`, `PurgeURLs`, `PurgeTags`, `PurgeHosts` and
  `PurgePrefixes` through `POST /zones/{zone}/purge_cache` with a bearer token, sent with the Laravel Go
  HTTP client. Input is trimmed, checked and de-duplicated, URLs are put in the form the cache sees
  (lower case scheme and host, punycode, percent encoded non ASCII path and query, no fragment or user
  info), and lists are split into requests of `BatchSize` (30).
- `Result` with `OK`, `Skipped`, `IDs`, `Messages`, `Requests` and the normalised items, also for a purge
  that failed in a later batch.
- Errors for `errors.Is` and `errors.As`: `*InvalidTargetError`, `*APIError` (codes and messages),
  `*UnreachableError` and `ErrNotConfigured`. The API token never appears in errors, logs or `fmt` output.
- Retries on connection errors, 429 and 5xx answers.
- Queued purges with `PurgeJob`: list purges are unique jobs, "purge everything" is a debounced job,
  retried with backoff, final failure logged without the token.
- Commands `cloudflare-cache:purge` and `cloudflare-cache:verify`.
- `cloudflarecache.Tag()` and the `AddCacheTags` middleware for the `Cache-Tag` header.
- `cloudflarecachetest` fake with `AssertPurgedEverything`, `AssertPurgedURLs`, `AssertPurgedTags`,
  `AssertPurgedHosts`, `AssertPurgedPrefixes` and `AssertNothingPurged`.
- `make check` (every check, in Docker) and a pre-push hook in `.githooks`. GitHub Actions runs only on
  pull requests, release tags and by hand; a `vX.Y.Z` tag becomes a GitHub Release with its changelog notes.

[Unreleased]: https://github.com/mgknetcom/laravel-cloudflare-cache-go/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/mgknetcom/laravel-cloudflare-cache-go/releases/tag/v0.1.0
