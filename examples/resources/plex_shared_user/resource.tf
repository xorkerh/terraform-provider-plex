# Share every library, including ones added later.
resource "plex_shared_user" "family" {
  username      = "example-family-member"
  all_libraries = true
}

# Share chosen libraries only.
resource "plex_shared_user" "friend" {
  username    = "friend@example.com"
  library_ids = [plex_library.movies.id]
}

# A kid's account: family-friendly movies and TV only, no downloads.
# plex.tv keeps ONE set of restrictions per person, so these also apply to
# any other server of yours shared with them.
resource "plex_shared_user" "kid" {
  username    = "example-kid"
  library_ids = [plex_library.movies.id, plex_library.tv.id]
  allow_sync  = false

  movie_filter      = { allowed_ratings = ["G", "PG"] }
  television_filter = { allowed_ratings = ["TV-Y", "TV-Y7", "TV-G", "TV-PG"], excluded_labels = ["scary"] }
}

# A managed user of your Plex Home (no Plex account of their own): no
# invite, the share is accepted at once. Changing a filter here replaces
# the share, because plex.tv only sets a managed user's filters on a new one.
resource "plex_managed_user" "little_one" {
  name = "Little One"
}

resource "plex_shared_user" "little_one" {
  managed_user_id = plex_managed_user.little_one.id
  library_ids     = [plex_library.movies.id]

  movie_filter = { allowed_ratings = ["G"] }
}
