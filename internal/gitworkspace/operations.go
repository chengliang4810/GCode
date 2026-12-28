package gitworkspace

import (
	"context"
	"errors"
	"path/filepath"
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
	commitRoot           string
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
	return o.begin(parent, &operation{projectID: projectID, access: access, requestID: requestID})
}

func (o *Operations) BeginCommit(parent context.Context, projectID, root string) (context.Context, func(), error) {
	return o.begin(parent, &operation{projectID: projectID, access: Exclusive, commitRoot: CanonicalPath(root)})
}

func (o *Operations) begin(parent context.Context, job *operation) (context.Context, func(), error) {
	ctx, err := o.register(parent, job)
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

func (o *Operations) register(parent context.Context, job *operation) (context.Context, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopped {
		return nil, context.Canceled
	}
	for running := range o.active {
		if job.requestID != "" && job.requestID == running.requestID {
			return nil, errors.New("this request's checkout is already being prepared")
		}
		if job.commitRoot != "" && running.commitRoot != "" {
			if job.commitRoot == running.commitRoot {
				return nil, ErrBusy
			}
			continue
		}
		if job.projectID != running.projectID {
			continue
		}
		if job.access == Prepare && running.access == Prepare {
			job.checkout = running.checkout
		}
		if job.access == Exclusive || running.access == Exclusive {
			return nil, ErrBusy
		}
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	job.cancel = cancel
	if o.active == nil {
		o.active = make(map[*operation]struct{})
	}
	if job.access == Prepare && job.checkout == nil {
		job.checkout = make(chan struct{}, 1)
	}
	o.active[job] = struct{}{}
	o.done.Add(1)
	return ctx, nil
}

// A subdirectory can be another repository or a linked worktree. Ask Git for
// its actual root only when the directory lies below a committing checkout.
func InCommitWorktree(ctx context.Context, root, directory string) (bool, error) {
	root, directory = CanonicalPath(root), CanonicalPath(directory)
	if root == directory {
		return true, nil
	}
	relative, err := filepath.Rel(root, directory)
	if err != nil || !filepath.IsLocal(relative) {
		return false, nil
	}
	top, err := Output(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		return false, err
	}
	return root == CanonicalPath(top), nil
}

func (o *Operations) CheckRun(ctx context.Context, directory string) error {
	o.mu.Lock()
	var roots []string
	for job := range o.active {
		if job.commitRoot != "" {
			roots = append(roots, job.commitRoot)
		}
	}
	o.mu.Unlock()
	for _, root := range roots {
		busy, err := InCommitWorktree(ctx, root, directory)
		if err != nil {
			return err
		}
		if busy {
			return errors.New("wait for the Git commit to finish before starting a session")
		}
	}
	return nil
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
