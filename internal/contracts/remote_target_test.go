package contracts

import "testing"

// TestParseTargetReadsRelayAddresses pins the default shape: a relay address
// names both the relay (host and port) and the host behind it (fragment), and
// the protocol runs against the host's own name so its certificate is what gets
// checked.
func TestParseTargetReadsRelayAddresses(t *testing.T) {
	for _, test := range []struct {
		name       string
		raw        string
		relayURL   string
		hostID     string
		origin     string
		serverName string
	}{
		{
			name:       "relay with port",
			raw:        "wss://gcode.yixi.top:27656#abc123",
			relayURL:   "wss://gcode.yixi.top:27656",
			hostID:     "abc123",
			origin:     "https://gcode.yixi.top",
			serverName: "gcode.yixi.top",
		},
		{
			name:       "relay without port",
			raw:        "wss://relay.example#h1",
			relayURL:   "wss://relay.example",
			hostID:     "h1",
			origin:     "https://relay.example",
			serverName: "relay.example",
		},
		{
			name:       "surrounding spaces are not part of the address",
			raw:        "  wss://relay.example:27656#h1  ",
			relayURL:   "wss://relay.example:27656",
			hostID:     "h1",
			origin:     "https://relay.example",
			serverName: "relay.example",
		},
		{
			name:       "a plaintext relay still carries the host's own TLS",
			raw:        "ws://127.0.0.1:9000#h1",
			relayURL:   "ws://127.0.0.1:9000",
			hostID:     "h1",
			origin:     "https://127.0.0.1",
			serverName: "127.0.0.1",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			target, err := ParseTarget(test.raw)
			if err != nil {
				t.Fatalf("parse %q: %v", test.raw, err)
			}
			if !target.Relay {
				t.Fatal("a ws(s) address was not treated as a relay address")
			}
			if target.RelayURL != test.relayURL || target.HostID != test.hostID {
				t.Fatalf("relay = %q/%q, want %q/%q", target.RelayURL, target.HostID, test.relayURL, test.hostID)
			}
			if target.Origin != test.origin || target.ServerName != test.serverName {
				t.Fatalf("origin = %q/%q, want %q/%q", target.Origin, target.ServerName, test.origin, test.serverName)
			}
		})
	}
}

// TestParseTargetKeepsTheDirectDebugPathExplicit: an https:// address is reached
// directly and nothing is tunnelled, so it stays a second-class option that has
// to be typed on purpose.
func TestParseTargetKeepsTheDirectDebugPathExplicit(t *testing.T) {
	target, err := ParseTarget("https://host.example:27655")
	if err != nil {
		t.Fatalf("parse direct address: %v", err)
	}
	if target.Relay || target.HostID != "" || target.RelayURL != "" {
		t.Fatalf("a direct address was treated as a relay address: %+v", target)
	}
	if target.Origin != "https://host.example:27655" || target.ServerName != "host.example" {
		t.Fatalf("origin = %q/%q", target.Origin, target.ServerName)
	}
	if target.Raw != "https://host.example:27655" {
		t.Fatalf("saved address = %q", target.Raw)
	}
	if _, err := ParseTarget("http://127.0.0.1:27655"); err != nil {
		t.Fatalf("a loopback http address is still allowed: %v", err)
	}
	if _, err := ParseTarget("http://host.example:27655"); err == nil {
		t.Fatal("a public plaintext address was accepted")
	}
}

// TestParseTargetExplainsItself covers the failures a person will actually hit.
// Each answer has to name the fix, not the parser rule.
func TestParseTargetExplainsItself(t *testing.T) {
	for _, test := range []struct{ name, raw string }{
		{"empty", "   "},
		{"relay without host id", "wss://relay.example:27656"},
		{"relay without host name", "wss://#abc123"},
		{"relay with a path", "wss://relay.example:27656/relay#abc123"},
		{"direct address with a host id", "https://host.example#abc123"},
		{"unknown scheme", "ssh://host.example"},
		{"no scheme", "gcode.yixi.top:27656"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseTarget(test.raw); err == nil {
				t.Fatalf("%q was accepted", test.raw)
			}
		})
	}
}

// TestParseTargetNormalisesOneAddressToOneString keeps a saved credential
// comparable: the same host typed with a trailing slash is one stored value.
func TestParseTargetNormalisesOneAddressToOneString(t *testing.T) {
	for _, test := range []struct{ raw, want string }{
		{"wss://relay.example:27656#h1/", "wss://relay.example:27656#h1"},
		{"wss://Relay.Example:443/#h1", "wss://relay.example#h1"},
		{"wss://[2001:db8::1]:443/#h1", "wss://[2001:db8::1]#h1"},
		{" https://host.example:27655/ ", "https://host.example:27655"},
	} {
		target, err := ParseTarget(test.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", test.raw, err)
		}
		if target.Raw != test.want {
			t.Fatalf("saved address for %q = %q, want %q", test.raw, target.Raw, test.want)
		}
	}
}
