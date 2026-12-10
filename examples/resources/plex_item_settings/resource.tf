data "plex_item" "show" {
  library_id = plex_library.tv.id
  title      = "Example Show"
}

# Follow The Movie Database's aired order for this show, newest
# episodes first. (Plex marks the TheTVDB orderings as deprecated.)
resource "plex_item_settings" "show" {
  item_id = data.plex_item.show.id
  settings = {
    showOrdering = "tmdbAiring"
    episodeSort  = "1"
  }
}
