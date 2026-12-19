package provider

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	kuma "github.com/breml/go-uptime-kuma-client"

	"github.com/breml/terraform-provider-uptimekuma/internal/client"
)

// requestSecrets tells whether the provider sends `headers` or `api_key`,
// credentials of the server or of an access proxy in front of it.
type requestSecrets int

const (
	withoutRequestSecrets requestSecrets = iota
	withRequestSecrets
)

// requestSecretsOf returns whether config sends `headers` or `api_key`.
func requestSecretsOf(config *client.Config) requestSecrets {
	if config.APIKey != "" || len(config.Headers) > 0 {
		return withRequestSecrets
	}

	return withoutRequestSecrets
}

// connectionError returns the summary and detail of the diagnostic for a
// failed connection to Uptime Kuma. A login failure the client reports with a
// typed error gets a diagnostic of its own that names the next step, since
// transport advice does not help with a rejected password. So do a request
// the client refused to make the way it was configured, a refused redirect and
// an auth scheme detection answered by something other than Uptime Kuma, see
// requestConfigErrorAdvice. Every other error, including a login rejection the
// client has no typed error for, gets the generic connection advice, and a
// malformed TOTP secret, which never reached the server, a diagnostic of its
// own.
//
// secrets tells whether the provider sends `headers` or `api_key`, which
// changes what a refused redirect and an unexpected auth scheme detection
// most likely mean. The endpoint is shown with its password redacted, and the
// password is removed from what err says too.
func connectionError(endpoint string, err error, secrets requestSecrets) (summary string, detail string) {
	err = withoutEndpointPassword(err, endpoint)
	endpoint = client.RedactURL(endpoint)

	// The secret is rejected before any connection is attempted, so neither
	// the login nor the transport advice fits it. The schema validator catches
	// a configured one at plan time; this is the one from the environment.
	if errors.Is(err, kuma.ErrInvalidTOTPSecret) {
		return "Invalid TOTP secret", fmt.Sprintf(
			"The TOTP secret in `totp_secret` (or the environment variable `UPTIMEKUMA_TOTP_SECRET`) is "+
				"not a base32 shared secret, so no one-time code can be derived from it. Copy the `secret` "+
				"out of the `otpauth://` URI Uptime Kuma showed while two-factor authentication was set "+
				"up.\n\nUnderlying error: %v",
			err,
		)
	}

	// Rejected before connecting too. validateTLS reports it in Configure
	// already, so this is only reached by a caller that skips it.
	if errors.Is(err, client.ErrInvalidCACertificate) {
		return "invalid ca_certificate", fmt.Sprintf(
			"`ca_certificate` (or the environment variable `UPTIMEKUMA_CA_CERTIFICATE`) is not a PEM "+
				"bundle of certificates.\n\nUnderlying error: %v",
			err,
		)
	}

	// The login errors come first: they are the server's answer, and an error
	// that wraps one of them may wrap an error requestConfigErrorAdvice
	// matches as well.
	summary, nextStep := loginErrorAdvice(err)
	if summary != "" {
		return summary, fmt.Sprintf(
			"Uptime Kuma at %q refused the login.\n\n"+
				"Underlying error: %v\n\n"+
				"%s",
			endpoint,
			err,
			nextStep,
		)
	}

	// Ahead of requestConfigErrorAdvice, which takes every request
	// configuration error for one of the headers.
	summary, detail = tlsErrorAdvice(endpoint, err)
	if summary != "" {
		return summary, detail
	}

	summary, detail = requestConfigErrorAdvice(endpoint, err, secrets)
	if summary != "" {
		return summary, detail
	}

	return "failed to connect to Uptime Kuma", transportErrorDetail(endpoint, err)
}

// apiKeyErrorAdvice returns the summary and the next step for a refused
// `api_key`, or empty strings for any other error. It is the tail of
// loginErrorAdvice.
func apiKeyErrorAdvice(err error) (summary string, nextStep string) {
	switch {
	case errors.Is(err, kuma.ErrAPIKeyUnsupported):
		return "Uptime Kuma does not accept API keys for this connection",
			"API keys authenticate the socket only on Uptime Kuma 3.0, and this server answered as Uptime " +
				"Kuma 2.x or earlier. Authenticate with `username` and `password` or `session_token` instead " +
				"of `api_key`, or upgrade Uptime Kuma. If the server does run Uptime Kuma 3.0, a reverse proxy " +
				"in front of it may answer the auth scheme detection itself: pin `auth_scheme = \"http\"`."

	case errors.Is(err, kuma.ErrAPIKeyRejected):
		return "Uptime Kuma rejected the API key",
			"The server asked for a login instead of accepting `api_key` (or `UPTIMEKUMA_API_KEY`): the key " +
				"is invalid, expired or revoked, or \"API and MCP\" is disabled in Settings (`apiEnabled`), " +
				"or `auth_scheme = \"http\"` is pinned against an Uptime Kuma 2.x server, which asks for a " +
				"login the same way. The server does not tell these apart. Check the key under Settings > " +
				"API Keys, that \"API and MCP\" is enabled, and that the server runs Uptime Kuma 3.0."

	case errors.Is(err, kuma.ErrAPIKeySetupRequired):
		return "Uptime Kuma is not set up yet",
			"The server has not been set up, so it has no API keys, and an API key cannot run the setup. " +
				"Set Uptime Kuma up with a username and password first, create an API key, then use it in " +
				"`api_key`."
	}

	return "", ""
}

// requestConfigErrorAdvice returns the summary and the detail of the
// diagnostic for a connection the client refused to make the way it was
// configured, or that something other than Uptime Kuma answered: an endpoint
// with userinfo next to an API key, an endpoint the client rejects itself, an
// `api_key`, `headers` or `user_agent` the client rejects, a redirect that
// leaves the origin of `endpoint`, and an auth scheme detection answered by neither Uptime Kuma 2.x nor 3.x. None of them is
// a refused login nor a transport failure. It returns empty strings for any
// other error. endpoint is already redacted.
func requestConfigErrorAdvice(endpoint string, err error, secrets requestSecrets) (summary string, detail string) {
	switch {
	case client.IsUserinfoError(err):
		return "endpoint contains a user name and password", fmt.Sprintf(
			"The endpoint %q carries a user name and password (user:password@), from which the HTTP client "+
				"builds an Authorization header of its own. That cannot be combined with `api_key` or an "+
				"`Authorization` header in `headers`, because the server would see two credentials.\n\n"+
				"Underlying error: %v\n\n"+
				"Remove the user:password@ part from `endpoint` (or `UPTIMEKUMA_ENDPOINT`).",
			endpoint, err,
		)

	// The endpoint is not shown: one the client rejects may hide a password
	// that url.Parse, and so client.RedactURL, does not find, see
	// validateEndpoint. The client's error hides it.
	case client.IsEndpointConfigError(err):
		return "invalid endpoint", fmt.Sprintf(
			"The client rejected the endpoint (or the environment variable UPTIMEKUMA_ENDPOINT) before "+
				"connecting.\n\nUnderlying error: %v\n\nSet it to the URL of the Uptime Kuma instance, without "+
				"a path, such as https://uptime-kuma.example.com.",
			err,
		)

	case client.IsRequestConfigError(err):
		return "Invalid api_key, headers or user_agent", requestConfigErrorDetail(endpoint, err)

	case client.IsRefusedRedirect(err):
		return redirectErrorAdvice(endpoint, err, secrets)

	case client.IsAuthSchemeProbeError(err):
		return "Unexpected answer to the auth scheme detection", probeErrorDetail(endpoint, err, secrets)
	}

	return "", ""
}

// requestConfigErrorDetail returns the detail of the diagnostic for an
// `api_key`, `headers` or `user_agent` the client rejects, see
// requestConfigErrorAdvice.
func requestConfigErrorDetail(endpoint string, err error) string {
	detail := fmt.Sprintf(
		"The provider could not connect to Uptime Kuma at %q with the configured `api_key`, `headers` "+
			"or `user_agent` (or `UPTIMEKUMA_API_KEY` and `UPTIMEKUMA_HEADERS`).\n\n"+
			"Underlying error: %v\n\n"+
			"`headers` cannot set what the client and its transport set themselves (Host, Origin, "+
			"Connection, Upgrade, Accept, Accept-Encoding, Content-Type, Content-Length, "+
			"Transfer-Encoding, TE, Trailer and Sec-WebSocket-*), nor an `Authorization: Bearer` token, "+
			"which belongs in `api_key`. Names and values must be valid HTTP header fields. `api_key` is "+
			"passed without the `Bearer ` prefix.",
		endpoint, err,
	)

	if strings.Contains(err.Error(), "whitespace or control characters") {
		detail += " The key contains whitespace or a control character, most often the line break at " +
			"the end of a file: use trimspace() when reading the key from a file, as in " +
			"`trimspace(file(\"api-key.txt\"))`."
	}

	return detail
}

// redirectErrorAdvice returns the summary and the detail of the diagnostic
// for a redirect the client refused to follow, see requestConfigErrorAdvice.
//
// An upgrade from http to https is a wrong scheme in the endpoint. A redirect
// to another host is too, unless the provider sends `headers` or `api_key`:
// then it is most likely an access proxy that rejected the request and sends
// it to its sign-in page, and the endpoint is right.
func redirectErrorAdvice(endpoint string, err error, secrets requestSecrets) (summary string, detail string) {
	const redirectPolicy = "The provider follows a redirect only within the origin (scheme, host and port) " +
		"of `endpoint` and reports any other with the URL to use instead, so that `endpoint` names the URL " +
		"Uptime Kuma is served from: a redirect turns the POST requests of the login and the long polling " +
		"into GET requests without a body, and the WebSocket connection follows none."

	reason := redirectPolicy
	if secrets == withRequestSecrets {
		reason += " The API key and the configured headers go to the origin of `endpoint` only, so a " +
			"request that followed the redirect would arrive without them."
	}

	if client.IsHTTPSUpgradeRedirect(err) {
		return "Uptime Kuma redirected to https", fmt.Sprintf(
			"Uptime Kuma at %q answered with a redirect from http to https.\n\n"+
				"Underlying error: %v\n\n"+
				"%s Set `endpoint` (or `UPTIMEKUMA_ENDPOINT`) to the https URL, as named above.",
			endpoint, err, reason,
		)
	}

	if secrets == withRequestSecrets {
		return "Uptime Kuma redirected to another origin", fmt.Sprintf(
			"The request to %q was redirected to another origin.\n\n"+
				"Underlying error: %v\n\n"+
				"A redirect to another host, such as <team>.cloudflareaccess.com, usually means that an "+
				"access proxy in front of Uptime Kuma rejected the request and sent it to its sign-in: check "+
				"the service token in `headers` (or `UPTIMEKUMA_HEADERS`). Otherwise set `endpoint` (or "+
				"`UPTIMEKUMA_ENDPOINT`) to the URL the redirect leads to, as named above. %s",
			endpoint, err, reason,
		)
	}

	return "Uptime Kuma redirected to another origin", fmt.Sprintf(
		"The request to %q was redirected to another origin.\n\n"+
			"Underlying error: %v\n\n"+
			"%s Set `endpoint` (or `UPTIMEKUMA_ENDPOINT`) to the URL the redirect leads to, as named above.",
		endpoint, err, redirectPolicy,
	)
}

// probeErrorDetail returns the detail of the diagnostic for an auth scheme
// detection that got an answer no Uptime Kuma gives, see
// requestConfigErrorAdvice.
//
// With `headers` or `api_key` configured, the answer most likely comes from
// an access proxy that wants other credentials. Without them, it most likely
// comes from a reverse proxy that answers the detection request itself, such
// as one serving its own page for an unknown path: provider versions up to
// 0.6.0 read any answer that was not JSON as Uptime Kuma 2.x, so pinning
// `auth_scheme = "socket"` restores what they did for a 2.x server.
func probeErrorDetail(endpoint string, err error, secrets requestSecrets) string {
	const intro = "Before it connects, the provider asks %q whether it runs Uptime Kuma 2.x or 3.x (GET " +
		"/api/auth/ok), and the answer was neither.\n\nUnderlying error: %v\n\n"

	if secrets == withRequestSecrets {
		return fmt.Sprintf(intro+
			"An access proxy in front of Uptime Kuma may be redirecting the request to its sign-in, or "+
			"rejecting it: check the credentials the proxy expects in `headers` (or `UPTIMEKUMA_HEADERS`), "+
			"such as the service token of Cloudflare Access. A reverse proxy that answers this request "+
			"itself can be bypassed by pinning `auth_scheme` (`http` for Uptime Kuma 3.x, `socket` for 2.x).",
			endpoint, err)
	}

	return fmt.Sprintf(intro+
		"A reverse proxy in front of the server most likely answered the request itself, with the status "+
		"or the redirect named above. For an Uptime Kuma 2.x server, pin `auth_scheme = \"socket\"`: "+
		"provider versions up to 0.6.0 took any such answer for Uptime Kuma 2.x, and pinning restores that. "+
		"For an Uptime Kuma 3.x server, pin `auth_scheme = \"http\"`. If the proxy guards the server and "+
		"wants credentials of its own, set them in `headers`.",
		endpoint, err)
}

// redactedPasswordError replaces the password of the endpoint's userinfo in what
// err says, see connectionError.
type redactedPasswordError struct {
	err  error
	text string
}

func (e redactedPasswordError) Error() string { return e.text }

func (e redactedPasswordError) Unwrap() error { return e.err }

// withoutEndpointPassword returns err with every occurrence of the password in
// the userinfo of endpoint replaced, keeping err for errors.Is and errors.As.
// The client quotes the raw base URL in some of its errors, such as one it
// cannot parse, and the diagnostics must not repeat the password from it.
// Configure rejects such an endpoint before connecting; this is the second
// line of defence.
func withoutEndpointPassword(err error, endpoint string) error {
	password := endpointPassword(endpoint)
	if err == nil || password == "" {
		return err
	}

	// The client's error then carries url.Parse's reason, which may quote a
	// part of the password that the replacement below does not find.
	_, parseErr := url.Parse(endpoint)
	if parseErr != nil {
		return redactedPasswordError{
			err:  err,
			text: "the endpoint is not a valid URL: " + endpointParseReason(parseErr, endpoint),
		}
	}

	if !strings.Contains(err.Error(), password) {
		return err
	}

	return redactedPasswordError{err: err, text: strings.ReplaceAll(err.Error(), password, "xxxxx")}
}

// endpointPassword returns the password of the userinfo of endpoint, read
// without url.Parse, so that it is found in an endpoint that does not parse
// as well. The authority ends at the first "/", "?" or "#". When it holds no
// "@", a password with one of those characters left unencoded may have ended
// it early, as in "https://admin:pa/ss@host", so the last "@" of the whole
// endpoint is taken instead. That may take part of a path for a password
// ("https://host:3001/a@b" gives "3001/a"), which only redacts too much.
func endpointPassword(endpoint string) string {
	rest := endpoint
	if _, afterScheme, ok := strings.Cut(rest, "://"); ok {
		rest = afterScheme
	}

	authority := rest
	if end := strings.IndexAny(authority, "/?#"); end >= 0 {
		authority = authority[:end]
	}

	at := strings.LastIndex(authority, "@")
	if at < 0 {
		authority = rest
		at = strings.LastIndex(authority, "@")
	}

	if at < 0 {
		return ""
	}

	_, password, _ := strings.Cut(authority[:at], ":")

	return password
}

// endpointParseReason tells why url.Parse rejected endpoint. For an endpoint
// with a password it does not repeat url.Parse's reason, which may quote part
// of the password: a "/", "?" or "#" in it turns its start into an "invalid
// port", and an invalid escape is quoted on its own, out of reach of
// withoutEndpointPassword, which only replaces the password as a whole.
func endpointParseReason(err error, endpoint string) string {
	if endpointPassword(endpoint) != "" {
		return "the user name or password does not parse; percent-encode the special characters in them, " +
			"such as / ? # @ and %"
	}

	reason := err
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		reason = urlErr.Err
	}

	return reason.Error()
}

// validateEndpoint rejects an endpoint that does not parse as a URL, whose
// scheme is not one the client connects with (http, https, ws, wss), that has
// a path, since Uptime Kuma cannot be served under a sub-path, or that has an
// @ in its query or fragment. The client rejects all of them as well; checking
// here reports them on the `endpoint` attribute before connecting, with a
// diagnostic that does not repeat the value. That matters most for the last:
// an unencoded "?" or "#" in a password whose first characters are digits,
// such as "http://admin:12?ss@host", ends the authority at what url.Parse
// takes for a port, so the endpoint parses without userinfo and nothing would
// redact the password when it is quoted. An empty or unknown endpoint is
// reported elsewhere in Configure.
func validateEndpoint(endpoint types.String, diags *diag.Diagnostics) {
	raw := endpoint.ValueString()
	if endpoint.IsUnknown() || raw == "" {
		return
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		diags.AddAttributeError(
			path.Root("endpoint"),
			"invalid endpoint",
			fmt.Sprintf("The endpoint (or the environment variable UPTIMEKUMA_ENDPOINT) is not a valid URL: "+
				"%s. Set it to the URL of the Uptime Kuma instance, such as https://uptime-kuma.example.com.",
				endpointParseReason(err, raw)),
		)

		return
	}

	if detail := endpointShapeProblem(raw, parsed); detail != "" {
		diags.AddAttributeError(path.Root("endpoint"), "invalid endpoint", detail)
	}
}

// endpointShapeProblem returns the detail of the diagnostic for an endpoint
// that parses but that the client rejects, see validateEndpoint, and "" for
// one it accepts. The checks follow the client's, in its order.
func endpointShapeProblem(raw string, parsed *url.URL) string {
	const prefix = "The endpoint (or the environment variable UPTIMEKUMA_ENDPOINT) "

	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "ws", "wss":
	default:
		return fmt.Sprintf(prefix+"has the scheme %q, but Uptime Kuma is reached on http or https (ws and "+
			"wss are accepted too). Set it to a URL such as https://uptime-kuma.example.com.", parsed.Scheme)
	}

	// The escaped path, so that an encoded slash is not taken for a trailing one.
	if escapedPath := parsed.EscapedPath(); strings.Trim(escapedPath, "/") != "" {
		detail := prefix + "has a path, but Uptime Kuma cannot be served under a sub-path. Remove the path " +
			"and set it to a URL such as https://uptime-kuma.example.com."

		// An unencoded "/" in a user name or password ends the host, and the
		// rest, up to the @, becomes the path.
		if lower := strings.ToLower(escapedPath); strings.Contains(lower, "@") || strings.Contains(lower, "%40") {
			detail += " If the path is part of a user name or password, percent-encode the special " +
				"characters in them instead, such as / as %2F."
		}

		return detail
	}

	// The client drops the query and the fragment, but not one with an @ in
	// it, which is most likely a password cut short by a "?" or "#".
	if start := strings.IndexAny(raw, "?#"); start >= 0 {
		ignored := strings.ToLower(raw[start:])
		if strings.Contains(ignored, "@") || strings.Contains(ignored, "%40") {
			return prefix + "has an @ in its query or fragment. Remove the query and fragment, or, if " +
				"they are part of a user name or password, percent-encode the special characters in " +
				"them, such as ? as %3F and # as %23."
		}
	}

	return ""
}
