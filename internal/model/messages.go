package model

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
)

type messagesAdapter struct{}

// A target-scoped UUIDv8 keeps routing stable without exposing the local root.
func messagesSessionID(scope, root string) string {
	id := sha256.Sum256([]byte("gcode/messages-session\x00" + scope + "\x00" + root))
	id[6] = id[6]&0x0f | 0x80
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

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
	messages := make([]any, 0, len(r.History))
	var replay jsontext.Decoder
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
			content, err = appendReplay(content, raw, &replay)
			if err != nil {
				return nil, err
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
	if !target.skipCache {
		cacheConversationPrefix(messages, trailing)
	}
	output := target.model.OutputLimit(Messages)
	body := map[string]any{
		"model": target.model.ID, "system": systemBlocks(r, !target.skipCache), "messages": messages,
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

// Place one breakpoint on each of the last two eligible wire messages.
// Walk backwards so old signed continuations need no extra decoding.
func cacheConversationPrefix(messages []any, trailing int) {
	remaining := 2
	for i := len(messages) - 1; i >= 0 && remaining > 0; i-- {
		content := messages[i].(map[string]any)["content"].([]any)
		end := len(content) - trailing
		trailing = 0
		for j := end - 1; j >= 0; j-- {
			switch block := content[j].(type) {
			case map[string]any:
				switch block["type"] {
				case "tool_use", "tool_result", "image":
				case "text":
					text, _ := block["text"].(string)
					if strings.TrimSpace(text) == "" {
						continue
					}
				default:
					continue
				}
				block["cache_control"] = map[string]any{"type": "ephemeral"}
			case json.RawMessage:
				// Preserve nested arguments verbatim, including ordering and large integers.
				var fields map[string]json.RawMessage
				if json.Unmarshal(block, &fields) != nil {
					continue
				}
				switch string(fields["type"]) {
				case `"tool_use"`:
				case `"text"`:
					var text string
					if json.Unmarshal(fields["text"], &text) != nil || strings.TrimSpace(text) == "" {
						continue
					}
				default:
					continue
				}
				fields["cache_control"] = json.RawMessage(`{"type":"ephemeral"}`)
				content[j] = fields
			default:
				continue
			}
			remaining--
			break
		}
	}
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
	event  messagesEvent
	blocks map[int]*messageBlock
	input  messageInput
}

// A single block can share the accumulated stream text. Once another block
// contributes, keep its replay text separate even when the indices interleave.
func appendBlockText(b *strings.Builder, current, piece, stream string) string {
	if len(current)+len(piece) == len(stream) {
		return stream
	}
	if b.Len() == 0 {
		b.WriteString(current)
	}
	return appendFragment(b, piece)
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

type messagesEvent struct {
	Type         string          `json:"type"`
	Error        json.RawMessage `json:"error"`
	Index        int             `json:"index"`
	ContentBlock messageBlock    `json:"content_block"`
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

func (d *messagesDecoder) consume(payload string) (Delta, error) {
	d.event = messagesEvent{}
	event := &d.event
	if err := json.Unmarshal([]byte(payload), event); err != nil {
		return Delta{}, errors.New("invalid model streaming event")
	}
	if len(event.Error) > 0 && string(event.Error) != "null" {
		return Delta{}, &streamProviderError{payload: payload}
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
		block.signature.WriteString(block.Signature)
		d.blocks[event.Index] = &block
		delta.Text, delta.Reasoning = block.Text, block.Thinking
		d.add(delta)
		if block.Type == "redacted_thinking" {
			d.hiddenReasoning = true
		}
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
		d.add(delta)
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
			block.Text = appendBlockText(&block.text, block.Text, change.Text, d.result.Message.Text)
		}
		if change.Thinking != "" {
			block.Thinking = appendBlockText(&block.thinking, block.Thinking, change.Thinking, d.result.Message.Reasoning)
		}
		if change.Signature != "" {
			block.Signature = appendFragment(&block.signature, change.Signature)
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
	return delta, nil
}

func (d *messagesDecoder) finish() (Result, error) {
	result, err := d.streamState.finish()
	if err != nil {
		return result, err
	}
	blocks := make([]any, 0, len(d.blocks))
	var prefix *string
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
				prefix = new(string)
				// Required fields must survive even when the reasoning text is empty.
				blocks = append(blocks, map[string]any{
					"type": "thinking", "thinking": block.Thinking, "signature": block.Signature,
				})
			}
		case "redacted_thinking":
			prefix = new(string)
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
		result.Message.Continuation = &Continuation{data: data, prefix: prefix}
	}
	return result, nil
}

func systemBlocks(r Request, cache bool) any {
	if r.System == "" {
		return ""
	}
	// Two system breakpoints leave two for the rolling conversation prefix.
	var blocks []any
	add := func(text string, stable bool) {
		if text == "" {
			return
		}
		block := map[string]any{"type": "text", "text": text}
		if cache && stable {
			block["cache_control"] = map[string]any{"type": "ephemeral"}
		}
		blocks = append(blocks, block)
	}
	start := 0
	for _, section := range r.Sections {
		if section.Start < start || section.Start > len(r.System) {
			continue
		}
		if section.Dynamic {
			add(strings.TrimSuffix(r.System[start:section.Start], "\n\n"), true)
			add(r.System[section.Start:], false)
			return blocks
		}
		if start == 0 && (section.Kind == "project" || section.Kind == "skills" || section.Kind == "environment") {
			add(strings.TrimSuffix(r.System[:section.Start], "\n\n"), true)
			start = section.Start
		}
	}
	add(r.System[start:], true)
	return blocks
}
