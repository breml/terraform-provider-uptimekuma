package provider

import (
	"os"
	"runtime"
	"strconv"
	"testing"

	"github.com/ory/dockertest/v3"
	"github.com/ory/dockertest/v3/docker"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// nonexistentPID is above pid_max on Linux (at most 2^22) and above the pid
// limit of macOS, so no process has it.
const nonexistentPID = 1 << 30

// TestKumaOwnerIsGone pins which owner labels count as dead. Everything it
// cannot tell for sure must keep the container.
func TestKumaOwnerIsGone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot be probed on Windows")
	}

	host, err := os.Hostname()
	if err != nil {
		t.Fatalf("hostname: %v", err)
	}

	ns := kumaPIDNamespace()
	owner := func(host string, pid string) string { return host + ":" + pid + ":" + ns }

	gone := strconv.Itoa(nonexistentPID)

	tests := []struct {
		name  string
		owner string
		want  bool
	}{
		{name: "the current process is alive", owner: kumaOwner(), want: false},
		{name: "a process that does not exist is gone", owner: owner(host, gone), want: true},
		{name: "a process on another host is kept", owner: owner("other-host", gone), want: false},
		{name: "a process in another PID namespace is kept", owner: host + ":" + gone + ":x", want: false},
		{name: "a label without a pid is kept", owner: host, want: false},
		{name: "a label with a bad pid is kept", owner: owner(host, "abc"), want: false},
		{name: "pid 0 is kept", owner: owner(host, "0"), want: false},
		{name: "a negative pid is kept", owner: owner(host, "-1"), want: false},
		{name: "an empty pid is kept", owner: owner(host, ""), want: false},
		{name: "a colon in the host is kept", owner: owner("a:b", gone), want: false},
		{name: "a process of another user is kept", owner: owner(host, "1"), want: false},
		{name: "an empty label is kept", owner: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := kumaOwnerIsGone(tc.owner)
			if got != tc.want {
				t.Errorf("kumaOwnerIsGone(%q) = %t, want %t", tc.owner, got, tc.want)
			}
		})
	}
}

// TestRemoveStaleKumaContainers checks against Docker that only the container
// of a dead owner is removed, and the one of the live test process is not.
func TestRemoveStaleKumaContainers(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs Docker, set TF_ACC")
	}

	if runtime.GOOS == "windows" {
		t.Skip("a process cannot be probed on Windows")
	}

	host, err := os.Hostname()
	if err != nil {
		t.Fatalf("hostname: %v", err)
	}

	pool, err := dockertest.NewPool("")
	if err != nil {
		t.Fatalf("docker pool: %v", err)
	}

	repository, tag := kumaImage()

	create := func(owner string) string {
		container, createErr := pool.Client.CreateContainer(docker.CreateContainerOptions{
			Config: &docker.Config{
				Image:  repository + ":" + tag,
				Labels: map[string]string{kumaOwnerLabel: owner},
			},
		})
		if createErr != nil {
			t.Fatalf("create container: %v", createErr)
		}

		t.Cleanup(func() {
			_ = pool.Client.RemoveContainer(docker.RemoveContainerOptions{ID: container.ID, Force: true})
		})

		return container.ID
	}

	dead := create(host + ":" + strconv.Itoa(nonexistentPID) + ":" + kumaPIDNamespace())
	live := create(kumaOwner())

	removeStaleKumaContainers(pool)

	_, err = pool.Client.InspectContainer(dead)
	if err == nil {
		t.Error("container of the dead owner was not removed")
	}

	_, err = pool.Client.InspectContainer(live)
	if err != nil {
		t.Errorf("container of the live owner was removed: %v", err)
	}
}
