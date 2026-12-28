package chrometab

import (
	"context"
	"encoding/json/v2"
	"time"

	"gcode/internal/browser"

	"golang.org/x/net/websocket"
)

const (
	maxHelloBytes  = 4 << 10
	maxResultBytes = 256 << 10
	maxActionBytes = 512 << 10 // 64 KiB text plus selector, including JSON escaping.
	idleTimeout    = 50 * time.Second
	writeTimeout   = 3 * time.Second
	actionTimeout  = 15 * time.Second
)

type hello struct {
	Type   string `json:"type"`
	Token  string `json:"token"`
	Origin string `json:"origin"`
}

type message struct {
	Type   string         `json:"type"`
	ID     uint64         `json:"id,omitempty"`
	Action string         `json:"action,omitempty"`
	URL    string         `json:"url,omitempty"`
	Input  *browser.Input `json:"input,omitempty"`
}

type result struct {
	Type     string `json:"type"`
	ID       uint64 `json:"id"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Scrolled bool   `json:"scrolled"`
	Loading  bool   `json:"loading"`
	Error    string `json:"error"`
	origin   string
}

type request struct {
	read       bool
	reply      chan result
	stopCancel func() bool
}

var wire = websocket.Codec{
	Marshal:   encodeMessage,
	Unmarshal: decodeMessage,
}

func encodeMessage(v any) ([]byte, byte, error) {
	data, kind, err := websocket.JSON.Marshal(v)
	if len(data) > maxActionBytes {
		return nil, kind, websocket.ErrFrameTooLarge
	}
	return data, kind, err
}

func decodeMessage(data []byte, kind byte, dest any) error {
	if kind != websocket.TextFrame {
		return websocket.ErrBadFrame
	}
	if err := json.Unmarshal(data, dest, json.RejectUnknownMembers(true)); err != nil {
		return websocket.ErrBadFrame
	}
	if r, ok := dest.(*result); ok && r.Type == "ping" {
		var ping struct {
			Type string `json:"type"`
		}
		return json.Unmarshal(data, &ping, json.RejectUnknownMembers(true))
	}
	return nil
}

func (s *binding) handle(ws *websocket.Conn) {
	ws.MaxPayloadBytes = maxHelloBytes
	var h hello
	if ws.SetReadDeadline(time.Now().Add(helloTimeout)) != nil || wire.Receive(ws, &h) != nil ||
		h.Type != "hello" || h.Origin == "" || pageOrigin(h.Origin) != h.Origin {
		return
	}

	// A tool observing the new generation cannot write ahead of ready.
	s.writeMu.Lock()
	if !s.authorize(ws, h) {
		s.writeMu.Unlock()
		return
	}
	defer s.release()
	ready := s.writeLocked(message{Type: "ready"})
	s.writeMu.Unlock()
	if !ready {
		return
	}
	ws.MaxPayloadBytes = maxResultBytes
	for {
		var r result
		if ws.SetReadDeadline(time.Now().Add(idleTimeout)) != nil || wire.Receive(ws, &r) != nil {
			return
		}
		switch r.Type {
		case "ping":
			if !s.send(message{Type: "pong"}) {
				return
			}
		case "result":
			if !s.deliver(r) {
				return
			}
		default:
			return
		}
	}
}

func (s *binding) send(m message) bool {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.writeLocked(m)
}

func (s *binding) writeLocked(m message) bool {
	return s.ws.SetWriteDeadline(time.Now().Add(writeTimeout)) == nil && wire.Send(s.ws, m) == nil
}

func (s *binding) deliver(r result) bool {
	s.bridge.mu.Lock()
	defer s.bridge.mu.Unlock()
	if s.bridge.sessions[s.sessionID] != s || s.pending == nil || r.ID != s.nextID ||
		!s.pending.read && r.Text != "" {
		return false
	}
	switch r.Error {
	case "":
		r.origin = s.origin
	case "denied", "changed", "unavailable":
		r = result{Error: r.Error}
	default:
		return false
	}
	// Resolve cancellation before admitting the next action on this socket.
	if !s.pending.stopCancel() {
		return false
	}
	s.pending.reply <- r
	s.pending = nil
	return true
}

func (b *Bridge) run(ctx context.Context, target browser.Target, m message) (result, error) {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	b.mu.Lock()
	s := b.authorizedLocked(target)
	if s == nil {
		b.mu.Unlock()
		return result{}, browser.ErrChromeAuthorization
	}
	if s.pending != nil {
		b.mu.Unlock()
		return result{}, browser.ErrUnavailable
	}
	if m.Action == "open" && pageOrigin(m.URL) != s.origin {
		b.mu.Unlock()
		return result{}, browser.ErrChromeAuthorization
	}
	s.nextID++
	m.Type, m.ID = "action", s.nextID
	reply := make(chan result, 1)
	s.pending = &request{
		read:       m.Action == "read" || m.Action == "dom",
		reply:      reply,
		stopCancel: context.AfterFunc(ctx, s.release),
	}
	b.mu.Unlock()

	if ctx.Err() != nil || !s.send(m) {
		s.release()
	}
	select {
	case r := <-reply:
		switch r.Error {
		case "":
			return r, nil
		case "denied":
			return result{}, browser.ErrChromeAuthorization
		case "changed":
			return result{}, browser.ErrPageChanged
		default:
			return result{}, browser.ErrUnavailable
		}
	case <-s.done:
		if err := ctx.Err(); err != nil {
			return result{}, err
		}
		return result{}, browser.ErrChromeAuthorization
	}
}
