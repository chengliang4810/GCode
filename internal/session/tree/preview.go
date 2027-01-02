package tree

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

// Only expanded deltas own a writable buffer. Journal entries stay immutable.
type previewTail struct {
	node Node
	end  int
}

func (tail *previewTail) preview(e entry, previousID string, previous json.RawMessage) (Node, json.RawMessage, error) {
	value := e.Value
	var insertedEnd int
	if previousID != "" {
		insertion := e.Prefix > 0 && e.Prefix <= len(previous) && e.Suffix == len(previous)-e.Prefix
		if insertion && tail.end == e.Prefix && tail.node.ID == previousID {
			var part string
			if err := json.Unmarshal(e.Value, &part); err != nil {
				return Node{}, nil, err
			}
			// A complete JSON string fragment cannot change any other field.
			// A quote might instead introduce a field, requiring full decoding.
			if json.Valid([]byte("\"" + part + "\"")) {
				value = slices.Insert(previous, e.Prefix, []byte(part)...)
				tail.end += len(part)
				return tail.node, value, nil
			}
		}
		var err error
		value, err = e.expand(previous, false)
		if err != nil {
			return Node{}, nil, err
		}
		if insertion && e.Suffix > 0 && previous[e.Prefix] == '"' {
			insertedEnd = len(value) - e.Suffix
		}
	}
	var message contracts.Message
	if err := json.Unmarshal(value, &message); err != nil {
		return Node{}, nil, err
	}
	node, truncatedText := previewMessage(&message)
	*tail = previewTail{}
	if insertedEnd > 0 && node.ID != "" && truncatedText != "" && isTextEnd(value, &message, truncatedText, insertedEnd) {
		*tail = previewTail{node: node, end: insertedEnd}
	}
	return node, value, nil
}

// Only text that already exceeds the preview limit is invariant under appends.
func previewMessage(message *contracts.Message) (Node, string) {
	node := Node{ID: message.ID, Role: message.Role, CreatedAt: message.CreatedAt}
	var text string
	for _, block := range message.Blocks {
		if block.Kind == "text" && strings.TrimSpace(block.Text) != "" {
			text = block.Text
			node.Text = strings.TrimSpace(text)
			break
		}
		if block.Tool != nil && node.Text == "" {
			node.Text = block.Tool.Name
		}
		if block.Attachment != nil && node.Text == "" {
			node.Text = block.Attachment.Name
		}
	}
	n := 0
	var truncatedText string
	for i := range node.Text {
		if n == 120 {
			node.Text = node.Text[:i] + "…"
			truncatedText = text
			break
		}
		n++
	}
	node.Text = strings.Join(strings.Fields(node.Text), " ")
	return node, truncatedText
}

// Require the exact typed encoding and a unique quoted value. Duplicate keys,
// alternate encodings and matches in other fields cannot authorize an append.
func isTextEnd(value json.RawMessage, message *contracts.Message, text string, end int) bool {
	encoded, err := json.Marshal(message)
	if err != nil || !bytes.Equal(encoded, value) {
		return false
	}
	quoted, err := json.Marshal(text)
	start := end + 1 - len(quoted)
	return err == nil && start >= 0 && bytes.Index(value, quoted) == start && bytes.LastIndex(value, quoted) == start
}
