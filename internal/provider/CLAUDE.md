# internal/provider Package

This package implements the Terraform provider for Uptime Kuma, including all resources, data sources, and provider configuration.

## Package Overview

- **Package**: `internal/provider`
- **Resources**: 155 resource types
- **Data Sources**: 155 data source types (mirroring resources)
- **Size**: One of the largest packages in the codebase

## Provider Structure

### Main Provider ([provider.go:24-30](provider.go))

```go
type UptimeKumaProvider struct {
    version string  // "dev", "test", or release version
}
```

**Type Name**: `uptimekuma` - all resources prefixed with `uptimekuma_`

**Configuration Model**:

```go
type UptimeKumaProviderModel struct {
    Endpoint          types.String `tfsdk:"endpoint"`            // Required: Uptime Kuma server URL
    Username          types.String `tfsdk:"username"`            // Optional: Login username
    Password          types.String `tfsdk:"password"`            // Optional: Login password (sensitive)
    SessionToken      types.String `tfsdk:"session_token"`       // Optional: token login (sensitive)
    TOTPSecret        types.String `tfsdk:"totp_secret"`         // Optional: 2FA shared secret (sensitive)
    AuthScheme        types.String `tfsdk:"auth_scheme"`         // Optional: auto, socket or http
    APIKey            types.String `tfsdk:"api_key"`             // Optional: 3.0 API key (sensitive)
    Headers           types.Map    `tfsdk:"headers"`             // Optional: request headers (sensitive)
    UserAgent         types.String `tfsdk:"user_agent"`          // Optional: default terraform-provider-uptimekuma/<version>
    CACertificate     types.String `tfsdk:"ca_certificate"`      // Optional: PEM CAs trusted on top of the system's
    CertificateFingerprint types.String `tfsdk:"certificate_fingerprint"` // Optional: pinned leaf SHA-256
    Timeout           types.String `tfsdk:"timeout"`             // Optional: overall connect budget
    PerAttemptTimeout types.String `tfsdk:"per_attempt_timeout"` // Optional: per-attempt cap
    OperationTimeout  types.String `tfsdk:"operation_timeout"`   // Optional: per-command bound
    MaxRetries        types.Int64  `tfsdk:"max_retries"`         // Optional: connect retries
}
```

The credential attributes and their helpers live in [provider_auth.go](provider_auth.go); `api_key`,
`headers` and `user_agent` in [provider_api_key.go](provider_api_key.go); `ca_certificate` and
`certificate_fingerprint` in [provider_tls.go](provider_tls.go).
Provider attributes cannot be write-only (the framework's `IsWriteOnly()` is false for provider
schemas), so the secrets are only `Sensitive`; the docs point at `ephemeral` variables instead.

**Environment Variables**:

- `UPTIMEKUMA_ENDPOINT` - Provider endpoint (e.g., `https://uptime-kuma.example.com`)
- `UPTIMEKUMA_USERNAME` - Login username
- `UPTIMEKUMA_PASSWORD` - Login password
- `UPTIMEKUMA_SESSION_TOKEN` - Session token from an earlier login
- `UPTIMEKUMA_TOTP_SECRET` - Base32 shared secret of an account with two-factor authentication
- `UPTIMEKUMA_AUTH_SCHEME` - `auto`, `socket` or `http`
- `UPTIMEKUMA_API_KEY` - API key of an Uptime Kuma 3.0 server
- `UPTIMEKUMA_HEADERS` - `headers` as a JSON object of strings (`applyHeadersEnvironmentDefault`);
  anything else is an error on `headers` that never quotes the variable's content
- `UPTIMEKUMA_CA_CERTIFICATE`, `UPTIMEKUMA_CERTIFICATE_FINGERPRINT` - TLS trust
  (`applyTLSEnvironmentDefaults`, null or empty falls back, sources recorded)
- `UPTIMEKUMA_TIMEOUT`, `UPTIMEKUMA_PER_ATTEMPT_TIMEOUT`, `UPTIMEKUMA_OPERATION_TIMEOUT`,
  `UPTIMEKUMA_MAX_RETRIES` - Connection options
- `SOCKETIO_LOG_LEVEL` - Socket.IO client logging level (for debugging)

The `endpoint`, the credentials (`username`, `password`, `session_token`, `totp_secret`, `api_key`) and
`auth_scheme` fall back to the environment when they are null *or empty* (`stringFromEnvironment`), so an
attribute fed from an unset variable does not shadow it; `headers` does the same for a null or empty map.
An unknown value is never replaced by the environment. `api_key` and the login credentials fall back
by group (`applyCredentialEnvironmentDefaults`): a configured `api_key` (non-empty or unknown) keeps
the login variables unread, a configured login credential keeps `UPTIMEKUMA_API_KEY` unread, so a
conflict can only come from one source. `applyEnvironmentDefaults` returns `envSources`
(attribute → variable) for diagnostics that name where a value came from. `user_agent` has no variable; provider schemas
cannot have defaults, so `resolveUserAgent` applies `terraform-provider-uptimekuma/<version>` in `Configure`.

**Configuration Validation**:

- Endpoint: Always required (checked in `Configure`, where an empty value counts as missing).
  `validateEndpoint` rejects one that does not parse, whose scheme is not http, https, ws or wss,
  that has a path (Uptime Kuma cannot be served under a sub-path), or that has an @ in its query or
  fragment (`endpointShapeProblem`, the same checks as the client's), before connecting, on the
  `endpoint` attribute and without repeating the value. The last is a password cut short by an
  unencoded `?` or `#`: with digits before it, `url.Parse` takes them for a port and finds no
  userinfo, so `client.RedactURL` would show the password. A path with an @ adds a hint to
  percent-encode a `/` in the user name or password
- Unknown values: `Configure` rejects an `endpoint`, credential, `auth_scheme` or `user_agent` that is
  still unknown (`rejectUnknownConnectionAttributes`), and an unknown `headers` map or value
  (`rejectUnknownHeaders`), naming the attribute: the provider logs in during plan, and an unknown
  value would reach the client as an empty string
- Credentials (`validateCredentials`, called only from `Configure`, which runs before the provider
  connects). Not from `ValidateConfig`: every shape error is a missing credential, and the
  environment of `terraform validate` (a CI lint job without secrets) need not be the one of the
  apply that supplies it. Accepted shapes: nothing;
  `username` + `password`, optionally with `totp_secret`; `session_token` alone or with
  `username` + `password`. Rejected: `username` without `password` and the other way round, and
  `totp_secret` without both. Shapes are judged by value, so an empty string counts as unset
- `auth_scheme`: `parseAuthScheme` is the one table of the names. `authSchemeValidator` checks the
  attribute (accepting `""` as unset), and `resolveAuthScheme` checks a value from
  `UPTIMEKUMA_AUTH_SCHEME`, which the schema validator never sees, in `ValidateConfig` and again in
  `Configure`, which hands the resolved scheme to `buildClientConfig` through `clientOptions`
- `api_key` (`validateAPIKey`): the only credential of a provider that sets it, so a non-empty
  `username`, `password`, `session_token` or `totp_secret` next to it is an error on that attribute,
  and so are an `Authorization` header (on `headers["<name>"]`) and `auth_scheme = "socket"` (2.x has
  no API key login). Each message names the source of both values (`envSources.source`).
  `ValidateConfig` judges the configuration alone (sources nil), before the environment applies;
  `Configure` judges it again with the environment applied. Unknown values are skipped. The provider
  exposes no autosetup, so the client's `WithAutosetup` conflict cannot arise, and its other
  `credentials:` errors are unreachable
- `headers` (`validateHeaders`, in `ValidateConfig` for the configuration and in `Configure` for
  what it connects with): names and values must pass `httpguts`, a value must not be null or empty,
  names that differ only in case and `User-Agent` (use `user_agent`) are rejected, each on the
  element path. The client's reserved-name list is deliberately not duplicated; `kuma.New` rejects
  those at connect time. An unknown map or value is rejected in `Configure` (`rejectUnknownHeaders`)
- `ca_certificate` / `certificate_fingerprint` (`validateTLS`, in `ValidateConfig` for the
  configuration and in `Configure` with the environment applied): every PEM block of the bundle must be
  a certificate that parses (`client.ValidateCACertificate`, whose error names the block), the
  fingerprint must parse (`validFingerprint`, which mirrors the client's rules;
  `TestValidFingerprint_MatchesClient` pins that against `kuma.New`) and needs an `https`/`wss`
  endpoint, and the two conflict, because the fingerprint replaces the chain
  verification. There is deliberately no `insecure_skip_verify`. `tlsErrorAdvice` gives a fingerprint
  mismatch, an x509 verification failure (`client.IsCertificateVerificationError`, not retried) and a
  rejected TLS configuration their own diagnostics,
  ahead of `requestConfigErrorAdvice`. The acceptance container serves plain http, so these are
  covered by `httptest.NewTLSServer` tests only
- `totp_secret`: `totpSecretValidator` rejects a value that is not base32 at plan time;
  `ValidateConfig` checks the environment value (`validateEnvironmentTOTPSecret`), and the client
  package checks it again before connecting (`kuma.ErrInvalidTOTPSecret`). All three use
  `kuma.ValidateTOTPSecret`, the rules `kuma.WithTOTPSecret` applies
- Precedence: Terraform config > environment variables

**Login diagnostics** (`connectionError` in [provider_connection_error.go](provider_connection_error.go),
`loginErrorAdvice` in [provider.go](provider.go)): every
typed login failure gets a summary and next step naming the attribute to fix. A refused session
token followed by a failed password login arrives as one `*kuma.SessionTokenFallbackError`, which
always wraps `kuma.ErrInvalidSessionToken`; `passwordFallbackAdvice` classifies it ahead of the switch by its
password half (`client.PasswordFallbackCause`), with a transport-style default for a half it does not
recognise, so the user is never told to add the `username` and `password` they already set.
`apiKeyErrorAdvice` (the tail of `loginErrorAdvice`) covers `kuma.ErrAPIKeyUnsupported` (2.x),
`kuma.ErrAPIKeyRejected` (invalid key, "API and MCP" off, or `http` pinned against 2.x, which the
server does not tell apart) and `kuma.ErrAPIKeySetupRequired`. The typed errors are matched first;
`requestConfigErrorAdvice` runs after them, for the client's `*kuma.RequestConfigError`,
`*kuma.RedirectError` and `*kuma.ProbeError`, matched in [../client/request_errors.go](../client/request_errors.go):
an endpoint with userinfo next to a key (`IsUserinfoError`, own summary pointing at `endpoint`), an
endpoint the client rejects itself (`IsEndpointConfigError`, summary `invalid endpoint`, which does
not quote the endpoint), a rejected header,
API key or User-Agent (`IsRequestConfigError`; whitespace in the key adds a `trimspace()` hint), a
refused redirect (`IsHTTPSUpgradeRedirect`: set the https URL; `IsRefusedRedirect` to another host:
with `headers` or `api_key` configured, the access proxy most likely rejected the request, so the
service token comes first; without, the reason is that POSTs would become GETs) and an auth scheme
detection answered by neither 2.x nor 3.x (`IsAuthSchemeProbeError`, `probeErrorDetail`: with
`headers` or `api_key` the access proxy and its credentials come first; without, a reverse proxy
answering the request, so pin `auth_scheme = "socket"` for 2.x, which restores what provider 0.6.0
and earlier detected). `connect` passes whether `headers` or `api_key` are configured. Every
diagnostic and the pool mismatch message show the endpoint through `client.RedactURL`, and
`connectionError` also removes the endpoint's password from the client's error text
(`withoutEndpointPassword`, which keeps the error for `errors.Is`).
`connect` sets the `OnSessionTokenRejected` callback and calls `warnRejectedSessionToken` whenever
the token was refused and the password login took over, also when the connection then failed; it
takes the client constructor as a parameter so `TestConnect` can pin that wiring.

### Provider Configuration ([provider.go](provider.go))

The `Configure()` method:

1. Reads configuration from Terraform
2. Applies environment variable defaults
3. Validates configuration (endpoint required, credential shape)
4. Builds the client configuration with `buildClientConfig()` and creates the client using
   [../client/client.go](../client/client.go)
5. Warns if the session token was refused and the password login took over
6. Passes client to resources via `resp.ResourceData`

**Critical Context Detail**:

```go
kumaCtx := context.Background()  // NOT ctx from Terraform
```

Terraform's context cancels after `Configure()` completes. Socket.IO connection must outlive this method, so
`context.Background()` is used.

## Resource Categories

### Monitor Resources (34 types)

#### HTTP-Based Monitors

Share common HTTP configuration via `MonitorHTTPBaseModel`:

- `uptimekuma_monitor_http` - Basic HTTP/HTTPS monitoring
- `uptimekuma_monitor_http_keyword` - HTTP with keyword presence checking
- `uptimekuma_monitor_http_json_query` - HTTP with JSON response validation
- `uptimekuma_monitor_grpc_keyword` - gRPC with keyword monitoring
- `uptimekuma_monitor_websocket_upgrade` - WebSocket handshake check

#### Network Monitors

- `uptimekuma_monitor_ping` - ICMP ping monitoring
- `uptimekuma_monitor_dns` - DNS resolution monitoring
- `uptimekuma_monitor_tcp_port` - TCP port connectivity
- `uptimekuma_monitor_snmp` - SNMP device monitoring
- `uptimekuma_monitor_ntp` - NTP (Network Time Protocol) server monitoring
- `uptimekuma_monitor_sftp` - SFTP server monitoring (SSH login, optional remote path check)
- `uptimekuma_monitor_smtp` - SMTP server monitoring
- `uptimekuma_monitor_sip_options` - SIP OPTIONS request monitoring
- `uptimekuma_monitor_radius` - RADIUS server authentication
- `uptimekuma_monitor_tailscale_ping` - Tailscale node connectivity and latency
- `uptimekuma_monitor_globalping` - Distributed checks from the Globalping probe network

#### Database Monitors

- `uptimekuma_monitor_postgres` - PostgreSQL database monitoring
- `uptimekuma_monitor_mysql` - MySQL database monitoring
- `uptimekuma_monitor_mongodb` - MongoDB monitoring
- `uptimekuma_monitor_redis` - Redis monitoring
- `uptimekuma_monitor_sqlserver` - SQL Server monitoring
- `uptimekuma_monitor_oracledb` - OracleDB monitoring

#### IoT/Protocol Monitors

- `uptimekuma_monitor_mqtt` - MQTT protocol monitoring
- `uptimekuma_monitor_kafka_producer` - Apache Kafka producer connectivity
- `uptimekuma_monitor_rabbitmq` - RabbitMQ monitoring
- `uptimekuma_monitor_push` - Push-based monitoring (for integrations)
- `uptimekuma_monitor_manual` - Passive monitor whose status (`up`, `down`, `pending`) is set from Terraform

#### Specialized Monitors

- `uptimekuma_monitor_real_browser` - Real browser automation (Puppeteer/Playwright)
- `uptimekuma_monitor_docker` - Docker container health monitoring
- `uptimekuma_monitor_steam` - Steam game server monitoring
- `uptimekuma_monitor_pm2` - PM2 process monitoring via `pm2 jlist` on the Uptime Kuma host
- `uptimekuma_monitor_system_service` - systemd (Linux) or Windows service state
- `uptimekuma_monitor_gamedig` - Game server monitoring via GameDig

#### Organization

- `uptimekuma_monitor_group` - Monitor groups for hierarchical organization

### Notification Resources (111 types)

111 typed notification resources plus the generic `uptimekuma_notification`. The list below is a
selection; `provider.go` holds the complete registration. All notification types follow the same
pattern with type-specific fields:

#### Webhook

- `uptimekuma_notification_webhook` - Generic webhook notifications

#### Chat Platforms

- `uptimekuma_notification_slack` - Slack
- `uptimekuma_notification_teams` - Microsoft Teams
- `uptimekuma_notification_discord` - Discord
- `uptimekuma_notification_mattermost` - Mattermost
- `uptimekuma_notification_rocketchat` - Rocket.Chat
- `uptimekuma_notification_googlechat` - Google Chat
- `uptimekuma_notification_matrix` - Matrix
- `uptimekuma_notification_wecom` - WeCom
- `uptimekuma_notification_kook` - KOOK (开黑啦)
- `uptimekuma_notification_milky` - Milky (QQ bot protocol)

#### Push Services

- `uptimekuma_notification_pushover` - Pushover
- `uptimekuma_notification_pushbullet` - Pushbullet
- `uptimekuma_notification_pushplus` - PushPlus
- `uptimekuma_notification_pushy` - Pushy
- `uptimekuma_notification_pushdeer` - PushDeer
- `uptimekuma_notification_pinglet` - Pinglet
- `uptimekuma_notification_notifyapp` - Notify!
- `uptimekuma_notification_bark` - Bark
- `uptimekuma_notification_signal` - Signal
- `uptimekuma_notification_signalgrid` - Signalgrid
- `uptimekuma_notification_telegram` - Telegram
- `uptimekuma_notification_line` - LINE
- `uptimekuma_notification_twilio` - Twilio

#### Cloud/Self-Hosted

- `uptimekuma_notification_gotify` - Gotify
- `uptimekuma_notification_apprise` - Apprise (multi-protocol)
- `uptimekuma_notification_ntfy` - ntfy.sh
- `uptimekuma_notification_home_assistant` - Home Assistant
- `uptimekuma_notification_grafana_oncall` - Grafana OnCall
- `uptimekuma_notification_indigo` - Indigo (home automation server)

#### Enterprise Alerting

- `uptimekuma_notification_pagerduty` - PagerDuty
- `uptimekuma_notification_opsgenie` - Opsgenie
- `uptimekuma_notification_opsimate` - OpsiMate
- `uptimekuma_notification_pagertree` - PagerTree
- `uptimekuma_notification_splunk` - Splunk
- `uptimekuma_notification_flashduty` - FlashDuty
- `uptimekuma_notification_alerta` - Alerta
- `uptimekuma_notification_alertnow` - AlertNow
- `uptimekuma_notification_trigv` - Trigv

#### SMS Services

- `uptimekuma_notification_aliyunsms` - Alibaba Cloud SMS
- `uptimekuma_notification_cellsynt` - Cellsynt
- `uptimekuma_notification_clicksendsms` - ClickSend SMS
- `uptimekuma_notification_smsgateway` - SMS Gateway (self-hosted)
- `uptimekuma_notification_freemobile` - Free Mobile
- `uptimekuma_notification_callmebot` - CallMeBot
- `uptimekuma_notification_octopush` - Octopush
- `uptimekuma_notification_46elks` - 46elks
- `uptimekuma_notification_bearsms` - BearSMS
- `uptimekuma_notification_amootsms` - Amoot SMS
- `uptimekuma_notification_kwtsms` - kwtSMS (Kuwait)

#### Regional Platforms

- `uptimekuma_notification_feishu` - Feishu (飞书)
- `uptimekuma_notification_dingding` - DingTalk (钉钉)
- `uptimekuma_notification_serverchan` - ServerChan (Server酱)

#### Specialized

- `uptimekuma_notification_threema` - Threema
- `uptimekuma_notification_nostr` - Nostr protocol
- `uptimekuma_notification_waha` - WAHA (WhatsApp API)
- `uptimekuma_notification_openwa` - OpenWA (self-hosted WhatsApp gateway)
- `uptimekuma_notification_brevo` - Brevo (Sendinblue)
- `uptimekuma_notification_bitrix24` - Bitrix24
- `uptimekuma_notification_evolution` - Evolution API
- `uptimekuma_notification_nextcloud_talk` - Nextcloud Talk
- `uptimekuma_notification_lunasea` - LunaSea
- `uptimekuma_notification_sendgrid` - SendGrid
- `uptimekuma_notification_stackfield` - Stackfield
- `uptimekuma_notification_clickup` - ClickUp (chat channel)

#### Email

- `uptimekuma_notification_smtp` - SMTP email notifications
- `uptimekuma_notification_turbosmtp` - TurboSMTP (transactional email API)
- `uptimekuma_notification_microsoftgraph` - Microsoft Graph (e-mail via `sendMail`, OAuth2 client credentials)

#### Generic

- `uptimekuma_notification` - Generic notification (deprecated, use specific types)

### Status Page Resources

- `uptimekuma_status_page` - Public status pages with monitor groups
- `uptimekuma_status_page_incident` - Status page incidents

Uptime Kuma has no command that returns one incident, so Read uses `GetIncident`, which pages
through `getIncidentHistory`. It returns `kuma.ErrNotFound` (slug or incident gone, Read removes the
resource) or `kuma.ErrIncidentNotLocated` when the history skipped incidents (Uptime Kuma pages by
`created_date` at second precision, so more than a page of 10 incidents created within one second
cannot all be listed; the client also returns it, for that call only, when incidents are created or
deleted while it pages). Read then warns and keeps the prior state, because in the first case
retrying does not help and an error would block every plan. An import (no title in state) errors
instead. Update maps `kuma.ErrNotFound` to an error pointing at `terraform state rm`, since an
incident kept that way may be gone.
`postIncident` always pins, so Create follows up with `EditIncident` when `pin = false`; Update
always uses `EditIncident`, which turns an unknown style into `warning` (hence the `style` default
and `OneOf`). Delete calls `DeleteIncident`. State with `id = 0`, written before the client returned
the ID, is removed by Read with a warning. Import ID: `<status_page_slug>/<incident_id>`.

### Maintenance Resources

- `uptimekuma_maintenance` - Scheduled maintenance windows
- `uptimekuma_maintenance_monitors` - Link monitors to maintenance windows
- `uptimekuma_maintenance_status_pages` - Link status pages to maintenance windows

Maintenance dates are `maintenance.DateTime`, not `time.Time` (issue #358). A window
created in the Uptime Kuma UI stores wall-clock time without UTC offset
(`"2026-06-29T13:39"`), a "floating" value; for the recurring strategies and cron the UI
also stores an "Effective Date Range", which the provider does not manage.

- **Read**: `maintenanceDateValue()` in [resource_maintenance.go](resource_maintenance.go)
  formats `DateTime.Time()`, so a floating value reads back as the same digits with `Z`,
  the form a UTC configuration takes; do not convert it through `In`. For `single`,
  `start_date` and `end_date` are each set from what the server returns, and are null
  when the range is shorter or the element is absent (`IsZero()`, decoded from JSON null;
  `DateRange` holds values, not pointers), so a date cleared out of band shows up in the
  plan. An absent date is never written as `0001-01-01T00:00:00Z`; a year-1 date the
  server actually stores is present and read as stored. `timeslot_list` dates go through
  the same mapping.
- **Update**: `Update` reads the stored window with `GetMaintenance` first
  (`storedMaintenance()`) and hands it to `preserveStoredMaintenanceDates()`, which
  changes the payload built from the plan. For `single`, a date whose stored counterpart
  is floating is sent floating again, with the digits of the planned value. A planned
  value with an offset other than zero is sent as planned, because a floating date reads
  back with `Z` and Terraform would reject that as not being the planned value. For the
  recurring strategies and cron, the stored date range is sent back as stored (normalised
  to two elements) while the stored strategy is one of those too, also across a change
  between them; a stored `single` range is the window itself and is not carried over.
  Without it an unrelated change would rewrite a UI window's dates with `Z` or erase its
  effective date range, with no plan line showing either. `Create` does not call it: a
  window the provider creates is written as configured.

The client decodes `maintenanceList` window by window. `kuma.ErrMaintenanceDecode` wraps
any failure to decode a window, not only a bad date, so messages point at "the field the
error names" (`maintenanceDecodeAdvice`).

- **Lists**: `GetMaintenances` returns the windows that decoded together with an error
  wrapping `kuma.ErrMaintenanceDecode` that names the rest, so check `errors.Is` before
  discarding the list. The by-name data source searches the partial list (a miss still
  resyncs and then names the undecodable windows); a hit next to undecodable windows and
  `uptimekuma_maintenances` warn.
- **Existence check**: `maintenanceExists` accepts a hit but treats a miss next to any
  decode error as no verdict; see its doc comment for why that trade-off is accepted.
  `suspectedNotFound()` never takes a decode error for a miss.
- **Read of one window**: the resource's `Read` and the data source's lookup by id report
  a decode error with `maintenanceDecodeErrorDetail()`, which names the escape hatches
  (`-refresh=false`, `terraform state rm`).
- **Writes**: `Create` adopts any window the server acknowledged (non-zero `m.ID`) whose
  read-back failed, with a warning (`maintenanceCreated()`); the lost update event keeps
  `createdWithoutEvent()` and is the only outcome after which `Create` reads the window
  back itself (`readBackCreatedMaintenance()`), because `CreateMaintenance` already does
  once the event arrived. `Update` likewise keeps what it sent when the read-back after a
  landed write fails, and goes ahead without a stored window when the read before it
  cannot decode the window, because that update may be the repair.
- `timeslot_list` has no `UseStateForUnknown`: the server recomputes it whenever the
  dates or the schedule change.
- Never store an undecodable window on the shared acceptance test server: it would turn
  up in every parallel test's list.

Acceptance tests create such a window out of band with `testAccCreateUIMaintenance()`
(`single` or `cron`) from a `PreConfig`, never before `resource.ParallelTest`, which would
put it on the server while the non-parallel `data_source_maintenances_test.go` counts
every window. Its cleanup deletes without a lookup: Uptime Kuma acknowledges deleting a
window that is already gone.

### Infrastructure Resources

- `uptimekuma_tag` - Tags for monitor organization
- `uptimekuma_proxy` - Proxy configuration for routing
- `uptimekuma_docker_host` - Docker host integration

### Data Sources

Each resource has a corresponding data source (155 total) that allows querying existing resources:

- By ID: `data.uptimekuma_monitor_http.example.id = 123`
- By name: `data.uptimekuma_monitor_http.example.name = "Production API"`

## Base Models and Patterns

### MonitorBaseModel ([resource_monitor_base.go:29-44](resource_monitor_base.go))

Common fields for ALL monitor types:

```go
type MonitorBaseModel struct {
    ID              types.Int64  // Computed
    Name            types.String // Required
    Description     types.String // Optional
    Parent          types.Int64  // Parent monitor group ID (for hierarchical organization)
    Interval        types.Int64  // Check interval in seconds (default: 60)
    RetryInterval   types.Int64  // Retry interval when failing (default: 60)
    ResendInterval  types.Int64  // Notification resend interval (default: 0)
    MaxRetries      types.Int64  // Max retries before marking down (default: 3)
    UpsideDown      types.Bool   // Invert status logic (down=up, up=down) (default: false)
    Active          types.Bool   // Monitor actively checking (default: true)
    NotificationIDs types.Set    // Set of notification channel IDs to alert
    Tags            types.Set    // Set of tags (MonitorTagModel objects)
}
```

**Helper Function**: `withMonitorBaseAttributes(attrs map[string]schema.Attribute)` ([resource_monitor_base.go:48](resource_monitor_base.go))

Adds all base attributes to any monitor schema. Usage:

```go
func (r *MonitorHTTPResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
    resp.Schema = schema.Schema{
        Attributes: withMonitorBaseAttributes(map[string]schema.Attribute{
            "url": schema.StringAttribute{...},
            // ... type-specific fields
        }),
    }
}
```

**Tag Model**:

```go
type MonitorTagModel struct {
    TagID types.Int64  `tfsdk:"tag_id"`  // Tag identifier
    Value types.String `tfsdk:"value"`   // Optional tag value
}
```

### MonitorHTTPBaseModel ([resource_monitor_http_base.go](resource_monitor_http_base.go))

Shared HTTP configuration for HTTP/keyword/JSON query/websocket upgrade/globalping monitors
(gRPC keyword monitors do **not** embed it):

```go
type MonitorHTTPBaseModel struct {
    URL                 types.String  // Required: Target URL
    Timeout             types.Float64 // Request timeout in seconds, fractional (default: 48)
    Method              types.String  // HTTP method (default: GET)
    ExpiryNotification  types.Bool    // Alert on SSL cert expiry
    IgnoreTLS           types.Bool    // Skip TLS verification
    MaxRedirects        types.Int64   // Max redirects to follow (default: 10)
    AcceptedStatusCodes types.List    // Accepted HTTP status codes (default: ["200-299"])
    ProxyID             types.Int64   // Proxy to use for requests
    HTTPBodyEncoding    types.String  // Body encoding (default: "json")
    Body                types.String  // Request body
    Headers             types.String  // Request headers (JSON format)
    AuthMethod          types.String  // "", "basic", "ntlm", "mtls", "oauth2-cc"

    // Basic Auth
    BasicAuthUser       types.String
    BasicAuthPass       types.String

    // NTLM Auth
    AuthDomain          types.String
    AuthWorkstation     types.String

    // mTLS
    TLSCert             types.String  // Client certificate
    TLSKey              types.String  // Client private key
    TLSCa               types.String  // CA certificate

    // OAuth2 Client Credentials
    OAuthAuthMethod     types.String  // "client_secret_basic" or "client_secret_post"
    OAuthTokenURL       types.String
    OAuthClientID       types.String
    OAuthClientSecret   types.String
    OAuthScopes         types.String

    CacheBust           types.Bool    // Add cache-busting query param
}
```

**Helper Function**: `withHTTPMonitorBaseAttributes(attrs map[string]schema.Attribute)`

Each HTTP attribute has a dedicated getter:

- `httpURLAttribute()`, `httpTimeoutAttribute()`, `httpMethodAttribute()`, etc.
- Allows fine-grained control over individual attribute configuration

### NotificationBaseModel ([resource_notification_base.go](resource_notification_base.go))

Common fields for ALL notification types:

```go
type NotificationBaseModel struct {
    ID            types.Int64  // Computed
    Name          types.String // Required: Notification name
    IsDefault     types.Bool   // Default notification for new monitors (default: false)
    ApplyExisting types.Bool   // Attach to existing monitors once, see below (default: false)
}
```

There is deliberately no `is_active` attribute: Uptime Kuma ignores the value, so Create and Update
always send `IsActive: true`. New notification resources do the same.

`apply_existing` is a one-time action that Uptime Kuma 2.x does not store (`Notification.save`
clears it, so it always reads back `false`; 1.23 persisted it), so a notification's Read keeps the
state value with `applyExistingFromState(data.ApplyExisting)` (`false` after an import), and Update
sends the value returned by `applyExistingOnUpdate(ctx, req, &resp.Diagnostics)`: `true` only when
the plan changes it from `false` to `true`. Sending the planned value on every Update would attach
the notification to every monitor again on any unrelated change. Because an import starts at
`false`, the first apply of a configuration with `true` after an import attaches the notification
to all monitors. New notification resources do the same, and so does `uptimekuma_proxy`, whose
`apply_existing` sets the proxy on every monitor (`TestAccProxyResourceApplyExisting`).

**Helper Function**: `withNotificationBaseAttributes(attrs map[string]schema.Attribute)` ([resource_notification_base.go](resource_notification_base.go))

**Usage Pattern**:

```go
type NotificationSlackResourceModel struct {
    NotificationBaseModel  // Embedded
    WebhookURL    types.String
    Username      types.String
    IconEmoji     types.String
    Channel       types.String
    // ... type-specific fields
}

func (r *NotificationSlackResource) Schema(...) {
    resp.Schema = schema.Schema{
        Attributes: withNotificationBaseAttributes(map[string]schema.Attribute{
            "webhook_url": schema.StringAttribute{Required: true},
            // ... type-specific fields
        }),
    }
}
```

### Status Page Models ([resource_status_page.go](resource_status_page.go))

Status pages support nested groups and monitors:

```go
type StatusPageResourceModel struct {
    ID                    types.Int64
    Slug                  types.String  // Immutable (RequiresReplace)
    Title                 types.String
    Description           types.String
    Icon                  types.String
    Theme                 types.String
    Published             types.Bool    // Deprecated, read from the server
    ShowTags              types.Bool
    DomainNameList        types.List
    GoogleAnalyticsID     types.String  // Deprecated, use AnalyticsType/AnalyticsID
    AnalyticsType         types.String
    AnalyticsID           types.String
    AnalyticsScriptURL    types.String
    CustomCSS             types.String
    FooterText            types.String
    ShowPoweredBy         types.Bool
    ShowCertificateExpiry types.Bool
    PublicGroupList       types.List    // List of PublicGroupModel
}

type PublicGroupModel struct {
    ID          types.Int64
    Name        types.String
    Weight      types.Int64   // Display order
    MonitorList types.List    // List of PublicMonitorModel
}

type PublicMonitorModel struct {
    ID      types.Int64
    SendURL types.Bool        // Show URL in status page
    URL     types.String      // Custom clickable URL, overriding the monitor's own check URL
}
```

**`published`** is deprecated: on both 2.x and 3.x, Uptime Kuma's `saveStatusPage` never writes it
and no route checks it, so every status page is public (the "Can fetch only if published" comment
in `status-page-router.js` is stale). Read sets it from the server, `UseStateForUnknown` keeps it
known on update, and `validateStatusPagePublished` rejects `published = false` (#520). Only a page
migrated from Uptime Kuma 1.x can hold `false`; without import support this resource never manages
one. Read also refreshes `show_tags`, `show_powered_by` and `show_certificate_expiry`, which the
server does store.

**Important**: Status pages were subject to perpetual diff bug (fixed in v0.1.6).
See [Status Page Helpers](#status-page-helpers) section below.

## Helper Functions

### Monitor Helpers

[resource_monitor_helpers.go](resource_monitor_helpers.go)

```go
// Convert Terraform types.String to Go *string (nil if null/unknown)
func strToPtr(s types.String) *string

// Convert Go *string to Terraform types.String (null if nil)
func ptrToTypes(s *string) types.String

// Same conversions for the other scalar types
func float64ToPtr(v types.Float64) *float64
func float64PtrToTypes(v *float64) types.Float64
func int64ToPtr(v types.Int64) *int64
func int64PtrToTypes(v *int64) types.Int64
func boolToPtr(v types.Bool) *bool
func boolPtrToTypes(v *bool) types.Bool

// Confirm a failed monitor read against Uptime Kuma's monitor list before
// dropping the monitor from state; see client_errors.go's removeOnServerMiss
// (monitors look twice instead of resyncing, see monitorExists).
func removeMonitorOnServerMiss(ctx, client, err, id, name, resp)

// Drop a monitor whose server-side type no longer matches this resource, warning
// rather than only logging. Reports false for an empty or matching type.
func monitorTypeDrifted(ctx, id, managed, actual, resp) bool

// Read a resource's timeout, substituting the schema default (with a warning
// diagnostic) when the response carries none.
func timeoutValueOrDefault(ctx, id, timeout, fallback, monitorType, diags) types.Float64
```

The `timeout` schema attribute of every monitor resource comes from
`monitorTimeoutAttribute()` in [resource_monitor_base.go](resource_monitor_base.go);
pass the same default to it and to `timeoutValueOrDefault()`.

The `ip_family` attribute of the HTTP, keyword and json-query monitors comes from
`ipFamilyAttribute()` in [monitor_ip_family.go](monitor_ip_family.go) (default `auto`).
Convert with `ipFamilyToAPI()` / `ipFamilyFromAPI(apiValue, prior, fallback)`: the server
stores the automatic selection as null, so pass the resource's schema default as
`fallback` (`ipFamilyAuto`, or `""` for globalping, which accepts both spellings).

Nil means SQL NULL for nullable columns, which is how Uptime Kuma is told to
apply a check's own fallback. Modelling such a fallback as a Terraform default
instead causes a perpetual diff, because the server reads the column back as
null rather than as the fallback value.

**Usage**: Converting between Terraform's type system and Go's pointer-based optionals.

### Tag Handling

Tags are added via separate API calls after monitor creation (not part of monitor creation request).

**Create Pattern** ([resource_monitor_base.go](resource_monitor_base.go)):

```go
func handleMonitorTagsCreate(ctx context.Context, client *kuma.Client, monitorID int64, tags []MonitorTagModel, diags *diag.Diagnostics)
```

Iterates through tags and calls `client.AddMonitorTag(ctx, tagID, monitorID, value)` for each.

**Read Pattern**:

```go
func handleMonitorTagsRead(ctx context.Context, monitorTags []tag.MonitorTag, stateTags types.Set, diags *diag.Diagnostics) types.Set
```

Converts API tag list to Terraform `types.Set` of `MonitorTagModel`. When the API returns no tags, a
null or unknown `stateTags` is returned as is, any other value becomes an empty set.

### Data Source Helpers

[datasource_monitor_helpers.go](datasource_monitor_helpers.go)

```go
// Find monitor by name and type, looking twice before a miss; nil with an error in
// diags on a miss or an ambiguous name
func findMonitorByName(ctx context.Context, client monitorLister, name string, monitorType string, diags *diag.Diagnostics) monitor.Monitor

// Validate that id or name is provided. Both may be set; the lookup then goes by id
func validateMonitorDataSourceInput(resp *datasource.ReadResponse, idValue types.Int64, nameValue types.String) bool

// Guard GetMonitorAs, which unmarshals a monitor of any type into the target without complaint
func monitorTypeMatches(diags *diag.Diagnostics, id int64, actual string, want string) bool

// Reject a configured name that contradicts the entity an id lookup resolved to
func dataSourceNameMatches(diags *diag.Diagnostics, kind string, id int64, configured types.String, actual string) bool
```

Every monitor and notification `readByID` calls `dataSourceNameMatches()` before it
overwrites `data.Name`, and every monitor `readByID` calls `monitorTypeMatches()` first. A
new monitor or notification data source must do the same: without them `id` silently wins
over a conflicting `name`, and a monitor of another type decodes into plausible-looking
values, empty or borrowed from a same-named field. `TestDataSourceReadByIDGuards` scans the
source files for both calls. The Docker host, maintenance and tag data sources do not make
the name check; there `id` still wins silently.

Similar helpers exist for notifications:

- `findNotificationByName()`
- `readNotificationByID()` / `readNotificationWithResync()`
- `validateNotificationDataSourceInput()`

The type check lives inside `readNotificationByID()`, so there is no notification
counterpart to `monitorTypeMatches()`; `dataSourceNameMatches()` is shared and called with
kind `"Notification"`.

**Cache-backed lookups must resync before reporting a miss.** The notification,
proxy, Docker host, maintenance-list and status-page-list getters all serve from
the client's local state cache, which Uptime Kuma refreshes by broadcasting a
whole list. The client confirms creates and deletes against that cache, but an
edit changes no property it can be checked against and so waits for the
broadcast by name alone, a create whose broadcast never arrived is adopted by
`createdWithoutEvent()` with the cache still lacking it, and a status page write
waits for no broadcast at all. With several writes in flight over the one
connection a provider holds, the cache can therefore briefly lack a resource the
server already has. Use [client_errors.go](client_errors.go):

- `readWithResync()` - a getter of the form `func(ctx, id) (T, error)` that
  reports a miss as `kuma.ErrNotFound`
- `findWithResync()` - a whole-list getter, searched by whatever key suits the
  caller, including an ID (see [data_source_status_page.go](data_source_status_page.go))

Both force one `client.Resync()` before a miss is believed, provided the client can resync at all
(`canResync`): a 2.x client needs a session token for that, a 3.x client (`AuthScheme() ==
kuma.AuthSchemeHTTP`) always can, because a resync there reconnects with the cookie, the API key
(whose client holds no session token) or nothing on a server with authentication disabled. The `find` closure
must report a failure as an error, never as a miss: only a miss is worth a
resync, and only a miss may be shown to the user as a resource that does not
exist.

**Then report the miss with `reportMiss()`, or `removeOnMiss()` in a resource
read.** A successful resync does not refresh every list. The client waits for
`monitorList`, `notificationList` and `statusPageList`, but gives
`maintenanceList`, `proxyList` and `dockerHostList` only a short grace period,
and drops from that wait any list the server did not send when the connection
was made. A miss in one of those can therefore mean the server never sent the
list at all - a reverse proxy dropping the socket.io event, or a version that
does not emit it - so both helpers take the list event behind the lookup and say
so rather than flatly reporting the resource as absent. `removeOnMiss()` also
refuses to drop the resource from state in that case, because doing so would
make the next apply create a duplicate. It refuses for the same reason when the
provider holds no session token: `resyncCache()` then skips the resync, so the
miss was never checked against fresh data and a live resource looks exactly like
a deleted one. `reportMiss()` says the same thing for a data source, which has
no state to protect and so still reports an error - but names which of the two
cases it is, so the two helpers never give different accounts of one lookup.
`resyncCache()` itself stays silent, leaving both to describe the miss once.

**A write that fails with `kuma.ErrUpdateEventTimeout` took effect.** The client
acknowledges the command and then waits for the event that carries the change;
when only the event is lost it says so with that sentinel, which its write
methods document as "was created" / "was updated" / "was deleted". Reporting it
as a plain error would leave a created resource out of state, keep the prior
values for an update the server already applied, or fail a destroy that
succeeded. Route every write through the helpers in
[client_errors.go](client_errors.go) instead:

- `createdWithoutEvent()` - adopts the ID the server assigned
- `updatedWithoutEvent()` - tells the caller to carry on to `resp.State.Set()`
- `deletedWithoutEvent()` - lets the framework drop the resource from state
- `updateLanded()` - the same warning for a caller that reports the failure
  itself, e.g. `handleMonitorActiveStateCreate()`

All three of the first form return false only for a write that genuinely
failed, and all three take a nil error as a success, so a caller may hand them
every outcome.

Each one warns rather than errors when the write landed. The rule for whether a
write needs them is how it goes out: only `syncEmitWithUpdateEvent` /
`syncEmitWithConfirmedUpdateEvent` can produce the sentinel, which covers the
monitor, notification, proxy, Docker host and maintenance writes. Every tag
write (`CreateTag`, `UpdateTag`, `DeleteTag`, `AddMonitorTag`,
`DeleteMonitorTagWithValue`), both maintenance link setters
(`SetMonitorMaintenance`, `SetMaintenanceStatusPage`), `SetSettings` and every
status page write go out as a plain `syncEmit` and need none of this.

The helpers take the `resyncer` interface rather than `*kuma.Client`, so they
are unit-testable; see [client_errors_test.go](client_errors_test.go).

`GetTag` needs none of this: it asks the server and filters the live response, so
its `kuma.ErrNotFound` is about a tag that is genuinely absent rather than a cache
that is behind. `GetTags` returns every tag and produces no sentinel at all.
`GetMonitorTags` and `GetTagMonitors` are cache-backed like the list above, but the
provider does not use them today.

**`GetMonitors` waits for the list, not the ack.** Since go-uptime-kuma-client
v0.6.2 it emits `getMonitorList` and returns on the first `monitorList` broadcast
applied after that, holding the exclusive side of the `monitorList` lock
throughout. This client's other `GetMonitors` calls and its monitor writes,
monitor-tag writes included, take the same lock, so none of them can interleave
with it (see [issue #430](https://github.com/breml/terraform-provider-uptimekuma/issues/430)).
The broadcast is matched by name alone, though. A `monitorList` that `GetMonitors`
did not request - from this client's `Resync`, from a proxy saved with
`apply_existing`, or from another session of the same user - can arrive first, and
`GetMonitors` then returns that list, which may predate the request. A list that
never arrives is an error (wrapping `kuma.ErrUpdateEventTimeout` when the ack came
but the broadcast did not), never the stale cache.

Besides `GetTag` and `GetIncident`, the getters that read the ack itself are
`GetMonitor`/`GetMonitorAs`, `GetMaintenance` and `GetStatusPage`. So the getters
fall into three tiers, and `GetMonitors` into none of them:

| getter | miss arrives as | use |
| --- | --- | --- |
| `GetNotification`, `GetProxy`, `GetDockerHost`, and the cache-backed lists other than `GetMonitors` | `kuma.ErrNotFound` or an empty list | `readWithResync` / `findWithResync`, then `removeOnMiss` / `reportMiss` |
| `GetMonitor`, `GetMonitorAs`, `GetMaintenance`, `GetStatusPage` | the server's or the client's prose | `suspectedNotFound`, then `removeOnServerMiss` |
| `GetTag`, `GetIncident` | `kuma.ErrNotFound` from a live response | `errors.Is` directly, no resync |

`GetMonitors` has two uses of its own. `monitorExists` is the veto
`removeMonitorOnServerMiss` hands to `removeOnServerMissWithoutResync` (the second
row, minus the resync): on a miss it calls `GetMonitors` a second time instead of
resyncing, because `Resync` takes no list lock and so sends one of the unordered
broadcasts above itself, and costs a login. `findMonitorByName`
([datasource_monitor_helpers.go](datasource_monitor_helpers.go)) looks twice the
same way before it reports a miss. Do not copy that pattern to the other
cache-backed lists, whose getters still read the cache without asking, so a second
look would read the same stale cache.

**`removeOnServerMiss()` is not `removeOnMiss()`, and the difference is which way
the burden of proof runs.** `removeOnMiss` has only a cache miss to go on, so it
refuses to act on one it could not verify - a list the server never sent, or a
provider with no session token and therefore no way to resync. `removeOnServerMiss`
starts from a server-backed getter that has *already* answered that the resource
is gone, and asks the list only whether it can overturn that. A hit keeps the
resource and reports the read failure; an absence removes it; a check that fails
outright reports both errors and keeps it. It therefore consults neither
`MissingReadyEvents` nor the session token: `username`/`password` are optional,
and refusing would leave every credential-less provider unable to detect an
external deletion at all. An unrefreshed list does not condemn a resource - the
read error already did - it merely fails to save it.

How much the veto is worth therefore depends on the list, and
[client_errors.go](client_errors.go) has the full account: `GetMonitors` asks the
server, `GetMaintenances` only reads a cache that stays empty for good on a server
that never sends `maintenanceList`, and `GetStatusPages` reads a cache that
`Client.New` refuses to start without. It also names the two things the veto cannot
rule out. The first is a superseded broadcast that drops a resource created after
the snapshot it carries. For monitors this narrows to an unrequested `monitorList`
(from `Resync`, a proxy saved with `apply_existing`, or another session) arriving
ahead of both looks (#430). The second is a hit on a deletion whose
broadcast has not landed yet, which neither check looks at twice. Both are
accepted deliberately, because a false absence costs a duplicate resource and a false
presence only costs an error.

List-all data sources (`uptimekuma_maintenances`) are deliberately exempt. A
stale cache costs them a silently short list rather than a miss, so there is
nothing to hang a resync on, and resyncing on every read would mean a login per
read on the shared pooled connection.

### Status Page Helpers

[status_page_helpers.go](status_page_helpers.go)

**Critical fix for v0.1.6**: Status pages had a perpetual diff issue where unknown group/monitor IDs caused Terraform to
think state differed from config on every plan.

**Solution**: `convertUnknownIDsToNull()` function family

```go
// Main entry point: converts all unknown IDs to null in group list
func convertUnknownIDsToNull(ctx context.Context, groupList types.List, diags *diag.Diagnostics) types.List

// Internal helpers
func deserializeGroupsForConversion(ctx context.Context, groupList types.List, diags *diag.Diagnostics) []PublicGroupModel
func convertGroupsUnknownToNull(groups []PublicGroupModel) []PublicGroupModel
func convertMonitorListUnknownToNull(monitors []PublicMonitorModel) []PublicMonitorModel
func buildGroupListFromModels(ctx context.Context, groups []PublicGroupModel, diags *diag.Diagnostics) types.List

// Null list constructors (with proper types)
func nullGroupList() types.List
func nullMonitorList() types.List

// Type definitions for nested objects
func groupListAttrType() attr.Type
func monitorListAttrType() attr.Type
```

**Usage** (in Create/Update handlers):

```go
// After creating/updating status page
data.PublicGroupList = convertUnknownIDsToNull(ctx, data.PublicGroupList, &resp.Diagnostics)
resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
```

This ensures Terraform sees explicit nulls instead of unknowns, preventing false diff detection.

### Write-only Secrets

[write_only.go](write_only.go)

An attribute that holds a real secret should offer a write-only alternative (Terraform 1.11 /
OpenTofu 1.11), so the secret never reaches plan or state:

- `<name>` - the existing attribute, still stored in state
- `<name>_wo` - write-only: sent to Uptime Kuma on create and on any update, but never stored
- `<name>_wo_version` - stored stand-in; a change to it triggers the update that sends
  `<name>_wo`, because a change to a write-only value alone produces no diff

```go
// Schema: after resp.Schema is built
resp.Schema.Attributes = withWriteOnlySecret(resp.Schema.Attributes, "api_key", "API key")

// Create/Update: before the HasError check that precedes the client call
APIKey: writeOnlyOrPlan(ctx, req.Config, "api_key", data.APIKey, &resp.Diagnostics),

// Read/populate: never refresh the secret while the write-only variant is in use
if data.APIKeyWOVersion.IsNull() {
    data.APIKey = types.StringValue(apiObject.APIKey)
}
```

- `withWriteOnlySecret()` adds `<name>_wo` and `<name>_wo_version` (each requires the other)
  and adjusts `<name>`: a `Required` attribute becomes `Optional` with `ExactlyOneOf`, an
  `Optional` one gets `ConflictsWith`. `<name>_wo` inherits the validators of `<name>`. It
  panics on a missing or non-string attribute; `TestResourceSchemasValidate` builds and
  validates every resource schema, so such a mistake fails `task test`.
- `writeOnlyOrPlan()` returns `<name>_wo` from the configuration, or else the plan value.
  `writeOnlyOrPlanValue()` returns a `types.String`, for API fields that tell an unset secret
  from an empty one (`strToPtr(writeOnlyOrPlanValue(...))`).
- The model gets `<Field>WO` and `<Field>WOVersion` fields. `<Field>WO` is always null outside
  the configuration: only `req.Config` carries a write-only value, never the plan or state.
- Never copy the resolved secret into the model that becomes state. Where a `build...()`
  helper takes the model, resolve the secrets after it in an `applyWriteOnlySecrets()` method
  on the model (see the SFTP, MQTT and RADIUS monitors and `MonitorHTTPBaseModel`).
- A `Computed` secret without a default (settings `steam_api_key`) gets the
  `writeOnlyComputedPlan` plan modifier. It plans null rather than the prior value while
  `<name>_wo_version` is set, and unknown when the configuration drops a
  `<name>_wo_version` that the state holds, so that Read may refresh the secret again.
- A `ValidateConfig` that checks a secret must accept `<name>_wo` in its place (see
  `validateSFTPCredentials()`).
- Import has no `<name>_wo_version` to go by, so a Read that refreshes the secret stores the
  server's value in `<name>` until the next apply with `<name>_wo` set. The generated
  attribute description says so.

**What counts as a secret**: passwords, tokens, API keys, shared secrets, private keys,
connection strings with credentials, and webhook URLs whose path is the credential. Not:
logins, usernames and account IDs, device or subscription identifiers, public keys and
certificates, plain server base URLs, and server-generated values such as the push monitor's
`push_token` (a write-only attribute cannot be `Computed`). The generic
`uptimekuma_notification.config` is a whole JSON blob and has no write-only variant.

**Testing**: [write_only_acc_test.go](write_only_acc_test.go) holds the shared acceptance
helper. A resource test describes its secrets in a `writeOnlyTestCase` and passes
`testAccWriteOnlyTestCase()` to `resource.ParallelTest` (or `resource.Test` for the
non-parallel files listed under [Test Parallelism](#test-parallelism)). The case creates the
resource with `<name>_wo`, checks that state holds neither the secret nor `<name>_wo`, that a
changed write-only value alone plans nothing, and that a version bump sends it, reading the
secret back from Uptime Kuma with `notificationSecrets()` or `monitorSecrets()`. It ends by
importing the resource and checking that every secret holds the server's value, except those
named in `importOmits` (Read never refreshes them). Use `writeOnlyAttrLines()` for the HCL;
`writeOnlyTestSecret()` gives an attribute named `*url` a URL value, so URL validators pass. A
notification adds an entry to the table test in
[write_only_notifications_test.go](write_only_notifications_test.go), which runs
`testAccNotificationWriteOnly()`; monitors use `testAccMonitorWriteOnly()` in
[write_only_monitors_test.go](write_only_monitors_test.go). The full set of transitions and the
validators are covered once, in `TestAccNotificationSMTPResourcePasswordWO`. Every write-only test needs
Terraform 1.11 or later and is skipped below. Locally, point `TF_ACC_TERRAFORM_PATH` at a
Terraform 1.11+ binary. Do not use `TF_ACC_TERRAFORM_VERSION` for a parallel run: every test
then downloads its own copy, and a run aborts on `text file busy`.

## Resource Lifecycle Patterns

### Generic Resource Structure

```go
type {Type}Resource struct {
    client *kuma.Client  // Set during Configure()
}

type {Type}ResourceModel struct {
    // Embedded base model (if applicable)
    MonitorBaseModel       // For monitors
    NotificationBaseModel  // For notifications

    // Type-specific fields
    SpecificField1 types.String
    SpecificField2 types.Int64
    // ...
}
```

### Metadata

```go
func (r *{Type}Resource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
    resp.TypeName = req.ProviderTypeName + "_{resource_name}"
}
```

### Schema

```go
func (r *{Type}Resource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
    resp.Schema = schema.Schema{
        MarkdownDescription: "...",
        Attributes: withBaseAttributes(map[string]schema.Attribute{
            "field1": schema.StringAttribute{Required: true},
            "field2": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(10)},
        }),
    }
}
```

**Plan Modifiers**:

- `int64planmodifier.UseStateForUnknown()` - For computed IDs
- `stringplanmodifier.RequiresReplace()` - For immutable fields (e.g., status page slug)

**Defaults**:

- `int64default.StaticInt64(value)`
- `booldefault.StaticBool(value)`
- `stringdefault.StaticString(value)`

### Configure

```go
func (r *{Type}Resource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
    if req.ProviderData == nil {
        return
    }

    client, ok := req.ProviderData.(*kuma.Client)
    if !ok {
        resp.Diagnostics.AddError(
            "Unexpected Resource Configure Type",
            fmt.Sprintf("Expected *kuma.Client, got: %T", req.ProviderData),
        )
        return
    }

    r.client = client
}
```

### Create

```go
func (r *{Type}Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
    var data {Type}ResourceModel

    // 1. Read plan
    resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
    if resp.Diagnostics.HasError() {
        return
    }

    // 2. Build API object from Terraform model
    apiObject := buildAPIObject(ctx, &data, &resp.Diagnostics)
    if resp.Diagnostics.HasError() {
        return
    }

    // 3. Call API
    id, err := r.client.CreateResource(ctx, apiObject)
    if err != nil {
        resp.Diagnostics.AddError("Create failed", fmt.Sprintf("Error: %s", err.Error()))
        return
    }

    // 4. Update state with computed values
    data.ID = types.Int64Value(id)

    // 5. Handle tags if monitor (separate API calls)
    if monitor && hasTags {
        handleMonitorTagsCreate(ctx, r.client, id, data.Tags, &resp.Diagnostics)
    }

    // 6. Handle status page groups if applicable
    if statusPage {
        data.PublicGroupList = convertUnknownIDsToNull(ctx, data.PublicGroupList, &resp.Diagnostics)
    }

    // 7. Save state
    resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
```

### Read

```go
func (r *{Type}Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
    var data {Type}ResourceModel

    // 1. Read current state
    resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
    if resp.Diagnostics.HasError() {
        return
    }

    // 2. Call API to get current resource
    id := data.ID.ValueInt64()

    // For monitors (polymorphic)
    var apiObject MonitorType
    err := r.client.GetMonitorAs(ctx, id, &apiObject)

    // For notifications (type erasure)
    baseNotification, err := r.client.GetNotification(ctx, id)

    // 3. Handle 404 (resource deleted externally). A cache-backed getter -
    //    GetNotification, GetProxy, GetDockerHost - reports the miss through
    //    readWithResync/findWithResync instead, and the miss goes to
    //    removeOnMiss rather than to RemoveResource directly. A server-backed
    //    getter reports it in the server's own words, which is a suspicion and
    //    never a verdict, so it goes to removeOnServerMiss: a hit in the list
    //    vetoes the removal, an absence confirms it, a check that cannot answer
    //    leaves the server's verdict standing, and a failed check errors.
    if err != nil {
        removeMonitorOnServerMiss(ctx, r.client, err, id, "HTTP monitor", resp)
        return
    }

    // 3a. Monitors only: the read may have succeeded on a monitor that is no
    //     longer of this resource's type. That is drift the server states rather
    //     than a miss the provider guesses, so the resource is dropped from state
    //     for Terraform to replace - but with a warning, because the monitor now
    //     at that ID stops being managed by anything.
    if monitorTypeDrifted(ctx, id, apiObject.Type(), apiObject.Base.Type(), resp) {
        return
    }

    // 4. Map API object to Terraform model
    // Keep non-sensitive computed values from state if not returned by API.
    // Skip a secret while its <name>_wo_version is set, see Write-only Secrets.
    mapAPIToModel(ctx, apiObject, &data, &resp.Diagnostics)

    // 5. Save state
    resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
```

### Update

```go
func (r *{Type}Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
    var data {Type}ResourceModel

    // 1. Read plan
    resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
    if resp.Diagnostics.HasError() {
        return
    }

    // 2. Build API object
    apiObject := buildAPIObject(ctx, &data, &resp.Diagnostics)
    if resp.Diagnostics.HasError() {
        return
    }

    // 3. Call API. A lost update event means the server applied the write, so
    //    the caller must carry on to resp.State.Set rather than report it.
    err := r.client.UpdateResource(ctx, apiObject)
    if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "Update failed") {
        return
    }

    // 4. Handle post-update operations (tags, status page groups, etc.)
    // ...

    // 5. Save state
    resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
```

### Delete

```go
func (r *{Type}Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
    var data {Type}ResourceModel

    // 1. Read current state
    resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
    if resp.Diagnostics.HasError() {
        return
    }

    // 2. Call API. deletedWithoutEvent reports nothing for a nil error, and
    //    warns rather than fails when only the confirming event was lost. It
    //    returns false for a genuine failure; a Delete with work left after
    //    the call must guard on that rather than on resp.Diagnostics.HasError().
    id := data.ID.ValueInt64()
    err := r.client.DeleteResource(ctx, id)
    deletedWithoutEvent(&resp.Diagnostics, err, "Delete failed")

    // 3. State automatically removed by Terraform
}
```

### ImportState (Optional)

```go
func (r *{Type}Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
    // Parse import ID (usually just the resource ID)
    id, err := strconv.ParseInt(req.ID, 10, 64)
    if err != nil {
        resp.Diagnostics.AddError("Import failed", fmt.Sprintf("Invalid ID format: %s", err.Error()))
        return
    }

    // Set ID in state
    resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)

    // Terraform will automatically call Read() to populate remaining fields
}
```

## State Management Patterns

### resp.Diagnostics Pattern

**Never use direct returns** when errors occur. Always add to diagnostics:

```go
// Bad
if err != nil {
    return err
}

// Good
if err != nil {
    resp.Diagnostics.AddError("Operation failed", err.Error())
    return
}
```

**Early return after diagnostics**:

```go
resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
if resp.Diagnostics.HasError() {
    return  // Don't proceed if there are errors
}
```

### Error Wrapping

All errors from external packages must be wrapped:

```go
if err != nil {
    return fmt.Errorf("create monitor: %w", err)
}
```

### Sentinel Error Handling

```go
import "errors"

// A cache-backed getter, read through readWithResync so the miss is checked
// against a refreshed list before it is believed.
notification, found, err := readWithResync(ctx, r.client, id, r.client.GetNotification)
if err != nil {
    resp.Diagnostics.AddError("failed to read notification", err.Error())
    return
}

if !found {
    // Removes the resource, or reports why the miss could not be trusted.
    removeOnMiss(ctx, r.client, notificationListEvent, "notification", resp)
    return
}
```

A bare `errors.Is(err, kuma.ErrNotFound)` on a monitor getter is *not* the pattern:
`GetMonitor`/`GetMonitorAs` never produce that sentinel, so the branch would be dead
(see the end of this section).

Only seven getters produce `kuma.ErrNotFound`: `GetNotification`, `GetProxy`,
`GetTag`, `GetIncident`, `GetIncidentHistory`, `GetMonitorTags` and
`GetDockerHost`. Four of those serve from the cache; `GetTag`, `GetIncident` and
`GetIncidentHistory` (which `GetIncident` wraps) are the odd ones out, reading a
live server response, so they return the sentinel without being cache-backed and
must *not* be routed through `readWithResync` / `removeOnMiss` - doing so would
resync on every read and refuse to drop a genuinely deleted tag or incident from
state.

Every other getter asks the server, which reports a missing resource as an
unwrapped `fmt.Errorf("%s: %s", ...)` carrying the server's own message, or as
the client's own "not found in response" for an ack that reported success and
then carried nothing.

**Matching that text is a suspicion, never a verdict.** `suspectedNotFound()`
([client_errors.go](client_errors.go)) is all the matching there is, and the
strings it looks for are not the provider's to rely on: `Cannot read properties
of null` is a generic Node.js `TypeError` that Uptime Kuma emits just as readily
for a server-side fault on a monitor that exists - a null column in a joined
record, a partially migrated row - and the ack carries a `msgI18n` flag that
lets the server send an untranslated key instead of prose, which only the
client's login path looks at.

So a suspicion must be confirmed before it is acted on. `removeOnServerMiss()`
does that, and every resource read on a server-backed getter goes through it
(monitors via the `removeMonitorOnServerMiss` wrapper). Believing the match
unchecked is what
[issue #409](https://github.com/breml/terraform-provider-uptimekuma/issues/409)
was: a live monitor silently dropped from state, recreated as a duplicate on the
next apply.

A write never produces `kuma.ErrNotFound` either, except the incident writes
that go through the client's `incidentEmit` (`PostIncident`, `EditIncident`,
`DeleteIncident`, `ResolveIncident`; not `UnpinIncident`, which uses plain
`syncEmit`). `incidentEmit` maps the server's "slug is not found" and "Incident
not found or access denied" to the sentinel; `PostIncident` returns it only for
an unknown slug, because posting an unknown incident ID creates a new incident.
So an `errors.Is(err, kuma.ErrNotFound)` branch on anything but those getters
and incident writes is dead code that reads as an idempotency guarantee the
provider does not have.

### List/Nested Object Handling

**Creating Lists**:

```go
listValue, diags := types.ListValueFrom(ctx, types.StringType, []string{"val1", "val2"})
resp.Diagnostics.Append(diags...)
data.StringList = listValue
```

**Reading Lists**:

```go
var stringSlice []string
diags := data.StringList.ElementsAs(ctx, &stringSlice, false)
resp.Diagnostics.Append(diags...)
```

**Nested Objects**:

```go
// Define type
tagsAttrType := types.ObjectType{
    AttrTypes: map[string]attr.Type{
        "tag_id": types.Int64Type,
        "value":  types.StringType,
    },
}

// Create list of objects
listValue, diags := types.ListValueFrom(ctx, tagsAttrType, tagModels)
```

### Unknown vs Null

- **Unknown**: Value not yet known (during plan phase)
- **Null**: Explicitly no value

**Perpetual Diff Issue**: Unknowns in nested objects cause Terraform to think state differs from config. Solution:
convert unknowns to nulls after Create/Update (see [Status Page Helpers](#status-page-helpers)).

## Client Integration Patterns

### Monitor Operations

```go
// Create monitor (returns ID)
id, err := r.client.CreateMonitor(ctx, &monitor)

// Read monitor (polymorphic - use .As() for specific type)
var httpMonitor kuma.MonitorHTTP
err := r.client.GetMonitorAs(ctx, id, &httpMonitor)

// Update monitor
err := r.client.UpdateMonitor(ctx, monitor)

// Delete monitor
err := r.client.DeleteMonitor(ctx, id)

// Get all monitors
monitors, err := r.client.GetMonitors(ctx)
```

### Notification Operations

```go
// Create notification (returns ID)
id, err := r.client.CreateNotification(ctx, notification)

// Read notification (returns base notification)
baseNotification, err := r.client.GetNotification(ctx, id)

// Update notification
err := r.client.UpdateNotification(ctx, notification)

// Delete notification
err := r.client.DeleteNotification(ctx, id)

// Get all notifications
notifications, err := r.client.GetNotifications(ctx)
```

### Tag Operations

```go
// Add tag to monitor (returns tag assignment, ignore return value usually)
_, err := r.client.AddMonitorTag(ctx, tagID, monitorID, value)

// Tags are included in monitor response during Read
```

## Testing Infrastructure

### Test Setup ([main_test.go](main_test.go))

**TestMain Lifecycle**:

1. Check `TF_ACC` environment variable (the container is only started when it is set)
2. Create Docker pool and ping daemon
3. Run the Uptime Kuma container with `AutoRemove`, publishing its port 3001 on a random
   host port. The image is `UPTIME_KUMA_IMAGE` if set (CI also runs
   `louislam/uptime-kuma:3.0.0-beta.4` and `louislam/uptime-kuma:nightly3`), otherwise
   `defaultKumaImage` (`louislam/uptime-kuma:2.5.13`).
   `UPTIME_KUMA_DISABLE_LEAK_PWD_CHECK=1` keeps a 3.x server from checking the test password
   against Have I Been Pwned. A 3.x-only test starts with `testAccSkipBelowKumaMajor(t, 3)`,
   which waits for `outOfBandClient.ServerVersion()` (the server sends it after the login)
4. Register the cleanup before connecting, so the container is purged even if the
   connection below never succeeds
5. Connect with `pool.Retry` (exponential backoff, up to dockertest's default 1 minute).
   This first connection runs autosetup, which creates the admin user
6. Keep that connection as `outOfBandClient` rather than closing it, see below. On 3.x its setup
   normally signs in twice. Apart from that, the suite only signs in on this server to open the
   pooled provider connection: once, and again after a test that closes it (`testAccIsolatePool`).
   A 3.x server allows three sign-ins per ten seconds per address, so do not add per-test logins
   here. `TestAccProviderLogin`, which needs more of them, runs a server of its own
7. Run all tests (provider creates its own pooled connection, shared across tests except
   those that call `testAccIsolatePool`)
8. Cleanup: disconnect `outOfBandClient`, close the pool, purge the container

There is deliberately no `container.Expire`: dockertest implements it as an immediate
`docker stop` request rather than one that fires after the period has passed, so it was
never the safety net it looked like. See the comment in
[main_test.go](main_test.go) for the details. The deferred purge is the real cleanup.

**Global Variables** (used by all tests):

```go
const (
    username = "admin"
    password = "Kuma-Test-8f4Q2xR9p"  // throwaway credentials for the test container
)

var (
    endpoint        string       // e.g., "http://localhost:32768"
    outOfBandClient *kuma.Client // see below
)
```

`kumaContainer` is the dockertest container, for a test that has to reach the server by other
means than the client: `TestAccProviderAPIKey` runs a `node -e` script inside it, on the image's
own `socket.io-client` (`runAPIKeyScript`, called by `testAccEnableAPIKey`), to enable "API and MCP"
and create an API key (the `addAPIKey` socket event) with the session cookie of `outOfBandClient`,
which costs no sign-in. The client keeps those helpers test-only and
has no generic emit. The test is not parallel, because the setting is server-wide and the pool holds
one connection that refuses any other configuration: `testAccIsolatePool` closes the pooled
connection before and after it. The cleanup that turns "API and MCP" off and revokes the key
(the `deleteAPIKey` socket event) is registered before enabling. A step deletes a notification out of band, so its
Read resyncs through the API key reconnect and the plan recreates it. Its last steps write
`uptimekuma_settings` without a password and reset it: Uptime Kuma checks the password of a settings
write only when it turns `disableAuth` on, which the client never sends. On 2.x it asserts the
`kuma.ErrAPIKeyUnsupported` diagnostic instead.

`TestAccProviderLogin` ([provider_login_acc_test.go](provider_login_acc_test.go)) logs in with
`session_token` and `totp_secret`, and writes `uptimekuma_settings` with the token alone.
It runs an Uptime Kuma container of its own
(`testAccStartLoginServer`, on the `startKumaContainer` and `setupKuma` helpers `TestMain` uses too),
because it enables two-factor authentication, which would break the password login of every other
test, and needs more logins than the shared server's rate limit leaves room for. On 3.x it waits
between sign-ins (`awaitSignInWindow`). `testAccEnable2FA` enables two-factor authentication without
the client, whose commands for it are test-only: with a node script in the container on 2.x, over
HTTP on 3.x. **A 3.x server replaces the session that confirms or disables two-factor authentication
and ends the old one**, so never do either with the session of `outOfBandClient`; use the token
`testAccEnable2FA` returns afterwards. `terraform-plugin-testing` cannot assert warnings, so the
password fallback subtest calls `Configure` directly.

`outOfBandClient` is deliberately separate from the provider's pooled connection: the
disappears tests use it to delete a resource behind Terraform's back, which only
simulates an external change if it does not go through the connection the provider
uses. It is created once in `TestMain` because Uptime Kuma rate limits logins.

### Provider Configuration Helper

```go
func providerConfig() string {
    return fmt.Sprintf(`
provider "uptimekuma" {
  endpoint = %[1]q
  username = %[2]q
  password = %[3]q
}
`, endpoint, username, password)
}
```

### Test Parallelism

Acceptance tests run concurrently. Their cost is dominated by Terraform CLI process
overhead (`init`/`plan`/`apply`/`destroy` cycles), not by Uptime Kuma, so they scale
well past the number of available cores. `task testacc` passes `-parallel 8`; override
with `task testacc PARALLEL=4`.

**Use `resource.ParallelTest` for new tests.** This is safe as long as every resource
the test creates is uniquely named via `acctest.RandomWithPrefix`, and the test only
asserts on resources it created itself.

**Seven test files must keep using `resource.Test`**, because they touch state shared by
the whole Uptime Kuma instance or the pooled connection:

| File | Reason |
| ------ | -------- |
| [resource_settings_test.go](resource_settings_test.go) | Settings are a singleton |
| [data_source_settings_test.go](data_source_settings_test.go) | Reads the settings singleton |
| [data_source_maintenances_test.go](data_source_maintenances_test.go) | Asserts an exact count over *all* maintenances |
| [resource_proxy_test.go](resource_proxy_test.go) | `default` and `apply_existing` rewrite every other proxy and monitor |
| [resource_notification_apply_existing_test.go](resource_notification_apply_existing_test.go) | `apply_existing` attaches the notification to every monitor |
| [provider_api_key_acc_test.go](provider_api_key_acc_test.go) | Toggles `apiEnabled` and swaps the pooled connection, see `testAccIsolatePool` |
| [provider_login_acc_test.go](provider_login_acc_test.go) | Swaps the pooled connection, see `testAccIsolatePool` |

Go's `testing` package runs all non-parallel top-level tests to completion *before*
releasing any parallel ones, so these seven files are automatically isolated from the
concurrent tests -- no extra synchronisation is required. ([provider_test.go](provider_test.go)
and [provider_auth_test.go](provider_auth_test.go) also use `resource.Test`, for `t.Setenv`, not
for shared state.)

When adding a test that asserts on a list data source (e.g. `uptimekuma_maintenances`),
mutates instance-wide state, or connects with a provider configuration other than
`providerConfig()`, use `resource.Test` and add it to the table above. A test that connects
with another provider configuration must also call `testAccIsolatePool`.

### CI Sharding

CI splits the suite across four concurrent jobs, each with its own Uptime Kuma container:

```shell
task testacc SHARD=1 SHARDS=4
```

The shards are computed from `go test -list`, not from a hand-written name pattern, so a
newly added test always lands in exactly one shard. Nothing has to be updated when tests
are added or renamed. A sharded run reports partial coverage, because it only exercises
the code its own tests reach; use an unsharded `task testacc` for a coverage figure.

### Acceptance Test Pattern

```go
func TestAcc{Type}Resource(t *testing.T) {
    name := acctest.RandomWithPrefix("Test{Type}")
    nameUpdated := acctest.RandomWithPrefix("Test{Type}Updated")

    resource.ParallelTest(t, resource.TestCase{
        PreCheck: func() { testAccPreCheck(t) },
        ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
        Steps: []resource.TestStep{
            // Step 1: Create
            {
                Config: testAcc{Type}ResourceConfig(name, field1, field2, ...),
                ConfigStateChecks: []statecheck.StateCheck{
                    statecheck.ExpectKnownValue(
                        "uptimekuma_{type}.test",
                        tfjsonpath.New("name"),
                        knownvalue.StringExact(name),
                    ),
                    statecheck.ExpectKnownValue(
                        "uptimekuma_{type}.test",
                        tfjsonpath.New("field1"),
                        knownvalue.StringExact(field1),
                    ),
                    // ... more checks
                },
            },
            // Step 2: Update
            {
                Config: testAcc{Type}ResourceConfig(nameUpdated, field1Updated, ...),
                ConfigStateChecks: []statecheck.StateCheck{
                    statecheck.ExpectKnownValue(
                        "uptimekuma_{type}.test",
                        tfjsonpath.New("name"),
                        knownvalue.StringExact(nameUpdated),
                    ),
                    // ... verify updated values
                },
            },
            // Step 3: Import (optional)
            {
                ResourceName:      "uptimekuma_{type}.test",
                ImportState:       true,
                ImportStateVerify: true,
            },
        },
    })
}

func testAcc{Type}ResourceConfig(name string, field1 string, ...) string {
    return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_{type}" "test" {
  name   = %[1]q
  field1 = %[2]q
  // ...
}
`, name, field1, ...)
}
```

**State Check Patterns**:

- `knownvalue.StringExact(value)` - Exact string match
- `knownvalue.Int64Exact(value)` - Exact int64 match
- `knownvalue.Bool(value)` - Boolean match
- `knownvalue.NotNull()` - Value is not null
- `knownvalue.ListSizeExact(n)` - List has exactly n elements

### Data Source Testing

Similar pattern but typically:

1. Create resource
2. Query via data source (by ID or name)
3. Verify returned attributes match resource

```go
func TestAcc{Type}DataSource(t *testing.T) {
    name := acctest.RandomWithPrefix("Test{Type}")

    resource.ParallelTest(t, resource.TestCase{
        PreCheck: func() { testAccPreCheck(t) },
        ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
        Steps: []resource.TestStep{
            {
                Config: testAcc{Type}DataSourceConfig(name),
                ConfigStateChecks: []statecheck.StateCheck{
                    statecheck.ExpectKnownValue(
                        "data.uptimekuma_{type}.test",
                        tfjsonpath.New("name"),
                        knownvalue.StringExact(name),
                    ),
                },
            },
        },
    })
}

func testAcc{Type}DataSourceConfig(name string) string {
    return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_{type}" "test" {
  name = %[1]q
}

data "uptimekuma_{type}" "test" {
  name = uptimekuma_{type}.test.name
}
`, name)
}
```

## Recent Changes and Patterns

### v0.1.6: Status Page Perpetual Diff Fix

**Problem**: Unknown IDs in `public_group_list` caused perpetual diffs. Terraform saw unknowns in state and thought
config changed.

**Solution**: `convertUnknownIDsToNull()` function ([status_page_helpers.go:15](status_page_helpers.go))

- Recursively converts unknown IDs to explicit nulls
- Runs after Create/Update before saving state
- Requires careful type management with nested objects

**PR**: #227

### Recent Feature Additions

Last 20 commits show active development:

**New Notifications**:

- 46elks (#224)
- WAHA (WhatsApp API) (#222)
- Threema (#220)
- Stackfield (#219)
- ServerChan (#211)
- SendGrid (#210)
- Pushy (#209)
- PushPlus (#208)
- PushDeer (#207)
- Nextcloud Talk (#203)

**New Monitors**:

- MongoDB (#218)
- MySQL (#215)
- SNMP (#213)
- SQL Server (#212)

**Pattern**: Each new resource follows established base model pattern with minimal code duplication.

## Design Patterns and Principles

### Composition over Inheritance

- Base models embedded in specific models
- Helper functions add common attributes to schemas
- Avoids deep inheritance hierarchies
- Go's struct embedding provides clean composition

### Polymorphic Resource Handling

**Monitors**: Use `.As()` type assertion pattern from client library

```go
var httpMonitor kuma.MonitorHTTP
err := client.GetMonitorAs(ctx, id, &httpMonitor)
```

**Notifications**: Use type-specific fields in embedded base model

```go
type NotificationSlackResourceModel struct {
    NotificationBaseModel  // Common fields
    WebhookURL types.String  // Type-specific
}
```

### Early Return Pattern

Reduce nesting by returning early on errors:

```go
if err != nil {
    resp.Diagnostics.AddError("...", err.Error())
    return
}
// Continue happy path
```

### State Management Pattern

```go
// 1. Deserialize from plan/state
resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
if resp.Diagnostics.HasError() {
    return
}

// 2. Build API object
apiObject := buildObject(ctx, &data, &resp.Diagnostics)

// 3. Call API
result, err := r.client.Operation(ctx, apiObject)
if err != nil {
    resp.Diagnostics.AddError("...", err.Error())
    return
}

// 4. Update state
data.ID = types.Int64Value(result.ID)

// 5. Save state
resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
```

## Integration Points with Other Modules

### internal/client

Provider uses [../client](../client/CLAUDE.md) package for:

- Client creation with retry logic
- Connection pooling during tests
- Context management (`context.Background()` vs Terraform context)

### go-uptime-kuma-client

External dependency (version in `go.mod`; its README names the Uptime Kuma versions it is tested
against) providing:

- `kuma.Client` type
- Monitor and notification types
- Socket.IO-based API communication
- `.As()` pattern for polymorphic monitor handling

### terraform-plugin-framework

Terraform SDK providing:

- Provider, Resource, DataSource interfaces
- Schema definition with attributes, validators, defaults
- Plan modifiers for computed values
- types package (types.String, types.Int64, types.Bool, types.List)

### terraform-plugin-testing

Testing framework providing:

- `resource.Test()` and `resource.TestCase`
- State checks with `statecheck` and `knownvalue`
- Provider factory registration
- Import state testing

## File Organization

### Naming Conventions

- `provider.go` - Provider definition and configuration
- `resource_{type}.go` - Resource implementation
- `resource_{type}_base.go` - Base model for resource category
- `resource_{type}_helpers.go` - Helper functions for resource category
- `datasource_{type}.go` - Data source implementation
- `datasource_{type}_helpers.go` - Data source helper functions
- `{type}_helpers.go` - General helpers (e.g., status_page_helpers.go)
- `main_test.go` - Test setup and Docker integration
- `provider_test.go` - Provider-level tests
- `resource_{type}_test.go` - Resource acceptance tests
- `datasource_{type}_test.go` - Data source acceptance tests

### File Size

Most files are 200-400 lines. Large files:

- `provider.go` (~960 lines) - 155 resource + 155 data source registrations
- `resource_monitor_http.go` (300+ lines) - Heavily documented
- `resource_monitor_http_base.go` (300+ lines) - Many HTTP configuration options
- `resource_status_page.go` (350+ lines) - Complex nested structures

## Code Quality Considerations

See [../../CODE_STYLE.md](../../CODE_STYLE.md) for:

- Function complexity limits (max 50 statements/100 lines)
- Parameter limits (max 6 parameters)
- Error wrapping requirements
- Naming conventions
- Linting configuration

**Provider-Specific Considerations**:

- CRUD methods often approach complexity limits - extract helpers when needed
- Use early returns to reduce nesting
- Break large functions into focused helpers
- Group related parameters into structs if exceeding 6-parameter limit

## Common Patterns Summary

1. **Base models** embedded in specific types with helper functions for schema building
2. **Tag handling** via separate API calls after monitor creation
3. **Error handling** with `errors.Is()` for sentinel errors and early returns
4. **State management** via `resp.Diagnostics`, never direct returns
5. **Nested objects** require careful type management and unknown-to-null conversion
6. **Connection pooling** for acceptance tests to prevent rate limiting
7. **Context management**: `context.Background()` in provider, Terraform context in resources
8. **Data sources** support both ID and name lookups for flexibility
9. **Imports** use simple ID parsing and automatic Read() call
10. **Testing** uses Docker containers with connection pooling and state checks

## Future Enhancements

Potential improvements:

1. **Code generation**: 50+ similar notification types could be code-generated
2. **Shared test utilities**: Extract common test patterns into helpers
3. **Better error messages**: Add more context to diagnostic errors
4. **Validation**: Add more schema validators for common patterns (URLs, ranges, etc.)
5. **Documentation**: Auto-generate more resource documentation from schema
