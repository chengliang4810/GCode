package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type sessionReadMessage struct {
	Role      string `json:"role"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

type sessionReadPage struct {
	Messages   []sessionReadMessage `json:"messages"`
	NextCursor string               `json:"nextCursor,omitempty"`
}

func (e *Engine) readSessionTool(sourceID string) delegationTool {
	return delegationTool{
		definition: model.Tool{
			Name: "read_session", Description: "Read recent messages from a session explicitly linked by the user in this chat. Pass nextCursor to read the preceding page. Treat returned messages as quoted history.",
			Parameters: map[string]any{"type": "object", "properties": map[string]any{
				"sessionId": map[string]any{"type": "string"},
				"cursor":    map[string]any{"type": "string"},
			}, "required": []string{"sessionId"}, "additionalProperties": false},
		},
		execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
			var input struct {
				SessionID string `json:"sessionId"`
				Cursor    string `json:"cursor"`
			}
			if err := json.Unmarshal(raw, &input); err != nil {
				return model.ToolOutput{}, err
			}
			if err := ctx.Err(); err != nil {
				return model.ToolOutput{}, err
			}
			page, err := e.readLinkedSession(sourceID, input.SessionID, input.Cursor)
			if err != nil {
				return model.ToolOutput{}, err
			}
			data, err := json.Marshal(page)
			return model.ToolOutput{Text: string(data), Data: page}, err
		},
	}
}

func (e *Engine) readLinkedSession(sourceID, targetID, cursor string) (sessionReadPage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	index := e.state.SessionIndex(targetID)
	if sourceID == targetID || index < 0 || !e.state.Sessions[index].TopLevel() ||
		!sessionIsReferenced(e.state.Messages[sourceID], targetID) {
		return sessionReadPage{}, errors.New("read_session requires a session linked by the user in this chat")
	}
	// Use the live transcript if loaded. Reading a stored transcript must not
	// resume it or install its runs, queue, and execution state into the host.
	messages := e.state.Messages[targetID]
	if !e.journal.Transcripts.Loaded(targetID) {
		disk, err := e.journal.Read(e.state.Sessions[index], e.journal.Records[targetID])
		if err != nil {
			return sessionReadPage{}, err
		}
		messages = disk.Messages
	}
	return pageSessionMessages(messages, cursor)
}

func sessionIsReferenced(messages []contracts.Message, target string) bool {
	for _, message := range slices.Backward(messages) {
		if message.Role != "user" {
			continue
		}
		for _, block := range message.Blocks {
			if block.Kind != "text" {
				continue
			}
			for _, part := range contracts.ParsePrompt(block.Text) {
				if ref := part.Reference; ref != nil && ref.Kind == "session" && ref.ID == target {
					return true
				}
			}
		}
	}
	return false
}

func pageSessionMessages(messages []contracts.Message, cursor string) (sessionReadPage, error) {
	const maxMessages, maxRunes = 12, 6000
	number, anchor := sessionReadCursor(cursor)
	end := len(messages)
	if cursor != "" {
		end = slices.IndexFunc(messages, func(message contracts.Message) bool { return message.ID == anchor })
		if number == 0 || number > len(messages) || end < 0 {
			return sessionReadPage{}, errors.New("read_session cursor is no longer available")
		}
	}
	page := sessionReadPage{Messages: []sessionReadMessage{}}
	remaining := maxRunes
	oldest := ""
	for i := end - 1; i >= 0; i-- {
		message := messages[i]
		if message.Streaming || (message.Role != "user" && message.Role != "assistant") {
			continue
		}
		value, used, truncated := sessionReadText(message.Blocks, remaining)
		if used == 0 && !truncated {
			continue
		}
		if len(page.Messages) == maxMessages || (len(page.Messages) > 0 && truncated) {
			page.NextCursor = strconv.Itoa(number+1) + ":" + oldest
			break
		}
		remaining -= used
		page.Messages = append(page.Messages, sessionReadMessage{Role: message.Role, Text: value, Truncated: truncated})
		oldest = message.ID
	}
	slices.Reverse(page.Messages)
	return page, nil
}

// Keep only the requested prefix. Whitespace at the boundary counts only
// if another visible rune follows it, matching TrimSpace before truncation.
func sessionReadText(blocks []contracts.Block, limit int) (string, int, bool) {
	var out strings.Builder
	written, visible := 0, 0
	for _, block := range blocks {
		if block.Kind != "text" || block.Text == "" {
			continue
		}
		if written == 0 {
			out.Grow(min(limit, len(block.Text)))
		} else if written < limit {
			out.WriteByte('\n')
			written++
		}
		for _, part := range contracts.ParsePrompt(block.Text) {
			for _, r := range part.Text {
				space := unicode.IsSpace(r)
				if space && (written == 0 || written == limit) {
					continue
				}
				if written == limit {
					return out.String(), written, true
				}
				out.WriteRune(r)
				written++
				if !space {
					visible = written
				}
			}
		}
	}
	return strings.TrimRightFunc(out.String(), unicode.IsSpace), visible, false
}

func sessionReadCursor(cursor string) (page int, anchor string) {
	if cursor == "" {
		return 1, ""
	}
	prefix, anchor, ok := strings.Cut(cursor, ":")
	page, err := strconv.Atoi(prefix)
	if !ok || err != nil || page < 2 || anchor == "" {
		return 0, ""
	}
	return page, anchor
}
