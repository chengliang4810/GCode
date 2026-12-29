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
		{ID: "open", Name: "browser_open", Arguments: "{}"},
		{ID: "click", Name: "browser_click", Arguments: "{}"},
		{ID: "write", Name: "write", Arguments: `{"path":"note","content":"retained"}`},
		{ID: "dom", Name: "browser_read_dom", Arguments: "{}"},
		{ID: "type", Name: "browser_type", Arguments: "{}"},
		{ID: "read", Name: "read", Arguments: `{"path":"note"}`},
		{ID: "eval", Name: "browser_eval", Arguments: "{}"},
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
		case "click", "type", "eval":
			if !m.IsError || !strings.HasPrefix(m.Text, "Skipped") {
				t.Fatal(m)
			}
		case "open", "dom":
			if !m.IsError || !strings.Contains(m.Text, "unknown tool") {
				t.Fatal(m)
			}
		default:
			if m.IsError || m.CallID == "read" && !strings.Contains(m.Text, "retained") {
				t.Fatal(m)
			}
		}
	}
	if err := executeTools(t.Context(), options, tools, calls[1:2], record); err != nil || strings.Contains(results[len(results)-1].Text, "Skipped") {
		t.Fatal("browser failure crossed batches", err)
	}
}
