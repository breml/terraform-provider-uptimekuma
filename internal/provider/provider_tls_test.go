package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	kuma "github.com/breml/go-uptime-kuma-client"

	"github.com/breml/terraform-provider-uptimekuma/internal/client"
)

// selfSignedServer returns a TLS server that refuses every request with a 403,
// so a connection that gets past the TLS handshake fails with an auth scheme
// probe error, together with its certificate in PEM and its fingerprint.
func selfSignedServer(t *testing.T) (server *httptest.Server, certPEM string, fingerprint string) {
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

func TestValidFingerprint(t *testing.T) {
	t.Parallel()

	hexFingerprint := strings.Repeat("ab", sha256.Size)
	colons := strings.TrimSuffix(strings.Repeat("AB:", sha256.Size), ":")

	tests := []struct {
		fingerprint string
		want        bool
	}{
		{fingerprint: hexFingerprint, want: true},
		{fingerprint: strings.ToUpper(hexFingerprint), want: true},
		{fingerprint: colons, want: true},
		{fingerprint: "sha256 Fingerprint=" + colons, want: true},
		{fingerprint: "SHA256 Fingerprint=" + colons, want: true},
		{fingerprint: "  " + hexFingerprint + "\n", want: true},
		{fingerprint: "sha1 Fingerprint=" + colons, want: false},
		{fingerprint: hexFingerprint[2:], want: false},
		{fingerprint: hexFingerprint + "ab", want: false},
		{fingerprint: "A" + colons[2:], want: false},
		{fingerprint: strings.Replace(colons, ":", "::", 1), want: false},
		{fingerprint: strings.Repeat("zz", sha256.Size), want: false},
	}

	for _, tc := range tests {
		if got := validFingerprint(tc.fingerprint); got != tc.want {
			t.Errorf("validFingerprint(%q) = %v, want %v", tc.fingerprint, got, tc.want)
		}
	}
}

// TestValidFingerprint_MatchesClient pins that what validFingerprint accepts,
// the real client accepts too, and the other way round, so the plan-time check
// cannot drift from the client's.
func TestValidFingerprint_MatchesClient(t *testing.T) {
	t.Parallel()

	colons := strings.TrimSuffix(strings.Repeat("AB:", sha256.Size), ":")

	for _, fingerprint := range []string{
		strings.Repeat("ab", sha256.Size),
		"sha256 Fingerprint=" + colons,
		"sha1 Fingerprint=" + colons,
		"A" + colons[2:],
		"abc",
	} {
		// Port 1 refuses the connection, so an accepted fingerprint fails
		// with a transport error instead.
		_, err := kuma.New(t.Context(), "https://127.0.0.1:1", "", "",
			kuma.WithCertificateFingerprint(fingerprint), kuma.WithAuthScheme(kuma.AuthSchemeHTTP),
			kuma.WithConnectTimeout(5*time.Second))

		clientAccepts := !client.IsTLSConfigError(err)
		if clientAccepts != validFingerprint(fingerprint) {
			t.Errorf("fingerprint %q: client accepts %v, validFingerprint %v (%v)",
				fingerprint, clientAccepts, validFingerprint(fingerprint), err)
		}
	}
}

func TestValidateTLS(t *testing.T) {
	t.Parallel()

	_, certPEM, fingerprint := selfSignedServer(t)

	tests := []struct {
		name        string
		endpoint    types.String
		ca          types.String
		fingerprint types.String
		sources     envSources
		want        []string
		wantDetail  string
	}{
		{name: "nothing set"},
		{name: "ca certificate", ca: types.StringValue(certPEM)},
		{
			name:        "fingerprint with https",
			endpoint:    types.StringValue("https://kuma"),
			fingerprint: types.StringValue(fingerprint),
		},
		{
			name:        "fingerprint with wss",
			endpoint:    types.StringValue("wss://kuma"),
			fingerprint: types.StringValue(fingerprint),
		},
		{
			name:     "fingerprint with endpoint not known yet",
			endpoint: types.StringUnknown(), fingerprint: types.StringValue(fingerprint),
		},
		{name: "unknown values", ca: types.StringUnknown(), fingerprint: types.StringUnknown()},
		{
			name:       "invalid ca certificate",
			ca:         types.StringValue("not a certificate"),
			want:       []string{"invalid ca_certificate@ca_certificate"},
			wantDetail: "the provider attribute ca_certificate",
		},
		{
			name:       "invalid ca certificate from environment",
			ca:         types.StringValue("not a certificate"),
			sources:    envSources{"ca_certificate": caCertificateEnvironmentVariable},
			want:       []string{"invalid ca_certificate@ca_certificate"},
			wantDetail: "the environment variable UPTIMEKUMA_CA_CERTIFICATE",
		},
		{
			name:        "malformed fingerprint",
			endpoint:    types.StringValue("https://kuma"),
			fingerprint: types.StringValue("abc"),
			want:        []string{"invalid certificate_fingerprint@certificate_fingerprint"},
		},
		{
			name:        "fingerprint with http",
			endpoint:    types.StringValue("http://kuma"),
			fingerprint: types.StringValue(fingerprint),
			want:        []string{"certificate_fingerprint requires https@certificate_fingerprint"},
			wantDetail:  `uses "http"`,
		},
		{
			name:        "both",
			endpoint:    types.StringValue("https://kuma"),
			ca:          types.StringValue(certPEM),
			fingerprint: types.StringValue(fingerprint),
			sources:     envSources{"certificate_fingerprint": certificateFingerprintEnvironmentVariable},
			want:        []string{"certificate_fingerprint conflicts with ca_certificate@certificate_fingerprint"},
			wantDetail: "the environment variable UPTIMEKUMA_CERTIFICATE_FINGERPRINT and the provider " +
				"attribute ca_certificate are both set",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			model := nullProviderModel()
			model.Endpoint = orNull(tc.endpoint)
			model.CACertificate = orNull(tc.ca)
			model.CertificateFingerprint = orNull(tc.fingerprint)

			var diags diag.Diagnostics

			validateTLS(&model, tc.sources, &diags)

			got := errorSummariesWithPath(t, diags)
			if fmt.Sprint(got) != fmt.Sprint(append([]string{}, tc.want...)) {
				t.Fatalf("expected errors %v, got %v", tc.want, got)
			}

			if tc.wantDetail != "" && !strings.Contains(diags.Errors()[0].Detail(), tc.wantDetail) {
				t.Errorf("expected the detail to contain %q, got %q", tc.wantDetail, diags.Errors()[0].Detail())
			}
		})
	}
}

// orNull returns s, or a null string for the zero value.
func orNull(s types.String) types.String {
	if s.Equal(types.String{}) {
		return types.StringNull()
	}

	return s
}

func TestApplyTLSEnvironmentDefaults(t *testing.T) {
	t.Setenv(caCertificateEnvironmentVariable, "ca-from-env")
	t.Setenv(certificateFingerprintEnvironmentVariable, "fingerprint-from-env")

	model := nullProviderModel()
	sources := envSources{}

	applyTLSEnvironmentDefaults(&model, sources)

	if model.CACertificate.ValueString() != "ca-from-env" ||
		model.CertificateFingerprint.ValueString() != "fingerprint-from-env" {
		t.Errorf("expected both values from the environment, got %v and %v",
			model.CACertificate, model.CertificateFingerprint)
	}

	if sources["ca_certificate"] != caCertificateEnvironmentVariable ||
		sources["certificate_fingerprint"] != certificateFingerprintEnvironmentVariable {
		t.Errorf("expected both sources recorded, got %v", sources)
	}

	configured := nullProviderModel()
	configured.CACertificate = types.StringValue("ca-from-config")
	configured.CertificateFingerprint = types.StringUnknown()
	sources = envSources{}

	applyTLSEnvironmentDefaults(&configured, sources)

	if configured.CACertificate.ValueString() != "ca-from-config" || !configured.CertificateFingerprint.IsUnknown() {
		t.Errorf("expected the configured values to win, got %v and %v",
			configured.CACertificate, configured.CertificateFingerprint)
	}

	if len(sources) != 0 {
		t.Errorf("expected no sources recorded, got %v", sources)
	}
}

func TestBuildClientConfig_TLS(t *testing.T) {
	t.Parallel()

	model := nullProviderModel()
	model.CACertificate = types.StringValue("ca")
	model.CertificateFingerprint = types.StringValue("ab")

	config := buildClientConfig(&model, clientOptions{})

	if config.CACertificate != "ca" || config.CertificateFingerprint != "ab" {
		t.Errorf("expected the TLS attributes in the client config, got %q and %q",
			config.CACertificate, config.CertificateFingerprint)
	}
}

// TestConfigure_TLSFailsBeforeConnecting pins that Configure reports a
// malformed or conflicting TLS attribute, from the configuration or from the
// environment, before it connects. The endpoint is a port nothing listens on.
func TestConfigure_TLSFailsBeforeConnecting(t *testing.T) {
	str := func(value string) tftypes.Value { return tftypes.NewValue(tftypes.String, value) }

	fingerprint := strings.Repeat("ab", sha256.Size)

	tests := []struct {
		name     string
		env      map[string]string
		values   map[string]tftypes.Value
		want     string
		endpoint string
	}{
		{
			name: "fingerprint from environment next to http",
			env:  map[string]string{certificateFingerprintEnvironmentVariable: fingerprint},
			want: "certificate_fingerprint requires https@certificate_fingerprint",
		},
		{
			name:     "invalid ca certificate from environment",
			env:      map[string]string{caCertificateEnvironmentVariable: "garbage"},
			want:     "invalid ca_certificate@ca_certificate",
			endpoint: "https://127.0.0.1:1",
		},
		{
			name:     "fingerprint in config, ca certificate from environment",
			env:      map[string]string{caCertificateEnvironmentVariable: "garbage"},
			values:   map[string]tftypes.Value{"certificate_fingerprint": str(fingerprint)},
			want:     "invalid ca_certificate@ca_certificate",
			endpoint: "https://127.0.0.1:1",
		},
		{
			name: "unknown fingerprint",
			values: map[string]tftypes.Value{
				"certificate_fingerprint": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
			want: "unknown certificate_fingerprint@certificate_fingerprint",
		},
		{
			name:   "unknown ca certificate",
			values: map[string]tftypes.Value{"ca_certificate": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)},
			want:   "unknown ca_certificate@ca_certificate",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearCredentialEnvironment(t)
			t.Setenv("UPTIMEKUMA_ENDPOINT", "")

			for name, value := range tc.env {
				t.Setenv(name, value)
			}

			target := tc.endpoint
			if target == "" {
				target = "http://127.0.0.1:1"
			}

			values := map[string]tftypes.Value{"endpoint": str(target)}
			maps.Copy(values, tc.values)

			req := provider.ConfigureRequest{Config: providerConfigValue(t, values)}

			var resp provider.ConfigureResponse

			(&UptimeKumaProvider{}).Configure(t.Context(), req, &resp)

			got := errorSummariesWithPath(t, resp.Diagnostics)
			if len(got) == 0 || !containsString(got, tc.want) {
				t.Fatalf("expected the error %q, got %v", tc.want, got)
			}

			if resp.ResourceData != nil {
				t.Error("expected no provider data after a failed Configure")
			}
		})
	}
}

func containsString(values []string, want string) bool {
	return slices.Contains(values, want)
}

// TestValidateConfig_TLS pins what `terraform validate` reports about the TLS
// attributes written in the configuration.
func TestValidateConfig_TLS(t *testing.T) {
	str := func(value string) tftypes.Value { return tftypes.NewValue(tftypes.String, value) }

	clearCredentialEnvironment(t)

	req := provider.ValidateConfigRequest{Config: providerConfigValue(t, map[string]tftypes.Value{
		"endpoint":                str("https://kuma.example.com"),
		"ca_certificate":          str("garbage"),
		"certificate_fingerprint": str(strings.Repeat("ab", sha256.Size)),
	})}

	var resp provider.ValidateConfigResponse

	(&UptimeKumaProvider{}).ValidateConfig(t.Context(), req, &resp)

	want := []string{
		"invalid ca_certificate@" + path.Root("ca_certificate").String(),
		"certificate_fingerprint conflicts with ca_certificate@" + path.Root("certificate_fingerprint").String(),
	}

	if got := errorSummariesWithPath(t, resp.Diagnostics); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("expected errors %v, got %v", want, got)
	}
}

// TestConnectionError_TLS_RealClient pins the diagnostic for the certificate
// errors the real client reports against a server with a self-signed
// certificate, and that a trusted certificate gets past the handshake to the
// server's own answer.
func TestConnectionError_TLS_RealClient(t *testing.T) {
	t.Parallel()

	server, certPEM, fingerprint := selfSignedServer(t)

	tests := []struct {
		name        string
		config      client.Config
		wantSummary string
		wantDetail  string
	}{
		{
			name:        "untrusted certificate",
			wantSummary: "Uptime Kuma certificate is not trusted",
			wantDetail:  "`ca_certificate`",
		},
		{
			name:        "mismatching fingerprint",
			config:      client.Config{CertificateFingerprint: strings.Repeat("00", sha256.Size)},
			wantSummary: "Uptime Kuma certificate does not match certificate_fingerprint",
			wantDetail:  "the server's is " + fingerprint,
		},
		{
			name:        "trusted CA",
			config:      client.Config{CACertificate: certPEM},
			wantSummary: "Unexpected answer to the auth scheme detection",
		},
		{
			name:        "matching fingerprint",
			config:      client.Config{CertificateFingerprint: fingerprint},
			wantSummary: "Unexpected answer to the auth scheme detection",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			config := tc.config
			config.Endpoint = server.URL
			config.ConnectTimeout = 10 * time.Second

			_, err := client.New(t.Context(), &config)
			if err == nil {
				t.Fatal("expected the connection to fail")
			}

			summary, detail := connectionError(config.Endpoint, err, requestSecretsOf(&config))
			if summary != tc.wantSummary {
				t.Errorf("expected summary %q, got %q: %s", tc.wantSummary, summary, detail)
			}

			if !strings.Contains(detail, tc.wantDetail) {
				t.Errorf("expected detail to contain %q, got:\n%s", tc.wantDetail, detail)
			}
		})
	}
}

func TestConnectionError_TLS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		err         error
		wantSummary string
	}{
		{
			name:        "invalid ca certificate",
			err:         fmt.Errorf("check ca certificate: %w", client.ErrInvalidCACertificate),
			wantSummary: "invalid ca_certificate",
		},
		{
			name:        "rejected fingerprint",
			err:         &kuma.RequestConfigError{Option: kuma.RequestConfigCertificateFingerprint},
			wantSummary: "Invalid certificate_fingerprint or ca_certificate",
		},
		{
			name:        "fingerprint mismatch",
			err:         fmt.Errorf("login failed: %w", kuma.ErrCertificateFingerprintMismatch),
			wantSummary: "Uptime Kuma certificate does not match certificate_fingerprint",
		},
		{
			name: "verification failure as text",
			err: errors.New(`dial websocket: tls: failed to verify certificate: x509: certificate signed ` +
				`by unknown authority`),
			wantSummary: "Uptime Kuma certificate is not trusted",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			summary, detail := connectionError("https://kuma.example.com", tc.err, withoutRequestSecrets)
			if summary != tc.wantSummary {
				t.Errorf("expected summary %q, got %q: %s", tc.wantSummary, summary, detail)
			}
		})
	}
}
