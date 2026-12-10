# terraform-provider-plex

A Terraform provider for [Plex Media Server](https://www.plex.tv/).

Manage the server as code: libraries, who it's shared with and what they can
see, server settings, collections, playlists, labels and webhooks, all
reviewed in `terraform plan` before anything changes. Already have a server?
The [getting-started guide](docs/guides/getting-started.md) shows how to
adopt it without recreating anything.

For automatic collections from lists, and poster overlays, use
[Kometa](https://kometa.wiki/); the two work side by side.

## Documentation

- **[Getting started](docs/guides/getting-started.md)**: install, adopt an
  existing server, and worked recipes.
- **[Resources](docs/resources/) and [data sources](docs/data-sources/)**:
  every attribute, with examples. Plex's own quirks that change how a
  resource behaves are called out there, e.g. why a managed user's filter
  change replaces the share.
- **[Notes on Plex's API](contributing/plex-api.md)**: Plex's API is mostly
  undocumented. This is everything we've learned by probing it: endpoints,
  quirks, and the calls that look right but don't work. Useful even if you
  never touch Terraform.

## Status

| Piece | Status |
|---|---|
| `data "plex_server"` | works |
| `data "plex_libraries"` | works |
| `plex_library` resource | works |
| `plex_shared_user` resource (share libraries with a user or a managed user, with rating/label restrictions) | works |
| `data "plex_shared_users"` | works |
| `plex_server_settings` resource | works |
| `data "plex_server_settings"` | works |
| `plex_collection` resource (regular, in a set order, and smart, with mode, sort and poster) | works |
| `data "plex_collection"` (find an existing one by title) | works |
| `plex_playlist` resource (regular, in order, and smart; yours or a managed user's) | works |
| `data "plex_playlist"` (find an existing one by title; yours or a managed user's) | works |
| `plex_webhook` resource and `plex_webhooks` data source (Plex Pass) | works |
| `plex_library_hubs` resource and data source (Recommended and Home screen rows) | works |
| `plex_managed_user` resource and `plex_home_users` data source (Plex Home) | works |
| `plex_online_media_sources` resource (the account's Online Media Sources page) | works |
| `data "plex_library_items"` | works |
| `data "plex_library_settings"` (and `plex_library.settings`) | works |
| `data "plex_item"` and `plex_item_labels` resource | works |
| `plex_item_metadata` resource (title, sort title, summary, dates...) | works |
| `plex_item_art` resource (poster, background and theme music from files) | works |
| `plex_item_tags` resource (genres, moods, styles, directors... as exact lists) | works |
| `plex_item_settings` resource (a show's episode ordering, sorting, languages...) | works |

## Usage

```hcl
terraform {
  required_providers {
    plex = { source = "xorkerh/plex" }
  }
}

provider "plex" {
  url = "http://192.168.1.10:32400"
  # token: export PLEX_TOKEN=... rather than writing it here
}

data "plex_server" "this" {}
```

## Development

Requires Go and Terraform.

```sh
go install .          # builds into $GOPATH/bin
go test ./...         # unit tests and fake-Plex tests: no Plex server needed
make testacc          # acceptance tests: needs PLEX_URL + PLEX_TOKEN for a THROWAWAY server
```

`go test ./...` runs against a small in-memory fake Plex (`internal/fakeplex`)
that covers the server, libraries and library settings, so you can check most
changes without a Plex server. If you add an API call, teaching the fake about
it lets your tests run there too.

Point `~/.terraformrc` `dev_overrides` at `$GOPATH/bin` to use the local build.

Acceptance tests create and delete real objects. Never run them against a server you care about.

Managed-user tests also need `PLEX_HOME_TEST=1` and `PLEX_HOME_TOKEN` set to a
**throwaway plex.tv account's** token: they turn on Plex Home for that account.

Plex's API is mostly undocumented. What we've learned about it (endpoints,
quirks, and the calls that look right but don't work) is in
[contributing/plex-api.md](contributing/plex-api.md).

## License

MPL-2.0
