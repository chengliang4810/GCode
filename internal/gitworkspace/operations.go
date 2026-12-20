package gitworkspace

import (
	"context"
	"errors"
	"sync"
	"time"
)

type Access uint8

const (
	Read Access = iota
	Prepare
	Exclusive
)

type operation struct {
	projectID, requestID string
	access               Access
	cancel               context.CancelFunc
	checkout             chan struct{}
}

type Operations struct {
	mu      sync.Mutex
	active  map[*operation]struct{}
	stopped bool
	done    sync.WaitGroup
}

var ErrBusy = errors.New("repository operation is already running")

func (o *Operations) Begin(parent context.Context, projectID string, access Access, requestID string) (context.Context, func(), error) {
	ctx, job, err := o.register(parent, projectID, access, requestID)
	if err != nil {
		return nil, nil, err
	}
	if job.checkout != nil {
		select {
		case job.checkout <- struct{}{}:
			if ctx.Err() != nil {
				<-job.checkout
				o.finish(job)
				return nil, nil, ctx.Err()
			}
		case <-ctx.Done():
			o.finish(job)
			return nil, nil, ctx.Err()
		}
	}
	return ctx, func() {
		if job.checkout != nil {
			<-job.checkout
		}
		o.finish(job)
	}, nil
}

func (o *Operations) finish(job *operation) {
	job.cancel()
	o.mu.Lock()
	delete(o.active, job)
	o.mu.Unlock()
	o.done.Done()
}

func (o *Operations) register(parent context.Context, projectID string, access Access, requestID string) (context.Context, *operation, error) {
	if err := parent.Err(); err != nil {
		return nil, nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopped {
		return nil, nil, context.Canceled
	}
	var checkout chan struct{}
	for running := range o.active {
		if requestID != "" && requestID == running.requestID {
			return nil, nil, errors.New("this request's checkout is already being prepared")
		}
		if projectID != running.projectID {
			continue
		}
		if access == Prepare && running.access == Prepare {
			checkout = running.checkout
		}
		if access == Exclusive || running.access == Exclusive {
			return nil, nil, ErrBusy
		}
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	if o.active == nil {
		o.active = make(map[*operation]struct{})
	}
	if access == Prepare && checkout == nil {
		checkout = make(chan struct{}, 1)
	}
	job := &operation{checkout: checkout, projectID: projectID, requestID: requestID, access: access, cancel: cancel}
	o.active[job] = struct{}{}
	o.done.Add(1)
	return ctx, job, nil
}

func (o *Operations) Close() {
	o.mu.Lock()
	o.stopped = true
	for job := range o.active {
		job.cancel()
	}
	o.mu.Unlock()
	o.done.Wait()
}
