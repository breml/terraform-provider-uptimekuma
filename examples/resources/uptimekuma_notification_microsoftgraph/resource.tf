# Send alerts from a shared mailbox through Microsoft Graph. The app
# registration needs the Mail.Send application permission with admin consent.
resource "uptimekuma_notification_microsoftgraph" "example" {
  name           = "Microsoft Graph Notifications"
  is_default     = false
  apply_existing = false
  tenant_id      = "contoso.onmicrosoft.com"
  client_id      = "00000000-0000-0000-0000-000000000000"
  client_secret  = "app-client-secret"
  mailbox        = "uptime@contoso.com"
  to             = "ops@contoso.com; oncall@contoso.com"
  cc             = "team-lead@contoso.com"
}

# An HTML body built from a template, sent to a blind carbon copy only.
resource "uptimekuma_notification_microsoftgraph" "templated" {
  name           = "Microsoft Graph with templates"
  tenant_id      = "contoso.onmicrosoft.com"
  client_id      = "00000000-0000-0000-0000-000000000000"
  client_secret  = "app-client-secret"
  mailbox        = "uptime@contoso.com"
  bcc            = "audit@contoso.com"
  custom_subject = "[{{ status }}] {{ name }}"
  custom_body    = "<p>{{ msg }}</p>"
  html_body      = true
}

# Requires Terraform or OpenTofu 1.11 or later: client_secret_wo is never
# stored in plan or state. Change client_secret_wo_version whenever the secret
# changes.
resource "uptimekuma_notification_microsoftgraph" "write_only" {
  name      = "Microsoft Graph with write-only client secret"
  tenant_id = "contoso.onmicrosoft.com"
  client_id = "00000000-0000-0000-0000-000000000000"
  mailbox   = "uptime@contoso.com"
  to        = "ops@contoso.com"

  client_secret_wo         = "app-client-secret"
  client_secret_wo_version = "1"
}
