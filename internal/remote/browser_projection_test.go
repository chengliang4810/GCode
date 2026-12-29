package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/projection"
	"gcode/internal/session"
)

func TestBrowserPreviewRemoteProjection(t *testing.T) {
	msg := contracts.Message{ID: "m", SessionID: "s", Blocks: []contracts.Block{
		{Kind: "text", Text: "keep-text"},
		{Kind: "attachment", Attachment: &contracts.Attachment{AssetRef: "keep-media"}},
	}}
	call := model.Call{ID: "capture", Name: "browser_screenshot"}
	session.ShowTool(&msg, session.NewToolCall(call, time.Now()), false)
	preview := contracts.Attachment{AssetRef: "data:image/png;base64,cHJpdmF0ZQ=="}
	if !session.FinishTool(&msg, agent.ToolEnded{Call: call, Data: preview}, time.Now(), nil) {
		t.Fatal("missing screenshot")
	}
	state := contracts.Snapshot{Revision: 2, Messages: map[string][]contracts.Message{"s": {msg}}}
	for name, event := range map[string]contracts.Event{
		"snapshot": {Snapshot: &state},
		"message":  {Kind: contracts.EventMessageChanged, Message: &msg},
		"patch":    {Kind: contracts.EventRunFinished, SessionID: "s", Update: projection.SelectSections(state, []contracts.Domain{contracts.DomainMessages}, []string{"s"})},
	} {
		t.Run(name, func(t *testing.T) {
			stream := make(chan contracts.Event, 1)
			stream <- event
			close(stream)
			w := &eventDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
			Server{}.writeEvents(w, httptest.NewRequest(http.MethodGet, "/v1/events", nil), "test", nil, stream, nil)
			body := w.Body.String()
			for _, want := range []string{"keep-text", "keep-media", "browser_screenshot"} {
				if !strings.Contains(body, want) {
					t.Fatalf("missing %s", want)
				}
			}
			if strings.Contains(body, preview.AssetRef) {
				t.Fatal("remote stream carried browser screenshot pixels")
			}
			if msg.Blocks[2].Attachment == nil || state.Messages["s"][0].Blocks[2].Attachment == nil {
				t.Fatal("local screenshot lost")
			}
		})
	}
}

func TestBrowserPreviewProjectionSharesUnrelatedMessages(t *testing.T) {
	ordinary := contracts.Message{Blocks: []contracts.Block{{Kind: "text", Text: "unchanged"}}}
	capture := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{Name: "browser_screenshot"}, Attachment: &contracts.Attachment{AssetRef: "local"}}
	state := contracts.Snapshot{Messages: map[string][]contracts.Message{
		"other":   {ordinary},
		"current": {ordinary, {Blocks: []contracts.Block{capture, capture}}},
	}}
	projected := state
	projectBrowserPreviews(&projected)
	if &projected.Messages["other"][0] != &state.Messages["other"][0] ||
		&projected.Messages["current"][0].Blocks[0] != &ordinary.Blocks[0] || remoteBrowserMessage(&ordinary) != &ordinary {
		t.Fatal("unrelated data copied")
	}
	for i, block := range projected.Messages["current"][1].Blocks {
		if block.Attachment != nil || state.Messages["current"][1].Blocks[i].Attachment == nil {
			t.Fatal("preview projection changed the local snapshot or retained pixels")
		}
	}
}
