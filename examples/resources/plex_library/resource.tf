resource "plex_library" "movies" {
  name      = "Movies"
  type      = "movie"
  locations = ["/data/movies"]

  # Optional: only the settings listed here are managed. The
  # plex_library_settings data source lists every name and choice.
  settings = {
    collectionMode                = "1"    # hide movies that are in a collection
    enableCreditsMarkerGeneration = "true" # skip-credits markers
  }

  # Recommended for libraries you care about: Terraform will refuse to delete it.
  lifecycle {
    prevent_destroy = true
  }
}


# A library kept off everyone's Home screen and out of search.
resource "plex_library" "home_videos" {
  name      = "Home Videos"
  type      = "movie"
  agent     = "tv.plex.agents.none"
  scanner   = "Plex Video Files"
  locations = ["/data/home-videos"]

  settings = {
    hidden = "2" # 0 = show, 1 = off Home, 2 = off Home and out of search
  }
}
