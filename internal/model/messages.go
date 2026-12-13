package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
)

type messagesAdapter struct{}

func (messagesAdapter) path() string { return "/messages" }
func (messagesAdapter) headers(header http.Header, key string) {
	header.Set("anthropic-version", "2023-06-01")
	if key != "" {
		header.Set("x-api-key", key)
	}
}

func (messagesAdapter) encode(r Request, target adapterTarget) (map[string]any, error) {
	effort, err := target.model.ResolveEffort(r.Effort)
	if err != nil {
		return nil, err
	}
	if effort == "minimal" {
		return nil, errors.New("anthropic messages does not support minimal effort")
	}
	messages := []any{}
	summary := r.ContextChange == "summary"
	trailing := 0
	for i, m := range r.History {
		content := []any{}
		role := m.Role
		if role == "tool" {
			role = "user"
			var result any = m.Text
			if len(m.Images) > 0 {
				blocks := []any{}
				if m.Text != "" {
					blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
				}
				for _, image := range m.Images {
					blocks = append(blocks, map[string]any{"type": "image", "source": map[string]any{
						"type": "base64", "media_type": image.MIME, "data": image.Data,
					}})
				}
				result = blocks
			}
			content = append(content, map[string]any{
				"type": "tool_result", "tool_use_id": m.CallID, "content": result, "is_error": m.IsError,
			})
		} else if raw := replayData(m, target.scope); len(raw) > 0 && role == "assistant" {
			var blocks []json.RawMessage
			if err := json.Unmarshal(raw, &blocks); err != nil {
				return nil, errors.New("invalid model continuation")
			}
			for _, block := range blocks {
				content = append(content, block)
			}
		} else {
			if m.Text != "" {
				content = append(content, map[string]any{"type": "text", "text": m.Text})
			}
			for _, image := range m.Images {
				content = append(content, map[string]any{"type": "image", "source": map[string]any{
					"type": "base64", "media_type": image.MIME, "data": image.Data,
				}})
			}
			for _, call := range m.Calls {
				content = append(content, map[string]any{
					"type": "tool_use", "id": call.ID, "name": call.Name, "input": json.RawMessage(call.Arguments),
				})
			}
		}
		if len(content) > 0 {
			if summary && i == len(r.History)-1 {
				// The final message of a summary request is a one-use instruction.
				trailing = len(content)
			}
			messages = appendAnthropicMessage(messages, role, content)
		}
	}
	cacheConversationPrefix(messages, trailing)
	output := target.model.OutputLimit(Messages)
	body := map[string]any{
		"model": target.model.ID, "system": cachedSystemBlocks(r.System), "messages": messages,
		"stream": true, "max_tokens": output,
	}
	tools := []any{}
	for _, tool := range r.Tools {
		tools = append(tools, map[string]any{
			"name": tool.Name, "description": tool.Description, "input_schema": tool.Parameters,
		})
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if r.RequiredTool != "" {
		body["tool_choice"] = map[string]any{"type": "tool", "name": r.RequiredTool, "disable_parallel_tool_use": true}
	}
	switch effort {
	case "":
	case "none":
		body["thinking"] = map[string]any{"type": "disabled"}
	default:
		body["thinking"] = map[string]any{"type": "adaptive"}
		body["output_config"] = map[string]any{"effort": effort}
	}
	return body, nil
}

// appendAnthropicMessage merges a message into the previous one when both use
// the same role. One assistant turn can produce several tool results and hook
// reminders; normalize them into a single user message at the wire boundary.
func appendAnthropicMessage(messages []any, role string, content []any) []any {
	if len(content) == 0 {
		return messages
	}
	if len(messages) > 0 {
		if last, ok := messages[len(messages)-1].(map[string]any); ok && last["role"] == role {
			if blocks, ok := last["content"].([]any); ok {
				last["content"] = append(blocks, content...)
				return messages
			}
		}
	}
	return append(messages, map[string]any{"role": role, "content": content})
}

// A summary reads the existing prefix but does not cache its one-use
// instruction, which is the trailing block count excluded from marking. Never
// put cache_control directly on thinking or empty text.
func cacheConversationPrefix(messages []any, trailing int) {
	total := 0
	for _, message := range messages {
		if content, ok := message.(map[string]any)["content"].([]any); ok {
			total += len(content)
		}
	}
	limit := total - trailing
	position := -1
	var target map[string]any
	var targetContent []any
	var targetIndex int
	for _, message := range messages {
		content, ok := message.(map[string]any)["content"].([]any)
		if !ok {
			continue
		}
		for j, entry := range content {
			position++
			if position >= limit {
				break
			}
			block, ok := entry.(map[string]any)
			if !ok {
				raw, ok := entry.(json.RawMessage)
				if !ok {
					continue
				}
				decoder := json.NewDecoder(bytes.NewReader(raw))
				decoder.UseNumber()
				if decoder.Decode(&block) != nil {
					continue
				}
			}
			switch block["type"] {
			case "thinking", "redacted_thinking":
				continue
			case "text":
				if block["text"] == "" {
					continue
				}
			}
			target, targetContent, targetIndex = block, content, j
		}
	}
	if target == nil {
		return
	}
	target["cache_control"] = map[string]any{"type": "ephemeral"}
	targetContent[targetIndex] = target
}

func (messagesAdapter) decoder() streamDecoder {
	return &messagesDecoder{streamState: newStreamState(), blocks: make(map[int]*messageBlock)}
}

// messageBlock retains provider ordering and reasoning signatures entirely inside
// the adapter. The Agent sees only text, reasoning and complete calls.
type messageBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Text      string          `json:"text,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Data      string          `json:"data,omitempty"`
	text      strings.Builder
	thinking  strings.Builder
	signature strings.Builder
}

type messagesDecoder struct {
	streamState
	blocks map[int]*messageBlock
	input  messageInput
}

// messageUsageCounters is the usage object of both message_start and
// message_delta. Every field is cumulative, never an increment.
type messageUsageCounters struct {
	Input    *int `json:"input_tokens"`
	Output   *int `json:"output_tokens"`
	Cached   *int `json:"cache_read_input_tokens"`
	Creation int  `json:"cache_creation_input_tokens"`
}

// messageInput keeps each input component at the largest value any event has
// reported. Official endpoints report the real counters in message_start;
// some compatible ones send a placeholder zero there and the real counters in
// message_delta. Reading either event alone loses one of the two.
type messageInput struct {
	uncached, cached, creation int
	inputKnown, cacheKnown     bool
}

func (in *messageInput) merge(usage messageUsageCounters) {
	next := *in
	if usage.Input != nil && *usage.Input >= 0 {
		next.inputKnown = true
		next.uncached = max(in.uncached, *usage.Input)
	}
	if usage.Cached != nil && *usage.Cached >= 0 {
		next.cacheKnown = true
		next.cached = max(in.cached, *usage.Cached)
	}
	next.creation = max(in.creation, usage.Creation)
	// A corrupt cumulative update must not replace a prior valid measurement.
	if next.uncached > math.MaxInt-next.cached-next.creation {
		return
	}
	*in = next
}

// record applies the input counters reported so far. Anthropic input_tokens
// excludes cache reads and writes:
// https://platform.claude.com/docs/en/build-with-claude/prompt-caching
// Without input_tokens the other counters stay a lower bound, not a report.
func (in *messageInput) record(s *streamState) {
	total := in.uncached + in.cached + in.creation
	var cached *int
	if in.cacheKnown {
		value := in.cached
		cached = &value
	}
	if in.inputKnown {
		s.recordUsage(&total, nil, cached)
		return
	}
	s.result.Usage.Input = max(s.result.Usage.Input, total)
	s.recordUsage(nil, nil, cached)
}

func (d *messagesDecoder) consume(payload string) (Delta, error) {
	var event struct {
		Type         string       `json:"type"`
		Index        int          `json:"index"`
		ContentBlock messageBlock `json:"content_block"`
		Delta        struct {
			Type      string `json:"type"`
			Text      string `json:"text"`
			Thinking  string `json:"thinking"`
			Signature string `json:"signature"`
			Partial   string `json:"partial_json"`
			Stop      string `json:"stop_reason"`
		} `json:"delta"`
		Message struct {
			Usage messageUsageCounters `json:"usage"`
		} `json:"message"`
		Usage messageUsageCounters `json:"usage"`
	}
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		return Delta{}, errors.New("invalid model streaming event")
	}
	delta := Delta{}
	switch event.Type {
	case "error":
		return Delta{}, &streamProviderError{payload: payload}
	case "message_start":
		d.input.merge(event.Message.Usage)
		d.input.record(&d.streamState)
		if event.Message.Usage.Output != nil {
			// Initial output is only a lower bound; final output reporting arrives
			// in message_delta and is required before Usage.Known becomes true.
			d.result.Usage.Output = max(d.result.Usage.Output, *event.Message.Usage.Output)
		}
	case "content_block_start":
		block := event.ContentBlock
		if d.blocks[event.Index] != nil {
			return Delta{}, fmt.Errorf("model reused content block index %d", event.Index)
		}
		block.text.WriteString(block.Text)
		block.thinking.WriteString(block.Thinking)
		block.signature.WriteString(block.Signature)
		d.blocks[event.Index] = &block
		delta.Text, delta.Reasoning = block.Text, block.Thinking
		if block.Type == "tool_use" {
			call := Call{ID: block.ID, Name: block.Name}
			if input := string(block.Input); input != "" && input != "{}" {
				call.Arguments = input
			}
			d.calls[event.Index] = newStreamCall(call)
		}
	case "content_block_delta":
		change := event.Delta
		if (change.Type == "input_json_delta" || change.Partial != "") && d.calls[event.Index] == nil {
			return Delta{}, &ToolCallError{
				Index: event.Index, Call: Call{Arguments: change.Partial},
				Field: "index", Problem: "has no matching tool block",
			}
		}
		delta.Text, delta.Reasoning = change.Text, change.Thinking
		delta.Output = change.Partial != ""
		block := d.blocks[event.Index]
		if block == nil {
			// Some compatible endpoints omit an empty text block start.
			block = &messageBlock{Type: "text"}
			if change.Thinking != "" {
				block.Type = "thinking"
			}
			d.blocks[event.Index] = block
		}
		if change.Text != "" {
			block.text.WriteString(change.Text)
			block.Text = block.text.String()
		}
		if change.Thinking != "" {
			block.thinking.WriteString(change.Thinking)
			block.Thinking = block.thinking.String()
		}
		if change.Signature != "" {
			block.signature.WriteString(change.Signature)
			block.Signature = block.signature.String()
		}
		if call := d.calls[event.Index]; call != nil {
			call.append("", change.Partial)
		}
	case "message_delta":
		switch event.Delta.Stop {
		case "":
		case "end_turn", "stop_sequence":
			d.stop = StopComplete
		case "refusal":
			d.refused, d.stop = true, StopComplete
		case "tool_use":
			d.stop = StopTools
		case "max_tokens":
			d.stopErr = errOutputLimit
		default:
			d.stopErr = fmt.Errorf("unsupported model stop reason %q", event.Delta.Stop)
		}
		// Both usage objects are cumulative, not increments.
		d.input.merge(event.Usage)
		d.input.record(&d.streamState)
		d.recordUsage(nil, event.Usage.Output, nil)
	case "message_stop":
		d.complete = true
	}
	d.add(delta)
	return delta, nil
}

func (d *messagesDecoder) finish() (Result, error) {
	result, err := d.streamState.finish()
	if err != nil {
		return result, err
	}
	blocks := make([]any, 0, len(d.blocks))
	for _, index := range sortedKeys(d.blocks) {
		block := d.blocks[index]
		switch block.Type {
		case "tool_use":
			call := d.calls[index]
			block.Input = json.RawMessage(call.Arguments)
			if len(block.Input) == 0 {
				block.Input = json.RawMessage("{}")
			}
			blocks = append(blocks, block)
		case "thinking":
			if block.Signature != "" {
				// Required fields must survive even when the reasoning text is empty.
				blocks = append(blocks, map[string]any{
					"type": "thinking", "thinking": block.Thinking, "signature": block.Signature,
				})
			}
		case "redacted_thinking":
			blocks = append(blocks, map[string]any{"type": "redacted_thinking", "data": block.Data})
		case "text":
			if block.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": block.Text})
			}
		default:
			return result, errors.New("unsupported model content block")
		}
	}
	if len(blocks) > 0 {
		data, err := json.Marshal(blocks)
		if err != nil {
			return result, err
		}
		result.Message.Continuation = &Continuation{data: data}
	}
	return result, nil
}

// cachedSystemBlocks splits the system prompt at its dynamic boundary so the
// stable prefix can be cached across requests. Prompt caching charges writes
// once and reads afterwards; without a breakpoint every request re-pays the
// whole instruction block. The marker is the same seam the original project
// uses between static instructions and per-request context.
func cachedSystemBlocks(system string) any {
	if system == "" {
		return ""
	}
	boundary := SystemPromptDynamicBoundary
	index := strings.Index(system, boundary)
	if index < 0 {
		return []any{map[string]any{"type": "text", "text": system, "cache_control": map[string]any{"type": "ephemeral"}}}
	}
	stable := strings.TrimSpace(system[:index])
	dynamic := strings.TrimSpace(system[index+len(boundary):])
	blocks := []any{}
	if stable != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": stable, "cache_control": map[string]any{"type": "ephemeral"}})
	}
	if dynamic != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": dynamic})
	}
	if len(blocks) == 0 {
		return ""
	}
	return blocks
}
