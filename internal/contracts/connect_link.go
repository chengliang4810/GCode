package contracts

import (
	"net/url"
	"strings"
)

type ConnectLink struct {
	Host string
	Code string
	Name string
}

const connectPrefix = "gcode://connect"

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
