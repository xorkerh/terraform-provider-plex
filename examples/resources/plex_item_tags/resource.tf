data "plex_item" "movie" {
  library_id = plex_library.movies.id
  title      = "Example Movie"
}

# Replace the agent's genres with these, and keep them through refreshes.
resource "plex_item_tags" "movie" {
  item_id = data.plex_item.movie.id
  genres  = ["Noir", "Mystery"]
}
