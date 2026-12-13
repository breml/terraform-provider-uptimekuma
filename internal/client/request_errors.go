package client

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	kuma "github.com/breml/go-uptime-kuma-client"
)

// IsRequestConfigError reports whether err is kuma.New rejecting its
// configuration before sending any request (a *kuma.RequestConfigError): the
// API key, headers or User-Agent, the base URL (see IsEndpointConfigError), or
// the userinfo of the base URL next to an API key or an Authorization header
// (see IsUserinfoError), or the certificate fingerprint and TLS configuration
// (see IsTLSConfigError). Such an error is the configuration's and no further
// attempt overcomes it. What the server makes of an API key
// (kuma.ErrAPIKeyUnsupported, ErrAPIKeyRejected, ErrAPIKeySetupRequired) is
// not one.
func IsRequestConfigError(err error) bool {
	return errors.Is(err, kuma.ErrInvalidRequestConfig)
}

// IsEndpointConfigError reports whether err is kuma.New rejecting the base URL
// itself: one that does not parse, has no host, has a path, has an @ in its
// query or fragment, or whose scheme is not http, https, ws or wss. The
// provider's validateEndpoint rejects most of them before connecting; this
// catches the rest. It is a request configuration error, see
// IsRequestConfigError, whose fix lies in the endpoint.
func IsEndpointConfigError(err error) bool {
	return requestConfigOption(err) == kuma.RequestConfigBaseURL
}

// IsTLSConfigError reports whether err is kuma.New rejecting the TLS
// configuration: a malformed certificate fingerprint, one next to a base URL
// that is not https or wss, or an http.DefaultTransport it cannot clone. It is
// a request configuration error, see IsRequestConfigError, whose fix lies in
// `certificate_fingerprint` or `ca_certificate`.
func IsTLSConfigError(err error) bool {
	option := requestConfigOption(err)

	return option == kuma.RequestConfigCertificateFingerprint || option == kuma.RequestConfigTLSConfig
}

// IsUserinfoError reports whether err is kuma.New rejecting a base URL with
// userinfo (user:password@) next to an API key or an Authorization header. It
// is a request configuration error, see IsRequestConfigError, whose fix lies
// in the endpoint rather than in the headers.
func IsUserinfoError(err error) bool {
	return requestConfigOption(err) == kuma.RequestConfigUserinfo
}

// requestConfigOption returns the option a *kuma.RequestConfigError in err's
// chain is about, and "" if there is none.
func requestConfigOption(err error) kuma.RequestConfigOption {
	configErr, ok := errors.AsType[*kuma.RequestConfigError](err)
	if !ok {
		return ""
	}

	return configErr.Option
}

// IsRefusedRedirect reports whether err is the client refusing a redirect that
// leaves the base URL's origin, an upgrade from http to https on the same host
// included. The client follows no such redirect, so the base URL itself has to
// change, which the error names. Like IsRequestConfigError, it matches the
// client's message text.
func IsRefusedRedirect(err error) bool {
	return IsHTTPSUpgradeRedirect(err) || (err != nil && strings.Contains(err.Error(), "leaves the server's origin"))
}

// IsHTTPSUpgradeRedirect reports whether err is the client refusing a
// redirect from http to https on the same host, see IsRefusedRedirect.
func IsHTTPSUpgradeRedirect(err error) bool {
	return err != nil && strings.Contains(err.Error(), "upgrades to https;")
}

// IsAuthSchemeProbeError reports whether err is the client's auth scheme
// detection getting an answer that is neither Uptime Kuma 2.x nor 3.x: a
// redirect within the server's origin, or a status and Content-Type no Uptime
// Kuma gives, such as an access proxy refusing the request. It matches the
// client's message text, like IsRequestConfigError. Such an error is retried,
// because a 5xx from a proxy may well pass, unless IsPermanentProbeError.
func IsAuthSchemeProbeError(err error) bool {
	if err == nil {
		return false
	}

	msg := err.Error()

	return strings.Contains(msg, "detect auth scheme: GET ") &&
		(strings.Contains(msg, " was redirected to ") || strings.Contains(msg, " answered status "))
}

// RedactURL returns rawURL with the password of its userinfo replaced, see
// url.URL.Redacted, for a message that reaches the user. A value that does not
// parse as a URL is not repeated, because it may hold a password all the same.
func RedactURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "(endpoint that is not a valid URL)"
	}

	return parsed.Redacted()
}

// probeStatusPattern finds the status in the error of an auth scheme detection
// that got an answer no Uptime Kuma gives, see IsAuthSchemeProbeError. The text
// is the client's: "detect auth scheme: GET <url> answered status <code> with
// Content-Type <type>".
var probeStatusPattern = regexp.MustCompile(`detect auth scheme: GET \S+ answered status (\d{3}) with Content-Type `)

// IsPermanentProbeError reports whether err is an auth scheme detection that
// got a 4xx answer no Uptime Kuma gives, see IsAuthSchemeProbeError. Uptime
// Kuma answers the detection with a 2xx (JSON on 3.x, the HTML catch-all on
// 2.x), with a 429 carrying X-Retry-After (3.x), or with a non-JSON 404 or 429
// (2.x), none of which the client reports as such an error. Any other 4xx is
// something in front of it refusing the request, such as an access proxy that
// wants credentials, which another attempt with the same configuration does
// not bring. A 408, 425 or 429 says to try again later, as a rate-limiting
// gateway does; those, a 5xx and a redirect within the origin may pass, and
// are retried.
func IsPermanentProbeError(err error) bool {
	if err == nil {
		return false
	}

	match := probeStatusPattern.FindStringSubmatch(err.Error())
	if match == nil {
		return false
	}

	status, convErr := strconv.Atoi(match[1])

	if convErr != nil || status < 400 || status >= 500 {
		return false
	}

	switch status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false

	default:
		return true
	}
}
