# One of your own playlists, by title.
data "plex_playlist" "road_trip" {
  title = "Road Trip"
}

# Or a managed user's: they need a library shared with them first.
data "plex_playlist" "kid_favorites" {
  managed_user_id = plex_shared_user.kid.managed_user_id
  title           = "Favorites"
}

output "road_trip_length" {
  value = length(data.plex_playlist.road_trip.items)
}
