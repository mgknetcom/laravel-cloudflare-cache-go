---
title: Installation and setup
weight: 2
---

Requires Go 1.27 or newer and Laravel Go `go.laravel.com v0.7.0` or newer.

```sh
go get github.com/mgknetcom/laravel-cloudflare-cache-go
```

Add `cloudflarecache.New()` to `Packages: []laravel.Package{...}` in `bootstrap/app.go`. Installing the
Go module alone does not activate the package. Set `CLOUDFLARE_CACHE_ZONE_ID` and
`CLOUDFLARE_CACHE_API_TOKEN`; every setting is listed in the
[README](https://github.com/mgknetcom/laravel-cloudflare-cache-go#configuration). Callbacks passed to
`New` run after the environment is read.
