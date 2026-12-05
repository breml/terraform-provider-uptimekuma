package provider

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// kumaMajorVersion returns the major version of an Uptime Kuma version string
// such as "2.5.13" or "3.0.0-beta.4", and false if it has none.
func kumaMajorVersion(version string) (int, bool) {
	major, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(version), "v"), ".")

	n, err := strconv.Atoi(major)
	if err != nil || n < 0 {
		return 0, false
	}

	return n, true
}

// testAccSkipBelowKumaMajor skips an acceptance test on an Uptime Kuma server
// older than the given major version, such as a 3.x-only feature on the
// default 2.x image. A server whose version cannot be read fails the test
// rather than skipping it, so a broken gate cannot hide the test for good.
func testAccSkipBelowKumaMajor(t *testing.T, major int) {
	t.Helper()

	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("acceptance test, set %s to run it", resource.EnvTfAcc)
	}

	version := outOfBandClient.ServerVersion()

	got, ok := kumaMajorVersion(version)
	if !ok {
		t.Fatalf("cannot read the major version of Uptime Kuma %q", version)
	}

	if got < major {
		t.Skipf("needs Uptime Kuma %d.x or later, the server runs %s", major, version)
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
// version of the server under test: it skips on 2.x and lets a 3.x server
// through.
func TestAccKumaVersionGate(t *testing.T) {
	testAccSkipBelowKumaMajor(t, 2)
	testAccSkipBelowKumaMajor(t, 3)

	if got, _ := kumaMajorVersion(outOfBandClient.ServerVersion()); got < 3 {
		t.Errorf("expected the gate to skip on Uptime Kuma %d.x", got)
	}
}
