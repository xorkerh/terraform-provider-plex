# The Movies library's rows: a favorites collection first, on everyone's
# Home screen, then Recently Added, then Top Unwatched. Every other row (By
# Genre, Continue Watching, ...) is hidden.
resource "plex_library_hubs" "movies" {
  library_id = plex_library.movies.id
  rows = [
    { collection_id = plex_collection.favorites.id, home = true, shared_home = true },
    { id = "movie.recentlyadded", home = true },
    { id = "movie.topunwatched" }, # in the library's Recommended tab only
  ]
}
