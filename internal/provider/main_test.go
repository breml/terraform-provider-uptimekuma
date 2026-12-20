package provider

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/ory/dockertest/v3"
	"github.com/ory/dockertest/v3/docker"

	kuma "github.com/breml/go-uptime-kuma-client"

	"github.com/breml/terraform-provider-uptimekuma/internal/client"
)

// The account the acceptance tests sign in as. The password satisfies the
// rules an Uptime Kuma 3.x server applies to the first user (at least eight
// characters); `admin1` cannot be created there. The leak check is turned off
// on the container, see kumaContainerEnv.
const (
	username = "admin"
	password = "Kuma-Test-8f4Q2xR9p"
)

// defaultKumaImage is the Uptime Kuma the acceptance tests run against unless
// UPTIME_KUMA_IMAGE names another one, such as
// louislam/uptime-kuma:3.0.0-beta.4 for the 3.x line. The CI workflow reads
// this constant to pre-pull the image.
const defaultKumaImage = "louislam/uptime-kuma:2.5.13"

// kumaImage returns the repository and tag of the Uptime Kuma image to test
// against.
func kumaImage() (repository string, tag string) {
	image := os.Getenv("UPTIME_KUMA_IMAGE")
	if image == "" {
		image = defaultKumaImage
	}

	repository, tag, ok := strings.Cut(image, ":")
	if !ok {
		return image, "latest"
	}

	return repository, tag
}

// kumaContainerEnv is the environment of the test container: a 3.x server
// checks the first user's password against the Have I Been Pwned database,
// which the test password has no business with. 2.x ignores the variable.
func kumaContainerEnv() []string {
	return []string{"UPTIME_KUMA_DISABLE_LEAK_PWD_CHECK=1"}
}

// kumaOwnerLabel is the label that marks an Uptime Kuma test container with
// the test process that owns it, as "<hostname>:<pid>:<pid namespace>".
const kumaOwnerLabel = "terraform-provider-uptimekuma.acctest-owner"

// kumaPIDNamespace returns the inode of the PID namespace of the current
// process, or "" where the system has none to tell (not Linux). A pid only
// means something inside the namespace it belongs to.
func kumaPIDNamespace() string {
	link, err := os.Readlink("/proc/self/ns/pid")
	if err != nil {
		return ""
	}

	_, inode, ok := strings.Cut(strings.TrimSuffix(link, "]"), "[")
	if !ok {
		return ""
	}

	return inode
}

// kumaOwner returns the value of kumaOwnerLabel for the current process.
func kumaOwner() string {
	host, err := os.Hostname()
	if err != nil {
		log.Printf("Warning: no hostname, its test container is never removed as stale: %v", err)

		host = "unknown"
	}

	return host + ":" + strconv.Itoa(os.Getpid()) + ":" + kumaPIDNamespace()
}

// kumaOwnerIsGone reports whether owner, a value of kumaOwnerLabel, names a
// process on this host and in this PID namespace that no longer runs. The
// deferred purge in runTests cannot run when the process dies without
// unwinding: the Terraform helper of terraform-plugin-testing calls os.Exit if
// it cannot find or download Terraform, and go test panics on a timeout. Such a
// container outlives its owner and is removed by the next run. Anything that
// cannot be told for sure is not gone: another host or PID namespace, an
// unparsable label, or an error other than "no such process". A reused pid
// keeps the container, which is the safe direction. Containers from before the
// label carried the namespace are kept for good.
func kumaOwnerIsGone(owner string) bool {
	if runtime.GOOS == "windows" {
		return false // No signal 0 to probe a process with.
	}

	host, rest, ok := strings.Cut(owner, ":")
	if !ok {
		return false
	}

	pidText, namespace, _ := strings.Cut(rest, ":")

	ownHost, err := os.Hostname()
	if err != nil || host != ownHost || namespace != kumaPIDNamespace() {
		return false
	}

	pid, err := strconv.Atoi(pidText)
	if err != nil || pid <= 0 {
		log.Printf("Warning: test container with the unusable owner %q is kept", owner)

		return false
	}

	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}

	err = process.Signal(syscall.Signal(0))
	if err == nil || errors.Is(err, syscall.EPERM) {
		return false
	}

	if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
		return true
	}

	log.Printf("Warning: cannot tell if the owner %q of a test container runs, it is kept: %v", owner, err)

	return false
}

// removeStaleKumaContainers removes the test containers whose owning process
// is gone, see kumaOwnerIsGone. It only logs what goes wrong, because a stale
// container does not stop the tests.
func removeStaleKumaContainers(pool *dockertest.Pool) {
	containers, err := pool.Client.ListContainers(docker.ListContainersOptions{
		All:     true,
		Filters: map[string][]string{"label": {kumaOwnerLabel}},
	})
	if err != nil {
		log.Printf("Warning: could not list stale test containers: %v", err)

		return
	}

	for _, stale := range containers {
		if !kumaOwnerIsGone(stale.Labels[kumaOwnerLabel]) {
			continue
		}

		err = pool.Client.RemoveContainer(docker.RemoveContainerOptions{
			ID:            stale.ID,
			Force:         true,
			RemoveVolumes: true,
		})
		if _, ok := errors.AsType[*docker.NoSuchContainer](err); ok {
			continue // Another run removed it first.
		}

		if err != nil {
			log.Printf("Warning: could not remove stale test container %.12s: %v", stale.ID, err)

			continue
		}

		log.Printf("Removed stale test container %.12s of the dead process %s", stale.ID, stale.Labels[kumaOwnerLabel])
	}
}

var endpoint string //nolint:gochecknoglobals // OK in tests.

// outOfBandClient is a dedicated kuma client for out-of-band operations in
// acceptance tests (e.g. deleting resources externally in disappears tests).
// It is separate from the provider's pooled connection to genuinely simulate
// external side effects, and is created once in TestMain to avoid Uptime
// Kuma's login rate limiting.
var outOfBandClient *kuma.Client //nolint:gochecknoglobals // OK in tests.

// kumaContainer is the Uptime Kuma container of the acceptance tests, for the
// few that have to act on the server by other means than the client, see
// testAccEnableAPIKey. It is nil unless TF_ACC is set.
var kumaContainer *dockertest.Resource //nolint:gochecknoglobals // OK in tests.

// startKumaContainer pulls the image to test against, creates a container based
// on it and runs it. The caller purges the container.
func startKumaContainer(pool *dockertest.Pool) (*dockertest.Resource, error) {
	repository, tag := kumaImage()

	removeStaleKumaContainers(pool)

	container, err := pool.RunWithOptions(&dockertest.RunOptions{
		Repository: repository,
		Tag:        tag,
		Env:        kumaContainerEnv(),
		Labels:     map[string]string{kumaOwnerLabel: kumaOwner()},
	}, func(config *docker.HostConfig) {
		// set AutoRemove to true so that stopped container goes away by itself.
		// It does not help a container whose owner died: that one keeps running
		// and is removed by removeStaleKumaContainers.
		config.AutoRemove = true
		config.RestartPolicy = docker.RestartPolicy{
			Name: "no",
		}
	})
	if err != nil {
		return nil, fmt.Errorf("run container %s:%s: %w", repository, tag, err)
	}

	return container, nil
}

// kumaEndpoint returns the URL of the Uptime Kuma in container.
func kumaEndpoint(container *dockertest.Resource) string {
	return "http://localhost:" + container.GetPort("3001/tcp")
}

// setupKuma waits for the Uptime Kuma at url, creates the admin user on it and
// returns the client that did. It retries with an exponential backoff, because
// the application in the container might not be ready to accept connections
// yet.
func setupKuma(pool *dockertest.Pool, url string) (*kuma.Client, error) {
	var kumaClient *kuma.Client

	err := pool.Retry(func() error {
		var retryErr error
		kumaClient, retryErr = kuma.New(
			context.Background(),
			url,
			username,
			password,
			kuma.WithAutosetup(),
			kuma.WithLogLevel(kuma.LogLevel(os.Getenv("SOCKETIO_LOG_LEVEL"))),
			kuma.WithConnectTimeout(30*time.Second),
		)

		return retryErr
	})
	if err != nil {
		return nil, fmt.Errorf("set up uptime kuma at %s: %w", url, err)
	}

	return kumaClient, nil
}

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) (exitcode int) {
	// We only start the docker based test application, if the TF_ACC env var is
	// set because they're slow.
	if os.Getenv(resource.EnvTfAcc) != "" {
		// uses a sensible default on windows (tcp/http) and linux/osx (socket)
		pool, err := dockertest.NewPool("")
		if err != nil {
			log.Fatalf("Could not construct pool: %v", err)
		}

		// uses pool to try to connect to Docker
		err = pool.Client.Ping()
		if err != nil {
			log.Fatalf("Could not connect to Docker: %v", err)
		}

		container, err := startKumaContainer(pool)
		if err != nil {
			log.Fatalf("Could not start resource: %v", err)
		}

		kumaContainer = container

		// No container.Expire here, on purpose. dockertest implements it as
		// `go StopContainer(id, seconds)`, an immediate
		// POST /containers/{id}/stop?t=seconds, where `seconds` is only the
		// SIGTERM-to-SIGKILL grace and not a delay before stopping. Nothing
		// about it schedules a stop `seconds` from now, so it was never the
		// safety net it looked like: what it asks for is a `docker stop` right
		// now, which for a suite that needs the container for the whole run is
		// the opposite of what was wanted. (Why it never actually killed a run
		// is unclear - a direct probe against the image showed the container
		// still up and its shutdown handler never entered - so this is about
		// dropping a call that cannot do the job, not about fixing a failure.)
		//
		// The deferred purge below is the real cleanup, and the timeout-minutes
		// on the "Run acceptance tests" step in .github/workflows/test.yml is
		// the outer backstop.

		// Register container cleanup immediately so the container is always
		// purged, even if the connection retry below fails.
		defer func() {
			// Close the out-of-band client (may be nil if connection failed).
			if outOfBandClient != nil {
				disconnectErr := outOfBandClient.Disconnect()
				if disconnectErr != nil {
					log.Printf("Warning: failed to disconnect out-of-band client: %v", disconnectErr)
					exitcode = 1
				}
			}

			// Close the connection pool before purging the container.
			closeErr := client.CloseGlobalPool()
			if closeErr != nil {
				log.Printf("Warning: failed to close connection pool: %v", closeErr)
				exitcode = 1
			}

			purgeErr := pool.Purge(container)
			if purgeErr != nil {
				log.Printf("Warning: could not purge resource: %v", purgeErr)
				exitcode = 1
			}
		}()

		endpoint = kumaEndpoint(container)

		// This first connection is kept as the out-of-band client for
		// disappears tests.
		//
		// On 3.x it normally signs in twice: before the admin user exists,
		// which the server refuses, and after the setup. Apart from that, the
		// suite only signs in on this server to open the pooled provider
		// connection: once, and again after a test that closes it, see
		// testAccIsolatePool. Keep it that way: a 3.x server allows three
		// sign-ins per ten seconds per address, so per-test logins would get
		// rate limited. TestAccProviderLogin, which needs more of them, runs a
		// server of its own.
		outOfBandClient, err = setupKuma(pool, endpoint)
		if err != nil {
			log.Printf("Could not connect to uptime kuma: %v", err)
			return 1 // exitcode
		}
	}

	// The terraform tests create a fresh connection pool, which we close after
	// all tests have been executed. Use log.Printf + exitcode instead of
	// log.Fatalf to avoid os.Exit skipping earlier deferred cleanups.
	defer func() {
		err := client.CloseGlobalPool()
		if err != nil {
			log.Printf("Failed to close connection pool after tests: %v", err)
			exitcode = 1
		}
	}()

	return m.Run()
}

func providerConfig() string {
	return fmt.Sprintf(`
provider "uptimekuma" {
  endpoint = %[1]q
  username = %[2]q
  password = %[3]q
}
`, endpoint, username, password)
}
