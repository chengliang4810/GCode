package workspace

import (
	"context"
	"sync/atomic"
	"time"
)

const ProjectScanTimeout = 30 * time.Second

type Scans map[string]*Refresh

type Refresh struct {
	ctx     context.Context
	cancel  context.CancelFunc
	delay   time.Duration
	started atomic.Bool
	rescan  bool
}

func (s Scans) Begin(parent context.Context, id string, delay time.Duration) *Refresh {
	if active := s[id]; active != nil {
		if delay > 0 {
			if active.started.Load() {
				active.rescan = true
			}
			return nil
		}
		active.cancel()
	}
	ctx, cancel := context.WithCancel(parent)
	task := &Refresh{ctx: ctx, cancel: cancel, delay: delay}
	task.started.Store(delay == 0)
	s[id] = task
	return task
}

func (r *Refresh) Wait() (context.Context, context.CancelFunc) {
	if r.delay > 0 {
		select {
		case <-r.ctx.Done():
		case <-time.After(r.delay):
		}
		r.started.Store(true)
	}
	return context.WithTimeout(r.ctx, ProjectScanTimeout)
}

func (s Scans) Finish(id string, task *Refresh) (current bool, rescan bool) {
	task.cancel()
	if s[id] != task {
		return false, false
	}
	delete(s, id)
	return true, task.rescan
}

func (s Scans) Cancel(id string) {
	if task := s[id]; task != nil {
		task.cancel()
		delete(s, id)
	}
}

func (s Scans) Close() {
	for id := range s {
		s.Cancel(id)
	}
}
