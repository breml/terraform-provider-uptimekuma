resource "uptimekuma_notification_kwtsms" "example" {
  name           = "kwtSMS Notifications"
  is_default     = false
  apply_existing = false
  username       = "kwtsms-api-user"
  password       = "kwtsms-api-password"
  to_number      = "96598765432,96512345678"
  sender_id      = "MY-SENDER"
}

# Messages are accepted by the kwtSMS API but not delivered, useful for a
# first setup.
resource "uptimekuma_notification_kwtsms" "test_mode" {
  name      = "kwtSMS in test mode"
  username  = "kwtsms-api-user"
  password  = "kwtsms-api-password"
  to_number = "96598765432"
  test_mode = true
}

# Requires Terraform or OpenTofu 1.11 or later: password_wo is never stored in
# plan or state. Change password_wo_version whenever the secret changes.
resource "uptimekuma_notification_kwtsms" "write_only" {
  name      = "kwtSMS with write-only password"
  username  = "kwtsms-api-user"
  to_number = "96598765432"

  password_wo         = "kwtsms-api-password"
  password_wo_version = "1"
}
