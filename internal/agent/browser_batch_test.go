package agent

import (
	"strings"
	"testing"

	"gcode/internal/model"
)

func TestBrowserFailureStopsOnlyLaterBrowserActionsInBatch(t *testing.T) {
	var results []model.Message
	var ended []string
	options := Options{CWD: t.TempDir(), Emit: func(event Event) error {
		if e, ok := event.(ToolEnded); ok {
			ended = append(ended, e.Call.ID)
		}
		return nil
	}}
	// A detached browser leaves the model's requested tools unavailable.
	tools := map[string]Tool{"write": writeTool{new(fileVersions)}, "read": readTool{versions: new(fileVersions)}}
	calls := []model.Call{
		{ID: "open", Name: "browser_navigate", Arguments: `{"action":"open","url":"http://localhost/"}`},
		{ID: "click", Name: "browser_interact", Arguments: `{"action":"click","selector":"#submit"}`},
		{ID: "write", Name: "write", Arguments: `{"path":"note","content":"retained"}`},
		{ID: "dom", Name: "browser_read", Arguments: `{"mode":"dom"}`},
		{ID: "type", Name: "browser_interact", Arguments: `{"action":"type","selector":"#value","text":"test"}`},
		{ID: "read", Name: "read", Arguments: `{"path":"note"}`},
		{ID: "text", Name: "browser_read", Arguments: `{"mode":"text"}`},
		{ID: "console", Name: "browser_read", Arguments: `{"mode":"console"}`},
		{ID: "screen", Name: "browser_screenshot", Arguments: "{}"},
		{ID: "eval", Name: "browser_eval", Arguments: `{"code":"document.title"}`},
		{ID: "reload", Name: "browser_navigate", Arguments: `{"action":"reload"}`},
	}
	record := func(m model.Message) error { results = append(results, m); return nil }
	if err := executeTools(t.Context(), options, tools, calls, record); err != nil {
		t.Fatal(err)
	}
	if len(results) != len(calls) || len(ended) != len(calls) {
		t.Fatalf("results=%d ended=%v", len(results), ended)
	}
	for i, m := range results {
		if m.CallID != calls[i].ID || ended[i] != m.CallID {
			t.Fatalf("out of order at %d", i)
		}
		switch m.CallID {
		case "click", "type", "eval", "reload":
			if !m.IsError || !strings.HasPrefix(m.Text, "skipped after a browser failure") ||
				!strings.Contains(m.Text, "Inspect the current page before acting") || !strings.Contains(m.Text, "Do not repeat uncertain submissions") {
				t.Fatal(m)
			}
		case "open", "dom", "text", "console", "screen":
			if !m.IsError || !strings.Contains(m.Text, "unknown tool") {
				t.Fatal(m)
			}
		default:
			if m.IsError || m.CallID == "read" && !strings.Contains(m.Text, "retained") {
				t.Fatal(m)
			}
		}
	}
	if err := executeTools(t.Context(), options, tools, calls[1:2], record); err != nil || !strings.Contains(results[len(results)-1].Text, "unknown tool") {
		t.Fatal("browser failure crossed batches", err)
	}
}
