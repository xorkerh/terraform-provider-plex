# Settings → Online Media Sources for the account the provider's token
# belongs to. Set only the rows you want Terraform to manage.
resource "plex_online_media_sources" "this" {
  # Hide Plex's free movies and shows everywhere, and its live TV from the
  # Home's managed users.
  movies_and_shows = "disabled"
  live_tv          = "disabled_for_managed_accounts"

  # Discover's extras on detail pages.
  friends_activity       = "disabled"
  streaming_availability = "enabled"
}
