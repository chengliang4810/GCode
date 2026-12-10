package remote

import (
	"context"
	"net/http"
	"strings"

	"gcode/internal/contracts"
)

type terminalDeviceKey struct{}

func (s Server) terminalAllowed(r *http.Request) bool {
	device, ok := r.Context().Value(terminalDeviceKey{}).(Device)
	if !ok || !Allows(device.Scope, ScopeControl) || !s.TerminalDevices[device.ID] {
		return false
	}
	// Streams may outlive the request that originally authenticated them.
	s.Devices.mu.Lock()
	defer s.Devices.mu.Unlock()
	for _, record := range s.Devices.records {
		if record.ID == device.ID {
			return record.RevokedAt == nil
		}
	}
	return false
}

func (s Server) deviceRevocation(r *http.Request) (<-chan struct{}, bool) {
	device, _ := r.Context().Value(terminalDeviceKey{}).(Device)
	return s.Devices.revocationSignal(device.ID)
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

func (s Server) terminalContext(r *http.Request, device Device) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), terminalDeviceKey{}, device))
}

func (s Server) terminalProjection(r *http.Request, snapshot *contracts.Snapshot) {
	if !s.terminalAllowed(r) {
		snapshot.Terminals = nil
	}
}

func (s Server) terminalEvent(r *http.Request, event *contracts.Event) {
	if event.Patch == nil || s.terminalAllowed(r) {
		return
	}
	patch := *event.Patch
	patch.Domains = nil
	patch.Ops = nil
	for _, domain := range event.Patch.Domains {
		if domain.Domain != contracts.DomainTerminals {
			patch.Domains = append(patch.Domains, domain)
		}
	}
	for _, op := range event.Patch.Ops {
		if op.Domain != contracts.DomainTerminals {
			patch.Ops = append(patch.Ops, op)
		}
	}
	event.Patch = &patch
}

func isTerminalCommand(kind string) bool { return strings.HasPrefix(kind, "terminal.") }
