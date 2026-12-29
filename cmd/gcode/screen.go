package main

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"sync"
	"time"

	"gcode/internal/remote"
)

// A grant belongs to one authorized device and one foreground viewer. A stale viewer never blocks another trusted device indefinitely.
type sharedScreen struct {
	mu             sync.Mutex
	allowed        map[string]bool
	apply          func(remote.ScreenAction) ([]byte, error)
	owner, session string
	last           time.Time
	dragTimer      *time.Timer
}

func (s *sharedScreen) isAllowed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allowed[id]
}

func (s *sharedScreen) setAllowed(allowed map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowed = allowed
	s.releaseIfDenied()
}

func (s *sharedScreen) revokeDevice(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.allowed, id)
	s.releaseIfDenied()
}

func (s *sharedScreen) releaseIfDenied() {
	if !s.allowed[s.owner] {
		s.owner, s.session = "", ""
		_ = s.release()
	}
}

func (s *sharedScreen) release() error {
	if s.dragTimer == nil {
		return nil
	}
	s.dragTimer.Stop()
	s.dragTimer = nil
	_, err := s.apply(remote.ScreenAction{Action: "up"})
	return err
}

// A dropped connection must not leave the physical mouse button held down.
func (s *sharedScreen) guardDrag() {
	if s.dragTimer != nil {
		s.dragTimer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(5*time.Second, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.dragTimer == timer {
			_ = s.release()
		}
	})
	s.dragTimer = timer
}

func (s *sharedScreen) HandleScreen(ctx context.Context, device remote.Device, a remote.ScreenAction) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	now := time.Now()
	if !s.allowed[device.ID] {
		return nil, remote.ErrScreenDisabled
	}
	if a.Action == "open" {
		if s.session != "" && s.owner != device.ID && now.Sub(s.last) < 10*time.Second {
			return nil, remote.ErrScreenBusy
		}
		if err := s.release(); err != nil {
			return nil, err
		}
		s.owner = device.ID
		s.session = rand.Text()
		s.last = now
		return []byte(s.session), nil
	}
	if s.session == "" || a.Session != s.session || device.ID != s.owner {
		return nil, remote.ErrScreenEnded
	}
	if a.Action == "close" {
		s.session = ""
		return nil, s.release()
	}
	switch a.Action {
	case "up":
		return nil, s.release()
	case "wheel":
		if n, err := strconv.Atoi(a.Text); err != nil || n == 0 || n < -8 || n > 8 {
			return nil, errors.New("滚动超出范围")
		}
	case "frame", "click", "right", "move", "down", "text", "enter", "backspace", "tab", "escape", "arrow_left", "arrow_right", "arrow_up", "arrow_down":
	default:
		return nil, errors.New("未知操作")
	}
	if !(a.X >= 0 && a.X <= 1 && a.Y >= 0 && a.Y <= 1) || len(a.Text) > 1024 {
		return nil, errors.New("输入超出范围")
	}
	if s.dragTimer != nil && a.Action != "move" && a.Action != "frame" {
		if err := s.release(); err != nil {
			return nil, err
		}
	}
	s.last = now
	data, err := s.apply(a)
	if err == nil && (a.Action == "down" || (a.Action == "move" && s.dragTimer != nil)) {
		s.guardDrag()
	}
	return data, err
}
