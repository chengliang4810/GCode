package session

import (
	"context"
	"errors"
	"sync/atomic"

	"gcode/internal/agent"
)

type Runtime struct {
	current  atomic.Pointer[Execution]
	started  atomic.Bool
	HookOnce agent.HookOnceState
}

type Execution struct {
	owner  *Runtime
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func (r *Runtime) Begin(parent context.Context) (context.Context, *Execution, error) {
	if err := parent.Err(); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	exec := &Execution{owner: r, cancel: cancel, done: make(chan struct{})}
	if !r.current.CompareAndSwap(nil, exec) {
		cancel()
		return nil, nil, errors.New("session is already running")
	}
	return ctx, exec, nil
}

func (r *Runtime) FirstTurn() bool { return !r.started.Swap(true) }

func (x *Execution) Stop()                 { x.cancel() }
func (x *Execution) Done() <-chan struct{} { return x.done }
func (x *Execution) Wait() error           { <-x.done; return x.err }

func (x *Execution) Finish(err error) {
	if !x.owner.current.CompareAndSwap(x, nil) {
		return
	}
	x.cancel()
	x.err = err
	close(x.done)
}
