# Every webhook on the account, including ones added by hand.
data "plex_webhooks" "all" {}

output "webhooks" {
  value = data.plex_webhooks.all.urls
}
