package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

const suggestionTool = "provide_prompt_suggestions"

func (e *Engine) AssistPrompt(ctx context.Context, input contracts.PromptAssistanceRequest, onText func(string) error) (contracts.PromptAssistanceResult, error) {
	var empty contracts.PromptAssistanceResult
	e.mu.Lock()
	models, request, err := e.prepareAssistanceLocked(ctx, input)
	if err != nil || len(models) == 0 {
		e.evictIdleSessionsLocked()
		e.mu.Unlock()
		return empty, err
	}
	if input.SessionID != "" {
		e.retainSessionDataLocked([]string{input.SessionID})
	}
	e.wg.Add(1)
	e.mu.Unlock()
	defer e.wg.Done()
	if input.SessionID != "" {
		defer func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.releaseSessionDataLocked([]string{input.SessionID})
		}()
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	stop := context.AfterFunc(e.background, cancel)
	defer stop()

	if input.Kind == contracts.PredictNextPrompt {
		for _, candidate := range models {
			response, err := candidate.Stream(ctx, request, nil)
			if ctx.Err() != nil {
				return empty, ctx.Err()
			}
			if err == nil {
				return contracts.PromptAssistanceResult{Suggestions: readSuggestions(response.Message)}, nil
			}
			e.mu.Lock()
			if e.predictionCooldown == nil {
				e.predictionCooldown = make(map[string]time.Time)
			}
			e.predictionCooldown[candidate.run.selection.ModelID] = time.Now().Add(2 * time.Minute)
			e.mu.Unlock()
		}
		return empty, nil
	}

	var visible strings.Builder
	response, err := models[0].Stream(ctx, request, func(d model.Delta) error {
		if onText == nil {
			return nil
		}
		if d.Retry != nil {
			visible.Reset()
			return onText("")
		}
		if d.Text != "" {
			visible.WriteString(d.Text)
			return onText(visible.String())
		}
		return nil
	})
	if err != nil {
		return empty, err
	}
	text := cleanOptimizedDraft(response.Message.Text)
	if text == "" || len(response.Message.Calls) != 0 {
		return empty, errors.New("model returned no rewritten draft")
	}
	if !samePromptReferences(input.Draft, text) {
		return empty, errors.New("rewritten draft changed a reference")
	}
	return contracts.PromptAssistanceResult{Text: text}, nil
}

func readSuggestions(msg model.Message) []string {
	var list []any
	if index := slices.IndexFunc(msg.Calls, func(c model.Call) bool { return c.Name == suggestionTool }); index >= 0 {
		var answer struct {
			Suggestions []any `json:"suggestions"`
		}
		if json.Unmarshal([]byte(msg.Calls[index].Arguments), &answer) != nil {
			return nil
		}
		list = answer.Suggestions
	} else {
		// Some endpoints return a JSON array as visible text even when a tool is available.
		if json.Unmarshal([]byte(cleanOptimizedDraft(msg.Text)), &list) != nil {
			return nil
		}
	}
	var result []string
	for _, raw := range list {
		s, ok := raw.(string)
		if !ok {
			continue
		}
		s = strings.TrimSpace(s)
		s = strings.TrimSpace(strings.Trim(s, "\"'“”‘’「」『』"))
		if s == "" || strings.ContainsAny(s, "\r\n") || len([]rune(s)) > 200 || slices.Contains(result, s) {
			continue
		}
		result = append(result, s)
		if len(result) == 3 {
			break
		}
	}
	return result
}

func (e *Engine) prepareAssistanceLocked(ctx context.Context, in contracts.PromptAssistanceRequest) ([]sessionModel, model.Request, error) {
	var req model.Request
	if err := e.checkLocked(ctx); err != nil {
		return nil, req, err
	}
	session := contracts.Session{ModelID: in.Model.ModelID, ReasoningLevel: in.Model.Reasoning}
	if in.SessionID != "" {
		if err := e.ensureSessionDataLocked(in.SessionID); err != nil {
			return nil, req, err
		}
		session = e.state.Sessions[e.sessionIndex(in.SessionID)]
	}
	messages := e.state.Messages[in.SessionID]
	settings := e.state.Settings
	switch in.Kind {
	case contracts.PredictNextPrompt:
		if !settings.General.PromptPrediction || session.SubagentType != "" || !e.canPredictLocked(session.ID, in.TurnID) {
			return nil, req, nil
		}
		excerpt := predictionExcerpt(messages)
		if excerpt == "" {
			return nil, req, nil
		}
		req = model.Request{
			System:          "Predict what the user would say next in their own language and voice. Use the provided tool to submit zero to three concrete first-person follow-ups, most likely first. Keep each under about 30 CJK characters or 15 words. An empty list is appropriate when the conversation is complete.",
			History:         []model.Message{{Role: "user", Text: excerpt}},
			MaxOutputTokens: 800,
			Tools: []model.Tool{{Name: suggestionTool, Description: "Return possible next user messages.", Parameters: map[string]any{
				"type": "object", "properties": map[string]any{"suggestions": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 3}},
				"required": []string{"suggestions"}, "additionalProperties": false,
			}}},
		}
		return e.predictionModelsLocked(session, settings.General.PredictionModel), req, nil
	case contracts.OptimizeDraft:
		if strings.TrimSpace(in.Draft) == "" {
			return nil, req, errors.New("enter a draft first")
		}
		if in.Model.ModelID != "" {
			session.ModelID, session.ReasoningLevel = in.Model.ModelID, in.Model.Reasoning
		}
		if id := settings.PromptOptimizer.ModelID; id != "" {
			session.ModelID, session.ReasoningLevel = id, ""
		}
		req.System = "Rewrite the draft as a clear request to an AI assistant in the draft's language. Preserve its intent, facts, names, paths, code and complete Markdown reference links exactly. Add no requirements. Use the conversation only to resolve references. Return only the rewritten draft."
		var prompt string
		if excerpt := []rune(strings.TrimSpace(in.Conversation)); !settings.PromptOptimizer.ExcludeConversation && len(excerpt) > 0 {
			prompt = "<conversation>\n" + string(excerpt[:min(len(excerpt), contracts.RewriteContextLimit)]) + "\n</conversation>\n\n"
		}
		if guidance := strings.TrimSpace(in.Guidance); guidance != "" {
			prompt += "Rewrite guidance:\n" + guidance + "\n\n"
		}
		prompt += "<draft>\n" + in.Draft + "\n</draft>"
		req.History = []model.Message{{Role: "user", Text: prompt}}
		temperature := 0.4
		if settings.PromptOptimizer.Count() > 1 {
			temperature = 0.9
		}
		req.Temperature = &temperature
		req.BoundedRetry = true
	default:
		return nil, req, errors.New("unknown prompt assistance operation")
	}
	providers := model.CloneProviders(e.providers)
	plan, target, err := e.selectRunModelLocked(session, providers, e.state.VirtualRoutes)
	if err != nil {
		return nil, req, err
	}
	active := &activeRun{selection: contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel}, route: plan, model: target.model, providers: providers}
	return []sessionModel{{core: e, sessionID: in.SessionID, run: active, source: string(in.Kind)}}, req, nil
}

func (e *Engine) canPredictLocked(sessionID, turnID string) bool {
	if sessionID == "" || turnID == "" || e.runs[sessionID] != nil {
		return false
	}
	for _, run := range slices.Backward(e.state.Runs) {
		if run.SessionID == sessionID {
			return run.ID == turnID && run.Status == contracts.RunStatusCompleted
		}
	}
	return false
}

// Prediction has its own short retry budget and never changes the conversation's model.
func (e *Engine) predictionModelsLocked(session contracts.Session, preferred contracts.ModelSelection) []sessionModel {
	providers := model.CloneProviders(e.providers)
	var candidates []sessionModel
	now := time.Now()
	for key, until := range e.predictionCooldown {
		if !now.Before(until) {
			delete(e.predictionCooldown, key)
		}
	}
	add := func(t routeTarget, requested string) {
		key := t.key()
		if len(candidates) >= 3 || now.Before(e.predictionCooldown[key]) || slices.ContainsFunc(candidates, func(c sessionModel) bool { return c.run.selection.ModelID == key }) {
			return
		}
		effort := model.EffortID(requested)
		if !slices.Contains(t.model.ReasoningLevels, effort) {
			effort = ""
			for _, level := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
				if slices.Contains(t.model.ReasoningLevels, level) {
					effort = level
					break
				}
			}
		}
		run := &activeRun{selection: contracts.ModelSelection{ModelID: key, Reasoning: effort}, model: t.model, providers: providers}
		candidates = append(candidates, sessionModel{core: e, sessionID: session.ID, run: run, source: string(contracts.PredictNextPrompt)})
	}
	for _, choice := range []contracts.ModelSelection{preferred, {ModelID: session.ModelID}} {
		if choice.ModelID == "" {
			continue
		}
		s := session
		s.ModelID, s.ReasoningLevel = choice.ModelID, ""
		plan, target, err := e.selectRunModelLocked(s, providers, e.state.VirtualRoutes)
		if err != nil {
			continue
		}
		if plan == nil {
			add(target, choice.Reasoning)
			continue
		}
		for _, member := range e.routeAttemptsLocked(plan, model.Request{}) {
			add(member, choice.Reasoning)
		}
	}
	for _, provider := range providers {
		if provider.Ready() {
			for _, m := range provider.Models {
				if !m.Disabled {
					add(routeTarget{provider: provider, model: m}, "")
				}
				if len(candidates) == 3 {
					return candidates
				}
			}
		}
	}
	return candidates
}

func predictionExcerpt(messages []contracts.Message) string {
	start, users := len(messages), 0
	for i, m := range slices.Backward(messages) {
		if m.Role == "user" {
			start = i
			users++
			if users == 3 {
				break
			}
		}
	}
	var excerpt strings.Builder
	remaining := 4000
	for _, m := range messages[start:] {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		body := []rune(strings.TrimSpace(contracts.DisplayPrompt(contracts.MessageText(m))))
		if len(body) == 0 {
			continue
		}
		line := m.Role + ": " + string(body[:min(len(body), 600)])
		if excerpt.Len() != 0 {
			line = "\n\n" + line
		}
		runes := []rune(line)
		used := min(remaining, len(runes))
		excerpt.WriteString(string(runes[:used]))
		remaining -= used
		if remaining == 0 {
			break
		}
	}
	return excerpt.String()
}

func cleanOptimizedDraft(text string) string {
	text = strings.TrimSpace(text)
	if first, rest, ok := strings.Cut(text, "\n"); ok && strings.HasPrefix(first, "```") && !strings.ContainsAny(strings.TrimPrefix(first, "```"), " \t") && strings.HasSuffix(rest, "\n```") {
		text = strings.TrimSpace(strings.TrimSuffix(rest, "\n```"))
	}
	for _, q := range [][2]string{{"\"", "\""}, {"“", "”"}, {"「", "」"}} {
		if len(text) > len(q[0])+len(q[1]) && strings.HasPrefix(text, q[0]) && strings.HasSuffix(text, q[1]) {
			return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(text, q[0]), q[1]))
		}
	}
	return text
}

func samePromptReferences(before, after string) bool {
	refs := func(text string) []string {
		var found []string
		for _, part := range contracts.ParsePrompt(text) {
			if part.Reference != nil {
				found = append(found, text[part.Start:part.End])
			}
		}
		slices.Sort(found)
		return found
	}
	return slices.Equal(refs(before), refs(after))
}
