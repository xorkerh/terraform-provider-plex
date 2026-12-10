data "plex_item" "cut" {
  library_id = plex_library.movies.id
  title      = "Example Movie"
}

# Mark the director's cut and keep it sorted next to the original.
# Plex won't change these fields back when it refreshes the movie.
resource "plex_item_metadata" "cut" {
  item_id    = data.plex_item.cut.id
  sort_title = "Example Movie 2"
  edition    = "Director's Cut"
  summary    = <<-EOT
    The longer cut, with twenty minutes put back.

    Watch the theatrical one first.
  EOT
}
