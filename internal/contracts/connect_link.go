package contracts

import (
	"net/url"
	"strings"
)

// ConnectLink is what gcode://connect?host=…&code=… names: the host this phone
// should talk to, and the pairing code when it is new to that host.
//
// The link exists because a phone is pointed at a host by whoever hands it the
// address: typing a URL into a soft keyboard on a device is the slowest and
// most error-prone part of setting the client up, and it is the part no
// automated run can do for a person. A link carries the same fields the
// connect screen shows, so the screen stays the source of truth for what they
// mean.
//
// A relay address names its host after a '#', which a URL treats as the start of
// a fragment. The link therefore spells the whole address the way a person reads
// it:
//
//	gcode://connect?host=wss://gcode.yixi.top:27656#abc123
//
// and ParseConnectLink puts the fragment back onto the address, so the phone
// receives the same string someone would have typed.
type ConnectLink struct {
	Host string
	Code string
	Name string
}

// connectPrefix is the route a connect link opens.
const connectPrefix = "gcode://connect"

// ParseConnectLink reads a gcode://connect link. It reports false for any other
// link, including gcode://framegate, so the caller keeps its existing routes.
// A link with no host names nothing to connect to and is not a connect link.
//
// The pairing code may come before or after the '#host-id', because a URL
// fragment runs to the end of the string: in
// "…?host=wss://relay:27656#host-id&code=K" the code arrives inside the
// fragment, and it is read from there. Both spellings name the same host.
func ParseConnectLink(raw string) (ConnectLink, bool) {
	if !strings.HasPrefix(raw, connectPrefix) {
		return ConnectLink{}, false
	}
	// gcode://connectx is a different route, not this one with a suffix.
	if rest := raw[len(connectPrefix):]; rest != "" && rest[0] != '?' && rest[0] != '#' {
		return ConnectLink{}, false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ConnectLink{}, false
	}
	query := parsed.Query()
	host := strings.TrimSpace(query.Get("host"))
	if host == "" {
		return ConnectLink{}, false
	}
	code := strings.TrimSpace(query.Get("code"))
	fragment := strings.TrimSpace(parsed.Fragment)
	// A fragment that carries "&" is the rest of the query wearing the wrong
	// hat: its first segment is the host id, the remainder holds the code.
	if index := strings.Index(fragment, "&"); index >= 0 {
		if code == "" {
			if tail, err := url.ParseQuery(fragment[index+1:]); err == nil {
				code = strings.TrimSpace(tail.Get("code"))
			}
		}
		fragment = strings.TrimSpace(fragment[:index])
	}
	// The fragment belongs to the address when the address names a relay host.
	if fragment != "" && !strings.Contains(host, "#") {
		host += "#" + fragment
	}
	return ConnectLink{Host: host, Code: code, Name: strings.TrimSpace(query.Get("name"))}, true
}
