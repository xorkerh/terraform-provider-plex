# Everyone in the account's Plex Home, and the ids to import managed users.
data "plex_home_users" "all" {}

output "managed_user_ids" {
  value = { for u in data.plex_home_users.all.users : u.name => u.id if u.managed }
}
