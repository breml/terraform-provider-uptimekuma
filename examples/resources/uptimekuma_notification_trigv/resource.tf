resource "uptimekuma_notification_trigv" "example" {
  name       = "Trigv Notifications"
  api_key    = "trigv_0123456789abcdef0123456789abcdef"
  is_default = false
}

# Post to a specific channel. If channel is unset, Uptime Kuma falls back to
# the "general" channel.
resource "uptimekuma_notification_trigv" "on_call" {
  name    = "Trigv On-Call"
  api_key = "trigv_0123456789abcdef0123456789abcdef"
  channel = "on-call"
}

# Requires Terraform or OpenTofu 1.11 or later: api_key_wo is never stored in
# plan or state. Change api_key_wo_version whenever the API key changes.
resource "uptimekuma_notification_trigv" "write_only" {
  name = "Trigv with write-only API key"

  api_key_wo         = "trigv_0123456789abcdef0123456789abcdef"
  api_key_wo_version = "1"
}
