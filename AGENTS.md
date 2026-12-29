# Laravel Go package

This repository is a reusable Go module for Laravel Go (`go.laravel.com v0.7.0`), not an application.
The public API stays at the module root (package `cloudflarecache`); the test fake is in
`cloudflarecachetest`. It ports `mgknetcom/laravel-cloudflare-cache`: the PHP behaviour, settings and
names are the contract, and every difference is listed in the README.

- Implement `Register(*laravel.Registrar) error`, keep it repeatable, read `CLOUDFLARE_CACHE_*` from
  `app.Env()` and apply the `New` callbacks after it. Use native registrar methods, no facades.
- `context.Context` first for I/O, explicit errors that work with `errors.Is` and `errors.As`.
- The API token never goes into errors, logs, queued jobs, command output or `fmt` output.
- Tests live beside the code in `_test` packages, use `laraveltest.New`, and fake HTTP with `httpclienttest`.
- Run `make check` (Docker, no local Go needed) before pushing; `git config core.hooksPath .githooks`
  makes the pre-push hook run it. GitHub Actions only runs on pull requests, tags and by hand.
- Never write the long dash character (U+2014) anywhere; use a hyphen, a colon or commas.
- Every change that users notice goes into `CHANGELOG.md` (Keep a Changelog) and both READMEs.
