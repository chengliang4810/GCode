package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
	"gcode/internal/hostauth"
)

func TestModelRequestInspectionIsAdminOnly(t *testing.T) {
	core, store := openStoredHost(t, t.TempDir())
	setupCommandProvider(t, core, false)
	admin := openTestClient(t, core)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	settings, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Settings.General.RecordModelWire {
		t.Fatal("diagnostics enabled by default")
	}
	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	send := func() {
		t.Helper()
		if err := core.SendMessage(ctx, contracts.SendMessage{Text: "Review code. password=example-private", ModelID: "test/model"}); err != nil {
			t.Fatal(err)
		}
		for {
			select {
			case event, ok := <-events:
				if !ok {
					t.Fatal("subscription closed")
				}
				if event.Kind == contracts.EventRunFinished {
					return
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	send()
	if list, err := admin.ListModelRequests(ctx, diagnostics.RequestQuery{}); err != nil || len(list.Records) != 0 || list.Disk != diagnostics.DiskNormal && list.Disk != diagnostics.DiskLimited {
		t.Fatalf("unexpected capture: %d %v", len(list.Records), err)
	}
	settings.Settings.General.RecordModelWire = true
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings.Settings}); err != nil {
		t.Fatal(err)
	}
	send()
	list, err := admin.ListModelRequests(ctx, diagnostics.RequestQuery{})
	records := list.Records
	if err != nil || len(records) != 1 {
		t.Fatalf("request count: %d %v", len(records), err)
	}
	id := records[0].ID
	if records[0].Cached != nil || records[0].Output != nil || records[0].Input != nil {
		t.Fatal("fabricated provider usage")
	}
	for _, view := range []diagnostics.RequestView{diagnostics.Raw, diagnostics.History, diagnostics.System, diagnostics.Tools} {
		content, err := admin.ReadModelRequest(ctx, id, view)
		if err != nil || content == "" || strings.Contains(content, "example-private") {
			t.Fatalf("%s: request readback failed: %v", view, err)
		}
		if (view == diagnostics.Raw || view == diagnostics.History) && !strings.Contains(content, diagnostics.Hidden) {
			t.Fatal("missing redaction")
		}
	}
	// Push the original request onto page two without running another 20 turns.
	for i := range diagnostics.RequestsPerPage {
		metadata, err := json.Marshal(diagnostics.ModelRequest{CreatedAt: time.Now(), Attempt: i + 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SaveModelCapture(diagnostics.Capture{
			RequestID: "page", Attempt: i + 1, Request: []byte("{}"), Metadata: metadata,
		}); err != nil {
			t.Fatal(err)
		}
	}
	list, err = admin.ListModelRequests(ctx, diagnostics.RequestQuery{})
	if err != nil || len(list.Records) != diagnostics.RequestsPerPage || list.Pages != 2 || list.Until <= 0 {
		t.Fatalf("remote pages: %d, entries: %d, %v", list.Pages, len(list.Records), err)
	}
	last, err := admin.ListModelRequests(ctx, diagnostics.RequestQuery{Page: 1, Until: list.Until})
	if err != nil || last.Page != 1 || len(last.Records) != 1 || last.Records[0].ID != id {
		t.Fatalf("old request missing on remote page: %v", err)
	}
	if text, err := admin.ReadModelRequest(ctx, id, diagnostics.Raw); err != nil || !strings.Contains(text, diagnostics.Hidden) {
		t.Fatalf("cannot read older remote request: %v", err)
	}
	h := serveTestHost(t, core)
	for _, suffix := range []string{"?page=-1", "?page=invalid", "?until=-10", "?until=invalid"} {
		if reply := h.call(hostauth.Admin, http.MethodGet, "/v1/diagnostics/requests"+suffix, ""); reply.Code != http.StatusBadRequest {
			t.Fatalf("%s got %d", suffix, reply.Code)
		}
	}
	for _, scope := range []hostauth.Scope{hostauth.Read, hostauth.Control} {
		for _, suffix := range []string{"", "?id=" + id + "&view=raw"} {
			if reply := h.call(scope, http.MethodGet, "/v1/diagnostics/requests"+suffix, ""); reply.Code != http.StatusForbidden {
				t.Fatalf("%s got %d", scope, reply.Code)
			}
		}
	}
	if _, err := admin.ReadModelRequest(ctx, "../"+id, diagnostics.Raw); err == nil {
		t.Fatal("invalid id accepted")
	}
	if _, err := admin.ReadModelRequest(ctx, id, "response.body"); err == nil {
		t.Fatal("invalid view accepted")
	}
}
