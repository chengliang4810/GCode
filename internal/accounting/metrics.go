// Package accounting computes durable execution metrics without depending on
// the desktop UI, persistence implementation, or a live core instance.
package accounting

import (
	"fmt"
	"time"

	"gcode/internal/contracts"
)

type accumulator struct {
	contracts.ExecutionMetrics
	tools map[string]toolTiming
}

type turnMetrics struct {
	accumulator
	messages     []*contracts.Message
	ran, replied bool
}

// Inherited messages have a different owner. Only execution records establish
// which turns are billable here, including requests without a run.
func Measure(sessionID string, messages []contracts.Message, requests []Attempt, runs []contracts.Run) (contracts.ExecutionMetrics, map[string]contracts.ExecutionMetrics) {
	var total accumulator
	turns := make(map[string]*turnMetrics, len(runs))
	turn := func(id string) *turnMetrics {
		if turns[id] == nil {
			turns[id] = &turnMetrics{}
		}
		return turns[id]
	}
	for _, req := range requests {
		t := turn(req.TurnID)
		if req.TurnID != "" && t.Turns == 0 {
			t.Turns = 1
			total.Turns++
		}
		t.addRequest(req)
		total.addRequest(req)
	}
	for _, r := range runs {
		if r.SessionID != sessionID {
			continue
		}
		t := turn(r.ID)
		t.ran = true
		t.addRun(r)
		total.addRun(r)
	}
	for i := range messages {
		m := &messages[i]
		t := turns[m.TurnID]
		if t == nil || m.SessionID != "" && m.SessionID != sessionID {
			continue
		}
		if m.Role == "assistant" {
			t.replied = t.replied || m.ModelID != ""
			if len(m.Blocks) > 0 {
				t.messages = append(t.messages, m)
			}
		}
		for j, b := range m.Blocks {
			if b.Tool == nil {
				continue
			}
			key := b.Tool.ID
			if key == "" {
				key = fmt.Sprintf("message:%s:%d:%d", m.ID, i, j)
			}
			total.addTool(key, b.Tool)
			t.addTool(key, b.Tool)
		}
	}
	details := make(map[string]contracts.ExecutionMetrics, len(turns))
	for id, t := range turns {
		if t.ran && t.replied && t.Totals.Requests == 0 {
			t.Totals.Unrecorded = true
			total.Totals.Unrecorded = true
		}
		t.Activity = contracts.SummarizeActivity(contracts.TurnActivity(t.messages, id))
		addActivity(&total.Activity, t.Activity)
		if id != "" {
			details[id] = t.finish()
		}
	}
	own := total.finish()
	if t := turns[""]; t != nil && t.ran {
		details[""] = own
	}
	return own, details
}

func (a *accumulator) addRequest(req Attempt) {
	req.AddTo(&a.Totals)
	if req.DecodeDuration > 0 {
		a.GenerationDuration += req.DecodeDuration
	}
	for i, m := range a.Models {
		if m.ProviderID == req.ProviderID && m.Provider == req.ProviderName && m.ModelID == req.ModelID {
			req.AddTo(&a.Models[i].Totals)
			return
		}
	}
	m := contracts.ModelMetrics{ProviderID: req.ProviderID, Provider: req.ProviderName, ModelID: req.ModelID}
	req.AddTo(&m.Totals)
	a.Models = append(a.Models, m)
}

type toolTiming struct {
	start, finished time.Time
}

func (a *accumulator) addTool(id string, tool *contracts.ToolCall) {
	if a.tools == nil {
		a.tools = make(map[string]toolTiming)
	}
	t := a.tools[id]
	if !tool.StartedAt.IsZero() && (t.start.IsZero() || tool.StartedAt.Before(t.start)) {
		t.start = tool.StartedAt
	}
	if tool.FinishedAt != nil {
		t.finished = *tool.FinishedAt
	}
	a.tools[id] = t
}

func (a *accumulator) finish() contracts.ExecutionMetrics {
	for _, t := range a.tools {
		if !t.start.IsZero() && t.finished.After(t.start) {
			a.ToolDuration += t.finished.Sub(t.start)
		}
	}
	return a.ExecutionMetrics
}

func (a *accumulator) addRun(run contracts.Run) {
	if run.StartedAt.IsZero() {
		return
	}
	a.WallKnown = true
	switch {
	case run.FinishedAt != nil:
		a.WallDuration += max(0, run.FinishedAt.Sub(run.StartedAt))
	case run.Status == contracts.RunStatusRunning:
		a.RunningSince = run.StartedAt
	default:
		a.WallDuration += time.Duration(max(0, run.DurationMS)) * time.Millisecond
	}
}

func addActivity(dst *contracts.ActivitySummary, src contracts.ActivitySummary) {
	dst.ToolCalls += src.ToolCalls
	dst.Commands += src.Commands
	dst.EditedFiles += src.EditedFiles
	dst.Reads += src.Reads
	dst.Searches += src.Searches
	dst.Fetches += src.Fetches
	dst.Todos += src.Todos
	dst.Other += src.Other
	dst.Failed += src.Failed
	dst.Thoughts += src.Thoughts
	dst.Notes += src.Notes
	dst.Subagents += src.Subagents
	dst.Hooks += src.Hooks
}
