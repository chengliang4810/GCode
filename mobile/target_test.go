package main

import (
	"strings"
	"testing"
)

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
	pin := strings.Repeat("a", 64)
	direct.host += "#sha256=" + pin
	relay.host += "@sha256=" + pin
	if direct.hostLabel() != "gcode.yixi.top" || relay.hostLabel() != "wpocworx" {
		t.Fatalf("labels include a TLS pin: %q %q", direct.hostLabel(), relay.hostLabel())
	}
	if label := newLink().hostLabel(); label != "" {
		t.Fatalf("a phone that is not connected named a host: %q", label)
	}
}
