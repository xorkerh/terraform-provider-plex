# Plex POSTs play, pause, new-media and other events here.
# Webhooks belong to the plex.tv account and need Plex Pass.
resource "plex_webhook" "home_assistant" {
  url = "https://ha.example.com/api/webhook/plex-events"
}
