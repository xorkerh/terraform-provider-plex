# List everyone this server is shared with, and the share ids to import.
data "plex_shared_users" "all" {}

output "share_ids" {
  value = { for s in data.plex_shared_users.all.shares : s.username => s.id }
}
