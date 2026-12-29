# Security policy

## Supported versions

Only the latest release gets security fixes. While the package is below 1.0, that is the latest
`0.x` release.

## Reporting a vulnerability

Please do not open a public issue. Report it privately on GitHub:
[Security > Report a vulnerability](https://github.com/mgknetcom/laravel-cloudflare-cache-go/security/advisories/new).

Include the version, what an attacker can do, and the steps or a short test that shows it. We answer
within 7 days, agree on a fix and a release date with you, and credit you in the advisory unless you
prefer not to be named.

## What counts

The package holds a Cloudflare API token that can purge the cache of a zone. Anything that can leak
the token (logs, errors, queued jobs, command output) or let someone trigger purges they should
not is in scope. A purge that does not match a cached page is a bug, not a vulnerability.
