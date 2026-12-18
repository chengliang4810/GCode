package contracts

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
)

type HookEvent string

const (
	HookSessionStart        HookEvent = "SessionStart"
	HookUserPromptSubmit    HookEvent = "UserPromptSubmit"
	HookUserPromptExpansion HookEvent = "UserPromptExpansion"
	HookMessageDisplay      HookEvent = "MessageDisplay"
	HookPreToolUse          HookEvent = "PreToolUse"
	HookPermissionRequest   HookEvent = "PermissionRequest"
	HookPostToolUse         HookEvent = "PostToolUse"
	HookPostToolUseFailure  HookEvent = "PostToolUseFailure"
	HookPostToolBatch       HookEvent = "PostToolBatch"
	HookSubagentStart       HookEvent = "SubagentStart"
	HookSubagentStop        HookEvent = "SubagentStop"
	HookStop                HookEvent = "Stop"
	HookStopFailure         HookEvent = "StopFailure"
	HookPreCompact          HookEvent = "PreCompact"
	HookPostCompact         HookEvent = "PostCompact"
)

// HookMatchField selects the input field used as a rule's matcher value.
type HookMatchField uint8

const (
	HookMatchToolName HookMatchField = iota
	HookMatchSource
	HookMatchSubagentType
	HookMatchTrigger
	HookMatchStopFailure
	HookMatchCommand
)

// HookEventSpec is the single table of event behavior. Matchers, handler
// support, output semantics, default timeouts and failure policy are read
// here instead of enumerating events in each runtime file.
type HookEventSpec struct {
	Event      HookEvent
	MatchField HookMatchField

	// Matcher gates
	IgnoreMatcher bool
	NarrowMatcher bool

	// Handler types: command and mcp_tool are supported for every event.
	HTTP   bool
	Prompt bool
	Agent  bool

	// Output semantics
	PlainTextContext      bool
	Context               bool
	TopLevelDecision      bool
	Observational         bool
	SuppressContinue      bool
	SuppressSystemMessage bool
	ExitTwoContext        bool
	ExitTwoSystemMessage  bool

	// Runtime policy
	IfCondition        bool
	EnvFile            bool
	FailuresNeverBlock bool
	DefaultTimeout     time.Duration
}

// hookEventSpecs is ordered as HookEvents() returns it.
var hookEventSpecs = []HookEventSpec{
	{
		Event: HookSessionStart, MatchField: HookMatchSource,
		HTTP: false, Prompt: false, Agent: false,
		PlainTextContext: true, Context: true, ExitTwoSystemMessage: true,
		EnvFile: true, DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookUserPromptSubmit, MatchField: HookMatchToolName,
		IgnoreMatcher: true, HTTP: true, Prompt: true, Agent: true,
		PlainTextContext: true, Context: true, TopLevelDecision: true,
		DefaultTimeout: 30 * time.Second,
	},
	{
		Event: HookUserPromptExpansion, MatchField: HookMatchCommand,
		HTTP: true, Prompt: true, Agent: true,
		Context: true, TopLevelDecision: true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookMessageDisplay, MatchField: HookMatchToolName,
		IgnoreMatcher: true, HTTP: true, Prompt: false, Agent: false,
		Observational: true, SuppressContinue: true, SuppressSystemMessage: true,
		DefaultTimeout: 10 * time.Second,
	},
	{
		Event: HookPreToolUse, MatchField: HookMatchToolName,
		HTTP: true, Prompt: true, Agent: true,
		Context: true, IfCondition: true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookPermissionRequest, MatchField: HookMatchToolName,
		HTTP: true, Prompt: true, Agent: false,
		IfCondition:    true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookPostToolUse, MatchField: HookMatchToolName,
		HTTP: true, Prompt: true, Agent: true,
		Context: true, TopLevelDecision: true, ExitTwoContext: true,
		IfCondition:    true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookPostToolUseFailure, MatchField: HookMatchToolName,
		HTTP: true, Prompt: true, Agent: true,
		Context: true, TopLevelDecision: true, ExitTwoContext: true,
		IfCondition:    true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookPostToolBatch, MatchField: HookMatchToolName,
		IgnoreMatcher: true, HTTP: true, Prompt: true, Agent: true,
		Context: true, TopLevelDecision: true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookSubagentStart, MatchField: HookMatchSubagentType,
		HTTP: true, Prompt: false, Agent: false,
		Context: true, ExitTwoSystemMessage: true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookSubagentStop, MatchField: HookMatchSubagentType,
		HTTP: true, Prompt: true, Agent: true,
		Context: true, TopLevelDecision: true,
		FailuresNeverBlock: true, DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookStop, MatchField: HookMatchToolName,
		IgnoreMatcher: true, HTTP: true, Prompt: true, Agent: true,
		Context: true, TopLevelDecision: true,
		FailuresNeverBlock: true, DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookStopFailure, MatchField: HookMatchStopFailure,
		NarrowMatcher: true, HTTP: true, Prompt: false, Agent: false,
		Observational: true, SuppressContinue: true, SuppressSystemMessage: true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookPreCompact, MatchField: HookMatchTrigger,
		HTTP: true, Prompt: false, Agent: false,
		TopLevelDecision: true, SuppressContinue: true, SuppressSystemMessage: true,
		DefaultTimeout: 600 * time.Second,
	},
	{
		Event: HookPostCompact, MatchField: HookMatchTrigger,
		HTTP: true, Prompt: false, Agent: false,
		Observational: true, SuppressContinue: true, SuppressSystemMessage: true,
		DefaultTimeout: 600 * time.Second,
	},
}

// HookEventSpecFor returns the behavior table entry for one event.
func HookEventSpecFor(event HookEvent) (HookEventSpec, bool) {
	for _, spec := range hookEventSpecs {
		if spec.Event == event {
			return spec, true
		}
	}
	return HookEventSpec{}, false
}

// HookRule is a flattened Claude handler plus its containing matcher group.
// Args nil means shell form; an empty nonnil slice means exec form.
type HookRule struct {
	SensitiveConfigKeys []string          `json:"-"`
	PluginID            string            `json:"-"`
	PluginOwnerID       string            `json:"-"`
	PluginMCPID         string            `json:"-"`
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	Event               HookEvent         `json:"event"`
	Matcher             string            `json:"matcher,omitempty"`
	Type                string            `json:"type"`
	Command             string            `json:"command,omitempty"`
	Args                []string          `json:"args"`
	Shell               string            `json:"shell,omitempty"`
	Async               bool              `json:"async,omitempty"`
	AsyncRewake         bool              `json:"asyncRewake,omitempty"`
	TimeoutSeconds      float64           `json:"timeout,omitempty"`
	StatusMessage       string            `json:"statusMessage,omitempty"`
	Once                bool              `json:"once,omitempty"`
	If                  string            `json:"if,omitempty"`
	OnFailure           string            `json:"onFailure,omitempty"`
	URL                 string            `json:"url,omitempty"`
	Headers             map[string]string `json:"headers,omitempty"`
	AllowedEnvVars      []string          `json:"allowedEnvVars,omitempty"`
	Prompt              string            `json:"prompt,omitempty"`
	Model               string            `json:"model,omitempty"`
	ContinueOnBlock     bool              `json:"continueOnBlock,omitempty"`
	MCPServer           string            `json:"server,omitempty"`
	ToolName            string            `json:"tool,omitempty"`
	ToolInput           json.RawMessage   `json:"input,omitempty"`
	// Source "skill" enables once; other sources ignore it.
	Source     string            `json:"source,omitempty"`
	PluginRoot string            `json:"pluginRoot,omitempty"`
	PluginData string            `json:"pluginData,omitempty"`
	UserConfig map[string]string `json:"userConfig,omitempty"`
	Enabled    bool              `json:"enabled"`
}

func HookEvents() []HookEvent {
	events := make([]HookEvent, len(hookEventSpecs))
	for i, spec := range hookEventSpecs {
		events[i] = spec.Event
	}
	return events
}

func CloneHookRules(rules []HookRule) []HookRule {
	result := slices.Clone(rules)
	for i := range result {
		result[i].Args = slices.Clone(result[i].Args)
		result[i].AllowedEnvVars = slices.Clone(result[i].AllowedEnvVars)
		result[i].SensitiveConfigKeys = slices.Clone(result[i].SensitiveConfigKeys)
		result[i].Headers = maps.Clone(result[i].Headers)
		result[i].UserConfig = maps.Clone(result[i].UserConfig)
		result[i].ToolInput = slices.Clone(result[i].ToolInput)
	}
	return result
}

// HookTypeSupported follows the event/type matrix in HookEventSpec. Unsupported
// handlers can be retained in plugin manifests; execution skips them.
func HookTypeSupported(event HookEvent, kind string) bool {
	if kind == "command" || kind == "mcp_tool" {
		return true
	}
	spec, ok := HookEventSpecFor(event)
	if !ok {
		return false
	}
	switch kind {
	case "http":
		return spec.HTTP
	case "prompt":
		return spec.Prompt
	case "agent":
		return spec.Agent
	}
	return false
}

func ValidateHookRules(rules []HookRule) error {
	seen := map[string]bool{}
	for _, rule := range rules {
		if strings.TrimSpace(rule.ID) == "" || seen[rule.ID] {
			return fmt.Errorf("hook IDs must be nonempty and unique")
		}
		seen[rule.ID] = true
		if _, ok := HookEventSpecFor(rule.Event); !ok {
			return fmt.Errorf("hook %q has an unsupported event", rule.ID)
		}
		switch rule.Type {
		case "command":
			if strings.TrimSpace(rule.Command) == "" || strings.ContainsRune(rule.Command, 0) {
				return fmt.Errorf("hook %q requires a valid command", rule.ID)
			}
		case "http":
			u, err := url.Parse(rule.URL)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return fmt.Errorf("hook %q requires an HTTP(S) URL", rule.ID)
			}
		case "prompt", "agent":
			if strings.TrimSpace(rule.Prompt) == "" {
				return fmt.Errorf("hook %q requires a prompt", rule.ID)
			}
		case "mcp_tool":
			if rule.MCPServer == "" || rule.ToolName == "" {
				return fmt.Errorf("hook %q requires server and tool", rule.ID)
			}
			if len(rule.ToolInput) > 0 && !json.Valid(rule.ToolInput) {
				return fmt.Errorf("hook %q has invalid MCP input", rule.ID)
			}
		default:
			return fmt.Errorf("hook %q has unsupported type %q", rule.ID, rule.Type)
		}
		if rule.Shell != "" && rule.Shell != "bash" && rule.Shell != "powershell" {
			return fmt.Errorf("hook %q shell must be bash or powershell", rule.ID)
		}
		if rule.OnFailure != "" && rule.OnFailure != "continue" && rule.OnFailure != "block" {
			return fmt.Errorf("hook %q onFailure must be continue or block", rule.ID)
		}
		if (rule.Async || rule.AsyncRewake) && rule.Type != "command" {
			return fmt.Errorf("hook %q async is only supported for command hooks", rule.ID)
		}
		for _, arg := range rule.Args {
			if strings.ContainsRune(arg, 0) {
				return fmt.Errorf("hook %q contains an invalid argument", rule.ID)
			}
		}
		if math.IsNaN(rule.TimeoutSeconds) || math.IsInf(rule.TimeoutSeconds, 0) ||
			rule.TimeoutSeconds < 0 || rule.TimeoutSeconds >= float64(1<<63-1)/float64(time.Second) {
			return fmt.Errorf("hook %q timeout must be finite, nonnegative and fit a duration", rule.ID)
		}
	}
	return nil
}

func hookLiteralMatcher(spec HookEventSpec, matcher string) bool {
	for _, c := range matcher {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '|' {
			continue
		}
		if !spec.NarrowMatcher && (c == '-' || c == ' ' || c == ',') {
			continue
		}
		return false
	}
	return true
}

// HookMatches distinguishes literal alternatives from unanchored regexes.
// Events whose HookEventSpec ignores matchers ignore a configured matcher.
func HookMatches(event HookEvent, matcher, value string) bool {
	spec, _ := HookEventSpecFor(event)
	if spec.IgnoreMatcher || matcher == "" || matcher == "*" {
		return true
	}
	if hookLiteralMatcher(spec, matcher) {
		for _, item := range strings.FieldsFunc(matcher, func(c rune) bool { return c == '|' || c == ',' }) {
			if strings.TrimSpace(item) == value {
				return true
			}
		}
		return false
	}
	re, err := regexp2.Compile(matcher, regexp2.ECMAScript)
	if err != nil {
		return strings.Contains(value, matcher)
	}
	re.MatchTimeout = 100 * time.Millisecond
	matched, err := re.MatchString(value)
	return err == nil && matched
}
