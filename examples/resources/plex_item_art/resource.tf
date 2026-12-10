data "plex_item" "show" {
  library_id = plex_library.tv.id
  title      = "Example Show"
}

# Custom art for a show, kept in the repo next to the config.
resource "plex_item_art" "show" {
  item_id    = data.plex_item.show.id
  poster     = "${path.module}/art/example-show-poster.jpg"
  background = "${path.module}/art/example-show-background.jpg"
  theme      = "${path.module}/art/example-show-theme.mp3"
}
