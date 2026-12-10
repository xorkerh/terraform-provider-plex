# One movie by title. year is only needed when two items share a title.
data "plex_item" "casino" {
  library_id = plex_library.movies.id
  title      = "Casino Royale"
  year       = 2006
}

resource "plex_collection" "bond" {
  library_id = plex_library.movies.id
  title      = "Bond"
  items      = [data.plex_item.casino.id]
}
