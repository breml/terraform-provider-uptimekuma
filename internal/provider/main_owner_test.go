package provider

import (
	"os"
	"runtime"
	"strconv"
	"testing"
)

func TestKumaOwnerIsGone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot be probed on Windows")
	}

	host, err := os.Hostname()
	if err != nil {
		t.Fatalf("hostname: %v", err)
	}

	tests := []struct {
		name  string
		owner string
		want  bool
	}{
		{name: "the current process is alive", owner: kumaOwner(), want: false},
		{name: "a process that does not exist is gone", owner: host + ":" + strconv.Itoa(1<<30), want: true},
		{
			name:  "a process on another host is not told apart from a live one",
			owner: "other-host:" + strconv.Itoa(1<<30),
			want:  false,
		},
		{name: "a label without a pid is kept", owner: host, want: false},
		{name: "a label with a bad pid is kept", owner: host + ":abc", want: false},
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
