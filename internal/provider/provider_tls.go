package provider

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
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

const (
	// caCertificateEnvironmentVariable holds the `ca_certificate`.
	caCertificateEnvironmentVariable = "UPTIMEKUMA_CA_CERTIFICATE"

	// certificateFingerprintEnvironmentVariable holds the
	// `certificate_fingerprint`.
	certificateFingerprintEnvironmentVariable = "UPTIMEKUMA_CERTIFICATE_FINGERPRINT"
)

// caCertificateDescription documents the `ca_certificate` attribute.
const caCertificateDescription = "PEM bundle of CA certificates to trust in addition to the system's, for an " +
	"Uptime Kuma server whose certificate a private CA issued, e.g. `file(\"ca.pem\")`. The provider verifies " +
	"the server's certificate chain, host name and validity period against them as usual. At least one " +
	"certificate of the bundle must parse. Conflicts with `certificate_fingerprint`, which replaces the " +
	"verification of the chain. Can be set via `UPTIMEKUMA_CA_CERTIFICATE` environment variable, which " +
	"applies when the attribute is unset or empty."

// certificateFingerprintDescription documents the `certificate_fingerprint`
// attribute.
const certificateFingerprintDescription = "SHA-256 fingerprint of the Uptime Kuma server's own (leaf) " +
	"certificate, for a server with a self-signed certificate: hex, upper or lower case, optionally " +
	"separated by `:`, as `openssl x509 -noout -fingerprint -sha256` prints it (its `sha256 Fingerprint=` " +
	"prefix is accepted). The provider then accepts exactly that certificate and no other, without " +
	"verifying its chain, host name or validity period. A renewed certificate has another fingerprint, " +
	"even with the same key, so update the fingerprint with it, or trust the issuing CA with " +
	"`ca_certificate` instead. Requires an `https` or `wss` `endpoint`, and conflicts with " +
	"`ca_certificate`. Can be set via `UPTIMEKUMA_CERTIFICATE_FINGERPRINT` environment variable, which " +
	"applies when the attribute is unset or empty."

// applyTLSEnvironmentDefaults takes `ca_certificate` and
// `certificate_fingerprint` from their environment variables where the
// attribute is null or empty, see stringFromEnvironment, and records in sources
// which it took.
func applyTLSEnvironmentDefaults(data *UptimeKumaProviderModel, sources envSources) {
	for _, attribute := range []struct {
		name  string
		env   string
		value *types.String
	}{
		{name: "ca_certificate", env: caCertificateEnvironmentVariable, value: &data.CACertificate},
		{
			name:  "certificate_fingerprint",
			env:   certificateFingerprintEnvironmentVariable,
			value: &data.CertificateFingerprint,
		},
	} {
		taken := stringFromEnvironment(*attribute.value, attribute.env)
		if !taken.Equal(*attribute.value) {
			sources[attribute.name] = attribute.env
		}

		*attribute.value = taken
	}
}

// validateTLS rejects a `ca_certificate` without a parseable PEM certificate,
// a malformed `certificate_fingerprint`, a fingerprint next to an endpoint
// that is not https or wss, and both attributes together. The client rejects
// all but the last itself, but only once it connects, and without naming the
// attribute.
//
// Both together is rejected because the fingerprint replaces the verification
// of the chain, so the CA certificates would silently have no effect.
//
// ValidateConfig passes the configuration alone (sources nil), Configure the
// values with the environment applied. Unknown and empty values are skipped;
// an endpoint that is not known or set yet skips the scheme check only.
func validateTLS(data *UptimeKumaProviderModel, sources envSources, diags *diag.Diagnostics) {
	caCertificate := knownString(data.CACertificate)
	fingerprint := knownString(data.CertificateFingerprint)

	if caCertificate != "" && client.ValidateCACertificate(caCertificate) != nil {
		diags.AddAttributeError(
			path.Root("ca_certificate"),
			"invalid ca_certificate",
			fmt.Sprintf(
				"%s holds no PEM certificate that parses. Set it to the CA certificates to trust, each "+
					"between `-----BEGIN CERTIFICATE-----` and `-----END CERTIFICATE-----`, for example "+
					"with `file(\"ca.pem\")`.",
				sources.source("ca_certificate"),
			),
		)
	}

	if fingerprint == "" {
		return
	}

	if !validFingerprint(fingerprint) {
		diags.AddAttributeError(
			path.Root("certificate_fingerprint"),
			"invalid certificate_fingerprint",
			fmt.Sprintf(
				"%s is not a SHA-256 fingerprint. Set it to the %d bytes in hex, optionally separated by "+
					"`:`, as `openssl x509 -noout -fingerprint -sha256 -in server.pem` prints them.",
				sources.source("certificate_fingerprint"), sha256.Size,
			),
		)
	}

	if caCertificate != "" {
		diags.AddAttributeError(
			path.Root("certificate_fingerprint"),
			"certificate_fingerprint conflicts with ca_certificate",
			fmt.Sprintf(
				"%s and %s are both set, but the pinned fingerprint replaces the verification of the "+
					"certificate chain, so the CA certificates would have no effect. Pin the fingerprint for "+
					"a self-signed certificate, or trust the issuing CA for a certificate it renews.",
				sources.source("certificate_fingerprint"), sources.source("ca_certificate"),
			),
		)
	}

	validateFingerprintEndpoint(data.Endpoint, sources, diags)
}

// validateFingerprintEndpoint rejects a `certificate_fingerprint` next to an
// endpoint that is not https or wss, where there is no certificate to check
// and the login would go out unencrypted. An endpoint that is unknown, empty or
// does not parse is reported elsewhere.
func validateFingerprintEndpoint(endpoint types.String, sources envSources, diags *diag.Diagnostics) {
	raw := knownString(endpoint)
	if raw == "" {
		return
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return
	}

	switch strings.ToLower(parsed.Scheme) {
	case "https", "wss":
		return
	}

	diags.AddAttributeError(
		path.Root("certificate_fingerprint"),
		"certificate_fingerprint requires https",
		fmt.Sprintf(
			"%s is set, but the endpoint (or the environment variable UPTIMEKUMA_ENDPOINT) uses %q, "+
				"which has no certificate to check. Set the endpoint to the https URL of Uptime Kuma, or "+
				"remove the fingerprint.",
			sources.source("certificate_fingerprint"), parsed.Scheme,
		),
	)
}

// knownString returns the value of s, or "" where it is null or unknown.
func knownString(s types.String) string {
	if s.IsUnknown() {
		return ""
	}

	return s.ValueString()
}

// validFingerprint reports whether fingerprint is a SHA-256 fingerprint the
// way kuma.WithCertificateFingerprint reads it: hex, with an optional
// "sha256 Fingerprint=" prefix, and either without separators or with every
// byte as two digits between ':'. The client remains the authority and rejects
// what this lets through when it connects.
func validFingerprint(fingerprint string) bool {
	value := strings.TrimSpace(fingerprint)

	if algorithm, rest, found := strings.Cut(value, "="); found {
		name, label, _ := strings.Cut(strings.ToLower(strings.TrimSpace(algorithm)), " ")
		if name != "sha256" || label != "fingerprint" {
			return false
		}

		value = strings.TrimSpace(rest)
	}

	if groups := strings.Split(value, ":"); len(groups) > 1 {
		for _, group := range groups {
			if len(group) != 2 {
				return false
			}
		}
	}

	decoded, err := hex.DecodeString(strings.ReplaceAll(value, ":", ""))

	return err == nil && len(decoded) == sha256.Size
}

// tlsErrorAdvice returns the summary and the detail of the diagnostic for a
// server certificate the provider refused: one that does not match the pinned
// `certificate_fingerprint`, one whose chain does not verify, and a TLS
// configuration the client rejects. It returns empty strings for any other
// error. endpoint is already redacted.
func tlsErrorAdvice(endpoint string, err error) (summary string, detail string) {
	switch {
	case errors.Is(err, kuma.ErrCertificateFingerprintMismatch):
		return "Uptime Kuma certificate does not match certificate_fingerprint", fmt.Sprintf(
			"The certificate Uptime Kuma at %q presented does not match the pinned `certificate_fingerprint` "+
				"(or `UPTIMEKUMA_CERTIFICATE_FINGERPRINT`). The connection is not retried.\n\n"+
				"Underlying error: %v\n\n"+
				"A renewed certificate has a new fingerprint, even with the same key. If the certificate was "+
				"renewed, update the fingerprint to the one named above after checking it on the server, "+
				"with `openssl x509 -noout -fingerprint -sha256 -in server.pem`. For a certificate that is "+
				"renewed regularly, trust its CA with `ca_certificate` instead. If the certificate was not "+
				"renewed, something between this host and Uptime Kuma presents another one.",
			endpoint, err,
		)

	case isCertificateVerificationError(err):
		return "Uptime Kuma certificate is not trusted", fmt.Sprintf(
			"The certificate Uptime Kuma at %q presented could not be verified.\n\n"+
				"Underlying error: %v\n\n"+
				"If a private CA issued it, set `ca_certificate` (or `UPTIMEKUMA_CA_CERTIFICATE`) to the CA "+
				"certificate in PEM. If it is self-signed, pin it with `certificate_fingerprint` (or "+
				"`UPTIMEKUMA_CERTIFICATE_FINGERPRINT`). If the error names another host name, set "+
				"`endpoint` to a name the certificate is issued for.",
			endpoint, err,
		)

	case client.IsTLSConfigError(err):
		return "Invalid certificate_fingerprint or ca_certificate", fmt.Sprintf(
			"The client rejected the TLS configuration before connecting to %q.\n\n"+
				"Underlying error: %v\n\n"+
				"`certificate_fingerprint` is the SHA-256 of the server's certificate in hex, optionally "+
				"separated by `:`, and requires an https `endpoint`.",
			endpoint, err,
		)
	}

	return "", ""
}

// isCertificateVerificationError reports whether err is a server certificate
// whose chain, host name or validity period did not verify. The WebSocket
// handshake may report it as text only, so the message Go's TLS stack gives it
// is matched too.
func isCertificateVerificationError(err error) bool {
	if err == nil {
		return false
	}

	var (
		verification *tls.CertificateVerificationError
		unknown      x509.UnknownAuthorityError
		hostname     x509.HostnameError
		invalid      x509.CertificateInvalidError
	)

	if errors.As(err, &verification) || errors.As(err, &unknown) || errors.As(err, &hostname) ||
		errors.As(err, &invalid) {
		return true
	}

	return strings.Contains(err.Error(), "tls: failed to verify certificate")
}
