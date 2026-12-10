data "plex_item" "scary" {
  library_id = plex_library.movies.id
  title      = "Example Scary Movie"
}

# Label it...
resource "plex_item_labels" "scary" {
  item_id = data.plex_item.scary.id
  labels  = ["scary"]
}

# ...and keep it from a shared user by that label.
resource "plex_shared_user" "kid" {
  username    = "example-kid"
  library_ids = [plex_library.movies.id]

  movie_filter = { excluded_labels = ["scary"] }
}
