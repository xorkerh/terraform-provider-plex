# Manage only the settings listed here; every other setting is left alone.
resource "plex_server_settings" "this" {
  settings = {
    FriendlyName              = "Living Room Plex"
    HardwareAcceleratedCodecs = "true"
    TranscoderQuality         = "2" # pick-one setting: use the value, not the label
    ButlerStartHour           = "3" # nightly maintenance starts at 3:00
  }
}
