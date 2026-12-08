data "plex_server" "this" {}

output "plex_version" {
  value = data.plex_server.this.version
}
