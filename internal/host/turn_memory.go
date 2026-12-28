package host

import (
	"context"
	"encoding/json"
	"errors"
	"log"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/memory"
	"gcode/internal/model"
)

// A turn's tools are fixed before hooks run. Only a successfully admitted
// human message may supply text to memory, including a later steering message.
type turnMemory struct {
	host    *Host
	session contracts.Session
	input   model.Message
	tool    agent.Tool
}

func (t *turn) turnMemory() *turnMemory {
	e, run := t.live.core, t.live.run
	if run.Subagent != nil || run.AutomationID != "" || t.assignedAgent != "" || !memory.Eligible(t.session) {
		return nil
	}
	return &turnMemory{host: e, session: t.session}
}

func (m *turnMemory) boundTool() agent.Tool {
	return sessionTool{definition: memory.Definition(), execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		if m.tool == nil {
			return model.ToolOutput{}, errors.New("memory is disabled for this turn")
		}
		return m.tool.Execute(ctx, m.session.CWD, raw)
	}}
}

func (m *turnMemory) afterAdmission(commit func(model.Message) error) func(model.Message) error {
	if m == nil {
		return commit
	}
	return func(input model.Message) error {
		if err := commit(input); err != nil {
			return err
		}
		if !input.UserInput {
			return nil
		}
		changed, err := m.host.memories.Capture(m.session, input)
		if err != nil {
			log.Printf("save user memory: %v", err)
		}
		if changed {
			m.host.memoryChanged()
		}
		m.input = input
		m.tool = m.host.memories.Tool(m.session, input, m.host.memoryChanged)
		return nil
	}
}
