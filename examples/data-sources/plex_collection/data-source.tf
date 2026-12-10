# A collection Plex (or another tool) made, found by title, so a config can
# point at it without managing it.
data "plex_collection" "marvel" {
  library_id = plex_library.movies.id
  title      = "Marvel Cinematic Universe"
}

# Show it as the first row of the Movies library's Recommended tab.
resource "plex_library_hubs" "movies" {
  library_id = plex_library.movies.id
  rows = [
    { collection_id = data.plex_collection.marvel.id },
    { id = "movie.recentlyadded", home = true },
  ]
}
