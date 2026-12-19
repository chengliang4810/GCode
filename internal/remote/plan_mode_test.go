package remote

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestRemotePlanApprovalScopesAndConcurrentEdits(t *testing.T) {
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		text := "Done"
		if calls.Add(1) == 1 {
			text = "<proposed_plan>\n# Review\n- Test the project\n</proposed_plan>"
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
	}))
	defer provider.Close()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	initial, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial.Settings.General.ThreadNamingModel = "first-message"
	if err := core.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &initial.Settings}); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "remote-plan", Name: "Planner", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "local"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Name: "Plan", Path: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	index, err := core.Snapshot(ctx)
	if err != nil || len(index.Projects) != 1 {
		t.Fatalf("projects: %v", err)
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create", Name: "Review", ProjectID: index.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	index, err = core.Snapshot(ctx)
	if err != nil || len(index.Sessions) != 1 {
		t.Fatalf("session: %v", err)
	}
	id := index.Sessions[0].ID
	devices, token := testPairedDevices(t, ScopeControl)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	control, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	reader, err := NewClient(host.URL, testDeviceToken(t, devices, ScopeRead))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := reader.SetPlanMode(ctx, id, true); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("readonly mode change: %v", err)
	}
	if err := control.SetPlanMode(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []map[string]any{
		{"sessionId": id},
		{"sessionId": id, "enabled": nil},
		{"sessionId": id, "enabled": false, "unexpected": true},
	} {
		if _, err := planRequest[struct{}](ctx, control, http.MethodPut, "/v1/plan-mode", invalid); err == nil || !strings.Contains(err.Error(), "400") {
			t.Fatalf("malformed mode change %v: %v", invalid, err)
		}
	}
	state, err := reader.Snapshot(ctx, id)
	if err != nil || !state.Sessions[0].PlanMode {
		t.Fatalf("plan mode did not sync: %v", err)
	}
	if _, err := control.ReadPlan(ctx, id); !errors.Is(err, contracts.ErrPlanChanged) {
		t.Fatalf("read before proposal: %v", err)
	}
	events, err := core.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	wait := func(count int) {
		t.Helper()
		for range events {
			current, err := core.Snapshot(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if len(current.Runs) >= count && current.Sessions[0].Status != contracts.Working {
				if current.Runs[count-1].Status != contracts.RunStatusCompleted {
					t.Fatalf("run %d: %+v", count, current.Runs)
				}
				return
			}
		}
		t.Fatalf("run %d did not finish: %v", count, ctx.Err())
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{RequestID: "review", SessionID: id, ModelID: "remote-plan/local", Text: "inspect"}}); err != nil {
		t.Fatal(err)
	}
	wait(1)
	doc, err := reader.ReadPlan(ctx, id)
	if err != nil || doc.Markdown != "# Review\n- Test the project\n" {
		t.Fatalf("read: %+v %v", doc, err)
	}
	for _, err := range []error{
		reader.ConfirmPlan(ctx, id, doc.ID),
		func() error {
			_, err := reader.SavePlan(ctx, contracts.PlanEdit{SessionID: id, PlanID: doc.ID, Markdown: "new"})
			return err
		}(),
		func() error {
			_, err := reader.ExportPlan(ctx, contracts.PlanExport{SessionID: id, PlanID: doc.ID, RelativePath: "plan.md"})
			return err
		}(),
	} {
		if err == nil || !strings.Contains(err.Error(), "403") {
			t.Fatalf("read-only mutation: %v", err)
		}
	}
	replies := make(chan error, 2)
	for _, text := range []string{"# first edit", "# second edit"} {
		go func() {
			_, err := control.SavePlan(ctx, contracts.PlanEdit{SessionID: id, PlanID: doc.ID, Markdown: text})
			replies <- err
		}()
	}
	first, second := <-replies, <-replies
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), contracts.ErrPlanChanged) {
		t.Fatalf("concurrent edits: %v, %v", first, second)
	}
	edited, err := control.ReadPlan(ctx, id)
	if err != nil || edited.ID == doc.ID {
		t.Fatalf("edited plan %+v %v", edited, err)
	}
	if err := control.ConfirmPlan(ctx, id, doc.ID); !errors.Is(err, contracts.ErrPlanChanged) {
		t.Fatalf("outdated plan: %v", err)
	}
	export, err := control.ExportPlan(ctx, contracts.PlanExport{SessionID: id, PlanID: edited.ID, RelativePath: "review.md"})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(export); err != nil || string(data) != edited.Markdown {
		t.Fatalf("export: %v %q", err, data)
	}
	if err := control.ConfirmPlan(ctx, id, edited.ID); err != nil {
		t.Fatal(err)
	}
	wait(2)
	if calls.Load() != 2 {
		t.Fatalf("unexpected executions %d", calls.Load())
	}
	if err := control.ConfirmPlan(ctx, id, edited.ID); !errors.Is(err, contracts.ErrPlanChanged) {
		t.Fatalf("repeat: %v", err)
	}
}
