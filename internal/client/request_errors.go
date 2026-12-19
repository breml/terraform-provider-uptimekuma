package client

import (
	"errors"
	"net/http"
	"net/url"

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
// included (a *kuma.RedirectError). The client follows no such redirect, so
// the base URL itself has to change, which the error names.
func IsRefusedRedirect(err error) bool {
	return errors.Is(err, kuma.ErrRedirectRefused)
}

// IsHTTPSUpgradeRedirect reports whether err is the client refusing a
// redirect from http to https on the same host, see IsRefusedRedirect.
func IsHTTPSUpgradeRedirect(err error) bool {
	redirectErr, ok := errors.AsType[*kuma.RedirectError](err)

	return ok && redirectErr.HTTPSUpgrade
}

// IsAuthSchemeProbeError reports whether err is the client's auth scheme
// detection getting an answer that is neither Uptime Kuma 2.x nor 3.x (a
// *kuma.ProbeError): a redirect within the server's origin, one that cannot
// be followed to its end such as a loop, or a status and Content-Type no
// Uptime Kuma gives, such as an access proxy refusing the request. Such an
// error is retried, because a 5xx from a proxy may well pass, unless
// IsPermanentProbeError.
func IsAuthSchemeProbeError(err error) bool {
	return errors.Is(err, kuma.ErrAuthSchemeProbe)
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

// IsPermanentProbeError reports whether err is an auth scheme detection that
// got a 4xx answer no Uptime Kuma gives, see IsAuthSchemeProbeError. Uptime
// Kuma answers the detection with a 2xx (JSON on 3.x, the HTML catch-all on
// 2.x), with a 429 carrying X-Retry-After (3.x), or with a non-JSON 404 or 429
// (2.x), none of which the client reports as such an error. Any other 4xx is
// something in front of it refusing the request, such as an access proxy that
// wants credentials, which another attempt with the same configuration does
// not bring. A 408, 425 or 429 says to try again later, as a rate-limiting
// gateway does; those, a 5xx and a redirect within the origin may pass, and
// are retried. The status of a redirected probe is that of the page it led
// to, and the one of a redirect that could not be followed is a 3xx, so
// neither is judged by its status.
func IsPermanentProbeError(err error) bool {
	probeErr, ok := errors.AsType[*kuma.ProbeError](err)
	if !ok || probeErr.Redirected || probeErr.Err != nil {
		return false
	}

	status := probeErr.StatusCode
	if status < 400 || status >= 500 {
		return false
	}

	switch status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false

	default:
		return true
	}
}
