package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

type TargetError string

func (e TargetError) Error() string { return string(e) }

type Target struct {
	RelayPassword string
	Relay         bool
	RelayURL      string
	LANAddress    string
	HostID        string
	HostSPKI      string
	Origin        string
	ServerName    string
	Raw           string
}

func ParseTarget(raw string) (Target, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return Target{}, TargetError("Enter the host address: wss://relay.example:27656#host-id, or https://host.example:27655 for a direct debug connection.")
	}
	base, hostID, _ := strings.Cut(trimmed, "#")
	parsed, err := url.Parse(base)
	if err != nil {
		return Target{}, TargetError("That is not a valid address: it should look like wss://relay.example:27656#host-id.")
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
				return Target{}, TargetError("HTTPS direct addresses only support a #sha256= certificate fingerprint.")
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
		return Target{}, TargetError("The host address needs a scheme: wss://relay.example:27656#host-id, or https://host.example:27655 for a direct debug connection.")
	default:
		return Target{}, TargetError("The host address must start with wss:// (through the relay) or https:// (direct debug connection).")
	}
}

func parseRelayTarget(parsed *url.URL, hostID string) (Target, error) {
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Path != "" && parsed.Path != "/" {
		return Target{}, TargetError("A relay address carries no user, path or query: use wss://relay.example:27656#host-id.")
	}
	hostID = strings.TrimSpace(hostID)
	hostID, lan, hybrid := strings.Cut(hostID, "@lan=")
	hostID, pin, pinned := strings.Cut(hostID, "@sha256=")
	if hostID == "" {
		return Target{}, TargetError("A relay address has to name its host: put #host-id after the address, for example wss://relay.example:27656#abc123.")
	}
	if pinned {
		if decoded, err := hex.DecodeString(pin); err != nil || len(decoded) != sha256.Size {
			return Target{}, TargetError("The host fingerprint after @sha256= must contain 64 hexadecimal characters.")
		}
		pin = strings.ToLower(pin)
	}
	if hybrid {
		endpoint, err := LANEndpoint(lan)
		if !pinned || parsed.Scheme != "wss" || err != nil {
			return Target{}, TargetError("A LAN route requires WSS, a pinned host and a private IP with a port.")
		}
		lan = endpoint.String()
	}
	name := strings.ToLower(parsed.Hostname())
	if name == "" {
		return Target{}, TargetError("The relay address has no host name: it should look like wss://relay.example:27656#host-id.")
	}
	originHost := name
	if strings.Contains(name, ":") {
		originHost = "[" + name + "]"
	}
	relayHost := originHost
	port := parsed.Port()
	defaultPort := parsed.Scheme == "wss" && port == "443" || parsed.Scheme == "ws" && port == "80"
	if port != "" && !defaultPort {
		relayHost = net.JoinHostPort(name, port)
	}
	base := (&url.URL{Scheme: parsed.Scheme, Host: relayHost}).String()
	raw := base + "#" + hostID
	if pinned {
		raw += "@sha256=" + pin
	}
	if hybrid {
		raw += "@lan=" + lan
	}
	return Target{
		Relay:      true,
		LANAddress: lan,
		RelayURL:   base,
		HostID:     hostID,
		HostSPKI:   pin,
		Origin:     (&url.URL{Scheme: "https", Host: originHost}).String(),
		ServerName: name,
		Raw:        raw,
	}, nil
}

func originHostName(address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	name := parsed.Hostname()
	if name == "" {
		return "", TargetError("The host address has no host name.")
	}
	return name, nil
}

// LANEndpoint restricts optional relay routes to literal private addresses.
func LANEndpoint(address string) (netip.AddrPort, error) {
	endpoint, err := netip.ParseAddrPort(address)
	if err != nil || !endpoint.Addr().IsPrivate() || endpoint.Addr().Zone() != "" || endpoint.Port() == 0 {
		return netip.AddrPort{}, TargetError("Enter a private HTTPS IP address with a port for the LAN route.")
	}
	return endpoint, nil
}
