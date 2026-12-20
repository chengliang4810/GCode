package main

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/relay"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
)

func tunnelDialer(target hostTarget, token string) remote.DialFunc {
	options := relayDialOptions(target.relayPassword)
	return relaydial.StreamDialer(target.tlsTarget(), nil, func(ctx context.Context) (*relay.Conn, error) {
		return dialPhoneRelay(ctx, target, token, options)
	})
}

func pairTunnelDialer(target hostTarget) remote.DialFunc {
	options := relayDialOptions(target.relayPassword)
	return relaydial.StreamDialer(target.tlsTarget(), nil, func(ctx context.Context) (*relay.Conn, error) {
		conn, err := relay.DialPair(ctx, target.relayURL, target.hostID, options)
		return conn, describeRelayRefusal(err)
	})
}

func (t hostTarget) tlsTarget() contracts.Target {
	return contracts.Target{ServerName: t.serverName, HostSPKI: t.hostSPKI}
}

// dialPhoneRelay gives canceled sockets time to release their relay slots
// during a quick scope change. A refused upgrade has not sent a host request.
func dialPhoneRelay(ctx context.Context, target hostTarget, token string, options relay.DialOptions) (*relay.Conn, error) {
	backoff := [...]time.Duration{25 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond}
	for attempt := 0; ; attempt++ {
		connection, err := relay.DialClient(ctx, target.relayURL, target.hostID, token, options)
		if err == nil {
			return connection, nil
		}
		var refusal *relay.HandshakeError
		if attempt == len(backoff) || !errors.As(err, &refusal) || refusal.Code != relay.CodeTooManyStreams {
			return nil, describeRelayRefusal(err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff[attempt]):
		}
	}
}

func relayDialOptions(password string) relay.DialOptions {
	return relay.DialOptions{Timeout: 15 * time.Second, Password: password}
}

func describeRelayRefusal(err error) error {
	var refusal *relay.HandshakeError
	if errors.As(err, &refusal) {
		switch refusal.Code {
		case relay.CodeRelayPassword:
			return fail("Enter or update the relay access password.")
		case relay.CodeTooManyStreams:
			return fail("This device has reached its relay connection limit. Wait a moment and try again.")
		}
	}
	return relaydial.DescribeRefusal(err)
}
