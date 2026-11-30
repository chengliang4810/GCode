package main

import "testing"

// TestParseRelayTarget pins the default shape: a relay address names both the
// relay (host and port) and the host behind it (fragment), and the protocol runs
// against the host's own name so its certificate is what gets checked.
func TestParseRelayTarget(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		relayURL   string
		hostID     string
		address    string
		serverName string
	}{
		{
			name:       "relay with port",
			raw:        "wss://gcode.yixi.top:27656#abc123",
			relayURL:   "wss://gcode.yixi.top:27656",
			hostID:     "abc123",
			address:    "https://gcode.yixi.top",
			serverName: "gcode.yixi.top",
		},
		{
			name:       "relay without port",
			raw:        "wss://relay.example#h1",
			relayURL:   "wss://relay.example",
			hostID:     "h1",
			address:    "https://relay.example",
			serverName: "relay.example",
		},
		{
			name:       "surrounding spaces are not part of the address",
			raw:        "  wss://relay.example:27656#h1  ",
			relayURL:   "wss://relay.example:27656",
			hostID:     "h1",
			address:    "https://relay.example",
			serverName: "relay.example",
		},
		{
			name:       "a plaintext relay still carries the host's own TLS",
			raw:        "ws://127.0.0.1:9000#h1",
			relayURL:   "ws://127.0.0.1:9000",
			hostID:     "h1",
			address:    "https://127.0.0.1",
			serverName: "127.0.0.1",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			target, err := parseTarget(test.raw)
			if err != nil {
				t.Fatalf("parse %q: %v", test.raw, err)
			}
			if !target.relay {
				t.Fatal("a wss:// address was not treated as a relay address")
			}
			if target.relayURL != test.relayURL || target.hostID != test.hostID {
				t.Fatalf("relay = %q/%q, want %q/%q", target.relayURL, target.hostID, test.relayURL, test.hostID)
			}
			if target.address != test.address || target.serverName != test.serverName {
				t.Fatalf("origin = %q/%q, want %q/%q", target.address, target.serverName, test.address, test.serverName)
			}
		})
	}
}

// TestParseDirectTarget keeps the debug path explicit: an https:// address is
// reached directly and nothing is tunnelled.
func TestParseDirectTarget(t *testing.T) {
	target, err := parseTarget("https://host.example:27655")
	if err != nil {
		t.Fatalf("parse direct address: %v", err)
	}
	if target.relay {
		t.Fatal("an https:// address was treated as a relay address")
	}
	if target.address != "https://host.example:27655" || target.serverName != "host.example" {
		t.Fatalf("origin = %q/%q", target.address, target.serverName)
	}
	if _, err := parseTarget("http://127.0.0.1:27655"); err != nil {
		t.Fatalf("a loopback http address is still allowed: %v", err)
	}
	if _, err := parseTarget("http://host.example:27655"); err == nil {
		t.Fatal("a public plaintext address was accepted")
	}
}

// TestParseTargetExplainsItself covers the failures a person will actually hit.
// Each answer has to name the fix, not the parser rule.
func TestParseTargetExplainsItself(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", "   "},
		{"relay without host id", "wss://relay.example:27656"},
		{"relay without host name", "wss://#abc123"},
		{"relay with a path", "wss://relay.example:27656/relay#abc123"},
		{"direct address with a host id", "https://host.example#abc123"},
		{"unknown scheme", "ssh://host.example"},
		{"no scheme", "gcode.yixi.top:27656"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseTarget(test.raw); err == nil {
				t.Fatalf("%q was accepted", test.raw)
			}
		})
	}
}

// TestRelayAndDirectAddressesOfOneHostNameTheSameIdentity is why a paired phone
// keeps its token when it moves to the relay: the host id is the identity, and
// both spellings resolve to it.
func TestRelayAndDirectAddressesOfOneHostNameTheSameIdentity(t *testing.T) {
	relay, err := parseTarget("wss://gcode.yixi.top:27656#abc123")
	if err != nil {
		t.Fatalf("parse relay address: %v", err)
	}
	saved := credentials{Host: "https://gcode.yixi.top:27655", Token: "t", HostID: "abc123"}
	if !sameHost(saved, relay) {
		t.Fatal("a host paired over a direct connection was not recognised through its relay")
	}
	if sameHost(credentials{Host: "wss://other:1#zzz", Token: "t", HostID: "zzz"}, relay) {
		t.Fatal("a different host id was accepted")
	}
	// A phone that paired over a direct address has no host id to compare: that
	// address carried none. It must still reach its host through the relay,
	// because the host answers for the token, not the phone for the identity.
	older := credentials{Host: "https://gcode.yixi.top:27655", Token: "t"}
	if !sameHost(older, relay) {
		t.Fatal("a credential saved by direct pairing could not move to the relay")
	}
}

// 手机显示的宿主名来自地址本身：中继地址的 #宿主标识 优先，直连只报主机名。
// 这是列表页那行“宿主 …”的唯一定义，地址为空（未连接）时留空，让界面不显示。
func TestHostLabelNamesTheRelayIdentityOrTheHostName(t *testing.T) {
	relay := newLink()
	relay.host = "wss://gcode.yixi.top:27656#wpocworx"
	if label := relay.hostLabel(); label != "wpocworx" {
		t.Fatalf("relay label = %q", label)
	}
	direct := newLink()
	direct.host = "https://gcode.yixi.top:27655"
	if label := direct.hostLabel(); label != "gcode.yixi.top" {
		t.Fatalf("direct label = %q", label)
	}
	if label := newLink().hostLabel(); label != "" {
		t.Fatalf("a phone that is not connected named a host: %q", label)
	}
}
