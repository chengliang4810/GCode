package delegation

import (
	"context"
	"errors"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	goals "gcode/internal/session/goal"
	"sync"
	"time"
)

type Child struct {
	startHook       func(context.Context, agent.HookInput) (agent.HookResult, error)
	startContext    context.Context
	started         chan struct{}
	startSignal     sync.Once
	ParentSessionID string
	Profile         contracts.SubagentProfile
	Background      bool
	Closing         bool
	LastActivity    time.Time
	LastTool        string
	LastReport      string
	Providers       []model.Provider
	Goal            goals.Scope
}

func NewChild(ctx context.Context, parentID string, profile contracts.SubagentProfile, background bool, providers []model.Provider, scope goals.Scope, hook func(context.Context, agent.HookInput) (agent.HookResult, error)) *Child {
	return &Child{startHook: hook, startContext: ctx, started: make(chan struct{}), ParentSessionID: parentID, Profile: profile, Background: background, Providers: providers, Goal: scope}
}

func (c *Child) SignalStarted() {
	if c != nil && c.started != nil {
		c.startSignal.Do(func() { close(c.started) })
	}
}

func (c *Child) WaitStarted() {
	if c != nil && c.started != nil {
		<-c.started
	}
}

func (c *Child) Start(ctx context.Context, id string) (agent.HookResult, error) {
	defer c.SignalStarted()
	if c == nil || c.startHook == nil {
		return agent.HookResult{}, nil
	}
	startContext := c.startContext
	if startContext == nil {
		startContext = ctx
	}
	result, err := c.startHook(startContext, agent.HookInput{Event: contracts.HookSubagentStart, AgentID: id, SubagentType: c.Profile.ID})
	if err != nil && c.Background && startContext.Err() != nil && ctx.Err() == nil {
		return agent.HookResult{}, nil
	}
	// The creation already succeeded; Start cannot reverse it.
	result.Deny = false
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return result, ctx.Err()
	}
	return result, err
}
