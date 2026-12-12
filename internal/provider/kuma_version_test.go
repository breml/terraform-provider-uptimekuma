package provider

import (
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	kuma "github.com/breml/go-uptime-kuma-client"
)

// testAccSkipBelowKumaMajor skips an acceptance test on an Uptime Kuma server
// older than the given major version, such as a 3.x-only feature on the
// default 2.x image. A server whose version cannot be read, also after
// awaitServerVersion waited for it, fails the test rather than skipping it, so
// a broken gate cannot hide the test for good.
func testAccSkipBelowKumaMajor(t *testing.T, major int) {
	t.Helper()

	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("acceptance test, set %s to run it", resource.EnvTfAcc)
	}

	version := awaitServerVersion()

	got, ok := kumaMajorVersion(version)
	if !ok {
		t.Fatalf("cannot read the major version of Uptime Kuma %q", version)
	}

	if got < major {
		t.Skipf("needs Uptime Kuma %d.x or later, the server runs %s", major, version)
	}
}

// serverVersionWait bounds how long awaitServerVersion waits for the version.
const serverVersionWait = 5 * time.Second

// awaitServerVersion returns the version of the server under test. The server
// sends it in an info event after the login, which kuma.New does not wait for,
// so a test that runs right after TestMain connected may find it still empty.
// It returns "" if the version has not arrived within serverVersionWait.
func awaitServerVersion() string {
	deadline := time.Now().Add(serverVersionWait)

	for {
		version := outOfBandClient.ServerVersion()
		if version != "" || time.Now().After(deadline) {
			return version
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func TestKumaMajorVersion(t *testing.T) {
	t.Parallel()

	for version, want := range map[string]int{
		"2.5.13":       2,
		"3.0.0-beta.4": 3,
		"v3.1.0":       3,
		"10.0.0":       10,
		"":             -1,
		"nightly":      -1,
		"-1.0.0":       -1,
	} {
		got, ok := kumaMajorVersion(version)
		if want < 0 {
			if ok {
				t.Errorf("kumaMajorVersion(%q): expected no version, got %d", version, got)
			}

			continue
		}

		if !ok || got != want {
			t.Errorf("kumaMajorVersion(%q): expected %d, got %d (ok=%t)", version, want, got, ok)
		}
	}
}

// TestAccKumaVersionGate pins that testAccSkipBelowKumaMajor can read the
// version of every server the suite runs against: no supported server is
// older than 2.x, so the gate must neither skip nor fail here. A gate that
// cannot read the version fails the test.
func TestAccKumaVersionGate(t *testing.T) {
	testAccSkipBelowKumaMajor(t, 2)
}

// TestAccKumaVersionGateFrom pins that testAccSkipFromKumaMajor neither skips
// nor fails for a major version no server the suite runs against reaches. A
// gate that always skipped would hide every test behind it.
func TestAccKumaVersionGateFrom(t *testing.T) {
	testAccSkipFromKumaMajor(t, 100)
}

// fakeServerInfo stands in for *kuma.Client in the version checks.
type fakeServerInfo struct {
	version string
	scheme  kuma.AuthScheme
}

func (f fakeServerInfo) ServerVersion() string { return f.version }

func (f fakeServerInfo) AuthScheme() kuma.AuthScheme { return f.scheme }

func TestKumaServerBeforeV3(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		server fakeServerInfo
		want   bool
	}{
		"2.x over HTTP":                  {server: fakeServerInfo{"2.5.13", kuma.AuthSchemeHTTP}, want: true},
		"2.x over socket":                {server: fakeServerInfo{"2.5.13", kuma.AuthSchemeSocket}, want: true},
		"3.x over socket":                {server: fakeServerInfo{"3.0.0-beta.4", kuma.AuthSchemeSocket}, want: false},
		"3.x over HTTP":                  {server: fakeServerInfo{"3.0.0-beta.4", kuma.AuthSchemeHTTP}, want: false},
		"no version yet, socket":         {server: fakeServerInfo{"", kuma.AuthSchemeSocket}, want: true},
		"no version yet, HTTP":           {server: fakeServerInfo{"", kuma.AuthSchemeHTTP}, want: false},
		"unreadable version, HTTP":       {server: fakeServerInfo{"nightly", kuma.AuthSchemeHTTP}, want: false},
		"unreadable version, socket":     {server: fakeServerInfo{"nightly", kuma.AuthSchemeSocket}, want: true},
		"later major, scheme irrelevant": {server: fakeServerInfo{"4.0.0", kuma.AuthSchemeSocket}, want: false},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := kumaServerBeforeV3(tc.server); got != tc.want {
				t.Errorf("expected %t, got %t", tc.want, got)
			}
		})
	}
}

// settingsConfig builds a configuration of uptimekuma_settings in which only
// the given attributes are set.
func settingsConfig(t *testing.T, values map[string]tftypes.Value) tfsdk.Config {
	t.Helper()

	var schemaResp frameworkresource.SchemaResponse

	NewSettingsResource().Schema(t.Context(), frameworkresource.SchemaRequest{}, &schemaResp)

	objectType, ok := schemaResp.Schema.Type().TerraformType(t.Context()).(tftypes.Object)
	if !ok {
		t.Fatal("expected the settings schema to be an object")
	}

	attributes := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for name, attrType := range objectType.AttributeTypes {
		attributes[name] = tftypes.NewValue(attrType, nil)
	}

	maps.Copy(attributes, values)

	return tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objectType, attributes)}
}

func TestRejectKuma3OnlyFields(t *testing.T) {
	t.Parallel()

	boolean := func(b bool) tftypes.Value { return tftypes.NewValue(tftypes.Bool, b) }

	unknown := tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)

	tests := map[string]struct {
		server fakeServerInfo
		values map[string]tftypes.Value
		want   []string
	}{
		"3.x accepts both": {
			server: fakeServerInfo{"3.0.0-beta.4", kuma.AuthSchemeHTTP},
			values: map[string]tftypes.Value{"prometheus_api_enabled": boolean(true), "api_enabled": boolean(true)},
		},
		"2.x without them": {
			server: fakeServerInfo{"2.5.13", kuma.AuthSchemeSocket},
		},
		"2.x with an unknown value": {
			server: fakeServerInfo{"2.5.13", kuma.AuthSchemeSocket},
			values: map[string]tftypes.Value{"api_enabled": unknown},
		},
		"2.x refuses both, naming the version": {
			server: fakeServerInfo{"2.5.13", kuma.AuthSchemeSocket},
			values: map[string]tftypes.Value{"prometheus_api_enabled": boolean(true), "api_enabled": boolean(false)},
			want: []string{
				"prometheus_api_enabled needs Uptime Kuma 3.0 or later, the server runs 2.5.13.",
				"api_enabled needs Uptime Kuma 3.0 or later, the server runs 2.5.13.",
			},
		},
		"version not reported yet": {
			server: fakeServerInfo{"", kuma.AuthSchemeSocket},
			values: map[string]tftypes.Value{"api_enabled": boolean(true)},
			want:   []string{"api_enabled needs Uptime Kuma 3.0 or later, the server runs an older version."},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var diags diag.Diagnostics

			rejectKuma3OnlyFields(t.Context(), tc.server, settingsConfig(t, tc.values), &diags)

			if len(diags) != len(tc.want) {
				t.Fatalf("expected %d diagnostics, got %d: %v", len(tc.want), len(diags), diags)
			}

			for i, want := range tc.want {
				if diags[i].Severity() != diag.SeverityError || !strings.HasPrefix(diags[i].Detail(), want) {
					t.Errorf("diagnostic %d: expected an error starting with %q, got %v", i, want, diags[i])
				}
			}
		})
	}
}

// testAccSkipFromKumaMajor skips an acceptance test on an Uptime Kuma server
// of the given major version or later, such as a check that a 3.x-only
// feature is rejected by a 2.x server. Like testAccSkipBelowKumaMajor it fails
// the test on a server whose version cannot be read.
func testAccSkipFromKumaMajor(t *testing.T, major int) {
	t.Helper()

	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("acceptance test, set %s to run it", resource.EnvTfAcc)
	}

	version := awaitServerVersion()

	got, ok := kumaMajorVersion(version)
	if !ok {
		t.Fatalf("cannot read the major version of Uptime Kuma %q", version)
	}

	if got >= major {
		t.Skipf("needs Uptime Kuma older than %d.x, the server runs %s", major, version)
	}
}
