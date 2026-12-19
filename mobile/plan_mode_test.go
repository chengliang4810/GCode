package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"github.com/egoist/mygo/ui"
)

func TestMobilePlanModeHostReviewEditAndConfirm(t *testing.T) {
	for _, shape := range []struct {
		width, height float32
		dark          bool
	}{{320, 720, false}, {800, 400, true}} {
		t.Run(fmt.Sprint(shape.dark), func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.screen = screenTranscript
			core, _ := mountConversationCreationHost(t, a)
			var requests atomic.Int32
			svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				reply := "Completed"
				if requests.Add(1) == 1 {
					reply = "<proposed_plan>\n# Mobile review\n- Test output\n</proposed_plan>"
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", reply)
			}))
			t.Cleanup(svc.Close)
			ctx := t.Context()
			initial, err := core.Snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			initial.Settings.General.ThreadNamingModel = "first-message"
			if err := core.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &initial.Settings}); err != nil {
				t.Fatal(err)
			}
			if err := core.Execute(ctx, contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "phone", Name: "Planner", Protocol: model.Chat, BaseURL: svc.URL, Models: []model.Model{{ID: "local"}}}}}); err != nil {
				t.Fatal(err)
			}
			project := t.TempDir()
			if err := core.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Name: "Workspace", Path: project}}); err != nil {
				t.Fatal(err)
			}
			index, err := core.Snapshot(ctx)
			if err != nil || len(index.Projects) == 0 {
				t.Fatalf("project: %v", err)
			}
			if err := core.Execute(ctx, contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{ProjectID: index.Projects[0].ID, ModelID: "phone/local", Text: "Review", PlanMode: true}}); err != nil {
				t.Fatal(err)
			}
			state, err := core.Snapshot(ctx)
			if err != nil || len(state.Sessions) != 2 {
				t.Fatalf("session: %v", err)
			}
			id := state.Sessions[0].ID
			if err := a.link.watch(id); err != nil {
				t.Fatal(err)
			}
			a.openSession = id
			eventually(t, 10*time.Second, "review on host stream", func() bool {
				session, ok := a.link.session(id)
				return ok && session.PlanMode && session.PlanID != "" && session.Status == contracts.Idle
			})
			tt := ui.NewTesterWith(a.view, shape.width, shape.height, ui.TesterOptions{Dark: shape.dark})
			defer tt.Close()
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%v, notice=%q, screen=%v", err, a.notice, tt.Texts())
				}
				tt.Frame()
			}
			click("Review plan")
			if !a.mobilePlan().open.Peek() || !tt.HasText("Confirm and run") {
				t.Fatalf("review unavailable, %s: %v", a.notice, tt.Texts())
			}
			writeConversationActionShot(t, tt, fmt.Sprintf("plan-mobile-review-%t", shape.dark))
			click("Edit plan")
			if err := tt.Focus("Edit plan"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			const edit = "# Revised\n- Review on phone"
			tt.Type(edit)
			a.hostProjectionChanged()
			tt.Frame()
			if tt.HasText("Confirm and run") || a.mobilePlan().draft.Peek() != edit {
				t.Fatalf("unsaved changes: %v", tt.Texts())
			}
			click("Preview")
			click("Save plan")
			if doc, err := core.ReadPlan(ctx, id); err != nil || doc.Markdown != edit {
				t.Fatalf("read saved: %+v %v", doc, err)
			}
			click("Save to project")
			click("Save as file")
			if data, err := os.ReadFile(filepath.Join(project, "plan.md")); err != nil || string(data) != edit {
				t.Fatalf("export %q: %v", data, err)
			}
			if requests.Load() != 1 {
				t.Fatal("executed before review")
			}
			click("Review plan")
			click("Confirm and run")
			eventually(t, 10*time.Second, "approved run", func() bool {
				session, ok := a.link.session(id)
				return ok && !session.PlanMode && session.Status == contracts.Idle && requests.Load() == 2
			})
			a.hostProjectionChanged()
			tt.Frame()
			click("Enter plan mode")
			eventually(t, 5*time.Second, "new proposal mode", func() bool { session, ok := a.link.session(id); return ok && session.PlanMode && session.PlanID == "" })
			a.hostProjectionChanged()
			tt.Frame()
			click("Exit plan mode")
			eventually(t, 5*time.Second, "normal mode", func() bool { session, ok := a.link.session(id); return ok && !session.PlanMode })
		})
	}
}
