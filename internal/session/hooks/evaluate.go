package hooks

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/model"
	sessions "gcode/internal/session"
	"slices"
	"strings"
)

//go:embed condition_prompt.md
var conditionPrompt string

//go:embed verifier_prompt.md
var verifierPrompt string

type Options struct {
	Model       agent.Model
	Protocol    model.Protocol
	Tools       []agent.Tool
	Warnings    []string
	Environment map[string]string
	EnvFile     string
	OnceState   *agent.HookOnceState
}

func Evaluator(options Options, session contracts.Session) agent.HookEvaluator {
	return func(ctx context.Context, rule contracts.HookRule, input agent.HookInput) (agent.HookEvaluation, error) {
		if rule.Type == "mcp_tool" {
			for _, tool := range options.Tools {
				remote, ok := tool.(mcp.RemoteTool)
				if !ok || !remote.Matches(rule.MCPServer, rule.ToolName) {
					continue
				}
				raw := rule.ToolInput
				if len(raw) == 0 {
					raw = json.RawMessage(`{}`)
				}
				// The MCP hook is already the active handler. Wrapping this call
				// in another hook boundary would recursively invoke itself.
				output, err := remote.Execute(ctx, input.CWD, raw)
				if err != nil {
					return agent.HookEvaluation{}, err
				}
				return agent.HookEvaluation{Output: output.Text}, nil
			}
			return agent.HookEvaluation{}, fmt.Errorf("MCP hook tool %q on server %q is not connected on this host", rule.ToolName, rule.MCPServer)
		}
		if options.Model == nil {
			return agent.HookEvaluation{}, errors.New("hook evaluator has no active conversation model")
		}
		request := model.Request{
			Effort: session.ReasoningLevel, History: []model.Message{{Role: "user", Text: rule.Prompt}}}
		if rule.Type == "prompt" {
			request.SetSystem("session/hooks/condition_prompt.md", strings.TrimSpace(conditionPrompt))
			sessions.AppendWarnings(&request, options.Warnings)
			result, err := options.Model.Stream(ctx, request, nil)
			if err != nil {
				return agent.HookEvaluation{}, err
			}
			if len(result.Message.Calls) > 0 {
				return agent.HookEvaluation{}, errors.New("prompt hook attempted a tool call")
			}
			return agent.HookEvaluation{Output: strings.TrimSpace(result.Message.Text)}, nil
		}
		if rule.Type != "agent" {
			return agent.HookEvaluation{}, fmt.Errorf("unsupported injected hook type %q", rule.Type)
		}
		request.SetSystem("session/hooks/verifier_prompt.md", strings.TrimSpace(conditionPrompt)+" "+strings.TrimSpace(verifierPrompt))
		tools := make([]agent.Tool, 0, len(options.Tools))
		for _, tool := range options.Tools {
			if contracts.ToolKindFor(tool.Definition().Name) == contracts.ToolBrowser {
				continue
			}
			if !slices.Contains([]string{"skill", "subagent", "send_message", "respond_to_coordinator", "request_user_input", "task_status", "bash_output", "kill_shell", "task_stop", "task_output"}, tool.Definition().Name) {
				tools = append(tools, tool)
			}
		}
		tools, warnings := sessions.FilterMCPTools(tools, options.Protocol)
		sessions.AppendWarnings(&request, slices.Concat(options.Warnings, warnings))
		reply := ""
		err := agent.Run(ctx, agent.Options{Model: &verifier{inner: options.Model}, Request: request, CWD: input.CWD, Tools: tools, SkipSessionStart: true,
			Record: func(message model.Message) error {
				if message.Role == "assistant" && len(message.Calls) == 0 {
					reply = message.Text
				}
				return nil
			},
			Emit: func(agent.Event) error { return nil }})
		if err != nil {
			return agent.HookEvaluation{}, err
		}
		if strings.TrimSpace(reply) == "" {
			return agent.HookEvaluation{}, errors.New("agent hook returned no decision")
		}
		return agent.HookEvaluation{Output: strings.TrimSpace(reply)}, nil
	}
}

type verifier struct {
	inner agent.Model
	turns int
}

func (m *verifier) Stream(ctx context.Context, request model.Request, emit func(model.Delta) error) (model.Result, error) {
	if m.turns >= 50 {
		return model.Result{}, errors.New("agent hook exceeded 50 verification turns")
	}
	m.turns++
	return m.inner.Stream(ctx, request, emit)
}
