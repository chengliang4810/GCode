package contracts

import (
	"errors"
	"net/url"
	"strings"
)

// Target is where a remote client sends its requests. Two shapes are accepted
// and they are not equal:
//
//   - wss://relay.example:27656#host-id — the default. The relay forwards
//     opaque bytes, and the host's own certificate is verified end to end
//     inside the stream, so the relay never sees plaintext.
//   - https://host.example:27655 — an explicitly chosen debugging shortcut that
//     reaches the host directly. It needs the host to listen on a reachable
//     port, which is no longer what a normal deployment does.
//
// The fragment carries the host id because the address and the identity are two
// different things: one relay can serve several hosts, and the relay needs to
// know which one this client means.
type Target struct {
	// Relay reports whether the host is reached through a relay.
	Relay bool
	// RelayURL is the relay's websocket base, for example
	// wss://relay.example:27656, without the host id.
	RelayURL string
	// HostID names the host inside the relay; empty for a direct target.
	HostID string
	// Origin is the HTTP origin the protocol runs against, for example
	// https://relay.example or https://host.example:27655. It is also what the
	// remote client stores and what the request URL is built from.
	Origin string
	// ServerName is the name the host's certificate is checked against.
	ServerName string
	// Raw is the normalised address the client saved, so a stored credential
	// compares the same string the settings screen shows.
	Raw string
}

// ParseTarget reads either address shape. Failures are written for the person
// who typed the address: each one says what to enter instead of naming a parser
// rule. The returned address is trimmed and has no trailing slash, so two
// spellings of one host compare equal.
func ParseTarget(raw string) (Target, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return Target{}, errors.New("enter the host address: wss://relay.example:27656#host-id, or https://host.example:27655 for a direct debug connection")
	}
	// A relay address carries its host id in the fragment. url.Parse keeps the
	// two apart, so they are split here and the rest of the client works with
	// one string.
	base, hostID := splitFragment(trimmed)
	parsed, err := url.Parse(base)
	if err != nil {
		return Target{}, errors.New("that is not a valid address: it should look like wss://relay.example:27656#host-id")
	}
	switch parsed.Scheme {
	case "wss", "ws":
		return parseRelayTarget(trimmed, base, parsed, hostID)
	case "https", "http":
		if hostID != "" {
			return Target{}, errors.New("https:// is a direct debug connection: drop the #host-id part, or use wss:// for the relay")
		}
		address, err := ValidateRemoteURL(base)
		if err != nil {
			return Target{}, err
		}
		name, err := originHostName(address)
		if err != nil {
			return Target{}, err
		}
		return Target{Origin: address, ServerName: name, Raw: address}, nil
	case "":
		return Target{}, errors.New("the host address needs a scheme: wss://relay.example:27656#host-id, or https://host.example:27655 for a direct debug connection")
	default:
		return Target{}, errors.New("the host address must start with wss:// (through the relay) or https:// (direct debug connection)")
	}
}

// parseRelayTarget validates the relay shape. The relay speaks websocket, so the
// address is a websocket URL; the host behind it is named by the fragment.
func parseRelayTarget(raw, base string, parsed *url.URL, hostID string) (Target, error) {
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Path != "" && parsed.Path != "/" {
		return Target{}, errors.New("accept a relay address with no user, path or query: wss://relay.example:27656#host-id")
	}
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		return Target{}, errors.New("a relay address has to name its host: put #host-id after the address, for example wss://relay.example:27656#abc123")
	}
	name := parsed.Hostname()
	if name == "" {
		return Target{}, errors.New("the relay address has no host name: it should look like wss://relay.example:27656#host-id")
	}
	return Target{
		Relay:    true,
		RelayURL: base,
		HostID:   hostID,
		// The host behind the relay serves its own TLS, so the origin the
		// protocol runs against is that host name itself. The relay's port is
		// the relay's business, not the host's.
		Origin:     "https://" + name,
		ServerName: name,
		Raw:        raw,
	}, nil
}

// splitFragment separates an address from the "#host-id" suffix. Only the first
// '#' separates: everything after it is the identity, which is a single token.
func splitFragment(raw string) (base, fragment string) {
	if index := strings.Index(raw, "#"); index >= 0 {
		return raw[:index], raw[index+1:]
	}
	return raw, ""
}

// originHostName returns the name part of an http(s) address, which is what a
// certificate is checked against.
func originHostName(address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	name := parsed.Hostname()
	if name == "" {
		return "", errors.New("the host address has no host name")
	}
	return name, nil
}
