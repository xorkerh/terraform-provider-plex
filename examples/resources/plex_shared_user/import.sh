# Import an existing share by its plex.tv share id. In the config, use the
# person's Plex username, not their email, or Terraform will plan to replace it.
# The plex_shared_users data source lists every share with its id.
terraform import plex_shared_user.friend 12345678
