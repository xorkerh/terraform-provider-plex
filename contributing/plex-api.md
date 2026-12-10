# Notes on Plex's undocumented API

Plex publishes very little about its HTTP API. Everything below was found
by probing a real Plex Media Server and plex.tv while building this
provider, and each point is something the provider's code relies on. It
should be useful to anyone automating Plex, with or without Terraform.

Plex can change any of this without notice. If something here stops being
true, please open an issue.

Placeholders: `{server}` is your server's URL (`http://host:32400`),
`{machineId}` its machine identifier (from `GET /identity`), `{key}` a
library section key or an item's rating key.

## Basics

- Send `X-Plex-Token` on every call. Send `Accept: application/json` and
  the server answers JSON; without it you get XML.
- Some plex.tv endpoints only answer XML, whatever you ask for (noted
  below). A client needs to handle both.
- Send `X-Plex-Client-Identifier` and `X-Plex-Product` too. They name
  your app to Plex and plex.tv; this provider always sends them.
- Many write calls take their values as **query parameters**, even on
  `PUT` and `POST`, not as a body.
- A server can be set to trust its own network without a token
  (Settings > Network > "List of IP addresses and networks that are
  allowed without auth"). This provider's CI relies on that, so no real
  token is stored on GitHub.

## Libraries

| What | Call |
|---|---|
| List | `GET /library/sections` |
| Create | `POST /library/sections?name=&type=&agent=&scanner=&language=&location=` |
| Change | `PUT /library/sections/{key}?agent=&name=&language=&location=` |
| Delete | `DELETE /library/sections/{key}` |

- **There is no "get one library" call.** List them all and pick yours.
- **Create needs `language`**, even though the web app never asks for one.
- **Every update must include `agent`**, even if it isn't changing.
  Without it Plex answers `400`.
- **Several folders:** repeat the parameter, `location=/a&location=/b`.
- A library deleted outside your tool gives `404` on delete. Treat that as
  success.

## Settings (server, library and item)

| What | Call |
|---|---|
| Server settings | `GET /:/prefs`, `PUT /:/prefs?Name=value&Other=value` |
| One library's settings | `GET /library/sections/{key}/prefs`, `PUT` the same way |
| One item's settings | `GET /library/metadata/{key}?includePreferences=1` (they're under `Preferences.Setting`), `PUT /library/metadata/{key}/prefs?Name=value` |

- Each setting comes with its type, current value, default, and for
  pick-one settings an `enumValues` list (`value:label|value:label`).
- **Plex does not check values.** It happily stores `ButlerStartHour=99`,
  or a choice that isn't in `enumValues`. Validate before you send.
- **One unknown setting name fails the whole request** (`400`), so a
  multi-setting `PUT` is all or nothing. That's useful: nothing is ever
  half applied.
- Which library settings exist depends on the library's type and agent.
- **Item settings** (Edit → Advanced in the web app): a show has
  `showOrdering`, `episodeSort`, `flattenSeasons`, the two auto-delete
  ones, `languageOverride`, `useOriginalTitle`,
  `enableCreditsMarkerGeneration` and the audio/subtitle language ones; a
  season has only the language ones; an episode, or a movie in an
  agent-less library, has none. `GET /library/metadata/{key}/prefs` is a
  `404`: read them with `includePreferences=1`.
- `showOrdering`'s choices (`tmdbAiring`, `tvdbAiring`, `tvdbAbsolute`;
  `""` = library default) are only listed for a show matched to an agent.
  On an unmatched show `enumValues` is empty and **every `PUT` that
  includes `showOrdering` answers `500` even though the value is stored**.
  Read back rather than trusting the status.

## Collections

| What | Call |
|---|---|
| Create | `POST /library/collections?type=&title=&sectionId=&smart=0\|1&uri=` |
| Read | `GET /library/collections/{key}`, items: `.../children` |
| Add items | `PUT /library/collections/{key}/items?uri=` |
| Remove one item | `DELETE /library/collections/{key}/items/{itemKey}` |
| Title, summary | `PUT /library/sections/{section}/all?type=18&id={key}&title.value=&title.locked=1&summary.value=&summary.locked=1` |
| Mode, sort | `PUT /library/metadata/{key}/prefs?collectionMode=&collectionSort=` |
| Delete | `DELETE /library/collections/{key}` |

- `type` is what the library holds: `1` movies, `2` shows, `8` music
  (artists), `13` photos. `type=18` in the title edit means "a collection".
- **Items are named by URI:**
  `server://{machineId}/com.plexapp.plugins.library/library/metadata/1,2,3`.
- **A smart collection's `uri` is a library filter:**
  `server://{machineId}/com.plexapp.plugins.library/library/sections/{section}/all?type=1&year>>=2000`.
  Read it back from the collection's `content` field. `>>=` means at
  least, `<<=` at most.
- **Lock what you set** (`title.locked=1`), or Plex's metadata agents may
  overwrite it later.
- **A deleted collection's title stays reserved.** Renaming another
  collection to it gives `409` until Settings > Troubleshooting >
  Optimize Database. The provider renames a collection to something
  unique just before deleting it, to avoid this.
- **Mode:** `-1` library default, `0` hide the collection, `1` hide its
  items (show the collection instead), `2` show both.
- **Sort:** `0` release date, `1` alphabetical, `2` custom.
- **Mode and sort are left out of the collection's JSON until they've been
  set.** Missing means `-1` and `0`.
- **Plex stores any number for mode and sort**, even `7`. Validate first.
- **Smart collections can't be sorted:** `collectionSort` on one gives
  `400`, because the filter decides the order. Mode works.
- Plex can't turn a regular collection into a smart one or back. It has
  to be recreated.

### Smart filters

- The field catalogue for a library is
  `GET /library/sections/<key>/all?type=<n>&includeMeta=1&X-Plex-Container-Size=0`:
  `MediaContainer.Meta.Type[].Field[].key`, plus `FieldType[].Operator` per
  field type (tag: `=` `!=`; integer: `=` `!=` `>>=` `<<=`; string adds `==`
  `!==` `<=` `>=` (begins/ends with); date: `>>=` `<<=`).
- Show and music libraries prefix fields with the item type (`show.genre`,
  `episode.unwatched`, `track.mood`); the bare name works for the type you
  filter on.
- **Unknown fields are silently ignored** (`bogusfield=1` → 200, matches
  everything). The provider checks names against the catalogue first.
- Change a smart collection's filter with
  `PUT /library/collections/<key>/items?uri=server://.../all?type=1&...`.
  Adding an item to a smart collection that way answers 400.
- Non-field keys: `sort=titleSort:desc`, `limit=`, and `push=1&...&or=1&...&pop=1`
  for "match any" groups (as the web app writes them).

## Playlists

| What | Call |
|---|---|
| List | `GET /playlists` |
| Create | `POST /playlists?type=video\|audio\|photo&title=&smart=0\|1&uri=` |
| Read | `GET /playlists/{key}`, items: `.../items` |
| Title, summary | `PUT /playlists/{key}?title=&summary=` |
| Add items | `PUT /playlists/{key}/items?uri=` |
| Remove one entry | `DELETE /playlists/{key}/items/{playlistItemID}` |
| Move an entry | `PUT /playlists/{key}/items/{playlistItemID}/move?after={playlistItemID}` |
| Delete | `DELETE /playlists/{key}` |

- Playlists belong to a **user**, not a library: the one whose token made
  them. A managed user's playlists need their token: see
  [Acting as a managed user](#acting-as-a-managed-user).
- **Entries have their own id.** Each item in `.../items` carries a
  `playlistItemID`; removing and moving use that, not the item's
  `ratingKey`.
- **Moving:** `after` names the entry to land behind. Leave it out to
  move an entry to the top.
- **An item can be in a playlist only once.** Adding one that's already
  there answers `200` and does nothing, and repeats within one `uri` are
  dropped.
- **A create that fails can still leave a playlist behind.** For example,
  a video item in a `type=audio` playlist answers `400`, but an empty
  playlist with that title now exists. Creating it empty first
  (`uri=server://{machineId}/com.plexapp.plugins.library/library/metadata/`)
  and then adding items avoids that, and empty playlists are allowed.
- **Smart playlists** take the same filter URI as smart collections, but
  the item type is what gets played: `1` movies, `4` episodes (not `2`,
  shows), `10` tracks (not `8`, artists), `13` photos.
- **A smart playlist's filter comes back differently** from a smart
  collection's: `content` is
  `library://x/directory/{the path, percent-escaped once}`. Unescape it to
  get `/library/sections/{section}/all?type=1&...` back.
- **A smart playlist's filter can be changed in place** with
  `PUT .../items?uri={new filter URI}`.

## Posters

| What | Call |
|---|---|
| Upload and select | `POST /library/metadata/{key}/posters` with the image bytes as the body |
| List (one is `selected`) | `GET /library/metadata/{key}/posters` |
| Select one | `PUT /library/metadata/{key}/poster?url={its id}` |
| Back to Plex's own (collections) | `PUT /library/metadata/{key}/poster?url=default://` |

Backgrounds and theme music work the same way, for collections and items:

| Kind | List and upload | Select | Upload id | Field it locks |
|---|---|---|---|---|
| Poster | `/posters` | `/poster` | `upload://posters/{sha1}` | `thumb` |
| Background | `/arts` | `/art` | `upload://art/{sha1}` (singular!) | `art` |
| Theme music | `/themes` | `/theme` | `upload://themes/{sha1}` | `theme` |

- **An uploaded poster's id is `upload://posters/{sha1}`, where `{sha1}`
  is the SHA-1 of the image file you sent.** So you can tell exactly
  which image is in use without downloading it. This provider uses that
  to spot a changed poster.
- Uploading an image that's already in the list just selects it again.
- A collection's default poster is a collage of its items, `default://`.
- **Uploading or selecting locks the field**, so a refresh won't change
  it. **Unlocking doesn't change the selection back**, and neither does a
  refresh afterwards (at least for an item with no agent): to undo an
  upload, select the old choice by id, then unlock.
- **No theme music** is `DELETE /library/metadata/{key}/theme`. (`PUT
  .../theme?url=` with nothing answers 400.)
- **Uploads can't be deleted.** `DELETE` on the list answers 404; they
  stay in the list of choices for good.

## Item metadata, labels and other tags

| What | Call |
|---|---|
| Read (fields, labels, locks) | `GET /library/metadata/{key}` |
| Edit a field | `PUT /library/sections/{section}/all?type={n}&id={key}&{field}.value=X&{field}.locked=1` |
| Add labels | same, with `label[0].tag.tag=X&label[1].tag.tag=Y&label.locked=1` |
| Remove labels | same, with `label[].tag.tag-={names, comma-separated}` |
| Refresh from the agent | `PUT /library/metadata/{key}/refresh?force=1` |

`{n}` is the item's type as a number (movie 1, show 2, season 3, episode
4, artist 8, album 9, track 10, photo 13). `PUT /library/metadata/{key}`
takes the same `{field}.value` parameters too.

- **Field names:** `title`, `titleSort`, `originalTitle`, `summary`,
  `tagline`, `studio`, `contentRating`, `originallyAvailableAt`
  (`YYYY-MM-DD`), `year`, `editionTitle` (movies). A summary can hold
  line breaks.
- **Locks:** the item's `Field` array lists locked fields as
  `{name, locked}`. Plex locks a field you edit in the web app. A locked
  field keeps its value through a refresh, even a forced one.
- **Unlocking** (`{field}.locked=0` with no value) keeps the value until
  the next refresh, which then puts the agent's value back. Refreshing
  runs in the background: the call returns before it's done.
- **An empty value clears a field**, except `year`: **an empty
  `year.value` answers 500 and fails the whole request**, every other
  field in it included. The only way to clear a year is to unlock it and
  refresh.
- Setting `originallyAvailableAt` doesn't change `year`.
- **Label names come back with a capital first letter** (`kids` reads as
  `Kids`), and Plex compares them ignoring case. Removing a label decodes
  each name once more after splitting on commas, so escape each name
  fully first (that's what lets a label with a comma be removed).
- **Other tags work exactly like labels**, with their own field names:
  `genre`, `mood`, `style`, `country`, `director`, `writer`, `producer`,
  `similar`, each with a `{field}.locked` of the same name. Adding,
  removing and (un)locking several kinds can all go in one request.
  Adding is additive, so setting an exact list means adding what's
  missing and removing the rest.
- **Plex stores kinds the web app doesn't offer**: a movie took `style`
  and `similar` (but not `mood`). The provider only allows what the web
  app shows: movie genre/country/director/writer/producer, show genre,
  episode director/writer, artist genre/mood/style/country/similar, album
  genre/mood/style, track genre/mood.
- Tags are shared across the library and matched ignoring case: adding
  `noir` when a `Noir` exists gives the item `Noir`.
- On a matched item, unlocking a kind and refreshing brings the agent's
  list back exactly. On an agent-less item a refresh fills in nothing, so
  to undo an edit, put the old list back yourself.

## Sharing (plex.tv)

Shares live on plex.tv, not on the server, and need the **server owner's**
token.

| What | Call |
|---|---|
| List accepted shares | `GET https://clients.plex.tv/api/v2/shared_servers/owned/accepted` |
| List pending invites | `GET https://clients.plex.tv/api/v2/shared_servers/owned/pending` |
| plex.tv's ids for your libraries | `GET https://plex.tv/api/servers/{machineId}` (XML only) |
| Invite | `POST https://plex.tv/api/servers/{machineId}/shared_servers` (JSON body) |
| Change libraries | `PUT https://plex.tv/api/servers/{machineId}/shared_servers/{shareId}` |
| Remove | `DELETE https://plex.tv/api/servers/{machineId}/shared_servers/{shareId}` |
| Change restrictions | `PUT https://plex.tv/api/friends/{invitedId}?filterMovies=...` |

- **The share lists include every server the account owns.** Filter by
  `machineIdentifier`.
- **plex.tv has its own library ids.** Share calls take those, not the
  server's section keys. Map them with `plex.tv/api/servers/{machineId}`:
  each `Section` there has both `key` (the server's) and `id` (plex.tv's).
- **Invite body:**
  ```json
  {
    "server_id": "{machineId}",
    "shared_server": {
      "library_section_ids": [123, 456],
      "invited_email": "username or email"
    },
    "sharing_settings": { "allowSync": "0", "filterMovies": "contentRating=G,PG" }
  }
  ```
  An empty `library_section_ids` means all libraries, including ones added
  later.
- **The invite reply is XML:** `<MediaContainer><SharedServer id="...">`,
  so the share id is one level deeper than you'd guess. The reply also
  holds an access token for the share, so don't log it.
- **Someone who already accepted a share of yours** gets new invites
  accepted automatically: the share appears under `accepted`, never
  `pending`.
- **Removing a share:** use the `shared_servers` `DELETE`. Plex's "remove
  friend" call cuts the person off **every** server you own.
- `GET https://plex.tv/api/v2/friends` answers `410 Gone`.

### Restrictions are per person, not per server

The restrictions on a share (`sharingSettings` in the share JSON) belong
to the **person**. Every server you share with them gets the same ones,
and they survive even deleting the share.

- **Fields:**
  - `filterMovies`, `filterTelevision` and `filterMusic` are the content
    filters;
  - `allowSync` allows downloads;
  - `allowCameraUpload`, `allowChannels`, `allowSubtitleAdmin` and
    `allowTuners` are the other switches.
- **Filter format:** `contentRating=G,PG|contentRating!=R|label=kids|label!=scary`.
  Parts are joined by `|`, values by `,`, so neither may appear inside a
  value. Empty (or `null`) means no restriction. Music filters by label
  only.
- **Set them with the invite** (`sharing_settings`), or later with
  `PUT https://plex.tv/api/friends/{invitedId}`, as query parameters.
  Only the parameters you send change.
- `invitedId` is the person's plex.tv user id, from the share JSON. An
  email invite to someone without a Plex account has none yet, so their
  restrictions can't be changed until they sign up.
- **These do NOT work** for changing restrictions:
  - `sharing_settings` on the `shared_servers` `PUT` is accepted and
    ignored;
  - the v2 `shared_servers/{id}` and `sharings` endpoints answer `404`.

## Online media sources (plex.tv)

Settings → Online Media Sources. Per **account**, not per server, so the
token has to be a plex.tv account token. Probed 2026-12-11 on the
throwaway account, with the rows and choices taken from Plex Web 4.163.

| What | Call |
|---|---|
| Account uuid | `GET https://plex.tv/api/v2/user` → `uuid` |
| Read | `GET https://plex.tv/api/v2/user/{uuid}/settings/opt_outs` |
| Set one | `POST .../opt_outs?key=&value=opt_in\|opt_out\|opt_out_managed` (201) |
| What sources exist | `GET https://plex.tv/media/providers?ignore_opt_outs=true` |

- **The list holds only what was ever changed**, as a JSON object of
  key → value. A fresh account answers `{}`. Rows that are missing are at
  the web app's default: `opt_in` for `tv.plex.provider.vod`,
  `includeAvailabilities` and `includeSocialProof`, and `opt_out_managed`
  for everything else.
- **Entries can't be removed** (DELETE is 405). Set the old value back.
- **plex.tv takes any key**, even a made-up one. Only the value is checked
  (`400`, code 1004). Check keys yourself.
- `opt_out_managed` means on for the account, off for its managed users.
- **The rows** are the content providers from `/media/providers`, without
  Discover and Metadata. Today that's `tv.plex.provider.vod` (Movies &
  Shows) and `tv.plex.provider.epg` (Live TV). Then come four Discover
  toggles: `includeDiscoverSource`, `includeMetadataInSearch` ("More Ways
  To Watch"), `includeAvailabilities` and `includeSocialProof` (friends'
  activity). The music provider (Tidal) is gone.
- **Not every row offers every value.** `includeSocialProof` (and music)
  has no `opt_out_managed`. `includeDiscoverSource` and
  `includeMetadataInSearch` offer only `opt_out_managed` and `opt_out`.
- `/media/providers` answers `[]` unless the request carries the web app's
  `X-Plex-Product`, `X-Plex-Features` and `X-Plex-Provider-Version`
  headers.
- An account can also have other keys there, e.g. `scrobbling`.

## Webhooks (plex.tv)

| What | Call |
|---|---|
| List | `GET https://plex.tv/api/v2/user/webhooks` gives `[{"url": ...}]` |
| Replace the list | `POST https://plex.tv/api/v2/user/webhooks` with `{"urls": [...]}` |

- They belong to the **account** (Plex Pass), not a server, so they fire
  for every server the account owns.
- **There is only "replace the whole list".** No add-one or delete-one,
  so changing one URL is read, change, write. The provider does that
  under a lock so parallel resources don't overwrite each other.
- `POST` answers `201`. `{"urls": []}` clears them all.
- The body can also be form fields (`urls[]=a&urls[]=b`), but an empty list
  can't be said that way, so JSON is simpler.
- Duplicates in one write are dropped. Any URL that isn't `http(s)://`
  fails the whole write with `422` (code 1998) and nothing changes.
- Plex doesn't check the URL is reachable: a private address or a port is
  fine.

## Plex Home and managed users (plex.tv)

Probed 2026-12-09 on a throwaway account. Home belongs to the plex.tv
account, not a server.

- `GET https://plex.tv/api/v2/home/users` returns `{"id", "name", ..., "users": [...]}`.
  With no Home it still answers 200 with just the account. `GET /api/v2/home`
  is `{}` (or `{"subscription":false}`) when there's no Home; the v1
  `/api/home` says 404 "You are not currently part of a home".
- Managed users have `restricted: true`; the owner has `admin: true`.
  `protected` means "has a PIN". `restrictionProfile` is null for none.
- **Create:** `POST /api/v2/home/users/restricted?friendlyName=<name>` answers
  201 with the user. It turns Home on if it was off. Duplicate names are
  allowed (two users, same name). `name=` is ignored: it must be `friendlyName`.
- **Rename / PIN:** `POST /api/v2/home/users/restricted/<id>` with
  `friendlyName=`, `pin=1234` (exactly 4 digits, else 400 `bad_request`) or
  `removePin=1`. Answers 201 with the user. A PIN can never be read back.
- **Age preset:** `POST /api/v2/home/users/restricted/profile` with JSON
  `{"userId": <id>, "restrictionProfile": "little_kid"|"older_kid"|"teen"}`,
  204. Leave `restrictionProfile` out for unrestricted. Anything else is 400.
  Sending `restrictionProfile` to the rename endpoint above returns 201 and
  silently does nothing, which is easy to mistake for success. (Found by
  reading the Plex web app's JS.)
- There is no GET for one user (`/api/v2/home/users/<id>` is 404): list and
  filter.
- **Delete:** `DELETE https://plex.tv/api/home/users/<id>` (v1, XML). 200,
  then 404 "could not be found in your home". When the last other member
  goes, plex.tv removes the Home.

### Acting as a managed user

Probed 2026-12-11 on the throwaway account's test server. Used for a
managed user's playlists.

1. `POST https://plex.tv/api/v2/home/users/{uuid}/switch` with the owner's
   token answers with the user's account JSON, including `authToken`. The
   owner needs **no PIN**, even when the user has one (a *wrong* `pin=`
   answers 403, code 1041). Switching twice gives the same token.
2. That plex.tv token is **refused by the server itself** (401). With it,
   `GET https://clients.plex.tv/api/v2/resources` lists the servers the
   user can reach, each with an `accessToken`. Use that one on the server.
   The server only appears there once something is shared with the user.
3. With it, `/playlists` works as the user: what they create is theirs.

The owner's token reaches a managed user's playlist by id: `GET` and the
title/summary `PUT` work, and the owner's own `GET /playlists` doesn't list
it. **`DELETE /playlists/{key}` with the owner's token answers 200 and
deletes nothing.** Delete with the user's token.

### Sharing with a managed user

Probed 2026-12-09 on a test server the throwaway account owns.

- **Share:** the usual `POST .../shared_servers`, with `"invited_id": <managed
  user id>` in `shared_server` instead of `invited_email`. There's no invite:
  it shows up straight away in the *accepted* list. In the share JSON,
  `invitedId` is set but `invited.username` and `invitedEmail` are empty,
  which is how to tell a managed user's share from a friend's.
- **Libraries** change in place with the usual `PUT .../shared_servers/{id}`,
  including `[]` for all libraries. `allowSync` changes with
  `PUT /api/friends/{id}` as for friends.
- **Filters can't be changed on an existing share.** `PUT /api/friends/{id}`
  (query or form), `sharing_settings` on the share `PUT`, and the v1 Home
  user `PUT` all answer 200 (or 403/404) and change nothing. A **new** share
  does set them from `sharing_settings`, so the provider replaces the share.
  Deleting a share keeps the filters, and a new share sent `{}` keeps them
  too; send `""` to clear one.
- **The share list lies about filters:** its `sharingSettings` shows a managed
  user's filters as unset when they aren't. Read them from
  `GET https://plex.tv/api/users` (XML), which has `filterMovies`,
  `filterTelevision`, `filterMusic`, `allowSync` and `allowCameraUpload` as
  attributes on each `<User>`.

## Terraform plugin framework gotchas

Not Plex, but these cost us time:

- **A `SingleNestedAttribute` that is Optional and Computed needs its
  inner attributes Optional and Computed too.** Otherwise, when the
  object is left out of the config, Terraform plans its inner values as
  empty, and every plan shows a change that never goes away. See
  `filterMember` in `internal/provider/shared_user_restrictions.go`.
- **A computed value that ModifyPlan copies from the state is wrong when
  the resource is being replaced:** the new object won't have it. Check
  `resp.RequiresReplace` and plan it as unknown instead. See
  `internal/provider/collection_extras.go`.
