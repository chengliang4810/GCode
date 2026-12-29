package session

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/delegation"
	goals "gcode/internal/session/goal"
	"gcode/internal/workspace"
)

type AcceptedModel struct {
	Selection contracts.ModelSelection
	Providers []model.Provider
}

type Runtime struct {
	current  atomic.Pointer[Execution]
	started  atomic.Bool
	HookOnce agent.HookOnceState
	accepted *AcceptedModel
}

type Wake struct {
	Goal goals.Scope
	Hook bool
}

type Execution struct {
	ActivityGlyph string
	PendingWake   *Wake
	AutomationID  string
	General       contracts.GeneralSettings

	Reply        Reply
	RetryBudget  model.RetryBudget
	Continuation goals.Continuation
	Hook         func(context.Context, agent.HookInput) (agent.HookResult, error)
	ID           string
	Question     *Question
	Edits        map[string]workspace.Before
	ReplyChanges workspace.ReplyChanges
	Compacting   bool
	InputClosed  bool
	Output       string
	OutputFile   string
	Subagent     *delegation.Child
	Selection    contracts.ModelSelection
	Providers    []model.Provider
	Model        model.Model
	Goal         goals.Scope
	SideChat     Transcript
	LastPersist  time.Time

	owner    *Runtime
	cancel   context.CancelFunc
	stopping <-chan struct{}
	done     chan struct{}
	err      error
}

func (r *Runtime) Begin(parent context.Context) (context.Context, *Execution, error) {
	if err := parent.Err(); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	exec := &Execution{ID: contracts.NewID("run"), owner: r, cancel: cancel, stopping: ctx.Done(), done: make(chan struct{})}
	if !r.current.CompareAndSwap(nil, exec) {
		cancel()
		return nil, nil, errors.New("session is already running")
	}
	return ctx, exec, nil
}

func (r *Runtime) LastModel() *AcceptedModel {
	if r == nil {
		return nil
	}
	return r.accepted
}

func (x *Execution) AcceptModel() {
	if x.Subagent == nil && !x.Compacting {
		x.owner.accepted = &AcceptedModel{Selection: x.Selection, Providers: x.Providers}
	}
}

func (r *Runtime) FirstTurn() bool { return !r.started.Swap(true) }

func (x *Execution) CheckTarget(runID string) error {
	if x == nil || x.ID != runID || runID == "" {
		return contracts.ErrRunChanged
	}
	select {
	case <-x.stopping:
		return contracts.ErrRunChanged
	default:
		return nil
	}
}

func (x *Execution) CheckSteering(runID string) error {
	if err := x.CheckTarget(runID); err != nil {
		return err
	}
	if x.InputClosed {
		return contracts.ErrRunChanged
	}
	if x.Compacting {
		return errors.New("wait for context compaction to finish before sending")
	}
	return nil
}

func (x *Execution) Stopping() <-chan struct{} { return x.stopping }
func (x *Execution) Stop()                     { x.cancel() }
func (x *Execution) Done() <-chan struct{}     { return x.done }
func (x *Execution) Wait() error               { <-x.done; return x.err }

func (x *Execution) Finish(err error) {
	if !x.owner.current.CompareAndSwap(x, nil) {
		return
	}
	x.cancel()
	x.err = err
	close(x.done)
}
