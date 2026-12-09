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
