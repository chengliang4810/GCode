// Package model implements the three user-configured model protocols.
package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gcode/internal/providerlogo"
	"gcode/internal/providerurl"
)

type Protocol string

const (
	Chat      Protocol = "openai-chat"
	Responses Protocol = "openai-responses"
	Messages  Protocol = "anthropic-messages"
)

type Model struct {
	ID              string   `json:"id"`
	Disabled        bool     `json:"disabled"`
	InputTypes      []string `json:"inputTypes"`
	ReasoningLevels []string `json:"reasoningLevels"`
	ContextWindow   int      `json:"contextWindow"`
	MaxOutput       int      `json:"maxOutput"`
	InputPrice      float64  `json:"inputPrice"`
	OutputPrice     float64  `json:"outputPrice"`
}

// ReasoningLabel returns the display label for a configured reasoning level.
func ReasoningLabel(id string) string {
	switch id {
	case "none":
		return "None"
	case "minimal":
		return "Minimal"
	case "low":
		return "Low"
	case "medium":
		return "Medium"
	case "high":
		return "High"
	case "xhigh":
		return "Extra high"
	case "max":
		return "Max"
	default:
		return id
	}
}

// EffortID converts a display label to its protocol ID.
// Unknown values remain visible to validation instead of silently becoming unset.
func EffortID(label string) string {
	switch value := strings.ToLower(strings.TrimSpace(label)); value {
	case "extra high":
		return "xhigh"
	default:
		return value
	}
}

// ResolveEffort validates an explicit level or selects the first configured level.
// Only a configured none level disables thinking.
func (m Model) ResolveEffort(value string) (string, error) {
	if err := m.validateReasoningLevels(); err != nil {
		return "", err
	}
	effort := EffortID(value)
	if effort == "" {
		if len(m.ReasoningLevels) == 0 {
			return "", nil
		}
		return m.ReasoningLevels[0], nil
	}
	if !slices.Contains(m.ReasoningLevels, effort) {
		return "", fmt.Errorf("model %q does not support reasoning level %q", m.ID, effort)
	}
	return effort, nil
}

func (m Model) validateReasoningLevels() error {
	seen := make(map[string]bool, len(m.ReasoningLevels))
	for _, level := range m.ReasoningLevels {
		switch level {
		case "none", "minimal", "low", "medium", "high", "xhigh", "max":
		default:
			return fmt.Errorf("model %q has invalid reasoning level %q", m.ID, level)
		}
		if seen[level] {
			return fmt.Errorf("model %q repeats reasoning level %q", m.ID, level)
		}
		seen[level] = true
	}
	return nil
}

type Provider struct {
	Logo        string   `json:"logo"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Disabled    bool     `json:"disabled"`
	Protocol    Protocol `json:"protocol"`
	BaseURL     string   `json:"baseUrl"`
	APIKey      string   `json:"apiKey,omitempty"`
	KeyRevision uint64   `json:"keyRevision,omitempty"`
	Models      []Model  `json:"models"`
}

// CloneProviders freezes the configured models and capabilities for an accepted task.
func CloneProviders(providers []Provider) []Provider {
	providers = slices.Clone(providers)
	for i, p := range providers {
		providers[i] = CloneProvider(p)
	}
	return providers
}

// CloneProvider freezes the caller-owned model and reasoning-level slices.
func CloneProvider(provider Provider) Provider {
	provider.Models = slices.Clone(provider.Models)
	for index := range provider.Models {
		provider.Models[index].ReasoningLevels = slices.Clone(provider.Models[index].ReasoningLevels)
		provider.Models[index].InputTypes = slices.Clone(provider.Models[index].InputTypes)
	}
	return provider
}

// Validate checks saved configuration, including an unfinished provider draft.
// Execution additionally requires a base URL and an enabled configured model.
func (p Provider) Validate() error {
	if err := providerlogo.Validate(p.Logo); err != nil {
		return err
	}
	return p.validateConfiguration()
}

func (p Provider) validateConfiguration() error {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Name) == "" {
		return errors.New("provider ID and name are required")
	}
	if strings.Contains(p.ID, "/") {
		return errors.New("provider ID cannot contain '/'")
	}
	if p.Protocol != Chat && p.Protocol != Responses && p.Protocol != Messages {
		return errors.New("choose OpenAI Chat, OpenAI Responses or Anthropic Messages")
	}
	if p.BaseURL != "" {
		if _, err := providerurl.Parse(p.BaseURL); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, m := range p.Models {
		if strings.TrimSpace(m.ID) == "" || seen[m.ID] || m.MaxOutput < 0 || m.ContextWindow < 0 {
			return errors.New("model IDs must be nonempty and unique; token limits cannot be negative")
		}
		if !validPrice(m.InputPrice) || !validPrice(m.OutputPrice) {
			return ErrModelPrice
		}
		seen[m.ID] = true
		inputs := map[string]bool{}
		for _, input := range m.InputTypes {
			if !slices.Contains([]string{"text", "image", "audio", "video", "pdf"}, input) || inputs[input] {
				return errors.New("model input types must be unique text, image, audio, video or pdf values")
			}
			inputs[input] = true
		}
		if err := m.validateReasoningLevels(); err != nil {
			return err
		}
		if p.Protocol == Messages && slices.Contains(m.ReasoningLevels, "minimal") {
			return errors.New("anthropic messages does not support minimal effort")
		}
	}
	return nil
}

// Ready reports whether the provider has at least one model available to run.
// Credentials may be empty for services that do not require authentication.
func (p Provider) ValidateForRequest() error {
	if p.Disabled {
		return errors.New("provider is disabled")
	}
	if p.BaseURL == "" {
		return errors.New("configure the provider base URL before using its models")
	}
	return p.validateConfiguration()
}

func (p Provider) Ready() bool {
	if p.ValidateForRequest() != nil {
		return false
	}
	for _, m := range p.Models {
		if !m.Disabled {
			return true
		}
	}
	return false
}

type Call struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Image struct {
	MIME   string `json:"mime"`
	Data   string `json:"data"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	// BlobSHA256 and BlobSize refer to prepared bytes in the session's data
	// root. The host resolves them before passing a history to the agent.
	BlobSHA256     string `json:"blobSha256,omitempty"`
	BlobSize       int64  `json:"blobSize,omitempty"`
	hashSource     imageContent
	dataHash       string
	diagnosticHash string
}

// ToolOutput preserves multimodal results without encoding them as display text.
type ToolOutput struct {
	ContentHash string
	Text        string
	Images      []Image
	// OutputFile is a host-owned complete stream, separate from bounded UI
	// text. It is set only after the tool has actually opened that output.
	OutputFile string
	// HookContext is trusted host context appended to Text for display. The
	// result budget preserves it verbatim outside the output preview.
	HookContext string
	// Data is the typed tool response delivered to hooks. Model adapters use
	// Text and Images; no in-process serialization is required.
	Data any
}

// Message is execution history, not a reconstruction from display summaries.
type Message struct {
	// ImageRefs tracks deduplicated media for host-owned context compaction.
	// Protocol adapters send Text and Images, never these identifiers.
	ImageRefs []string `json:"imageRefs,omitempty"`
	// SourceText retains the accepted user invocation for hook input and skill
	// expansion. Provider adapters only send the prepared Text.
	SourceText string `json:"sourceText,omitempty"`
	// UserInput distinguishes human submissions from host-generated context,
	// goal continuations and subagent notifications. Providers never receive it.
	UserInput bool `json:"userInput,omitempty"`
	// Listings are projected as reminders without adding transcript nodes.
	Listings Listings `json:"listings,omitempty"`
	// InputIDs track accepted queued inputs through compaction. Adapters do
	// not send these host-owned identifiers to providers.
	InputIDs []string `json:"inputIds,omitempty"`
	// ReplyID links a model response to its displayed session node, independent of display hooks.
	ReplyID      string        `json:"replyId,omitempty"`
	Role         string        `json:"role"`
	Text         string        `json:"text,omitempty"`
	Reasoning    string        `json:"reasoning,omitempty"`
	Calls        []Call        `json:"calls,omitempty"`
	CallID       string        `json:"callId,omitempty"`
	IsError      bool          `json:"isError,omitempty"`
	Images       []Image       `json:"images,omitempty"`
	Continuation *Continuation `json:"continuation,omitempty"`
	// ContextUsage is host-owned accounting for this complete response. It is
	// never encoded by an adapter or reconstructed from display text.
	ContextUsage *ContextUsage `json:"contextUsage,omitempty"`
	// ContentHash identifies an original Read result, not a deduplication stub.
	ContentHash   string   `json:"contentHash,omitempty"`
	OutputFile    string   `json:"outputFile,omitempty"`
	Summary       bool     `json:"summary,omitempty"`
	ReadFiles     []string `json:"readFiles,omitempty"`
	ModifiedFiles []string `json:"modifiedFiles,omitempty"`
}

type ContextUsage struct {
	HistoryHash   string `json:"historyHash,omitempty"`
	PromptTokens  int    `json:"promptTokens,omitempty"`
	Known         bool   `json:"known"`
	InputTokens   int    `json:"inputTokens"`
	OutputTokens  int    `json:"outputTokens"`
	HistoryLength int    `json:"historyLength"`
	ModelKey      string `json:"modelKey"`
}

// MCPToolIdentity stays fixed when a session assigns a unique model-facing name.
type MCPToolIdentity struct {
	Server, Tool, QualifiedName string
}

type Tool struct {
	// Presentation and rule matching metadata never enter provider protocols.
	MCP         MCPToolIdentity `json:"-"`
	DisplayName string          `json:"-"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  map[string]any  `json:"parameters"`
}

func (t Tool) RuleName() string {
	if t.MCP.QualifiedName != "" {
		return t.MCP.QualifiedName
	}
	return t.Name
}

type Usage struct {
	// Known requires provider-reported input and output counters; explicit zero
	// counts. Otherwise Input and Output retain only the reported lower bounds.
	Known       bool `json:"known"`
	InputKnown  bool `json:"inputKnown"`
	OutputKnown bool `json:"outputKnown"`
	// CacheKnown requires explicitly reported cached input and total input.
	// Missing cache fields are never an observed zero-hit request.
	CacheKnown bool `json:"cacheKnown"`
	// Input includes cached input. Cached is a subset, never added to Input again.
	Input  int `json:"input"`
	Output int `json:"output"`
	Cached int `json:"cached"`
}

type Request struct {
	// Responses and Messages derive opaque, target-specific routing IDs from this local root.
	CacheRoot string `json:"-"`
	System    string
	Sections  []SystemSection
	History   []Message
	Tools     []Tool
	Effort    string
	// MaxOutputTokens can further restrict the configured model limit for one request.
	MaxOutputTokens int
	// Temperature is optional. Reasoning models keep their own sampling defaults.
	Temperature *float64
	// RequiredTool requests exactly one call to the named tool. An empty
	// name leaves ordinary tool selection and parallelism to the model.
	RequiredTool string
	// ContextChange explains an intentional cache baseline change. It is
	// diagnostic metadata, not a provider parameter.
	ContextChange string
	// BoundedSummary requests the low-effort, bounded digest of a locally prepared transcript.
	BoundedSummary bool
}

type Delta struct {
	Retry     *RetryStatus
	Text      string
	Reasoning string
	// Output also marks tool argument fragments that have no visible text.
	Output bool
}

type Result struct {
	AttemptDuration time.Duration
	HTTPStatus      int
	Failed          bool
	Sources         []ContextSource
	Message         Message
	Usage           Usage
	Stop            StopReason
}

// Some gateways report a single cached token when handing off another tool
// call from the same generation. This is billing data, not a window size.
func (r Result) CachedToolHandoff() bool {
	u := r.Usage
	return len(r.Message.Calls) > 0 && u.Known && u.CacheKnown && u.Input == 1 && u.Cached == 1 && u.Output == 0
}

// StopReason describes execution semantics, independent of provider finish strings.
type StopReason string

const (
	StopComplete StopReason = "complete"
	StopTools    StopReason = "tools"
)
