package main

import (
	"errors"
	"net/url"
	"strings"

	"gcode/internal/contracts"
)

// hostTarget is where the phone sends its requests.
//
// Two shapes are accepted, and they are not equal:
//
//   - wss://relay.example:27656#host-id — the default. The relay forwards
//     opaque bytes; the host's own certificate is verified end to end inside
//     the stream, so the relay never sees plaintext.
//   - https://host.example:27655 — a debugging shortcut that reaches the host
//     directly. It requires the host to listen on a public port, which is no
//     longer what a normal deployment does.
//
// The fragment carries the host id because the address and the identity are two
// different things: one relay can serve several hosts, and the relay needs to
// know which one this phone means.
type hostTarget struct {
	// relay reports whether the host is reached through a relay.
	relay bool
	// relayURL is the relay's websocket base, for example
	// wss://gcode.yixi.top:27656.
	relayURL string
	// hostID names the host inside the relay.
	hostID string
	// address is what remote.Client takes: the host's own origin, for example
	// https://gcode.yixi.top. It is also the TLS name the certificate must
	// carry.
	address string
	// serverName is the name the host's certificate is checked against.
	serverName string
	// raw is what the person typed, kept so the saved credential compares the
	// same string the screen shows.
	raw string
}

// parseTarget reads a host address. Failures are written for the person holding
// the phone: each one says what to type instead of naming a parser rule.
func parseTarget(raw string) (hostTarget, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return hostTarget{}, errors.New("enter the host address: wss://relay.example:27656#host-id, or https://host.example:27655 for a direct debug connection")
	}
	// A relay address carries its host id in the fragment. url.Parse keeps it
	// apart from the query, and the two halves are re-joined here so the rest
	// of the client deals with one string.
	base, hostID := splitFragment(trimmed)
	parsed, err := url.Parse(base)
	if err != nil {
		return hostTarget{}, errors.New("that is not a valid address: it should look like wss://relay.example:27656#host-id")
	}
	switch parsed.Scheme {
	case "wss", "ws":
		return parseRelayTarget(trimmed, base, parsed, hostID)
	case "https", "http":
		if hostID != "" {
			return hostTarget{}, errors.New("https:// is a direct debug connection: drop the #host-id part, or use wss:// for the relay")
		}
		address, err := contracts.ValidateRemoteURL(base)
		if err != nil {
			return hostTarget{}, err
		}
		name, err := hostName(address)
		if err != nil {
			return hostTarget{}, err
		}
		return hostTarget{address: address, serverName: name, raw: trimmed}, nil
	case "":
		return hostTarget{}, errors.New("the host address needs a scheme: wss://relay.example:27656#host-id, or https://host.example:27655 for a direct debug connection")
	default:
		return hostTarget{}, errors.New("the host address must start with wss:// (through the relay) or https:// (direct debug connection)")
	}
}

// parseRelayTarget validates the relay shape. The relay speaks websocket, so the
// address is a websocket URL; the host behind it is named by the fragment.
func parseRelayTarget(raw, base string, parsed *url.URL, hostID string) (hostTarget, error) {
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Path != "" && parsed.Path != "/" {
		return hostTarget{}, errors.New("accept a relay address with no user, path or query: wss://relay.example:27656#host-id")
	}
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		return hostTarget{}, errors.New("a relay address has to name its host: put #host-id after the address, for example wss://relay.example:27656#abc123")
	}
	name := parsed.Hostname()
	if name == "" {
		return hostTarget{}, errors.New("the relay address has no host name: it should look like wss://relay.example:27656#host-id")
	}
	return hostTarget{
		relay:    true,
		relayURL: base,
		hostID:   hostID,
		// The host behind the relay serves its own TLS, so the origin the
		// protocol runs against is the host name itself. The relay's port is
		// the relay's business, not the host's.
		address:    "https://" + name,
		serverName: name,
		raw:        raw,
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

// hostName returns the name part of an http(s) address, which is what a
// certificate is checked against.
func hostName(address string) (string, error) {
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
