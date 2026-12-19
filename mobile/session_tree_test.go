package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"github.com/egoist/mygo/ui"
)

func TestSessionTreePhoneBrowseSwitchAndFork(t *testing.T) {
	for _, shape := range []struct {
		width, height float32
		dark          bool
	}{{320, 760, false}, {430, 900, true}, {360, 640, true}, {800, 360, false}} {
		t.Run(fmt.Sprint(shape.width), func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			if shape.dark {
				a.language = i18n.Chinese
			}
			a.screen = screenTranscript
			core, source := mountConversationCreationHost(t, a)
			var count atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Reply %d\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", count.Add(1))
			}))
			t.Cleanup(provider.Close)
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			index, err := core.Snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			index.Settings.General.ThreadNamingModel = "first-message"
			if err = core.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &index.Settings}); err != nil {
				t.Fatal(err)
			}
			if err = core.Execute(ctx, contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "tree", Name: "Local", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "local"}}}}}); err != nil {
				t.Fatal(err)
			}
			id := source.ID
			events, err := core.Subscribe(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for i, question := range []string{"Read the project", "Explain the model", "Review the changes"} {
				if err := core.Execute(ctx, contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: id, ModelID: "tree/local", Text: question}}); err != nil {
					t.Fatal(err)
				}
				for {
					s, err := core.Snapshot(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					if s.Sessions[0].Status == contracts.Idle && len(s.Messages[id]) == 2*(i+1) {
						break
					}
					if _, ok := <-events; !ok {
						t.Fatal("host stream closed", ctx.Err())
					}
				}
			}
			tt := ui.NewTesterWith(a.view, shape.width, shape.height, ui.TesterOptions{Dark: shape.dark})
			defer tt.Close()
			click := func(name string) {
				t.Helper()
				if err := tt.Click(name); err != nil {
					t.Fatalf("%v: notice=%q screen=%v", err, a.chatPanel.notice, tt.Texts())
				}
				tt.Frame()
			}
			open := func() {
				t.Helper()
				click(a.t("Conversation actions"))
				click(a.t("Conversation tree"))
				if a.chatPanel.notice != "" || len(a.chatPanel.tree.rows) != 6 {
					t.Fatalf("open: %q %v", a.chatPanel.notice, tt.Texts())
				}
			}
			open()
			if !tt.HasText("Reply 3") || a.chatPanel.tree.anchor != 5 {
				t.Fatalf("current message not visible: %v", tt.Texts())
			}
			page := func(label string) {
				t.Helper()
				for range 6 {
					button, ok := tt.AccessByRole(ui.RoleButton, a.t(label))
					if !ok {
						t.Fatalf("missing page action %q: %v", label, tt.Texts())
					}
					if button.Disabled {
						return
					}
					click(a.t(label))
				}
				t.Fatal("page boundary was not reached")
			}
			page("Previous page")
			click("Read the project")
			writeConversationActionShot(t, tt, fmt.Sprintf("storage-tree-phone-%v", shape.width))
			click(a.t("Switch to this message"))
			if a.chatPanelOpen.Peek() {
				t.Fatalf("switch failed: %s", a.chatPanel.notice)
			}
			eventually(t, 5*time.Second, "stream after node switch", func() bool {
				a.link.mu.Lock()
				defer a.link.mu.Unlock()
				msgs := a.link.historyMessagesLocked(id)
				return len(msgs) == 1 && contracts.MessageText(msgs[0]) == "Read the project"
			})
			open()
			page("Next page")
			click("Reply 3")
			click(a.t("Branch from here"))
			if a.openSession == id || a.chatPanelOpen.Peek() {
				t.Fatalf("branch failed: %s", a.chatPanel.notice)
			}
			s, err := core.Snapshot(ctx, a.openSession)
			if err != nil || len(s.Messages[a.openSession]) != 6 || len(s.Sessions) != 2 {
				t.Fatal("phone fork did not copy selected history", err)
			}
		})
	}
}
