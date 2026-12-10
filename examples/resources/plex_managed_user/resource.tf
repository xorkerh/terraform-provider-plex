# A child's profile, picked from "Switch user" in the Plex apps.
# The first managed user turns on Plex Home for the account.
resource "plex_managed_user" "kid" {
  name                = "Kiddo"
  restriction_profile = "older_kid" # little_kid, older_kid or teen; leave out for none
  pin                 = var.kid_pin # 4 digits, optional
}

variable "kid_pin" {
  type      = string
  sensitive = true
}
