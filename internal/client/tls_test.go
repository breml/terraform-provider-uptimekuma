package client

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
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

	_, otherPEM := generatedCertificate(t, time.Now().Add(time.Hour))

	keyOnly := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("secret-key")}))
	garbage := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("garbage")}))
	truncated, _, _ := strings.Cut(certPEM, "-----END")

	tests := []struct {
		name    string
		bundle  string
		wantErr string
	}{
		{name: "empty", bundle: ""},
		{name: "certificate", bundle: certPEM},
		{name: "two certificates", bundle: certPEM + otherPEM},
		{
			name:   "text around the blocks",
			bundle: "subject=CN = Example\n" + certPEM + "# second\n" + otherPEM + "\n# end\n",
		},
		{name: "not PEM", bundle: "not a certificate", wantErr: "no PEM certificate found"},
		{name: "private key only", bundle: keyOnly, wantErr: `block 1 is a "PRIVATE KEY"`},
		{name: "private key after a certificate", bundle: certPEM + keyOnly, wantErr: `block 2 is a "PRIVATE KEY"`},
		{name: "certificate that does not parse", bundle: garbage, wantErr: "block 1: x509:"},
		{name: "damaged certificate next to a good one", bundle: certPEM + garbage, wantErr: "block 2: x509:"},
		{name: "last block without END line", bundle: otherPEM + truncated, wantErr: "block 2 is not complete PEM"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := ValidateCACertificate(tc.bundle)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}

				return
			}

			if !errors.Is(err, ErrInvalidCACertificate) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected ErrInvalidCACertificate containing %q, got %v", tc.wantErr, err)
			}

			if strings.Contains(err.Error(), "secret-key") || strings.Contains(err.Error(), "BEGIN") {
				t.Errorf("expected the error not to quote the bundle, got %v", err)
			}
		})
	}
}

// generatedCertificate returns a self-signed certificate for 127.0.0.1 that
// expires at notAfter, as a tls.Certificate to serve and in PEM. It differs
// from the certificate every httptest server shares.
func generatedCertificate(t *testing.T, notAfter time.Time) (certificate tls.Certificate, certPEM string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: "uptime-kuma test"},
		NotBefore:             notAfter.Add(-24 * time.Hour),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// TestCATrust_RealClient_Rejects pins that a configured CA adds trust without
// switching verification off: the real client still refuses a certificate the
// CA did not issue, one for another host name and one that expired. Without
// these, a CA path that skipped verification would pass every other test.
func TestCATrust_RealClient_Rejects(t *testing.T) {
	t.Parallel()

	server, certPEM, _ := tlsServer(t)
	_, otherPEM := generatedCertificate(t, time.Now().Add(time.Hour))

	expiredCert, expiredPEM := generatedCertificate(t, time.Now().Add(-time.Hour))
	expired := httptest.NewUnstartedServer(http.NotFoundHandler())
	expired.TLS = &tls.Config{Certificates: []tls.Certificate{expiredCert}, MinVersion: tls.VersionTLS12}
	expired.StartTLS()
	t.Cleanup(expired.Close)

	tests := []struct {
		name     string
		endpoint string
		ca       string
		want     string
	}{
		{name: "CA that did not issue it", endpoint: server.URL, ca: otherPEM, want: "unknown authority"},
		{
			// The httptest certificate is issued for 127.0.0.1, ::1 and
			// example.com, not for localhost.
			name:     "other host name",
			endpoint: strings.Replace(server.URL, "127.0.0.1", "localhost", 1),
			ca:       certPEM,
			want:     "localhost",
		},
		{name: "expired", endpoint: expired.URL, ca: expiredPEM, want: "expired"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			config := Config{
				Endpoint:       tc.endpoint,
				CACertificate:  tc.ca,
				ConnectTimeout: 10 * time.Second,
				MaxRetries:     0,
			}

			_, err := newClientDirect(t.Context(), &config)
			if err == nil {
				t.Fatal("expected the certificate to be refused")
			}

			if !IsCertificateVerificationError(err) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("expected a certificate verification error naming %q, got %v", tc.want, err)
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

// TestFingerprint_Permanent pins that a mismatching fingerprint, a rejected
// TLS configuration and a certificate that does not verify end the retries
// after the first attempt: the server presents the same certificate again.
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
		{name: "unverified certificate", wantAttempts: 1},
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

	pinned := Config{Endpoint: "https://localhost:3001", CertificateFingerprint: "ab:CD:ef"}
	pinnedPool := &Pool{config: &pinned}

	for _, spelling := range []string{"abcdef", "ABCDEF", "sha256 Fingerprint=AB:CD:EF", " SHA256 Fingerprint= ab:cd:ef "} {
		requested := pinned
		requested.CertificateFingerprint = spelling

		if !pinnedPool.configMatches(&requested) {
			t.Errorf("expected fingerprint %q to match %q", spelling, pinned.CertificateFingerprint)
		}
	}

	for _, other := range []string{"abcdee", "md5 Fingerprint=ab:cd:ef"} {
		requested := pinned
		requested.CertificateFingerprint = other

		if pinnedPool.configMatches(&requested) {
			t.Errorf("expected fingerprint %q not to match %q", other, pinned.CertificateFingerprint)
		}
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
