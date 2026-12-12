package provider

import (
	"strconv"
	"strings"

	kuma "github.com/breml/go-uptime-kuma-client"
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

// serverInfo is the part of *kuma.Client that kumaServerBeforeV3 needs. It
// exists so the check can be exercised without a server, see
// kuma_version_test.go.
type serverInfo interface {
	// ServerVersion is the version the server reported, or empty while its
	// info event has not arrived.
	ServerVersion() string
	// AuthScheme is how the client logged in.
	AuthScheme() kuma.AuthScheme
}

// kumaServerBeforeV3 reports whether the server runs Uptime Kuma 2.x or
// earlier. The server reports its version in an event after the login, which
// may not have arrived yet; until it has, the way the client logged in stands
// in for it: only Uptime Kuma 2.x and earlier take the login on the Socket.IO
// API. That stand-in tells 3.x apart from older releases and nothing finer,
// which is why the check is not one for an arbitrary major version.
func kumaServerBeforeV3(server serverInfo) bool {
	got, ok := kumaMajorVersion(server.ServerVersion())
	if ok {
		return got < 3
	}

	return server.AuthScheme() == kuma.AuthSchemeSocket
}
