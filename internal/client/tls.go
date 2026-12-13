package client

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidCACertificate is returned, wrapped, for a CACertificate that is
// not a PEM bundle of certificates, see ValidateCACertificate.
var ErrInvalidCACertificate = errors.New("invalid ca certificate")

// pemCertificateType is the PEM block type of an X.509 certificate.
const pemCertificateType = "CERTIFICATE"

// ValidateCACertificate reports, wrapping ErrInvalidCACertificate, a PEM bundle
// that holds no certificate, a block that is not a CERTIFICATE (a private key
// from a combined server.pem, a certificate request), a certificate that does
// not parse, and a block cut short before its END line. Each is named by its
// position in the bundle, never by its content. x509.CertPool.AppendCertsFromPEM
// skips all of these without a word, so a bundle with one good certificate
// would pass with the CA the user meant to trust silently missing. Text outside
// the blocks, such as the subject lines openssl prints, is allowed. An empty
// bundle trusts nothing extra and passes.
func ValidateCACertificate(pemBundle string) error {
	if pemBundle == "" {
		return nil
	}

	rest := []byte(pemBundle)
	blocks := 0

	for {
		block, remaining := pem.Decode(rest)
		if block == nil {
			break
		}

		blocks++
		rest = remaining

		if block.Type != pemCertificateType {
			return fmt.Errorf("%w: block %d is a %q, not a %s", ErrInvalidCACertificate, blocks, block.Type,
				pemCertificateType)
		}

		_, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return fmt.Errorf("%w: block %d: %w", ErrInvalidCACertificate, blocks, err)
		}
	}

	if bytes.Contains(rest, []byte("-----BEGIN")) {
		return fmt.Errorf("%w: block %d is not complete PEM, is its -----END line missing?",
			ErrInvalidCACertificate, blocks+1)
	}

	if blocks == 0 {
		return fmt.Errorf("%w: no PEM certificate found", ErrInvalidCACertificate)
	}

	return nil
}

// caTLSConfig returns the TLS configuration that trusts the CA certificates of
// pemBundle in addition to the system's, or nil for an empty bundle, which
// keeps the client's default verification. A system pool that cannot be
// loaded is an error rather than an empty pool, which would silently trust the
// configured CAs only.
func caTLSConfig(pemBundle string) (*tls.Config, error) {
	if pemBundle == "" {
		return nil, nil //nolint:nilnil // No CA configured is not an error, and asks for no TLS config.
	}

	err := ValidateCACertificate(pemBundle)
	if err != nil {
		return nil, err
	}

	pool, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("load system certificate pool: %w", err)
	}

	pool.AppendCertsFromPEM([]byte(pemBundle))

	return &tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	}, nil
}

// IsCertificateVerificationError reports whether err is a server certificate
// whose chain, host name or validity period did not verify. The WebSocket
// handshake may report it as text only, so the message Go's TLS stack gives it
// is matched too.
func IsCertificateVerificationError(err error) bool {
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

// normalizeFingerprint renders a certificate fingerprint for the pool identity:
// without the "sha256 Fingerprint=" prefix openssl prints, without ':'
// separators and in lower case, so two spellings of one pin share a
// connection. It reads the prefix the way kuma.WithCertificateFingerprint
// does; a value with any other prefix is returned as it is: kuma.New rejects
// it, and it must not match a pin that kuma.New accepted.
func normalizeFingerprint(fingerprint string) string {
	value := strings.TrimSpace(fingerprint)

	if algorithm, rest, found := strings.Cut(value, "="); found {
		name, label, _ := strings.Cut(strings.ToLower(strings.TrimSpace(algorithm)), " ")
		if name != "sha256" || label != "fingerprint" {
			return fingerprint
		}

		value = strings.TrimSpace(rest)
	}

	return strings.ToLower(strings.ReplaceAll(value, ":", ""))
}

// caCertificateDigest renders a CA bundle for the pool mismatch message: unset,
// or the start of its SHA-256, which tells two bundles apart without printing
// one in full.
func caCertificateDigest(pemBundle string) string {
	if pemBundle == "" {
		return "unset"
	}

	sum := sha256.Sum256([]byte(pemBundle))

	return fmt.Sprintf("sha256:%s", hex.EncodeToString(sum[:8]))
}
