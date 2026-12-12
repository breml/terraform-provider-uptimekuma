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

// kumaServerBelowMajor reports whether the server the client is connected to
// runs an Uptime Kuma major version below the given one. The server reports
// its version in an event after the login, which may not have arrived yet;
// until it has, the way the client logged in stands in for it: only Uptime
// Kuma 2.x and earlier take the login on the Socket.IO API.
func kumaServerBelowMajor(client *kuma.Client, major int) bool {
	got, ok := kumaMajorVersion(client.ServerVersion())
	if ok {
		return got < major
	}

	return major > 2 && client.AuthScheme() == kuma.AuthSchemeSocket
}
