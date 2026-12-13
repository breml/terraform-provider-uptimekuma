# Configure the Uptime Kuma Provider using environment variables.
# Set the following environment variables before running Terraform:
#   export UPTIMEKUMA_ENDPOINT="http://localhost:3001"
#   export UPTIMEKUMA_USERNAME="admin"
#   export UPTIMEKUMA_PASSWORD="password"
#   export UPTIMEKUMA_TOTP_SECRET="JBSWY3DPEHPK3PXP"  # Optional: 2FA shared secret
#   export UPTIMEKUMA_SESSION_TOKEN="..."             # Optional: instead of, or before, the password
#   export UPTIMEKUMA_AUTH_SCHEME="auto"              # Optional: auto, socket or http
#   export UPTIMEKUMA_API_KEY="..."                   # Optional: Uptime Kuma 3.0 API key, instead of
#                                                     # USERNAME, PASSWORD, TOTP_SECRET and SESSION_TOKEN
#   export UPTIMEKUMA_HEADERS='{"CF-Access-Client-Id":"...","CF-Access-Client-Secret":"..."}'  # Optional: JSON object
#   export UPTIMEKUMA_CA_CERTIFICATE="$(cat ca.pem)"  # Optional: private CA to trust, in PEM
#   export UPTIMEKUMA_CERTIFICATE_FINGERPRINT="AB:CD:..."  # Optional: pin a self-signed certificate
#   export UPTIMEKUMA_TIMEOUT="30s"                   # Optional: connection timeout
#
# The provider block can be empty when all configuration is provided via environment variables.

provider "uptimekuma" {
}

# If you need to override environment variables for specific provider instances,
# you can still provide values in the provider block. Terraform configuration
# takes precedence over environment variables.
#
# Example: Override only the endpoint
# provider "uptimekuma" {
#   endpoint = "http://alternative-host:3001"
#   # username and password will still come from environment variables
# }
