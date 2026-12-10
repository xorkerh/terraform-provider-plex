# The playlist's rating key, e.g. from the Plex web app URL
# (.../playlist?key=%2Fplaylists%2F123 means 123).
terraform import plex_playlist.marathon 123

# A managed user's playlist: <managed user id>:<playlist id>.
terraform import plex_playlist.kid_favourites 12345678:124
