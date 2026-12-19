package automation

import (
	"context"
	"time"

	"gcode/internal/applog"
	"gcode/internal/contracts"
)

type Scheduler struct{ changed chan struct{} }

func New() *Scheduler { return &Scheduler{changed: make(chan struct{}, 1)} }

func (s *Scheduler) Wake() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *Scheduler) Run(ctx context.Context, next func() contracts.Automation, fire func(context.Context, contracts.Automation, time.Time) error) {
	for ctx.Err() == nil {
		job := next()
		if job.NextAt.IsZero() {
			select {
			case <-ctx.Done():
				return
			case <-s.changed:
				continue
			}
		}
		if wait := time.Until(job.NextAt); wait > 0 {
			if !s.wait(ctx, wait) {
				return
			}
			continue
		}
		if err := fire(ctx, job, time.Now()); err != nil && ctx.Err() == nil {
			applog.Printf(applog.Automation, job.ID, "save schedule: %v", err)
			if !s.wait(ctx, time.Minute) {
				return
			}
		}
	}
}

func (s *Scheduler) wait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-s.changed:
	case <-timer.C:
	}
	return true
}

func Earliest(jobs []contracts.Automation, active map[string]bool) contracts.Automation {
	var next contracts.Automation
	if len(active) >= 3 {
		return next
	}
	for _, job := range jobs {
		if !job.Enabled || job.NextAt.IsZero() || active[job.ID] {
			continue
		}
		if next.NextAt.IsZero() || job.NextAt.Before(next.NextAt) {
			next = job
		}
	}
	return next
}
