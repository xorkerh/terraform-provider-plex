# Contributing

Thanks for helping. Bug reports, fixes and new features are all welcome.
Before starting on a feature, check the README's
[Not planned, and why](README.md#not-planned-and-why) and open an issue
first, so we can agree on the shape before you write the code.

## What you need

- Go (the version in `go.mod`) and Terraform 1.13 or newer.
- For most changes, nothing else. `go test ./...` runs against a small
  in-memory fake Plex.
- For acceptance tests, a Plex Media Server **you don't care about**. A
  fresh one in a container or VM is ideal. The tests create, change and
  delete real libraries, collections, playlists and settings.

## Build and try it

```sh
go install .   # builds into $(go env GOPATH)/bin
```

To use your build from Terraform, add this to `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "registry.terraform.io/xorkerh/plex" = "/home/you/go/bin"
  }
  direct {}
}
```

## Tests

| Command | Needs | What it covers |
|---|---|---|
| `go test ./...` | nothing | unit tests, plus the fake-Plex tests in `internal/fakeplex` |
| `make testacc` | `PLEX_URL`, `PLEX_TOKEN` for a throwaway server | everything that talks to a real server |

Some acceptance tests touch the **plex.tv account** rather than the server,
so they're off unless you turn them on:

| Variable | Turns on | Use |
|---|---|---|
| `PLEX_HOME_TEST=1`, `PLEX_HOME_TOKEN`, `PLEX_HOME_URL` | managed users, Home sharing, managed users' playlists, Online Media Sources | a **throwaway plex.tv account** and a server it owns. These turn on Plex Home for that account. |
| `PLEX_WEBHOOK_TEST=1` | webhooks | edits the account's webhooks (uses `example.invalid` URLs) |
| `PLEX_TV_TEST=1` | data sources that read plex.tv | read-only |
| `PLEX_TEST_SECTION` | | library id holding at least two items (default `1`) |

Run one test with `-run`, e.g.
`TF_ACC=1 go test ./internal/provider -run TestAccCollectionResource -v`.

**About CI:** pull requests get build, lint, docs and unit tests on GitHub's
machines. The acceptance tests run only on the maintainer's test server,
after a change is pushed to this repository. So please run the acceptance
tests for what you changed against your own throwaway server, and say in
the PR which ones you ran.

## Before you open a PR

```sh
gofmt -s -w .
golangci-lint run           # CI runs this too
make generate                 # regenerates docs/ from the schema and examples/
```

- Commit the regenerated `docs/`. CI fails if they're out of date.
- Add a line to `CHANGELOG.md` under the unreleased version.
- New resource or data source: add an example under `examples/`, a row to
  the README's status table, and an acceptance test. If your test leaves
  something behind, it's a bug: `CheckDestroy` should prove it's gone.

## Plex's API

It's mostly undocumented. Everything we've learned (endpoints, quirks, and
calls that look right but silently do nothing) is in
[contributing/plex-api.md](contributing/plex-api.md). If you discover
something new, add it there in the same PR. The next person will thank you.

Some habits that have saved us:

- **Read back after every write.** Plex often answers `200` to a request
  it ignored. The provider checks what actually changed.
- **Validate at plan time.** Plex accepts nonsense values without
  complaint, so the provider checks them before anything is sent.
- **Never put real names, tokens or server addresses** in examples, tests
  or issues. Use made-up ones.

## Security

Found a way to leak a token or reach something you shouldn't? Please don't
open a public issue. See [SECURITY.md](SECURITY.md).
