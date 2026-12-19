package plan

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gcode/internal/contracts"
)

func Command(text string) (string, bool) {
	body, ok := strings.CutPrefix(strings.TrimSpace(text), "/plan")
	if !ok {
		return "", false
	}
	if first, n := utf8.DecodeRuneInString(body); n != 0 && !unicode.IsSpace(first) {
		return "", false
	}
	return strings.TrimSpace(body), true
}

type span struct{ start, end int }
type proposal struct {
	markdown string
	tags     [2]span
}

func parse(reply string) (proposal, error) {
	const open, close = "<proposed_plan>", "</proposed_plan>"
	startTag, start, end, after := -1, -1, -1, -1
	offset := 0
	fence := ""
	for line := range strings.SplitAfterSeq(reply, "\n") {
		value := strings.TrimSpace(line)
		pos := offset
		offset += len(line)
		if fence != "" {
			if strings.HasPrefix(value, fence) && strings.Trim(value, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(value, "```") || strings.HasPrefix(value, "~~~") {
			fence = value[:len(value)-len(strings.TrimLeft(value, value[:1]))]
			continue
		}
		switch value {
		case open:
			if start != -1 || end != -1 {
				return proposal{}, errors.New("expected one plan proposal")
			}
			startTag, start = pos, offset
		case close:
			if start == -1 || end != -1 {
				return proposal{}, errors.New("unexpected end of plan proposal")
			}
			end, after = pos, offset
		}
	}
	if start == -1 {
		return proposal{}, nil
	}
	if end < start {
		return proposal{}, errors.New("incomplete plan proposal")
	}
	markdown := strings.TrimSpace(reply[start:end]) + "\n"
	if err := validate(markdown); err != nil {
		return proposal{}, err
	}
	return proposal{markdown: markdown, tags: [2]span{{startTag, start}, {end, after}}}, nil
}

func (p proposal) visible(text string, offset int) string {
	for _, tag := range slices.Backward(p.tags[:]) {
		start, end := max(0, tag.start-offset), min(len(text), tag.end-offset)
		if start < end {
			text = text[:start] + text[end:]
		}
	}
	return text
}

type Revision struct {
	Markdown string
	blocks   []contracts.Block
	message  *contracts.Message
}

func (r Revision) Present() { r.message.Blocks = r.blocks }

func FromTurn(messages []contracts.Message, runID string) (Revision, error) {
	for i, msg := range slices.Backward(messages) {
		if msg.TurnID != runID || msg.Role != "assistant" {
			continue
		}
		var text strings.Builder
		for _, block := range msg.Blocks {
			if block.Kind == "text" {
				text.WriteString(block.Text)
			}
		}
		p, err := parse(text.String())
		if err != nil || p.markdown == "" {
			return Revision{}, err
		}
		blocks := slices.Clone(msg.Blocks)
		pos := 0
		for j, block := range blocks {
			if block.Kind != "text" {
				continue
			}
			blocks[j].Text = p.visible(block.Text, pos)
			pos += len(block.Text)
		}
		return Revision{Markdown: p.markdown, message: &messages[i], blocks: blocks}, nil
	}
	return Revision{}, nil
}
