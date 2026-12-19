package desktop

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"github.com/egoist/mygo/ui"
)

func TestPlanModeDesktopQuestionReviewEditAndConfirm(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			var calls atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				switch calls.Add(1) {
				case 1:
					args := `{"questions":[{"question":"Select scope","header":"Scope","options":[{"label":"Current package","description":"Review one package"},{"label":"All packages","description":"Review the whole project"}]}]}`
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"scope\",\"function\":{\"name\":\"request_user_input\",\"arguments\":%q}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", args)
				case 2:
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", "<proposed_plan>\n# Review\n\n- Inspect commands\n</proposed_plan>")
				default:
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Completed\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
				}
			}))
			defer provider.Close()
			app, core := settingsTestApp(t)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			if err := core.Execute(ctx, contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "desk", Name: "Desktop planner", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "local"}}}}}); err != nil {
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
			if err := core.Execute(ctx, contracts.Command{Kind: "session.create", Name: "Review", ProjectID: index.Projects[0].ID}); err != nil {
				t.Fatal(err)
			}
			index, err = core.Snapshot(ctx)
			if err != nil || len(index.Sessions) != 1 {
				t.Fatalf("session: %v", err)
			}
			id := index.Sessions[0].ID
			index.Settings.General.ThreadNamingModel = "first-message"
			theme, width := "gcode-light", float32(900)
			if dark {
				theme, width = "gcode-dark", 1320
			}
			index.Settings.Appearance.Mode = "light"
			if dark {
				index.Settings.Appearance.Mode = "dark"
			}
			if err := core.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &index.Settings}); err != nil {
				t.Fatal(err)
			}
			state, err := core.Snapshot(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			app.apply(state)
			app.selectSession(id)
			app.palette = design.Palette(theme, dark)
			tt := ui.NewTester(app.View, width, 810)
			t.Cleanup(tt.Close)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%v, toast=%q, screen=%v", err, app.toast, tt.Texts())
				}
				tt.Frame()
			}
			click("Enter plan mode")
			if !app.currentSession().PlanMode || !tt.Checked("Exit plan mode") {
				t.Fatal("mode not selected")
			}
			click("Exit plan mode")
			if app.currentSession().PlanMode {
				t.Fatal("mode not disabled")
			}
			click("Enter plan mode")
			events, err := core.Subscribe(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			until := func(status contracts.SessionStatus, n int) {
				t.Helper()
				for range events {
					state, err := core.Snapshot(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					if state.Sessions[0].Status == status && len(state.Runs) == n {
						app.apply(state)
						tt.Frame()
						return
					}
				}
				t.Fatalf("status %s not reached: %v", status, ctx.Err())
			}
			if err := core.Execute(ctx, contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: id, ModelID: "desk/local", Text: "review"}}); err != nil {
				t.Fatal(err)
			}
			until(contracts.AwaitingInput, 1)
			click("Your answer")
			tt.Type("Custom scope")
			click("Current package")
			tt.Advance(questionAutoAdvance * 2)
			if !tt.HasText("Submit") || calls.Load() != 1 {
				t.Fatal("final answer submitted automatically")
			}
			click("All packages")
			click("Submit")
			until(contracts.Idle, 1)
			for _, message := range app.state.Messages[id] {
				for _, block := range message.Blocks {
					if q := block.Question; q != nil && (!q.Resolved || len(q.Answers) != 1 || q.Answers[0].Text != "" || len(q.Answers[0].Options) != 1 || q.Answers[0].Options[0] != "All packages") {
						t.Fatalf("submitted stale answer: %+v", q.Answers)
					}
				}
			}
			click("Review plan")
			tt.Advance(300 * time.Millisecond)
			if !tt.HasText("Confirm and run") {
				t.Fatalf("review unavailable: %v", tt.Texts())
			}
			captureFrostEvidence(t, tt, fmt.Sprintf("plan-review-%t", dark))
			click("Edit")
			if err := tt.Focus("Edit plan"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("# My changes\n\n- Validate draft")
			if tt.HasText("Confirm and run") || !tt.HasText("Save plan") {
				t.Fatalf("draft can execute before saving: %v", tt.Texts())
			}
			click("Preview")
			click("Save plan")
			doc, err := core.ReadPlan(ctx, id)
			if err != nil || !strings.Contains(doc.Markdown, "Validate draft") {
				t.Fatalf("edit: %+v, %v", doc, err)
			}
			click("Save to project")
			click("Save as file")
			if data, err := os.ReadFile(filepath.Join(project, "plan.md")); err != nil || string(data) != doc.Markdown {
				t.Fatalf("export %q: %v", data, err)
			}
			if calls.Load() != 2 {
				t.Fatal("execution before confirmation")
			}
			click("Confirm and run")
			until(contracts.Idle, 2)
			if app.currentSession().PlanMode || calls.Load() != 3 {
				t.Fatal("approved run did not settle")
			}
		})
	}
}
