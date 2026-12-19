// Package accounting computes durable execution metrics without depending on
// the desktop UI, persistence implementation, or a live core instance.
package accounting

import (
	"fmt"
	"sort"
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
func Measure(sessionID string, messages []contracts.Message, requests []contracts.ModelRequest, runs []contracts.Run) (contracts.ExecutionMetrics, map[string]contracts.ExecutionMetrics) {
	var total accumulator
	turns := make(map[string]*turnMetrics, len(runs))
	turn := func(id string) *turnMetrics {
		if turns[id] == nil {
			turns[id] = &turnMetrics{}
		}
		return turns[id]
	}
	for _, req := range requests {
		if req.SessionID != sessionID {
			continue
		}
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
		if span, ok := runSpan(r); ok {
			t.Spans = append(t.Spans, span)
			total.Spans = append(total.Spans, span)
		}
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

func (a *accumulator) addRequest(req contracts.ModelRequest) {
	a.Totals.Add(req)
	if req.DecodeDuration > 0 {
		a.GenerationDuration += req.DecodeDuration
	}
	for i, m := range a.Models {
		if m.ProviderID == req.ProviderID && m.Provider == req.ProviderName && m.ModelID == req.ModelID {
			a.Models[i].Totals.Add(req)
			return
		}
	}
	m := contracts.ModelMetrics{ProviderID: req.ProviderID, Provider: req.ProviderName, ModelID: req.ModelID}
	m.Totals.Add(req)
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
	setWallFields(&a.ExecutionMetrics, a.Spans)
	for _, t := range a.tools {
		if !t.start.IsZero() && t.finished.After(t.start) {
			a.ToolDuration += t.finished.Sub(t.start)
		}
	}
	return a.ExecutionMetrics
}

// Merge combines an own view with delegated child views. Model/request and
// measured duration totals are additive; wall time is a union of intervals so
// concurrent work is counted once. Turns and Activity belong to base's view
// and therefore are intentionally retained from base.
func Merge(base contracts.ExecutionMetrics, children ...contracts.ExecutionMetrics) contracts.ExecutionMetrics {
	out := base.Clone()
	if len(children) == 0 {
		return out
	}

	modelIndexes := make(map[string]int, len(out.Models))
	for i, model := range out.Models {
		modelIndexes[modelKey(model.ProviderID, model.Provider, model.ModelID)] = i
	}
	wallInputs := make([]contracts.ExecutionMetrics, 0, len(children)+1)
	wallInputs = append(wallInputs, base)
	for _, child := range children {
		out.Totals.Merge(child.Totals)
		out.GenerationDuration += child.GenerationDuration
		out.ToolDuration += child.ToolDuration
		for _, model := range child.Models {
			key := modelKey(model.ProviderID, model.Provider, model.ModelID)
			index, exists := modelIndexes[key]
			if !exists {
				index = len(out.Models)
				modelIndexes[key] = index
				out.Models = append(out.Models, model)
				continue
			}
			out.Models[index].Totals.Merge(model.Totals)
		}
		wallInputs = append(wallInputs, child)
	}
	mergeWallFields(&out, wallInputs...)
	return out
}

func modelKey(providerID, provider, modelID string) string {
	return providerID + "\x00" + provider + "\x00" + modelID
}

func runSpan(run contracts.Run) (contracts.ExecutionSpan, bool) {
	if run.StartedAt.IsZero() {
		return contracts.ExecutionSpan{}, false
	}
	span := contracts.ExecutionSpan{Start: run.StartedAt}
	switch {
	case run.FinishedAt != nil:
		span.End = *run.FinishedAt
	case run.Status == "running":
		// End remains zero to preserve a live tail for Elapsed.
	default:
		// Preserve the existing wall-duration convention for historical rows
		// that have a duration but no explicit finish timestamp.
		span.End = run.StartedAt.Add(time.Duration(run.DurationMS) * time.Millisecond)
	}
	if !span.End.IsZero() && span.End.Before(span.Start) {
		span.End = span.Start
	}
	return span, true
}

func setWallFields(metrics *contracts.ExecutionMetrics, spans []contracts.ExecutionSpan) {
	metrics.Spans = unionSpans(spans)
	metrics.WallKnown = len(metrics.Spans) > 0
	metrics.WallDuration = 0
	metrics.RunningSince = time.Time{}
	for _, span := range metrics.Spans {
		if span.End.IsZero() {
			metrics.RunningSince = span.Start
			continue
		}
		if duration := span.End.Sub(span.Start); duration > 0 {
			metrics.WallDuration += duration
		}
	}
}

func mergeWallFields(out *contracts.ExecutionMetrics, metrics ...contracts.ExecutionMetrics) {
	spans := make([]contracts.ExecutionSpan, 0)
	var scalarClosed time.Duration
	known := false
	for _, metrics := range metrics {
		if len(metrics.Spans) > 0 {
			spans = append(spans, metrics.Spans...)
			known = true
			continue
		}
		if !metrics.WallKnown {
			continue
		}
		known = true
		if metrics.WallDuration > 0 {
			scalarClosed += metrics.WallDuration
		}
		if !metrics.RunningSince.IsZero() {
			spans = append(spans, contracts.ExecutionSpan{Start: metrics.RunningSince})
		}
	}

	setWallFields(out, spans)
	out.WallKnown = known || out.WallKnown
	out.WallDuration += scalarClosed
}

func unionSpans(spans []contracts.ExecutionSpan) []contracts.ExecutionSpan {
	valid := make([]contracts.ExecutionSpan, 0, len(spans))
	for _, span := range spans {
		if span.Start.IsZero() {
			continue
		}
		if !span.End.IsZero() && span.End.Before(span.Start) {
			span.End = span.Start
		}
		valid = append(valid, span)
	}
	if len(valid) == 0 {
		return nil
	}
	sort.SliceStable(valid, func(i, j int) bool {
		if valid[i].Start.Equal(valid[j].Start) {
			if valid[i].End.IsZero() != valid[j].End.IsZero() {
				return valid[i].End.IsZero()
			}
			return valid[i].End.Before(valid[j].End)
		}
		return valid[i].Start.Before(valid[j].Start)
	})

	merged := make([]contracts.ExecutionSpan, 0, len(valid))
	for _, current := range valid {
		if len(merged) == 0 {
			merged = append(merged, current)
			continue
		}
		last := &merged[len(merged)-1]
		if last.End.IsZero() {
			// An open interval covers every later interval.
			continue
		}
		if current.Start.After(last.End) {
			merged = append(merged, current)
			continue
		}
		if current.End.IsZero() {
			last.End = time.Time{}
			continue
		}
		if current.End.After(last.End) {
			last.End = current.End
		}
	}
	return merged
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
