package main

import (
	"context"
	"crypto/rand"
	"errors"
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
}

func (s *sharedScreen) HandleScreen(ctx context.Context, device remote.Device, a remote.ScreenAction) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	now := time.Now()
	if !s.allowed[device.ID] {
		return nil, errors.New("请在电脑的远程访问设置中为此设备开启远程桌面")
	}
	if a.Action == "open" {
		if s.session != "" && s.owner != device.ID && now.Sub(s.last) < 10*time.Second {
			return nil, errors.New("另一台设备正在使用远程桌面")
		}
		s.owner = device.ID
		s.session = rand.Text()
		s.last = now
		return []byte(s.session), nil
	}
	if s.session == "" || a.Session != s.session || device.ID != s.owner {
		return nil, errors.New("远程桌面会话已结束，请重新连接")
	}
	if a.Action == "close" {
		s.session = ""
		return nil, nil
	}
	if a.Action != "frame" && a.Action != "click" && a.Action != "right" && a.Action != "text" && a.Action != "enter" && a.Action != "backspace" {
		return nil, errors.New("未知操作")
	}
	if !(a.X >= 0 && a.X <= 1 && a.Y >= 0 && a.Y <= 1) || len(a.Text) > 1024 {
		return nil, errors.New("输入超出范围")
	}
	s.last = now
	return s.apply(a)
}
