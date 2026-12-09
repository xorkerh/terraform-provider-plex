# Every server setting, to find names and allowed values.
data "plex_server_settings" "all" {}

# For example, the transcoder settings and their current values:
output "transcoder_settings" {
  value = {
    for s in data.plex_server_settings.all.settings : s.name => s.value
    if s.group == "transcoder"
  }
}
