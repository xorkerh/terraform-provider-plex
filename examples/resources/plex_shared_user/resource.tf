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

# A kid's account: family-friendly movies and TV only, no downloads.
# plex.tv keeps ONE set of restrictions per person, so these also apply to
# any other server of yours shared with them.
resource "plex_shared_user" "kid" {
  username     = "example-kid"
  library_keys = [plex_library.movies.id, plex_library.tv.id]
  allow_sync   = false

  movie_filter      = { allowed_ratings = ["G", "PG"] }
  television_filter = { allowed_ratings = ["TV-Y", "TV-Y7", "TV-G", "TV-PG"], excluded_labels = ["scary"] }
}
