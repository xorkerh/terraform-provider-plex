data "plex_library_items" "movies" {
  library_id = plex_library.movies.id
}

locals {
  movie_ids = { for m in data.plex_library_items.movies.items : m.title => m.id }
}

# A regular playlist: you pick what's in it, and the play order.
resource "plex_playlist" "marathon" {
  type    = "video"
  title   = "Saturday Marathon"
  summary = "In watching order."
  items = [
    local.movie_ids["Example One"],
    local.movie_ids["Example Two"],
    local.movie_ids["Example Three"],
  ]
}

# A smart playlist: Plex keeps it filled from a library filter.
# A TV library gives episodes; music gives tracks (type = "audio").
resource "plex_playlist" "unwatched" {
  type       = "video"
  title      = "Unwatched Movies"
  library_id = plex_library.movies.id
  filter     = "unwatched=1"
}

# A playlist for a managed user of your Plex Home: it shows in their
# Plex, not yours. Something must be shared with them first; taking the id
# from the share makes Terraform create the share first and remove it last.
resource "plex_managed_user" "kid" {
  name = "Kid"
}

resource "plex_shared_user" "kid" {
  managed_user_id = plex_managed_user.kid.id
  library_ids     = [plex_library.movies.id]
}

resource "plex_playlist" "kid_favourites" {
  managed_user_id = plex_shared_user.kid.managed_user_id
  type            = "video"
  title           = "Favourites"
  items           = [local.movie_ids["Example One"]]
}
