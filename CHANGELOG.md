# Changelog

## v1.4.1 (2026-12-11)

- CONTRIBUTING.md, SECURITY.md, issue forms (bug, feature) and a
  plain-English PR template, replacing the scaffold's.
- Built with Go 1.27.5 (was 1.25, which no longer gets security fixes), and
  golang.org/x/net, x/text and google.golang.org/grpc (1.83.2) bumped: govulncheck
  found 15 reachable vulnerabilities, all fixed by these.
- CI: `govulncheck` in the Build job, and a weekly scheduled run so a new
  vulnerability or a rotted dependency shows up even without a push.

## v1.4.0 (2026-12-10)

- README: a "Not planned, and why" section. It covers list-based
  collections and overlays (use Kometa), match/refresh/scan, intro and
  credit markers, watched state, and each app's layout.
- New `plex_online_media_sources` resource: the account's Settings →
  Online Media Sources page. Turn Plex's own Movies & Shows and Live TV
  on, off or off for managed users only, and the Discover extras
  (activity views, "More Ways To Watch", other services' availability,
  friends' activity). Each row offers the same choices as the web app,
  checked at plan time. Removing a row puts back what it was before.
- New `plex_collection` and `plex_playlist` data sources: find an
  existing collection or playlist by title (case doesn't matter) without
  managing it, with its id, kind, summary and current items. The playlist
  one can look among a managed user's playlists too.
- `plex_server_settings` now has an acceptance test (create, drift,
  import, releasing a setting, bad values and names).
- Every resource's import now has a test that a made-up id is refused
  ("Cannot import non-existent remote object"). Importing
  `plex_item_settings` for an item that doesn't exist now says so plainly
  instead of showing the raw API error.
- Notes on Plex's API: online media sources (`opt_outs`), their defaults,
  and that plex.tv takes any key.

## v1.3.0 (2026-12-10)

- New `plex_item_art` resource: a custom poster, background or theme
  music for a movie, show, season, episode, artist, album or track,
  uploaded from a file. A changed file, or someone picking another image
  in Plex, shows in the plan. Each one is locked against refreshes.
  Removing one puts back what the item had before.
- New `plex_item_settings` resource: an item's own settings from Edit →
  Advanced, most usefully a show's episode ordering (`showOrdering`), plus
  episode sort, hiding seasons, preferred languages and auto-delete. Names
  and values are checked at plan time against the item's own list.
  Removing a setting puts back what it was before.
- New `plex_item_tags` resource: set an item's genres, moods, styles,
  countries, directors, writers, producers or similar artists to an exact
  list, replacing the agent's, and lock them. Which kinds an item can have
  is checked at plan time. Removing a kind puts back the list it had
  before; after an import it unlocks the kind and refreshes the item.
- `plex_playlist` can make a playlist for a managed user of your Plex
  Home with `managed_user_id`: it shows in their Plex, not yours. The
  provider switches to the user (no PIN needed) and works with their
  token, which only reaches the server once something is shared with
  them. Import with `<managed user id>:<playlist id>`.
- Notes on Plex's API: backgrounds and theme music, the `upload://art/`
  id, and how to undo an upload; item settings and the `showOrdering` 500;
  genres, moods and the other tag kinds; acting as a managed user, and why
  the owner's token can't delete their playlists.

## v1.2.0 (2026-12-10)

- New `plex_item_metadata` resource: set and lock an item's title, sort
  title, original title, summary, tagline, studio, content rating, release
  date, year and edition. Only the fields listed are managed. Unlocking a
  field in Plex shows up as a change to lock it again. Taking a field out
  of the config, or removing the resource, unlocks it and refreshes the
  item so Plex's own value comes back. Import by rating key adopts every
  locked field.
- Notes on Plex's API: item metadata, locks, and the empty-year 500.

## v1.1.0 (2026-12-09)

- `plex_shared_user`: new `managed_user_id`, to share with a managed user
  of your Plex Home (e.g. `plex_managed_user.kid.id`) instead of inviting
  someone by `username`. Set one of the two. The share is accepted at
  once. plex.tv can't change a managed user's filters on an existing
  share, so a filter change replaces it. Importing a managed user's share
  fills in `managed_user_id`.
- `plex_shared_users`: new `managed_user_id` on each share (null except
  for managed users), to find the share id to import.
- README: a Documentation section pointing at the guide, the per-resource
  docs, and the notes on Plex's undocumented API (now including how
  sharing with managed users behaves).

## v1.0.0 (2026-12-09)

The first stable release: from here on, breaking changes wait for 2.0.

- Getting-started guide: a recipe for putting a collection on your own Home
  screen without changing what friends see, and a `~> 1.0` version pin in
  the install snippet.
- **Breaking (1.0 schema review):**
  - `plex_library_settings` and `plex_server_settings`: `choices` is now a
    map from each allowed value to its label (`{ "0" = "Never", ... }`)
    instead of a `"0:Never|1:..."` string. Empty map for other settings.
  - `plex_shared_users` `library_ids` and `plex_libraries` `locations` are
    sets, like the matching resource attributes, so they can't show
    order-only differences. Index them with `tolist()` if needed.
  - `plex_library_items` and `plex_item`: `year` is null, not `0`, when
    Plex doesn't know it.
- New resource `plex_library_hubs`: a library's rows (Plex's "Manage
  Recommendations" screen) — which show in the Recommended tab, on your Home
  screen and on your friends' Home screens, in what order, including
  collections as rows. Rows not listed are hidden. Destroying it puts the
  library back to Plex's defaults.
- New data source `plex_library_hubs`: all of a library's rows, to find
  their ids.
- New guide: *Getting started*, including adopting an existing server with
  `import` blocks and `terraform plan -generate-config-out`.
- Importing a custom-sorted collection gives `ordered_items`, so the order
  survives adoption.
- A smart collection may say `sort = "release"` (what Plex reports for every
  smart collection, and what generated config contains).
- List data sources (`plex_shared_users`, `plex_webhooks`, `plex_libraries`,
  `plex_library_items`, `plex_home_users` and the settings ones) return an
  empty list instead of null when there's nothing, so `length()` works.

## v0.11.0 (2026-12-09)

- `plex_collection` takes `ordered_items`: a list instead of the `items` set,
  kept in that order (sort `custom`), for series that should play in story
  order rather than release order. A reorder in Plex shows up as drift.
  Moving between `items` and `ordered_items` changes the collection in place.

## v0.10.0 (2026-12-09)

- New data source `plex_item`: find one movie, show or artist by its exact
  title (and year, for remakes), so configs can use
  `data.plex_item.casino.id` instead of a bare rating key.
- New resource `plex_item_labels`: labels on an item, the ones
  `plex_shared_user` restrictions (`excluded_labels`) and smart collections
  filter on. It manages only the labels it lists; hand-added labels stay.

## v0.9.0 (2026-12-09)

- **Renamed, for consistent names before 1.0** (existing state upgrades
  itself; only your `.tf` files need the new names):
  - `plex_library`: `name` is now `title`, like collections and playlists.
  - `plex_shared_user`: `library_keys` is now `library_ids`, like `library_id`
    everywhere else. Same in the `plex_shared_users` data source.
  - `plex_libraries` data source: each library's `key` is now `id`.
- Smart collections and playlists: a misspelled filter field now fails the
  apply, listing the library's real fields. Plex itself ignores unknown
  fields, so `unwatchd=1` used to match the whole library.

## v0.8.0 (2026-12-09)

- New resource `plex_managed_user` and data source `plex_home_users`: Plex
  Home managed users (profiles with no login of their own, e.g. a child's),
  with a name, an age preset (`restriction_profile`) and an optional PIN.
  Note the first managed user turns on Plex Home for the account.

## v0.7.0 (2026-12-09)

- Requests to Plex and plex.tv are retried (up to 3 tries, honouring
  `Retry-After`) when the server is briefly unavailable: 429, 502, 503, 504
  or a dropped connection. Requests that create something are only retried
  when the server clearly refused them, so nothing is made twice.
- Tests: `go test ./...` now runs against a fake in-memory Plex, so
  contributors can test without a Plex server. CI runs these on every pull
  request.

## v0.6.0 (2026-12-09)

- New resource `plex_webhook` and data source `plex_webhooks`: webhook URLs
  on the plex.tv account (Plex Pass). Each resource manages one URL and
  leaves the account's other webhooks alone.
- New resource `plex_playlist`: regular playlists (an ordered list of
  items; reordering in Plex shows in the plan and apply puts the order
  back) and smart ones (a library filter, changed in place). Playlists
  belong to the account whose token the provider uses.
- `plex_collection` gains `mode` (library default, hide, hide items, show
  both), `sort` (release date, alphabetical, custom; regular collections
  only) and `poster` (a local image file). `poster_sha1` tracks the
  uploaded image, so a changed file, or someone picking another poster in
  Plex, shows in the plan. Removing `poster` leaves the current one.

## v0.5.0 (2026-12-09)

- `plex_library` has a new optional `settings` map for the library's
  advanced settings (`hidden`, `collectionMode`,
  `enableCreditsMarkerGeneration`...). Only listed settings are managed;
  changes made in the Plex web app show up in the plan, and values are
  checked at plan time. Removing a setting leaves its value alone.
- New data source `plex_library_settings`: one library's settings with
  current values, defaults and allowed choices.
- `plex_shared_user` can now restrict what a person sees: `movie_filter`,
  `television_filter` and `music_filter` (allow or exclude by content
  rating or label), plus `allow_sync` and `allow_camera_upload`. Leave
  one out to keep what's set now; `{}` lifts a filter. plex.tv keeps one
  set of restrictions per person, so they also apply to that person's
  shares of your other servers; the plan warns when that's the case.

## v0.4.0 (2026-12-09)

- New resource `plex_collection`: regular collections (`items`, a set of item
  ids) or smart ones (`filter`, copied from the Plex web app's address bar).
  Title and summary are locked so Plex's agents don't overwrite them.
  Switching between regular and smart makes a new collection; destroying one
  never touches the media in it.
- New data source `plex_library_items`: everything in a library with its id,
  title and year, so collections can pick items by title.

## v0.3.0 (2026-12-09)

- New resource `plex_server_settings`: manage chosen server settings as a map.
  Only listed settings are touched; changes made in the Plex web app show up
  in the plan. Values are checked at plan time (Plex itself accepts nonsense
  like a maintenance hour of 99). Removing a setting or the resource leaves
  its value on the server.
- New data source `plex_server_settings`: every setting with its current
  value, default, type and allowed values.

## v0.2.0 (2026-12-09)

- New resource `plex_shared_user`: share the server with a Plex user, either
  every library (`all_libraries`) or chosen ones (`library_keys`). Tracks
  whether the invite was accepted; removing it unshares this server only.
- New data source `plex_shared_users`: everyone the server is shared with,
  including pending invites, with the share ids that importing needs.

## v0.1.0 (2026-12-08)

- New resource `plex_library`: create, update, delete and import Plex libraries.
- New data sources `plex_server` and `plex_libraries`.
