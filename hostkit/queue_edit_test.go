package hostkit

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestMobileConcurrentQueueEdit(t *testing.T) {
	ctx := t.Context()
	provider := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	t.Cleanup(provider.Close)
	core, phone := mobileHost(t, func(h http.Handler) http.Handler { return h })
	cfg := model.Provider{ID: "test", Name: "Test", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "chat"}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}); err != nil {
		t.Fatal(err)
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{RequestID: "first", ModelID: "test/chat", Text: "start"}); err != nil {
		t.Fatal(err)
	}
	state, err := phone.client.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("session count=%d err=%v", len(state.Sessions), err)
	}
	id := state.Sessions[0].ID
	send, err := phone.PrepareSend(id, "", "", "", contracts.DeliveryFollowUp, contracts.ActiveRunID(state, id), "note.txt", []byte("note"))
	if err != nil {
		t.Fatal(err)
	}
	if err := send.Submit(); err != nil {
		t.Fatal(err)
	}
	read := func() contracts.QueuedMessage {
		t.Helper()
		s, err := phone.client.Snapshot(ctx, id)
		if err != nil || len(s.Queue) != 1 || len(s.Queue[0].Attachments) != 1 {
			t.Fatalf("attachment-only follow-up: %+v, %v", s.Queue, err)
		}
		return s.Queue[0]
	}
	empty := read()
	if empty.Text != "" {
		t.Fatalf("original text = %q", empty.Text)
	}
	if err := phone.client.EditQueuedMessage(ctx, contracts.EditQueuedMessage{SessionID: id, ID: empty.ID, Text: "missing original"}); err == nil {
		t.Fatal("a missing original matched an empty message")
	}
	if err := phone.EditQueued(id, empty.ID, empty.Text, "A"); err != nil {
		t.Fatal(err)
	}
	row := read()
	if row.Text != "A" {
		t.Fatalf("first edit = %q", row.Text)
	}
	if err := phone.EditQueued(id, empty.ID, empty.Text, "late"); err == nil || !strings.Contains(err.Error(), "已在别处修改") {
		t.Errorf("stale empty original must report a readable conflict: %v", err)
	}
	if got := read().Text; got != row.Text {
		t.Fatalf("stale empty original replaced %q with %q", row.Text, got)
	}
	start := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		<-start
		result <- phone.EditQueued(id, row.ID, row.Text, "phone")
	}()
	close(start)
	local := core.EditQueuedMessage(ctx, contracts.EditQueuedMessage{SessionID: id, ID: row.ID, ExpectedText: &row.Text, Text: "desktop"})
	mobile := <-result
	if (local == nil) == (mobile == nil) {
		t.Fatalf("expected exactly one accepted edit, desktop=%v phone=%v, final text=%q", local, mobile, read().Text)
	}
	want := "desktop"
	if mobile == nil {
		want = "phone"
		if !errors.Is(local, contracts.ErrQueueChanged) {
			t.Fatalf("desktop conflict: %v", local)
		}
	} else if !strings.Contains(mobile.Error(), "已在别处修改") {
		t.Fatalf("phone conflict: %v", mobile)
	}
	shown := read()
	if shown.ID != row.ID || shown.Text != want || shown.Attachments[0].ID != empty.Attachments[0].ID {
		t.Fatalf("lost winning edit or attachment: %+v, want %q", shown, want)
	}
	if err := core.EditQueuedMessage(ctx, contracts.EditQueuedMessage{SessionID: id, ID: row.ID, ExpectedText: &shown.Text, Text: "changed again"}); err != nil {
		t.Fatal(err)
	}
	if err := phone.EditQueued(id, row.ID, shown.Text, "draft"); err == nil || !strings.Contains(err.Error(), "已在别处修改") {
		t.Fatalf("reviewing an earlier version bypassed the second conflict: %v", err)
	}
	latest := read()
	if latest.Text != "changed again" {
		t.Fatalf("lost the new edit: %q", latest.Text)
	}
	if err := phone.EditQueued(id, row.ID, latest.Text, "draft"); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Text != "draft" || got.Attachments[0].ID != empty.Attachments[0].ID {
		t.Fatalf("save after reviewing the latest edit: %+v", got)
	}
	phone.Close()
	if err := phone.EditQueued(id, row.ID, "draft", "offline"); err == nil || !strings.Contains(err.Error(), "检查连接") {
		t.Fatalf("disconnected editor did not get a readable error: %v", err)
	}
}
