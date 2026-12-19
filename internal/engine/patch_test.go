package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
)

var patchEmptyDomains = map[contracts.EventKind]string{
	contracts.EventSessionNamingFailed:  "标题保持原样，只带失败文案",
	contracts.EventModelRequestRecorded: "只追加请求记账行（modelRequests 与 statistics 未进补丁词汇表）",
	contracts.EventTerminalChanged:      "终端输入与清屏只写 PTY，快照区段未变",
}

var patchSnapshotOnly = map[contracts.EventKind]string{
	contracts.EventStateChanged:         "provider changes, project files and reloaded session bodies span several snapshot sections",
	contracts.EventUserResourcesChanged: "userResources has no patch domain",
	contracts.EventStorageChanged:       "Runtime has no patch domain",
	contracts.EventGitRefsChanged:       "Git refs can update multiple project scopes and session source rows",
	contracts.EventProvidersChanged:     "customProviders (model checks and fetch progress) has no patch domain",
}

type patchFrameSize struct {
	kind  string
	bytes int
}

func TestPatchTurnStaysWithinByteGates(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done: inspected the project and kept the change small.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{
		Text: "Summarize the workspace.", ModelID: "goal/model", ProjectID: state.Projects[0].ID,
	}}); err != nil {
		t.Fatal(err)
	}

	var frames []patchFrameSize
	var total int
	for done := false; !done; {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Patch != nil:
				encoded, err := event.Patch.Bytes()
				if err != nil {
					t.Fatal(err)
				}
				if encoded > 2048 {
					t.Fatalf("R1: %s patch is %d B, over the 2 KiB gate", event.Kind, encoded)
				}
				total += encoded
				frames = append(frames, patchFrameSize{string(event.Kind), encoded})
			case event.Snapshot != nil:
				reason, known := patchSnapshotOnly[event.Kind]
				if !known {
					t.Fatalf("kind %q still published a whole snapshot; register its domains in patch.go", event.Kind)
				}
				encoded, err := json.Marshal(event.Snapshot)
				if err != nil {
					t.Fatal(err)
				}
				total += len(encoded)
				frames = append(frames, patchFrameSize{string(event.Kind) + " (snapshot: " + reason + ")", len(encoded)})
			}
			if event.Kind == "run.finished" {
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("turn did not settle: %v; frames=%+v", ctx.Err(), frames)
		}
	}
	if len(frames) == 0 {
		t.Fatal("the turn published no typed deltas")
	}
	first := frames[:min(len(frames), 10)]
	window := 0
	for _, item := range first {
		window += item.bytes
	}
	if window > 65536 {
		t.Fatalf("R2: first %d frames total %d B, over the 64 KiB gate: %+v", len(first), window, first)
	}
	slices.SortFunc(frames, func(a, b patchFrameSize) int { return b.bytes - a.bytes })
	t.Logf("R1/R2: %d frames, first %d = %d B, turn total = %d B, largest = %s=%d B",
		len(frames), len(first), window, total, frames[0].kind, frames[0].bytes)
	for _, item := range frames {
		t.Logf("  %-30s %4d B", item.kind, item.bytes)
	}
}

func TestPatchScopeKeepsConversationBodiesInsideTheirSubscription(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	for range 2 {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
			t.Fatal(err)
		}
	}
	first, second := core.state.Sessions[0].ID, core.state.Sessions[1].ID
	storeTestMessage(t, core, first, "first viewer's private body")
	storeTestMessage(t, core, second, "second viewer's private body")
	core.mu.Lock()
	if index := core.state.SessionIndex(second); index >= 0 {
		core.state.Sessions[index].Goal = &contracts.SessionGoal{ID: "goal", Objective: "second viewer's goal"}
	}
	core.mu.Unlock()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	firstEvents, err := subscribeFrames(t, core, ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	secondEvents, err := subscribeFrames(t, core, ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	firstEvents.next(t)
	secondEvents.next(t)

	core.mu.Lock()
	core.publishLocked(contracts.Event{Kind: "run.finished", SessionID: second})
	core.mu.Unlock()

	frame := firstEvents.next(t)
	if frame.Patch == nil {
		t.Fatalf("run.finished must publish a typed delta: %+v", frame)
	}
	raw, err := json.Marshal(*frame.Patch)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	if strings.Contains(body, "second viewer's private body") {
		t.Fatalf("another conversation's body leaked into the delta: %s", body)
	}
	if strings.Contains(body, "second viewer's goal") {
		t.Fatalf("another conversation's goal leaked into the delta: %s", body)
	}
	if !strings.Contains(body, "first viewer's private body") {
		t.Fatalf("the subscriber's own conversation is missing from the delta: %s", body)
	}
	other := secondEvents.next(t)
	if other.Patch == nil {
		t.Fatalf("run.finished must publish a typed delta: %+v", other)
	}
	otherRaw, err := json.Marshal(*other.Patch)
	if err != nil {
		t.Fatal(err)
	}
	otherBody := string(otherRaw)
	if !strings.Contains(otherBody, "second viewer's private body") ||
		strings.Contains(string(otherBody), "first viewer's private body") {
		t.Fatalf("the second subscriber did not get its own scope: %s", otherBody)
	}
}

func TestPatchSequenceRebuildsAuthoritativeState(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Both checks passed.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	scope := core.state.Sessions[0].ID
	events, err := subscribeFrames(t, core, ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{
		SessionID: scope, Text: "Check the workspace.", ModelID: "goal/model", ProjectID: state.Projects[0].ID,
	}}); err != nil {
		t.Fatal(err)
	}
	applied := 0
	for done := false; !done; {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Patch != nil:
				if _, err := wire.ApplyPatch(&view, *event.Patch); err != nil {
					t.Fatalf("apply %s delta: %v", event.Kind, err)
				}
				applied++
			case event.Snapshot != nil:
				view = *event.Snapshot
			}
			if event.Kind == "run.finished" {
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("turn did not settle: %v", ctx.Err())
		}
	}
	if applied == 0 {
		t.Fatal("no delta reached the subscriber")
	}
	authoritative, err := core.Snapshot(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if diff := comparePatchView(view, authoritative); diff != "" {
		t.Fatalf("replayed deltas diverge from the authoritative snapshot: %s", diff)
	}
}

func comparePatchView(rebuilt, authoritative contracts.Snapshot) string {
	type comparable struct {
		Sessions []contracts.Session
		Messages map[string][]contracts.Message
		Runs     []contracts.Run
	}
	left, err := json.Marshal(comparable{rebuilt.Sessions, rebuilt.Messages, rebuilt.Runs})
	if err != nil {
		return err.Error()
	}
	right, err := json.Marshal(comparable{authoritative.Sessions, authoritative.Messages, authoritative.Runs})
	if err != nil {
		return err.Error()
	}
	if string(left) == string(right) {
		return ""
	}
	return fmt.Sprintf("rebuilt=%s authoritative=%s", left, right)
}

func TestPublishSelectsOnlyChangedSections(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	<-events
	for range 20 {
		core.mu.Lock()
		core.publishLocked(contracts.Event{Kind: "run.finished"})
		core.mu.Unlock()
		event := <-events
		update, ok := event.Update.(*contracts.Sections)
		if !ok || event.Snapshot != nil || !slices.Equal(update.Domains, changedDomains("run.finished")) || len(update.State.Projects) != 0 || len(update.State.Files) != 0 || len(update.State.Models) != 0 {
			t.Fatalf("unexpected local update %T domains %+v", event.Update, update)
		}
	}
}

type frameStream struct {
	stream  <-chan contracts.Event
	encoder wire.Encoder
}

func subscribeFrames(t *testing.T, core *Engine, ctx context.Context, ids ...string) (*frameStream, error) {
	t.Helper()
	stream, err := core.Subscribe(ctx, ids...)
	if err != nil {
		return nil, err
	}
	return &frameStream{stream: stream}, nil
}

func (s *frameStream) encode(t *testing.T, event contracts.Event) wire.Frame {
	t.Helper()
	frame, err := s.encoder.Encode(event)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func (s *frameStream) next(t *testing.T) wire.Frame {
	t.Helper()
	select {
	case event, ok := <-s.stream:
		if !ok {
			t.Fatal("subscription closed")
		}
		return s.encode(t, event)
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for event")
	}
	return wire.Frame{}
}
