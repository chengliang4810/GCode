package main

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
)

// A connect link names a host and, for a phone new to it, the pairing code.
// Everything else stays out: this is how a run reaches the connect screen on a
// device no one is typing on.
func TestParseConnectLink(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want contracts.ConnectLink
		ok   bool
	}{
		{
			name: "host and code",
			raw:  "gcode://connect?host=https%3A%2F%2Fgcode.yixi.top%3A27655&code=abcd2345",
			want: contracts.ConnectLink{Host: "https://gcode.yixi.top:27655", Code: "abcd2345"},
			ok:   true,
		},
		{
			name: "host only, a phone that already holds a token",
			raw:  "gcode://connect?host=https%3A%2F%2Fhost.example%3A27655",
			want: contracts.ConnectLink{Host: "https://host.example:27655"},
			ok:   true,
		},
		{
			name: "no host names nothing to connect to",
			raw:  "gcode://connect?code=abcd2345",
		},
		{
			name: "the frame gate keeps its own route",
			raw:  "gcode://framegate",
		},
		{
			name: "an unrelated link is not a connect link",
			raw:  "gcode://open/session/abc",
		},
		{
			name: "not a link at all",
			raw:  "gcode://connectx?host=https%3A%2F%2Fhost.example%3A27655",
		},
		{
			name: "a relay address keeps its host id, escaped",
			raw:  "gcode://connect?host=wss%3A%2F%2Fgcode.yixi.top%3A27656%23abc123",
			want: contracts.ConnectLink{Host: "wss://gcode.yixi.top:27656#abc123"},
			ok:   true,
		},
		{
			name: "a relay address keeps its host id, written the way a person reads it",
			raw:  "gcode://connect?host=wss://gcode.yixi.top:27656#abc123",
			want: contracts.ConnectLink{Host: "wss://gcode.yixi.top:27656#abc123"},
			ok:   true,
		},
		{
			name: "the code may follow the host id",
			raw:  "gcode://connect?host=wss://gcode.yixi.top:27656&code=abcd2345#abc123",
			want: contracts.ConnectLink{Host: "wss://gcode.yixi.top:27656#abc123", Code: "abcd2345"},
			ok:   true,
		},
		{
			name: "the code may be written after the host id",
			raw:  "gcode://connect?host=wss://gcode.yixi.top:27656#abc123&code=abcd2345",
			want: contracts.ConnectLink{Host: "wss://gcode.yixi.top:27656#abc123", Code: "abcd2345"},
			ok:   true,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, ok := contracts.ParseConnectLink(test.raw)
			if ok != test.ok {
				t.Fatalf("contracts.ParseConnectLink(%q) ok = %v, want %v", test.raw, ok, test.ok)
			}
			if got != test.want {
				t.Fatalf("contracts.ParseConnectLink(%q) = %+v, want %+v", test.raw, got, test.want)
			}
		})
	}
}

func TestInvalidPairingClipboardPreservesManualFields(t *testing.T) {
	a := newApp()
	a.host, a.code = "wss://relay.example#working", "previous-code"
	for _, raw := range []string{
		"private clipboard text",
		"gcode://connect?host=wss://relay.example&code=malformed#",
		"gcode://connect?host=wss://relay.example#unpaired",
	} {
		a.prefillPairingLink(raw)
		if a.host != "wss://relay.example#working" || a.code != "previous-code" {
			t.Fatalf("invalid clipboard unexpectedly changed manual fields")
		}
		if a.phone.pairingNotice == "" || strings.Contains(a.phone.pairingNotice, raw) {
			t.Fatalf("expected a safe, actionable notice for invalid clipboard")
		}
	}
}
