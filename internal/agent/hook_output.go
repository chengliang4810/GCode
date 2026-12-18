package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

type hookJSONOutput struct {
	Continue         *bool               `json:"continue"`
	StopReason       string              `json:"stopReason"`
	SuppressOutput   bool                `json:"suppressOutput"`
	SystemMessage    string              `json:"systemMessage"`
	TerminalSequence string              `json:"terminalSequence"`
	Decision         string              `json:"decision"`
	Reason           string              `json:"reason"`
	Specific         *hookSpecificOutput `json:"hookSpecificOutput"`
}

type hookSpecificOutput struct {
	Event                contracts.HookEvent   `json:"hookEventName"`
	Context              string                `json:"additionalContext"`
	PermissionDecision   string                `json:"permissionDecision"`
	PermissionReason     string                `json:"permissionDecisionReason"`
	UpdatedInput         json.RawMessage       `json:"updatedInput"`
	UpdatedToolOutput    json.RawMessage       `json:"updatedToolOutput"`
	UpdatedMCPToolOutput json.RawMessage       `json:"updatedMCPToolOutput"`
	Decision             *hookPermissionOutput `json:"decision"`
	InitialUserMessage   string                `json:"initialUserMessage"`
	SessionTitle         string                `json:"sessionTitle"`
	ReloadSkills         bool                  `json:"reloadSkills"`
	DisplayContent       *string               `json:"displayContent"`
}

type hookPermissionOutput struct {
	Behavior           string          `json:"behavior"`
	Message            string          `json:"message"`
	Interrupt          bool            `json:"interrupt"`
	UpdatedInput       json.RawMessage `json:"updatedInput"`
	UpdatedPermissions json.RawMessage `json:"updatedPermissions"`
}

func parseHookOutput(event contracts.HookEvent, text string, jsonOnly bool) (HookResult, error) {
	spec, _ := contracts.HookEventSpecFor(event)
	text = strings.TrimSpace(text)
	if text == "" {
		return HookResult{}, nil
	}
	if !strings.HasPrefix(text, "{") {
		if jsonOnly {
			return HookResult{}, errors.New("expected a JSON object")
		}
		if spec.PlainTextContext {
			return HookResult{Context: escapeHookContext(text)}, nil
		}
		return HookResult{}, nil
	}
	var output hookJSONOutput
	decoder := json.NewDecoder(strings.NewReader(text))
	if err := decoder.Decode(&output); err != nil {
		return HookResult{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return HookResult{}, errors.New("expected one JSON object")
	}
	if output.Decision != "" && output.Decision != "block" {
		return HookResult{}, errors.New("decision must be block or absent")
	}
	result := HookResult{Continue: output.Continue, StopReason: output.StopReason, SuppressOutput: output.SuppressOutput,
		SystemMessage: output.SystemMessage, TerminalSequence: output.TerminalSequence}
	if output.Decision == "block" && spec.TopLevelDecision {
		result.Deny, result.Reason = true, firstHookText(output.Reason, "Hook blocked execution.")
	}
	if specific := output.Specific; specific != nil {
		if specific.Event == "" || specific.Event != event {
			return HookResult{}, fmt.Errorf("hookSpecificOutput.hookEventName must be %q", event)
		}
		if spec.Context {
			result.Context = escapeHookContext(specific.Context)
		}
		switch event {
		case contracts.HookPreToolUse:
			if !slices.Contains([]string{"", "allow", "deny", "ask", "defer"}, specific.PermissionDecision) {
				return HookResult{}, errors.New("invalid permissionDecision")
			}
			result.PermissionDecision = specific.PermissionDecision
			result.Reason = firstHookText(specific.PermissionReason, result.Reason)
			if specific.PermissionDecision == "deny" {
				result.Deny = true
			}
			if specific.PermissionDecision == "defer" {
				result.Context = ""
			} else if specific.UpdatedInput != nil {
				if !hookJSONObject(specific.UpdatedInput) {
					return HookResult{}, errors.New("updatedInput must be an object")
				}
				result.UpdatedInput = slices.Clone(specific.UpdatedInput)
			}
		case contracts.HookPermissionRequest:
			if decision := specific.Decision; decision != nil {
				if decision.Behavior != "allow" && decision.Behavior != "deny" {
					return HookResult{}, errors.New("decision.behavior must be allow or deny")
				}
				result.PermissionDecision, result.Reason = decision.Behavior, decision.Message
				result.Deny = decision.Behavior == "deny"
				if decision.Interrupt {
					value := false
					result.Continue = &value
					result.StopReason = decision.Message
				}
				if decision.Behavior == "allow" {
					if decision.UpdatedInput != nil && !hookJSONObject(decision.UpdatedInput) {
						return HookResult{}, errors.New("decision.updatedInput must be an object")
					}
					result.UpdatedInput = slices.Clone(decision.UpdatedInput)
					result.UpdatedPermissions = slices.Clone(decision.UpdatedPermissions)
				}
			}
		case contracts.HookPostToolUse:
			result.UpdatedToolOutput = slices.Clone(specific.UpdatedToolOutput)
			result.UpdatedMCPToolOutput = slices.Clone(specific.UpdatedMCPToolOutput)
		case contracts.HookSessionStart:
			result.InitialUserMessage, result.SessionTitle = specific.InitialUserMessage, specific.SessionTitle
			result.ReloadSkills = specific.ReloadSkills
		case contracts.HookMessageDisplay:
			result.DisplayContent = specific.DisplayContent
		}
		if event == contracts.HookUserPromptSubmit {
			result.SessionTitle = specific.SessionTitle
		}
	}
	// Observational and compact events cannot terminate or redirect processing.
	if spec.SuppressContinue {
		result.Continue, result.StopReason = nil, ""
	}
	if spec.SuppressSystemMessage {
		result.SystemMessage = ""
	}
	return result, nil
}

func hookJSONObject(raw json.RawMessage) bool {
	data := strings.TrimSpace(string(raw))
	return strings.HasPrefix(data, "{") && json.Valid(raw)
}

func escapeHookContext(text string) string {
	text = strings.ReplaceAll(text, "<system-reminder>", "&lt;system-reminder>")
	return strings.ReplaceAll(text, "</system-reminder>", "&lt;/system-reminder>")
}

func exitTwoHookResult(event contracts.HookEvent, reason string) HookResult {
	spec, _ := contracts.HookEventSpecFor(event)
	if event == contracts.HookPermissionRequest || spec.Observational {
		return HookResult{}
	}
	if spec.ExitTwoContext {
		return HookResult{Context: escapeHookContext(reason)}
	}
	if spec.ExitTwoSystemMessage {
		return HookResult{SystemMessage: reason}
	}
	return HookResult{Deny: true, Reason: reason}
}

func parseHookEvaluation(rule contracts.HookRule, output string) (HookResult, error) {
	var evaluation struct {
		OK         *bool  `json:"ok"`
		Reason     string `json:"reason"`
		Impossible bool   `json:"impossible"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &evaluation); err != nil {
		return HookResult{}, err
	}
	if evaluation.OK == nil {
		return HookResult{}, errors.New("hook evaluator must return ok")
	}
	if *evaluation.OK {
		return HookResult{}, nil
	}
	if strings.TrimSpace(evaluation.Reason) == "" {
		return HookResult{}, errors.New("hook evaluator requires reason when ok is false")
	}
	if rule.Event == contracts.HookPermissionRequest {
		return HookResult{}, nil
	}
	if rule.Type == "prompt" && evaluation.Impossible && (rule.Event == contracts.HookStop || rule.Event == contracts.HookSubagentStop) {
		return HookResult{}, nil
	}
	result := HookResult{Deny: true, Reason: evaluation.Reason}
	if rule.Type == "prompt" && !rule.ContinueOnBlock && slices.Contains([]contracts.HookEvent{contracts.HookPreToolUse,
		contracts.HookPostToolUse}, rule.Event) {
		value := false
		result.Continue, result.StopReason = &value, evaluation.Reason
	}
	return result, nil
}
