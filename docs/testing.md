---
title: Testing
weight: 90
---

In an application, `cloudflarecachetest.New(t, client)` records purges instead of sending them. To
check the package itself, run `make check`, which runs gofmt, go vet, `go mod tidy -diff`,
staticcheck, `go test -race` and govulncheck in Docker.
