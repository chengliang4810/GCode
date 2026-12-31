package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type QuotedMessage struct {
	Role      string `json:"role"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

type Page struct {
	Messages   []QuotedMessage `json:"messages"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

type LinkedReader struct {
	SourceID string
	Read     func(ctx context.Context, sourceID, targetID, cursor string) (Page, error)
}

func (LinkedReader) Concurrent() bool { return true }
func (LinkedReader) Definition() model.Tool {
	return model.Tool{
		Name: "read_session", Description: "Read a user-linked session as quoted history. Pass nextCursor as cursor for older messages.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"sessionId": map[string]any{"type": "string"},
			"cursor":    map[string]any{"type": "string"},
		}, "required": []string{"sessionId"}, "additionalProperties": false},
	}
}

func (r LinkedReader) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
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
	page, err := r.Read(ctx, r.SourceID, input.SessionID, input.Cursor)
	if err != nil {
		return model.ToolOutput{}, err
	}
	data, err := json.Marshal(page)
	return model.ToolOutput{Text: string(data), Data: page}, err
}

func ReferencesSession(messages []contracts.Message, target string) bool {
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

func ReadPage(messages []contracts.Message, cursor string) (Page, error) {
	const maxMessages, maxRunes = 12, 6000
	number, anchor := sessionReadCursor(cursor)
	end := len(messages)
	if cursor != "" {
		end = slices.IndexFunc(messages, func(message contracts.Message) bool { return message.ID == anchor })
		if number == 0 || number > len(messages) || end < 0 {
			return Page{}, errors.New("read_session cursor is no longer available")
		}
	}
	page := Page{Messages: []QuotedMessage{}}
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
		page.Messages = append(page.Messages, QuotedMessage{Role: message.Role, Text: value, Truncated: truncated})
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
		// A link label can extend arbitrarily far past the page boundary.
		// Only consume plain text before the first possible opening bracket.
		text := block.Text
		end := min(len(text), utf8.UTFMax*(limit-written+1))
		if i := strings.IndexByte(text[:end], '['); i >= 0 {
			end = i
		} else {
			for end > 0 && end < len(text) && !utf8.RuneStart(text[end]) {
				end--
			}
		}
		if sessionReadTextPart(&out, text[:end], limit, &written, &visible) {
			return out.String(), written, true
		}
		for _, part := range contracts.ParsePrompt(text[end:]) {
			if sessionReadTextPart(&out, part.Text, limit, &written, &visible) {
				return out.String(), written, true
			}
		}
	}
	return strings.TrimRightFunc(out.String(), unicode.IsSpace), visible, false
}

func sessionReadTextPart(out *strings.Builder, text string, limit int, written, visible *int) bool {
	for _, r := range text {
		space := unicode.IsSpace(r)
		if space && (*written == 0 || *written == limit) {
			continue
		}
		if *written == limit {
			return true
		}
		out.WriteRune(r)
		(*written)++
		if !space {
			*visible = *written
		}
	}
	return false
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
