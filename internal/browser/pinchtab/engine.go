// Package pinchtab controls a private headless PinchTab v0.15.2 bridge per conversation.
package pinchtab

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"

	"gcode/internal/browser"
)

const maxSessions = 4

type Engine struct {
	executable, chrome string
	idle               time.Duration
	mu                 sync.Mutex
	sessions           map[string]*session
	slots              chan struct{}
	closed             bool
}

func New(executable, chrome string) *Engine {
	return &Engine{executable: executable, chrome: chrome, idle: 15 * time.Minute, sessions: make(map[string]*session), slots: make(chan struct{}, maxSessions)}
}

// Fork creates an independent lifetime while sharing the process limit.
func (e *Engine) Fork() *Engine {
	return &Engine{executable: e.executable, chrome: e.chrome, idle: e.idle, sessions: make(map[string]*session), slots: e.slots}
}

type session struct {
	id   string
	page *page
	// The engine lock protects the queue and lifetime. Only the running
	// operation touches the page, never while holding the engine lock.
	busy     chan struct{}
	cancel   context.CancelFunc
	timer    *time.Timer
	closing  chan struct{}
	closeErr error
}

func valid(t browser.Target) bool {
	return t.Automated && strings.TrimSpace(t.SessionID) != ""
}

func (e *Engine) acquire(ctx context.Context, t browser.Target, open bool, cancel context.CancelFunc) (*session, error) {
	if !valid(t) {
		return nil, browser.ErrTab
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if e.closed {
		return nil, browser.ErrUnavailable
	}
	s := e.sessions[t.SessionID]
	if s == nil {
		if !open || t.TabID != "" {
			return nil, browser.ErrTab
		}
		select {
		case e.slots <- struct{}{}:
		default:
			return nil, browser.ErrCapacity
		}
		s = &session{id: rand.Text()}
		e.sessions[t.SessionID] = s
	}
	if t.TabID != "" && t.TabID != s.id {
		return nil, browser.ErrTab
	}
	for s.busy != nil && s.closing == nil {
		busy := s.busy
		e.mu.Unlock()
		select {
		case <-busy:
		case <-ctx.Done():
		}
		e.mu.Lock()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if s.closing != nil {
		return nil, browser.ErrTab
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.busy = make(chan struct{})
	s.cancel = cancel
	return s, nil
}

func (e *Engine) do(ctx context.Context, t browser.Target, open bool, fn func(context.Context, *page) error) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	s, err := e.acquire(ctx, t, open, cancel)
	if err != nil {
		return err
	}
	if s.page != nil {
		// Check the previous tab before sending a new navigation. A renderer
		// can die without taking down its bridge. Never replay an action.
		if open {
			err = s.page.update(ctx)
		} else {
			select {
			case <-s.page.exited:
				err = browser.ErrTab
			default:
			}
		}
		if open && ctx.Err() == nil && (errors.Is(err, browser.ErrTab) || errors.Is(err, browser.ErrUnavailable)) {
			err = s.page.stop()
			s.page = nil
		}
	}
	if s.page == nil && err == nil {
		if open {
			var b *bridge
			b, err = e.start(ctx)
			if err == nil {
				s.page = &page{bridge: b, tab: browser.Tab{ID: s.id, Automated: true, Active: true}}
			}
		} else {
			err = browser.ErrTab
		}
	}
	if err == nil {
		err = fn(ctx, s.page)
	}
	return e.finish(ctx, t.SessionID, s, err)
}

func (e *Engine) finish(ctx context.Context, id string, s *session, err error) error {
	e.mu.Lock()
	s.cancel = nil
	close(s.busy)
	s.busy = nil
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if s.page == nil || s.page.remoteID == "" || ctx.Err() != nil || errors.Is(err, browser.ErrUnavailable) || errors.Is(err, browser.ErrTab) {
		e.retire(id, s)
	} else if s.closing == nil {
		var timer *time.Timer
		timer = time.AfterFunc(e.idle, func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			if s.timer == timer {
				e.retire(id, s)
			}
		})
		s.timer = timer
	}
	done := s.closing
	e.mu.Unlock()
	if done != nil {
		<-done
		if s.closeErr != nil {
			return errors.Join(err, s.closeErr)
		}
	}
	return err
}

// retire is called with mu held. A slot stays occupied until its entire process
// tree and data directory have been released.
func (e *Engine) retire(id string, s *session) <-chan struct{} {
	if s.closing != nil {
		return s.closing
	}
	s.closing = make(chan struct{})
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.cancel != nil {
		s.cancel()
	}
	busy := s.busy
	go func() {
		if busy != nil {
			<-busy
		}
		if s.page != nil {
			s.closeErr = s.page.stop()
		}
		e.mu.Lock()
		delete(e.sessions, id)
		<-e.slots
		close(s.closing)
		e.mu.Unlock()
	}()
	return s.closing
}

func (e *Engine) Close(ctx context.Context, t browser.Target) error {
	if !valid(t) {
		return browser.ErrTab
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.Lock()
	s := e.sessions[t.SessionID]
	if s == nil || t.TabID != "" && t.TabID != s.id {
		e.mu.Unlock()
		return browser.ErrTab
	}
	done := e.retire(t.SessionID, s)
	e.mu.Unlock()
	select {
	case <-done:
		return s.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *Engine) Release(sessionID string) {
	e.mu.Lock()
	s := e.sessions[sessionID]
	if s == nil {
		e.mu.Unlock()
		return
	}
	done := e.retire(sessionID, s)
	e.mu.Unlock()
	<-done
}

func (e *Engine) Shutdown() {
	e.mu.Lock()
	e.closed = true
	var pending []<-chan struct{}
	for id, s := range e.sessions {
		pending = append(pending, e.retire(id, s))
	}
	e.mu.Unlock()
	for _, done := range pending {
		<-done
	}
}

func (*Engine) Evaluate(_ context.Context, t browser.Target, _ string) (string, error) {
	if !valid(t) {
		return "", browser.ErrTab
	}
	return "", browser.ErrUnsupported
}

func (*Engine) Console(_ context.Context, t browser.Target) (string, error) {
	if !valid(t) {
		return "", browser.ErrTab
	}
	return "", browser.ErrUnsupported
}
