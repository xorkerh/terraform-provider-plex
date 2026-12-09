# Changelog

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
