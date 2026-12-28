package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// Screen requests always traverse the existing protocol, device and scope gate.
// A desktop host supplies an additional per-device authorization gate.
type ScreenAction struct {
	Action  string
	Session string
	X, Y    float64
	Text    string
}

type ScreenService interface {
	HandleScreen(context.Context, Device, ScreenAction) ([]byte, error)
}

func (s Server) screenAction(w http.ResponseWriter, r *http.Request) {
	if s.Screen == nil {
		http.Error(w, "此宿主没有启用远程桌面", http.StatusNotImplemented)
		return
	}
	var action ScreenAction
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&action) != nil {
		http.Error(w, "invalid screen action", 400)
		return
	}
	revoked, active := s.deviceRevocation(r)
	if !active {
		Unauthorized(w)
		return
	}
	ctx, cancel := cancelOnRevocation(r.Context(), revoked)
	defer cancel()
	data, err := s.Screen.HandleScreen(ctx, requestDevice(r), action)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(data)
}

func (c *Client) Screen(ctx context.Context, action ScreenAction) ([]byte, error) {
	if action.Action != "frame" {
		return c.screenOnce(ctx, action)
	}
	// Keep the same grant across a short handoff, within the host idle limit.
	ctx, stop := context.WithTimeout(ctx, 7*time.Second)
	defer stop()
	for {
		attempt, cancel, route := c.routeAttempt(ctx)
		data, err := c.screenOnce(attempt, action)
		cancel()
		var failure *responseError
		if err == nil || errors.As(err, &failure) || ctx.Err() != nil {
			return data, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-route.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
}
func (c *Client) screenOnce(ctx context.Context, action ScreenAction) ([]byte, error) {
	resp, err := c.request(ctx, http.MethodPost, "/v1/screen", action)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if len(data) > limit {
		return nil, errors.New("desktop frame too large")
	}
	return data, err
}
