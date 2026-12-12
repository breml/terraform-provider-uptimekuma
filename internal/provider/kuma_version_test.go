package provider

import (
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
