package client

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
)

// ErrInvalidCACertificate is returned, wrapped, for a CACertificate that holds
// no PEM certificate x509.CertPool.AppendCertsFromPEM can parse.
var ErrInvalidCACertificate = errors.New("ca certificate holds no parseable PEM certificate")

// ValidateCACertificate reports, with ErrInvalidCACertificate, a PEM bundle
// that holds no certificate x509.CertPool.AppendCertsFromPEM can parse. Blocks
// of another type and certificates that do not parse are skipped, the way
// AppendCertsFromPEM skips them, so a bundle passes as long as one of its
// certificates does. An empty bundle trusts nothing extra and passes.
func ValidateCACertificate(pemBundle string) error {
	if pemBundle == "" {
		return nil
	}

	if !x509.NewCertPool().AppendCertsFromPEM([]byte(pemBundle)) {
		return ErrInvalidCACertificate
	}

	return nil
}

// caTLSConfig returns the TLS configuration that trusts the CA certificates of
// pemBundle in addition to the system's, or nil for an empty bundle, which
// keeps the client's default verification. It falls back to an empty pool
// where the system pool cannot be loaded, so the configured CAs are trusted
// either way.
func caTLSConfig(pemBundle string) (*tls.Config, error) {
	if pemBundle == "" {
		return nil, nil //nolint:nilnil // No CA configured is not an error, and asks for no TLS config.
	}

	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}

	if !pool.AppendCertsFromPEM([]byte(pemBundle)) {
		return nil, ErrInvalidCACertificate
	}

	return &tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	}, nil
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
