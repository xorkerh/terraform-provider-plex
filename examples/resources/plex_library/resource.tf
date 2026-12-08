resource "plex_library" "movies" {
  name      = "Movies"
  type      = "movie"
  locations = ["/data/movies"]

  # Recommended for libraries you care about: Terraform will refuse to delete it.
  lifecycle {
    prevent_destroy = true
  }
}

