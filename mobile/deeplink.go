package main

import (
	"net/url"
	"strings"
)

// connectLink is what gcode://connect?host=…&code=… names: the host this phone
// should talk to, and the pairing code when it is new to that host.
//
// The link exists because a phone is pointed at a host by whoever hands it the
// address: typing a URL into a soft keyboard on a device is the slowest and
// most error-prone part of setting the client up, and it is the part no
// automated run can do for a person. A link carries the same fields the
// connect screen shows, so the screen stays the source of truth for what they
// mean.
type connectLink struct {
	Host string
	Code string
}

// connectPrefix is the route a connect link opens.
const connectPrefix = "gcode://connect"

// parseConnectLink reads a gcode://connect link. It reports false for any other
// link, including gcode://framegate, so the caller keeps its existing routes.
// A link with no host names nothing to connect to and is not a connect link.
func parseConnectLink(raw string) (connectLink, bool) {
	if !strings.HasPrefix(raw, connectPrefix) {
		return connectLink{}, false
	}
	// gcode://connectx is a different route, not this one with a suffix.
	if rest := raw[len(connectPrefix):]; rest != "" && rest[0] != '?' && rest[0] != '#' {
		return connectLink{}, false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return connectLink{}, false
	}
	host := strings.TrimSpace(parsed.Query().Get("host"))
	if host == "" {
		return connectLink{}, false
	}
	return connectLink{Host: host, Code: strings.TrimSpace(parsed.Query().Get("code"))}, true
}
