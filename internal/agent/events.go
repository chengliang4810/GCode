package agent

import "gcode/internal/model"

type Event interface{ agentEvent() }

type MessageStarted struct{}
type MessageRetry struct{}
type MessageDelta struct{ Text, Reasoning string }
type MessageDisplay struct{ Text string }
type MessageEnded struct {
	Sources           []model.ContextSource
	Usage             model.Usage
	CachedToolHandoff bool
}
type ToolStarted struct {
	Call        model.Call
	DisplayName string
}
type ToolInputChanged struct{ Call model.Call }
type ToolEnded struct {
	Call   model.Call
	Output string
	Data   any
	Err    error
}

func (MessageStarted) agentEvent()   {}
func (MessageRetry) agentEvent()     {}
func (MessageDelta) agentEvent()     {}
func (MessageDisplay) agentEvent()   {}
func (MessageEnded) agentEvent()     {}
func (ToolStarted) agentEvent()      {}
func (ToolInputChanged) agentEvent() {}
func (ToolEnded) agentEvent()        {}
