# Every check runs locally in Docker, so Go does not need to be installed and GitHub Actions
# minutes are kept for pull requests and releases. Run `make check` before pushing; the
# pre-push hook in .githooks does it for you (git config core.hooksPath .githooks).

GO_IMAGE    ?= golang:1.27.5
STATICCHECK ?= honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK ?= golang.org/x/vuln/cmd/govulncheck@v1.11.0

DOCKER = docker run --rm -v "$(CURDIR)":/src -w /src \
	-v laravel-cloudflare-cache-go-mod:/go/pkg/mod \
	-v laravel-cloudflare-cache-go-build:/root/.cache/go-build \
	$(GO_IMAGE)

.PHONY: check fmt vet tidy lint test vuln dashes deps

## check: every CI check (format, vet, go.mod, staticcheck, race tests, vulnerabilities, long dashes)
check: dashes
	$(DOCKER) sh -c 'set -e; \
		echo "== gofmt"; test -z "$$(gofmt -l .)" || { gofmt -l .; echo "run make fmt"; exit 1; }; \
		echo "== go vet"; go vet ./...; \
		echo "== go mod tidy -diff"; go mod tidy -diff; \
		echo "== go mod verify"; go mod verify; \
		echo "== staticcheck"; go run $(STATICCHECK) ./...; \
		echo "== go test -race"; go test -race -count=1 ./...; \
		echo "== govulncheck"; go run $(GOVULNCHECK) ./...'

fmt:
	$(DOCKER) gofmt -w .

vet:
	$(DOCKER) go vet ./...

tidy:
	$(DOCKER) go mod tidy

lint:
	$(DOCKER) go run $(STATICCHECK) ./...

test:
	$(DOCKER) go test -race -count=1 ./...

vuln:
	$(DOCKER) go run $(GOVULNCHECK) ./...

## dashes: the long dash (U+2014) is not used anywhere in the repository
dashes:
	@if git grep -n -I -F "$$(printf '\342\200\224')" -- . ; then echo "Replace the long dashes above with a hyphen, a colon or commas."; exit 1; fi

## deps: direct dependencies with newer versions, plus known vulnerabilities (no Dependabot)
deps:
	$(DOCKER) sh -c 'go list -m -u -f "{{if and (not .Indirect) .Update}}{{.Path}} {{.Version}} -> {{.Update.Version}}{{end}}" all; go run $(GOVULNCHECK) ./...'
