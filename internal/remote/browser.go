package remote

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"net/http"
	"sync"
	"time"

	"gcode/internal/browser"
)

const (
	browserPinned      = "请先取消固定标签页"
	browserTakenOver   = "此标签页已由用户接管"
	browserPageChanged = "页面已变化，请刷新画面后再操作"
)

func (s Server) browserAllowed(device string) bool {
	return device != "" && s.BrowserAllowed != nil && s.BrowserAllowed(device)
}

type browserTicket struct {
	owner   string
	target  browser.Target
	expires time.Time
}

type browserTickets struct {
	mu      sync.Mutex
	pending map[string]browserTicket
}

func (t *browserTickets) issue(device string, target browser.Target) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	count := 0
	for id, p := range t.pending {
		if !now.Before(p.expires) {
			delete(t.pending, id)
		} else if p.owner == device {
			count++
		}
	}
	if count >= 32 || len(t.pending) >= maxDevices*32 {
		return ""
	}
	id := rand.Text()
	t.pending[id] = browserTicket{owner: device, target: target, expires: now.Add(10 * time.Second)}
	return id
}

func (t *browserTickets) consume(id, device string, target browser.Target) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	p, ok := t.pending[id]
	if !ok || p.owner != device || p.target != target || !time.Now().Before(p.expires) {
		return false
	}
	delete(t.pending, id)
	return true
}

func (s Server) browserHandler() http.HandlerFunc {
	tickets := browserTickets{pending: make(map[string]browserTicket)}
	frames := make(chan struct{}, 2)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		device := requestDevice(r).ID
		revoked, active := s.deviceRevocation(r)
		if !active {
			Unauthorized(w)
			return
		}
		ctx, cancel := cancelOnRevocation(r.Context(), revoked)
		defer cancel()
		ctx, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		deadline, _ := ctx.Deadline()
		response := http.NewResponseController(w)
		_ = response.SetReadDeadline(deadline)
		_ = response.SetWriteDeadline(deadline)
		defer response.SetReadDeadline(time.Time{})
		defer response.SetWriteDeadline(time.Time{})
		a, err := decodeBrowserRequest(http.MaxBytesReader(w, r.Body, browserRequestLimit))
		if err != nil || r.URL.RawQuery != "" {
			http.Error(w, errBrowserRequest.Error(), http.StatusBadRequest)
			return
		}
		input, err := a.validate()
		if err != nil {
			http.Error(w, errBrowserRequest.Error(), http.StatusBadRequest)
			return
		}
		if !s.browserAllowed(device) {
			writeProtocolError(w, http.StatusForbidden, ProtocolError{Error: forbiddenCode, Message: "此设备未获浏览器访问权限"})
			return
		}
		var c browser.Controls
		if host, ok := s.Core.(interface{ Browser() browser.Controller }); ok {
			c = host.Browser()
		}
		if c == nil {
			http.Error(w, "宿主没有桌面浏览器", http.StatusNotImplemented)
			return
		}
		if sessions, ok := s.Core.(interface{ HasBrowserSession(string) bool }); ok && !sessions.HasBrowserSession(a.SessionID) {
			http.Error(w, "会话不存在", http.StatusNotFound)
			return
		}
		target := browser.Target{SessionID: a.SessionID, TabID: a.TabID}
		if streamRevoked(revoked) {
			Unauthorized(w)
			return
		}
		if ctx.Err() != nil {
			http.Error(w, "浏览器请求超时", http.StatusGatewayTimeout)
			return
		}
		if a.Action == "ticket" {
			id := tickets.issue(device, target)
			if id == "" {
				http.Error(w, "浏览器操作过于频繁", http.StatusTooManyRequests)
				return
			}
			writeJSON(w, id)
			return
		}
		if a.writes() && !tickets.consume(a.Ticket, device, target) {
			ScopeDenied(w)
			return
		}
		if a.Action == "frame" {
			select {
			case frames <- struct{}{}:
				defer func() { <-frames }()
			default:
				http.Error(w, "浏览器画面繁忙", http.StatusTooManyRequests)
				return
			}
		}
		data, err := a.execute(ctx, c, target, input)
		var frame browser.Frame
		if err == nil && a.Action == "frame" {
			frame, err = encodeBrowserFrame(ctx, data, a.Previous)
			data = frame.Data
		}
		if streamRevoked(revoked) {
			Unauthorized(w)
			return
		}
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
			http.Error(w, "浏览器操作超时", http.StatusGatewayTimeout)
			return
		}
		if err != nil {
			switch {
			case errors.Is(err, browser.ErrUnavailable):
				http.Error(w, "宿主没有桌面浏览器", http.StatusNotImplemented)
			case errors.Is(err, browser.ErrTab):
				http.Error(w, "此会话中没有该标签页", http.StatusNotFound)
			case errors.Is(err, browser.ErrPinned):
				http.Error(w, browserPinned, http.StatusConflict)
			case errors.Is(err, browser.ErrTakenOver):
				http.Error(w, browserTakenOver, http.StatusConflict)
			case errors.Is(err, browser.ErrPageChanged):
				http.Error(w, browserPageChanged, http.StatusConflict)
			default:
				http.Error(w, "浏览器操作失败", http.StatusConflict)
			}
			return
		}
		s.writeBrowserResponse(w, device, frame.Tag, data)
	}
}

func (s Server) writeBrowserResponse(w http.ResponseWriter, device, tag string, data []byte) {
	if len(data) > browserResponseLimit {
		http.Error(w, "浏览器响应过大", http.StatusInternalServerError)
		return
	}
	if !s.browserAllowed(device) {
		ScopeDenied(w)
		return
	}
	if tag != "" {
		w.Header().Set(browserFrameHeader, tag)
		w.Header().Set("Content-Type", "image/jpeg")
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	_, _ = w.Write(data)
}

func (a browserRequest) execute(ctx context.Context, c browser.Controls, target browser.Target, input browser.Input) ([]byte, error) {
	var tab browser.Tab
	var err error
	switch a.Action {
	case "tabs":
		tabs, err := c.Tabs(ctx, target.SessionID)
		if err != nil {
			return nil, err
		}
		return json.Marshal(tabs)
	case "frame":
		return c.Capture(ctx, target)
	case "open":
		tab, err = c.Open(ctx, target, a.Address)
	case "input":
		result, inputErr := c.Input(ctx, target, input)
		tab, err = result.Tab, inputErr
	case "select":
		tab, err = c.Select(ctx, target)
	case "close":
		return []byte("{}"), c.Close(ctx, target)
	default:
		tab, err = c.Navigate(ctx, target, browser.Navigation(a.Action))
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(tab)
}
