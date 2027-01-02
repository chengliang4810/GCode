package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"strings"
)

type responsesAdapter struct{}

func (responsesAdapter) path() string { return "/responses" }
func (responsesAdapter) headers(header http.Header, key string) {
	if key != "" {
		header.Set("Authorization", "Bearer "+key)
	}
}

func (responsesAdapter) encode(r Request, target adapterTarget) (map[string]any, error) {
	effort, err := target.model.ResolveEffort(r.Effort)
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(r.History)+1)
	var replay jsontext.Decoder
	// Keep reusable instructions at the start of the cacheable input prefix.
	if system := r.System; system != "" {
		items = append(items, map[string]any{"role": "developer", "content": system})
	}
	for _, m := range r.History {
		if m.Role == "tool" {
			var output any = m.Text
			if len(m.Images) > 0 {
				content := []any{}
				if m.Text != "" {
					content = append(content, map[string]any{"type": "input_text", "text": m.Text})
				}
				for _, image := range m.Images {
					content = append(content, map[string]any{
						"type": "input_image", "image_url": "data:" + image.MIME + ";base64," + image.Data,
					})
				}
				output = content
			}
			items = append(items, map[string]any{
				"type": "function_call_output", "call_id": m.CallID, "output": output,
			})
			continue
		}
		if raw := replayData(m, target.scope); len(raw) > 0 && m.Role == "assistant" {
			before := len(items)
			items, err = appendReplay(items, raw, &replay)
			if err != nil {
				return nil, err
			}
			if len(items) > before {
				continue
			}
		}
		if m.Text != "" || len(m.Images) > 0 {
			kind := "input_text"
			if m.Role == "assistant" {
				kind = "output_text"
			}
			content := []any{}
			if m.Text != "" {
				content = append(content, map[string]any{"type": kind, "text": m.Text})
			}
			for _, image := range m.Images {
				content = append(content, map[string]any{
					"type": "input_image", "image_url": "data:" + image.MIME + ";base64," + image.Data,
				})
			}
			items = append(items, map[string]any{"role": m.Role, "content": content})
		}
		for _, call := range m.Calls {
			items = append(items, map[string]any{
				"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": call.Arguments,
			})
		}
	}
	body := map[string]any{
		"model": target.model.ID, "input": items,
		"stream": true, "store": false, "include": []string{"reasoning.encrypted_content"},
	}
	if !target.skipCache && r.CacheRoot != "" {
		key := sha256.Sum256([]byte("gcode/prompt-cache\x00" + target.scope + "\x00" + r.CacheRoot))
		body["prompt_cache_key"] = hex.EncodeToString(key[:])
	}
	tools := []any{}
	for _, tool := range r.Tools {
		tools = append(tools, map[string]any{
			"type": "function", "name": tool.Name, "description": tool.Description,
			"parameters": tool.Parameters, "strict": false,
		})
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if r.RequiredTool != "" {
		body["tool_choice"] = map[string]any{"type": "function", "name": r.RequiredTool}
		body["parallel_tool_calls"] = false
	}
	if target.model.MaxOutput > 0 {
		body["max_output_tokens"] = target.model.MaxOutput
	}
	if effort != "" {
		body["reasoning"] = map[string]any{"effort": effort, "summary": "auto"}
	}
	return body, nil
}

func (responsesAdapter) decoder() streamDecoder {
	return &responsesDecoder{
		streamState: newStreamState(),
		output:      make(map[int]json.RawMessage),
		streamed:    make(map[int]*responseCall),
	}
}

type responseCall struct {
	streamCall
	itemID string
}

type responsesDecoder struct {
	streamState
	event  responsesEvent
	output map[int]json.RawMessage
	// streamed accumulates function_call items that arrive as deltas, so a host
	// that never repeats them in the final output still executes the calls.
	streamed map[int]*responseCall
	// functionDeltas counts streamed tool arguments, which must never end in a
	// silent answer without an executable call.
	functionDeltas int
	finalOutput    bool
}

// responsesEvent is one streamed Responses API event.
type responsesEvent struct {
	Type        string          `json:"type"`
	Error       json.RawMessage `json:"error"`
	Delta       string          `json:"delta"`
	Item        json.RawMessage `json:"item"`
	ItemID      string          `json:"item_id"`
	OutputIndex *int            `json:"output_index"`
	Response    struct {
		Status            string `json:"status"`
		IncompleteDetails struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Output []json.RawMessage `json:"output"`
		Usage  struct {
			Input   *int `json:"input_tokens"`
			Output  *int `json:"output_tokens"`
			Details struct {
				Cached *int `json:"cached_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
	} `json:"response"`
}

func (d *responsesDecoder) consume(payload string) (Delta, error) {
	d.event = responsesEvent{}
	event := &d.event
	if err := json.Unmarshal([]byte(payload), event); err != nil {
		return Delta{}, errors.New("invalid model streaming event")
	}
	index := 0
	if event.OutputIndex != nil {
		index = *event.OutputIndex
	}
	delta := Delta{}
	switch event.Type {
	case "response.completed", "response.incomplete", "response.failed":
		d.recordUsage(event.Response.Usage.Input, event.Response.Usage.Output, event.Response.Usage.Details.Cached)
	}
	if len(event.Error) > 0 && string(event.Error) != "null" {
		return Delta{}, &streamProviderError{payload: payload}
	}
	switch event.Type {
	case "error", "response.failed":
		return Delta{}, &streamProviderError{payload: payload}
	case "response.refusal.delta":
		d.refused = true
		delta.Text = event.Delta
	case "response.output_text.delta":
		delta.Text = event.Delta
	case "response.reasoning_summary_text.delta":
		delta.Reasoning = event.Delta
	case "response.output_item.added":
		var item struct {
			Type   string `json:"type"`
			ID     string `json:"id"`
			CallID string `json:"call_id"`
			Name   string `json:"name"`
		}
		if err := json.Unmarshal(event.Item, &item); err != nil {
			return Delta{}, errors.New("invalid model output item")
		}
		if d.streamed[index] != nil {
			return Delta{}, errors.New("model reused a tool output index")
		}
		if item.Type == "function_call" {
			d.streamed[index] = &responseCall{
				streamCall: streamCall{Call: Call{ID: item.CallID, Name: item.Name}},
				itemID:     item.ID,
			}
		}
	case "response.function_call_arguments.delta":
		call, err := d.streamedCall(event.OutputIndex, event.ItemID)
		if err != nil {
			return Delta{}, err
		}
		call.append("", event.Delta)
		if event.Delta != "" {
			d.functionDeltas++
		}
		delta.Output = event.Delta != ""
	case "response.reasoning_text.delta":
		delta.Output = event.Delta != ""
		d.hiddenReasoning = d.hiddenReasoning || delta.Output
	case "response.output_item.done":
		if _, exists := d.output[index]; exists {
			return Delta{}, errors.New("model repeated a completed output index")
		}
		d.output[index] = event.Item
	case "response.completed":
		if event.Response.Status != "completed" {
			return Delta{}, errors.New("model response did not complete")
		}
		d.complete, d.stop = true, StopComplete
		if event.Response.Output != nil {
			d.finalOutput = true
			// The final array is authoritative; never execute stale interim items.
			d.output = make(map[int]json.RawMessage, len(event.Response.Output))
			for index, item := range event.Response.Output {
				d.output[index] = item
			}
		}
	case "response.incomplete":
		if event.Response.IncompleteDetails.Reason == "content_filter" {
			return Delta{}, errContentFiltered
		}
		return Delta{}, errors.New("model response was truncated")
	}
	d.add(delta)
	return delta, nil
}

// An omitted output_index is not index zero. item_id identifies an output item,
// whereas call_id identifies the tool result in the next request.
func (d *responsesDecoder) streamedCall(index *int, itemID string) (*streamCall, error) {
	if index == nil {
		var match *responseCall
		for _, call := range d.streamed {
			if itemID != "" && call.itemID != itemID {
				continue
			}
			if match != nil {
				return nil, errors.New("model streamed ambiguous tool arguments")
			}
			match = call
		}
		if match == nil {
			return nil, errors.New("model streamed tool arguments without an output item")
		}
		return &match.streamCall, nil
	}
	call := d.streamed[*index]
	if call == nil {
		// A later completed item may supply the missing call metadata.
		call = &responseCall{}
		d.streamed[*index] = call
	}
	if itemID != "" {
		if call.itemID != "" && call.itemID != itemID {
			return nil, errors.New("model tool argument item id does not match its output index")
		}
		call.itemID = itemID
	}
	return &call.streamCall, nil
}

func (d *responsesDecoder) finish() (Result, error) {
	if !d.complete {
		return d.streamState.finish()
	}
	output := make([]json.RawMessage, 0, len(d.output))
	doneCalls := make(map[string]bool)
	var finalText strings.Builder
	hasFinalMessage := false
	for _, index := range sortedKeys(d.output) {
		raw := d.output[index]
		var item struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Type    string `json:"type"`
				Text    string `json:"text"`
				Refusal string `json:"refusal"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return d.result, errors.New("invalid model output item")
		}
		output = append(output, raw)
		if item.Type == "reasoning" {
			d.hiddenReasoning = true
		}
		if item.Type == "function_call" {
			d.calls[index] = newStreamCall(Call{ID: item.CallID, Name: item.Name, Arguments: item.Arguments})
			doneCalls[item.CallID] = true
		}
		if item.Type == "message" {
			hasFinalMessage = true
			for _, part := range item.Content {
				switch part.Type {
				case "output_text":
					finalText.WriteString(part.Text)
				case "refusal":
					d.refused = true
					finalText.WriteString(part.Refusal)
				}
			}
		}
	}
	if hasFinalMessage {
		if !strings.HasPrefix(finalText.String(), d.result.Message.Text) {
			return d.result, errors.New("model final text does not match streamed text")
		}
		d.result.Message.Text = finalText.String()
	}
	// Calls that only ever arrived as deltas still execute, and stay in the
	// replayed output so the next request carries the assistant tool use.
	for _, index := range sortedKeys(d.streamed) {
		if d.finalOutput {
			break
		}
		call := &d.streamed[index].streamCall
		if _, ok := d.output[index]; ok {
			continue
		}
		// Only completed items can supersede a renumbered call. Two streamed
		// calls with the same ID must reach the shared duplicate check.
		if call.ID != "" && doneCalls[call.ID] {
			continue
		}
		d.calls[index] = call
		item, err := json.Marshal(map[string]any{
			"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": call.Arguments,
		})
		if err != nil {
			return d.result, err
		}
		output = append(output, item)
	}
	result, err := d.streamState.finish()
	if err == nil && !d.finalOutput && d.functionDeltas > 0 && len(result.Message.Calls) == 0 {
		return result, errors.New("model streamed tool arguments without a complete call")
	}
	if err == nil && len(output) > 0 {
		data, marshalErr := json.Marshal(output)
		if marshalErr != nil {
			return result, marshalErr
		}
		result.Message.Continuation = &Continuation{data: data}
	}
	return result, err
}
