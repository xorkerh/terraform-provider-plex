# terraform-provider-plex

A Terraform and OpenTofu provider for [Plex Media Server](https://www.plex.tv/).
Published as `xorkerh/plex` on HashiCorp's
[Terraform Registry](https://registry.terraform.io/providers/xorkerh/plex/latest)
and the [OpenTofu Registry](https://search.opentofu.org/provider/xorkerh/plex/latest),
so `terraform init` and `tofu init` install it like any other provider.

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

## What it manages

| Area | Resources | Data sources |
|---|---|---|
| Server | `plex_server_settings` | `plex_server`, `plex_server_settings` |
| Libraries | `plex_library` (with its settings), `plex_library_hubs` (Recommended and Home screen rows) | `plex_libraries`, `plex_library_settings`, `plex_library_hubs`, `plex_library_items` |
| Sharing | `plex_shared_user` (libraries for a friend or managed user, with rating/label restrictions), `plex_managed_user` (Plex Home) | `plex_shared_users`, `plex_home_users` |
| Collections and playlists | `plex_collection` (regular, ordered, smart; mode, sort, poster), `plex_playlist` (regular, ordered, smart; yours or a managed user's) | `plex_collection`, `plex_playlist` |
| Items | `plex_item_metadata` (title, summary, dates...), `plex_item_tags` (genres, moods, directors... as exact lists), `plex_item_labels`, `plex_item_art` (poster, background, theme), `plex_item_settings` (episode ordering, languages...) | `plex_item` |
| Account | `plex_online_media_sources`, `plex_webhook` (Plex Pass) | `plex_webhooks` |

Every change is acceptance-tested in CI against a real Plex Media Server
(currently 1.43.6) with Terraform 1.13 and 1.14.

## Not planned, and why

Terraform describes how things should *be*, and puts them back when they
drift. Some parts of Plex don't fit that model, so this provider leaves
them alone on purpose.

- **Collections from lists, and poster overlays.** Building a collection
  from an IMDb or Trakt list, or stamping "4K" and ratings onto posters,
  means re-checking outside sources and redrawing images on a schedule.
  That's a job runner, not a description of state.
  [Kometa](https://kometa.wiki/) does it well. Point it at the
  collections and items Terraform doesn't manage, and the two work side
  by side.
- **Match, refresh, analyze and scan.** These are actions, not settings.
  A resource that "refreshes" either does it on every apply or never
  again after the first. Fix a wrong match once in the web app.
  `plex_item_metadata` then locks the fields you care about, so a later
  refresh can't undo them.
- **Intro and credit markers.** Plex finds these itself by analyzing each
  file, and finds them again when a file is replaced or re-analyzed.
  Declared markers would fight Plex's own detection.
- **Watched state, ratings and play progress.** They change every time
  someone presses play, and they belong to each viewer. Managing them
  would mean every plan shows drift, or an apply quietly undoes what
  people actually watched.
- **Each app's layout.** Which libraries an app pins to its sidebar, and
  in what order, is chosen per person in each Plex app. The server-side
  part, which rows a library shows and which reach the Home screen, is
  `plex_library_hubs`.

Something else missing? Open an issue. Requests that fit the model above
are welcome.

## Quick start

Works with Terraform 1.5+ and OpenTofu 1.6+. Five minutes, and nothing on your
server changes.

**1. Point it at your server.** Put this in an empty folder as `main.tf`:

```hcl
terraform {
  required_providers {
    plex = { source = "xorkerh/plex", version = "~> 1.4" }
  }
}

provider "plex" {
  url = "http://192.168.1.10:32400" # your server, as your browser reaches it on your network
}

# Data sources only read. This one lists your libraries.
data "plex_libraries" "all" {}

output "libraries" {
  value = { for l in data.plex_libraries.all.libraries : l.id => l.title }
}
```

**2. Give it a token.** Use the **server owner's** token (Plex's guide:
[Finding an authentication token](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/)).
Keep it in the environment, never in a `.tf` file:

```sh
export PLEX_TOKEN=...   # treat it like your Plex password
terraform init          # or: tofu init
terraform apply         # or: tofu apply
```

**3. Look.** The output lists your libraries by id:

```
libraries = {
  "1" = "Movies"
  "2" = "TV Shows"
}
```

**Next:** adopt what you already have (libraries, shares, collections)
without recreating anything. The
[getting-started guide](docs/guides/getting-started.md) walks through it:
import, let Terraform write the config, protect your libraries, then manage
them as code. Every resource has examples in [docs/resources](docs/resources/).

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for the full guide: tests, the
opt-in plex.tv tests, and what a PR needs. In short, it requires Go and Terraform.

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
