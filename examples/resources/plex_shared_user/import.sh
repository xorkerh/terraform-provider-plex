# Import an existing share by its plex.tv share id. In the config, use the
# person's Plex username, not their email, or Terraform will plan to replace it.
# The plex_shared_users data source lists every share with its id.
terraform import plex_shared_user.friend 12345678

# A managed user's share imports the same way; the import fills in
# managed_user_id (plex_shared_users shows it next to each share id).
terraform import plex_shared_user.little_one 23456789
