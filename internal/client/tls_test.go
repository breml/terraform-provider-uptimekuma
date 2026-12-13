package client

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	kuma "github.com/breml/go-uptime-kuma-client"
)

// tlsServer returns a TLS server that answers every request like an access
// proxy refusing it, so a connection that gets past the TLS handshake fails
// with an auth scheme probe error instead of a certificate error. It also
// returns the server's self-signed certificate in PEM and its fingerprint.
func tlsServer(t *testing.T) (server *httptest.Server, certPEM string, fingerprint string) {
	t.Helper()

	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(server.Close)

	raw := server.Certificate().Raw
	sum := sha256.Sum256(raw)

	return server, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})), hex.EncodeToString(sum[:])
}

func TestValidateCACertificate(t *testing.T) {
	t.Parallel()

	_, certPEM, _ := tlsServer(t)

	keyOnly := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("key")}))

	tests := []struct {
		name    string
		bundle  string
		wantErr bool
	}{
		{name: "empty", bundle: ""},
		{name: "certificate", bundle: certPEM},
		{name: "certificate after another block", bundle: keyOnly + certPEM},
		{name: "not PEM", bundle: "not a certificate", wantErr: true},
		{name: "private key only", bundle: keyOnly, wantErr: true},
		{
			name:    "certificate that does not parse",
			bundle:  string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("garbage")})),
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := ValidateCACertificate(tc.bundle)
			if tc.wantErr != errors.Is(err, ErrInvalidCACertificate) {
				t.Errorf("expected error %v, got %v", tc.wantErr, err)
			}
		})
	}
}

// TestCATLSConfig pins that the configured CA is trusted on top of the system
// pool, and that no TLS configuration is built without one.
func TestCATLSConfig(t *testing.T) {
	t.Parallel()

	server, certPEM, _ := tlsServer(t)

	cfg, err := caTLSConfig("")
	if err != nil || cfg != nil {
		t.Fatalf("expected no TLS config and no error without a CA, got %v, %v", cfg, err)
	}

	_, err = caTLSConfig("garbage")
	if !errors.Is(err, ErrInvalidCACertificate) {
		t.Fatalf("expected ErrInvalidCACertificate, got %v", err)
	}

	cfg, err = caTLSConfig(certPEM)
	if err != nil {
		t.Fatalf("expected a TLS config, got %v", err)
	}

	_, err = server.Certificate().Verify(x509.VerifyOptions{Roots: cfg.RootCAs, DNSName: "127.0.0.1"})
	if err != nil {
		t.Errorf("expected the configured CA to verify the server certificate, got %v", err)
	}
}

// TestNew_RejectsInvalidCACertificate pins that a bundle without a certificate
// is rejected before the pool and before any connection attempt.
func TestNew_RejectsInvalidCACertificate(t *testing.T) {
	t.Parallel()

	_, err := New(t.Context(), &Config{Endpoint: "https://127.0.0.1:1", CACertificate: "garbage"})
	if !errors.Is(err, ErrInvalidCACertificate) {
		t.Fatalf("expected ErrInvalidCACertificate, got %v", err)
	}
}

// TestTLSOptions_RealClient pins what the real client makes of the CA
// certificate and the pinned fingerprint against a server with a self-signed
// certificate. A connection that gets past the handshake fails with the
// server's 403, as an auth scheme probe error.
func TestTLSOptions_RealClient(t *testing.T) {
	t.Parallel()

	server, certPEM, fingerprint := tlsServer(t)

	upper := strings.ToUpper(fingerprint)

	var colons []string
	for i := 0; i < len(upper); i += 2 {
		colons = append(colons, upper[i:i+2])
	}

	tests := []struct {
		name   string
		config Config
		check  func(t *testing.T, err error)
	}{
		{
			name:   "untrusted self-signed certificate",
			config: Config{},
			check: func(t *testing.T, err error) {
				t.Helper()

				if !strings.Contains(err.Error(), "tls: failed to verify certificate") {
					t.Errorf("expected a certificate verification error, got %v", err)
				}
			},
		},
		{name: "trusted CA", config: Config{CACertificate: certPEM}, check: wantProbeError},
		{name: "matching fingerprint", config: Config{CertificateFingerprint: fingerprint}, check: wantProbeError},
		{
			name:   "matching fingerprint as openssl prints it",
			config: Config{CertificateFingerprint: "sha256 Fingerprint=" + strings.Join(colons, ":")},
			check:  wantProbeError,
		},
		{
			name:   "mismatching fingerprint",
			config: Config{CertificateFingerprint: strings.Repeat("00", sha256.Size)},
			check: func(t *testing.T, err error) {
				t.Helper()

				if !errors.Is(err, kuma.ErrCertificateFingerprintMismatch) {
					t.Errorf("expected ErrCertificateFingerprintMismatch, got %v", err)
				}
			},
		},
		{
			name:   "malformed fingerprint",
			config: Config{CertificateFingerprint: "abc"},
			check:  wantTLSConfigError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			config := tc.config
			config.Endpoint = server.URL
			config.ConnectTimeout = 10 * time.Second
			config.MaxRetries = 0

			_, err := newClientDirect(t.Context(), &config)
			if err == nil {
				t.Fatal("expected the connection to fail")
			}

			tc.check(t, err)
		})
	}
}

func wantProbeError(t *testing.T, err error) {
	t.Helper()

	if !IsAuthSchemeProbeError(err) {
		t.Errorf("expected the TLS handshake to pass and the probe to fail, got %v", err)
	}
}

func wantTLSConfigError(t *testing.T, err error) {
	t.Helper()

	if !IsTLSConfigError(err) {
		t.Errorf("expected IsTLSConfigError, got %v", err)
	}
}

// TestFingerprint_Permanent pins that a mismatching fingerprint and a rejected
// TLS configuration end the retries after the first attempt, while a
// certificate that does not verify is retried like any other transport error.
func TestFingerprint_Permanent(t *testing.T) {
	t.Parallel()

	server, _, _ := tlsServer(t)

	tests := []struct {
		name         string
		fingerprint  string
		endpoint     string
		wantAttempts int
	}{
		{name: "mismatch", fingerprint: strings.Repeat("ab", sha256.Size), wantAttempts: 1},
		{name: "malformed", fingerprint: "zz", wantAttempts: 1},
		{
			name:         "next to http",
			fingerprint:  strings.Repeat("ab", sha256.Size),
			endpoint:     "http://127.0.0.1:1",
			wantAttempts: 1,
		},
		{name: "unverified certificate", wantAttempts: 2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			endpoint := tc.endpoint
			if endpoint == "" {
				endpoint = server.URL
			}

			config := Config{
				Endpoint:               endpoint,
				CertificateFingerprint: tc.fingerprint,
				ConnectTimeout:         10 * time.Second,
				MaxRetries:             1,
			}

			var attempts int

			_, err := newClientDirectWithRetry(t.Context(), &config, countingConnect(&attempts), noDelay)
			if err == nil {
				t.Fatal("expected the connection to fail")
			}

			if attempts != tc.wantAttempts {
				t.Errorf("expected %d attempt(s), got %d: %v", tc.wantAttempts, attempts, err)
			}
		})
	}
}

func TestIsTLSConfigError(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		&kuma.RequestConfigError{Option: kuma.RequestConfigCertificateFingerprint},
		fmt.Errorf("connect: %w", &kuma.RequestConfigError{Option: kuma.RequestConfigTLSConfig}),
	} {
		if !IsTLSConfigError(err) {
			t.Errorf("expected IsTLSConfigError for %v", err)
		}
	}

	for _, err := range []error{
		nil,
		&kuma.RequestConfigError{Option: kuma.RequestConfigHeaders},
		kuma.ErrCertificateFingerprintMismatch,
	} {
		if IsTLSConfigError(err) {
			t.Errorf("expected no IsTLSConfigError for %v", err)
		}
	}
}

func TestPool_ConfigMatches_TLS(t *testing.T) {
	t.Parallel()

	base := Config{Endpoint: "https://localhost:3001", CACertificate: "ca-pem"}
	pool := &Pool{config: &base}

	same := base
	if !pool.configMatches(&same) {
		t.Error("expected configMatches to return true for identical TLS settings")
	}

	for name, mutate := range map[string]func(*Config){
		"other CA":       func(c *Config) { c.CACertificate = "other-pem" },
		"no CA":          func(c *Config) { c.CACertificate = "" },
		"fingerprint":    func(c *Config) { c.CACertificate, c.CertificateFingerprint = "", "ab" },
		"CA fingerprint": func(c *Config) { c.CertificateFingerprint = "ab" },
	} {
		requested := base
		mutate(&requested)

		if pool.configMatches(&requested) {
			t.Errorf("%s: expected configMatches to return false", name)
		}
	}
}

// TestPool_GetOrCreate_MismatchNamesTLS pins that the mismatch message tells
// two CA bundles apart by a digest instead of printing them.
func TestPool_GetOrCreate_MismatchNamesTLS(t *testing.T) {
	t.Parallel()

	pool := &Pool{client: &kuma.Client{}, config: &Config{Endpoint: "https://localhost:3001"}}

	_, err := pool.GetOrCreate(t.Context(), &Config{
		Endpoint:               "https://localhost:3001",
		CACertificate:          "-----BEGIN CERTIFICATE-----",
		CertificateFingerprint: "ab",
	})
	if err == nil {
		t.Fatal("expected a config mismatch error, got nil")
	}

	message := err.Error()

	if strings.Contains(message, "BEGIN CERTIFICATE") {
		t.Errorf("expected the mismatch message not to print the CA bundle, got %q", message)
	}

	for _, want := range []string{
		`ca_certificate=unset certificate_fingerprint=""`,
		`ca_certificate=sha256:`,
		`certificate_fingerprint="ab"`,
	} {
		if !strings.Contains(message, want) {
			t.Errorf("expected the mismatch message to contain %q, got %q", want, message)
		}
	}
}
