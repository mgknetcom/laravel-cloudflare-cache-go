# Contributing

Issues and pull requests are welcome. Keep changes small, with a test that shows the behaviour.

1. `git config core.hooksPath .githooks` once, so `make check` runs before every push.
2. `make fmt` to format, `make check` for every check (Docker only, Go does not need to be installed).
3. Add the change to `CHANGELOG.md` under `Unreleased`, and to `README.md` and `README.bg.md` when users see it.

Report security problems privately, see [SECURITY.md](SECURITY.md).
