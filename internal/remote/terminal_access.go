package remote

import (
	"context"
	"net/http"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/remote/wire"
)

// Each grant has its own lifetime. Turning it back on cannot revive a stream
// opened under an earlier grant.
func (d *Devices) SetTerminalDevices(allowed map[string]bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.records {
		record := &d.records[i]
		if allowed[record.ID] && record.RevokedAt == nil && hostauth.Allows(record.Scope, hostauth.Control) {
			if record.terminal == nil {
				record.terminal = make(chan struct{})
			}
		} else if record.terminal != nil {
			close(record.terminal)
			record.terminal = nil
		}
	}
}

func (s Server) terminalGrant(r *http.Request) <-chan struct{} {
	device := requestDevice(r)
	if s.Devices == nil || device.ID == "" || !hostauth.Allows(device.Scope, hostauth.Control) {
		return nil
	}
	s.Devices.mu.Lock()
	defer s.Devices.mu.Unlock()
	for _, record := range s.Devices.records {
		if record.ID == device.ID {
			return record.terminal
		}
	}
	return nil
}

func (s Server) terminalAllowed(r *http.Request) bool {
	return s.terminalGrant(r) != nil
}

func (s Server) deviceRevocation(r *http.Request) (<-chan struct{}, bool) {
	return s.Devices.revocationSignal(requestDevice(r).ID)
}

func streamRevoked(revoked <-chan struct{}) bool {
	select {
	case <-revoked:
		return true
	default:
		return false
	}
}

func cancelOnRevocation(parent context.Context, revoked <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	go func() {
		select {
		case <-revoked:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

func (s Server) terminalProjection(r *http.Request, snapshot *contracts.Snapshot) {
	if !s.terminalAllowed(r) {
		snapshot.Terminals = nil
	}
}

func (s Server) terminalEvent(r *http.Request, event *wire.Frame) {
	if event.Patch == nil || s.terminalAllowed(r) {
		return
	}
	patch := *event.Patch
	patch.Domains = nil
	patch.Ops = nil
	for _, domain := range event.Patch.Domains {
		if domain.Domain == contracts.DomainTerminals {
			if event.Kind != contracts.EventTerminalAccessChanged {
				continue
			}
			// The previous grant may have populated this client's mirror.
			domain.Value = []byte("[]")
		}
		patch.Domains = append(patch.Domains, domain)
	}
	for _, op := range event.Patch.Ops {
		if op.Domain != contracts.DomainTerminals {
			patch.Ops = append(patch.Ops, op)
		}
	}
	event.Patch = &patch
}

func isTerminalCommand(kind string) bool { return strings.HasPrefix(kind, "terminal.") }
