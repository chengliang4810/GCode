package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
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
	// RelayPassword is supplied by the caller from local configuration.
	RelayPassword string
	// Relay reports whether the host is reached through a relay.
	Relay bool
	// RelayURL is the relay's websocket base, for example
	// wss://relay.example:27656, without the host id.
	RelayURL string
	// HostID names the host inside the relay; empty for a direct target.
	HostID string
	// HostSPKI pins the inner host TLS key when its certificate is self-signed.
	HostSPKI string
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
		return parseRelayTarget(parsed, hostID)
	case "https", "http":
		pin := ""
		if hostID != "" {
			value, ok := strings.CutPrefix(hostID, "sha256=")
			decoded, err := hex.DecodeString(value)
			if !ok || parsed.Scheme != "https" || err != nil || len(decoded) != sha256.Size {
				return Target{}, errors.New("HTTPS direct addresses only support a #sha256= certificate fingerprint")
			}
			pin = strings.ToLower(value)
		}
		address, err := ValidateRemoteURL(base)
		if err != nil {
			return Target{}, err
		}
		name, err := originHostName(address)
		if err != nil {
			return Target{}, err
		}
		raw := address
		if pin != "" {
			raw += "#sha256=" + pin
		}
		return Target{Origin: address, ServerName: name, HostSPKI: pin, Raw: raw}, nil
	case "":
		return Target{}, errors.New("the host address needs a scheme: wss://relay.example:27656#host-id, or https://host.example:27655 for a direct debug connection")
	default:
		return Target{}, errors.New("the host address must start with wss:// (through the relay) or https:// (direct debug connection)")
	}
}

// parseRelayTarget validates the relay shape. The relay speaks websocket, so the
// address is a websocket URL; the host behind it is named by the fragment.
func parseRelayTarget(parsed *url.URL, hostID string) (Target, error) {
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Path != "" && parsed.Path != "/" {
		return Target{}, errors.New("accept a relay address with no user, path or query: wss://relay.example:27656#host-id")
	}
	hostID = strings.TrimSpace(hostID)
	hostID, pin, pinned := strings.Cut(hostID, "@sha256=")
	if hostID == "" {
		return Target{}, errors.New("a relay address has to name its host: put #host-id after the address, for example wss://relay.example:27656#abc123")
	}
	if pinned {
		if decoded, err := hex.DecodeString(pin); err != nil || len(decoded) != sha256.Size {
			return Target{}, errors.New("the host fingerprint after @sha256= must contain 64 hexadecimal characters")
		}
		pin = strings.ToLower(pin)
	}
	name := strings.ToLower(parsed.Hostname())
	if name == "" {
		return Target{}, errors.New("the relay address has no host name: it should look like wss://relay.example:27656#host-id")
	}
	originHost := name
	if strings.Contains(name, ":") {
		originHost = "[" + name + "]"
	}
	relayHost := originHost
	port := parsed.Port()
	if port != "" && !(parsed.Scheme == "wss" && port == "443") && !(parsed.Scheme == "ws" && port == "80") {
		relayHost = net.JoinHostPort(name, port)
	}
	base := (&url.URL{Scheme: parsed.Scheme, Host: relayHost}).String()
	raw := base + "#" + hostID
	if pinned {
		raw += "@sha256=" + pin
	}
	return Target{
		Relay:    true,
		RelayURL: base,
		HostID:   hostID,
		HostSPKI: pin,
		// The host behind the relay serves its own TLS, so the origin the
		// protocol runs against is that host name itself. The relay's port is
		// the relay's business, not the host's.
		Origin:     (&url.URL{Scheme: "https", Host: originHost}).String(),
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
