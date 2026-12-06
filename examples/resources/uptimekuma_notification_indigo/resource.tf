# Write the alert message to an Indigo variable and then run an action group,
# which can read the message from that variable.
resource "uptimekuma_notification_indigo" "example" {
  name            = "Indigo Notifications"
  is_default      = false
  apply_existing  = false
  url             = "https://myreflector.indigodomo.net"
  api_key         = "indigo-api-key"
  variable_id     = 1234567
  action_group_id = 7654321
}

# An Indigo Web Server on the LAN with a self-signed certificate.
resource "uptimekuma_notification_indigo" "lan" {
  name             = "Indigo on the LAN"
  url              = "https://indigo.local:8176"
  api_key          = "indigo-api-key"
  ignore_tls_error = true
  action_group_id  = 7654321
}

# Requires Terraform or OpenTofu 1.11 or later: api_key_wo is never stored in
# plan or state. Change api_key_wo_version whenever the secret changes.
resource "uptimekuma_notification_indigo" "write_only" {
  name        = "Indigo with write-only API key"
  url         = "https://myreflector.indigodomo.net"
  variable_id = 1234567

  api_key_wo         = "indigo-api-key"
  api_key_wo_version = "1"
}
