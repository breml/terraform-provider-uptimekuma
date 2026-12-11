resource "uptimekuma_notification_opsimate" "example" {
  name           = "OpsiMate Notifications"
  is_default     = false
  apply_existing = false
  url            = "https://opsimate.example.com:3001"
  api_token      = "opsimate-api-token"
}

# Requires Terraform or OpenTofu 1.11 or later: api_token_wo is never stored in
# plan or state. Change api_token_wo_version whenever the secret changes.
resource "uptimekuma_notification_opsimate" "write_only" {
  name = "OpsiMate with write-only API token"
  url  = "https://opsimate.example.com:3001"

  api_token_wo         = "opsimate-api-token"
  api_token_wo_version = "1"
}
