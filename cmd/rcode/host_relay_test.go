package main

import "testing"

func TestDesktopRelayNeedsOnlyAnAddress(t *testing.T) {
	options := desktopHostRelayOptions{url: "wss://relay.example"}
	if err := options.validate(); err != nil {
		t.Fatal(err)
	}
}
