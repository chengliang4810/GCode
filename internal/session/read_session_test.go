package session

import (
	"gcode/internal/contracts"
	"strings"
	"testing"
)

func TestReadSessionUnicodeBudgetAndPaging(t *testing.T) {
	label := contracts.PromptReference{Kind: "session", ID: "target", Label: "A&B"}
	prefix := strings.Repeat("\u754c", 5995)
	for _, test := range []struct {
		name, suffix string
		truncated    bool
	}{
		{name: "exact", suffix: "\u3000\n"},
		{name: "extra rune", suffix: "\u754c", truncated: true},
		{name: "internal whitespace", suffix: strings.Repeat(" ", 7000) + "x", truncated: true},
		{name: "long tail", suffix: strings.Repeat("x", 1<<20), truncated: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			messages := []contracts.Message{
				{ID: "older", Role: "user", Blocks: []contracts.Block{{Kind: "text", Text: "previous"}}},
				{ID: "blank", Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: " \n\t"}}},
				{ID: "latest", Role: "assistant", Blocks: []contracts.Block{
					{Kind: "text", Text: "\u3000" + prefix},
					{Kind: "tool", Text: "hidden"},
					{Kind: "text", Text: label.Markdown() + "\U0001f680" + test.suffix},
				}},
			}
			page, err := ReadPage(messages, "")
			if err != nil || len(page.Messages) != 1 || page.NextCursor != "2:latest" {
				t.Fatalf("page has %d messages, cursor=%q err=%v", len(page.Messages), page.NextCursor, err)
			}
			got := page.Messages[0]
			if got.Text != prefix+"\nA&B\U0001f680" || got.Truncated != test.truncated {
				t.Fatalf("got %d bytes, truncated=%v", len(got.Text), got.Truncated)
			}
			before, err := ReadPage(messages, page.NextCursor)
			if err != nil || len(before.Messages) != 1 || before.Messages[0].Text != "previous" || before.NextCursor != "" {
				t.Fatalf("earlier page lost: %+v err=%v", before, err)
			}
		})
	}
}

func TestReadSessionLargeBlockReferenceBoundary(t *testing.T) {
	const limit = 6000
	long := strings.Repeat("界", 15000)
	link := contracts.PromptReference{Kind: "file", ID: "readme", Label: "A&B" + long}
	for _, tc := range []struct {
		name, text, want string
		truncated        bool
	}{
		{"long label", link.Markdown(), "A&B" + strings.Repeat("界", limit-3), true},
		{"escaped closing bracket", "[A\\]B" + long + "](gcode://session/one)", "A]B" + strings.Repeat("界", limit-3), true},
		{"leading whitespace", strings.Repeat(" ", 40000) + "[final](gcode://session/two)", "final", false},
		{"trailing whitespace", strings.Repeat("a", limit) + strings.Repeat(" ", 40000) + "[](gcode://session/three)", strings.Repeat("a", limit), false},
		{"plain prefix", long + link.Markdown(), strings.Repeat("界", limit), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page, err := ReadPage([]contracts.Message{{
				ID: "one", Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: tc.text}},
			}}, "")
			if err != nil || len(page.Messages) != 1 {
				t.Fatalf("read large block: messages=%d err=%v", len(page.Messages), err)
			}
			got := page.Messages[0]
			if got.Text != tc.want || got.Truncated != tc.truncated {
				t.Fatalf("got %q… (%d bytes, truncated=%t)", got.Text[:min(15, len(got.Text))], len(got.Text), got.Truncated)
			}
		})
	}
}
