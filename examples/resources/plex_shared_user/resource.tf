# Share every library, including ones added later.
resource "plex_shared_user" "family" {
  username      = "example-family-member"
  all_libraries = true
}

# Share chosen libraries only.
resource "plex_shared_user" "friend" {
  username     = "friend@example.com"
  library_keys = [plex_library.movies.id]
}
