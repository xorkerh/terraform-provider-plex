# Look up item ids by title, so the collection can list movies by name.
data "plex_library_items" "movies" {
  library_id = plex_library.movies.id
}

locals {
  movie_ids = { for m in data.plex_library_items.movies.items : m.title => m.id }
}

# A regular collection: you pick what's in it.
resource "plex_collection" "favorites" {
  library_id = plex_library.movies.id
  title      = "Family Favorites"
  summary    = "Movie night picks."
  items = [
    local.movie_ids["The Princess Bride"],
    local.movie_ids["Paddington 2"],
  ]
}

# A smart collection: Plex keeps it filled from a filter.
# ">>=" means at least, "<<=" at most; join several with "&".
resource "plex_collection" "recent" {
  library_id = plex_library.movies.id
  title      = "Added This Year"
  filter     = "year>>=2026"
}
