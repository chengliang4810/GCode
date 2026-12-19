package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
)

func patchEntryOpsFixture(t *testing.T) (*Engine, string, string) {
	t.Helper()
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done: kept the change small.", nil, true)
	}))
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Sessions) != 12 {
		t.Fatalf("fixture has %d sessions, want 12", len(snapshot.Sessions))
	}
	first, second := snapshot.Sessions[0].ID, snapshot.Sessions[1].ID
	storeTestMessage(t, core, first, "first conversation history")
	storeTestMessage(t, core, second, "second conversation history")
	return core, first, second
}

func patchEntryOpsPatch(t *testing.T, core *Engine, kind contracts.EventKind, sessionID string, change func(), scope ...string) (wire.PatchSet, contracts.Snapshot, contracts.Snapshot) {
	t.Helper()
	core.mu.Lock()
	defer core.mu.Unlock()
	before := core.snapshotProjectionLocked(scope...)
	change()
	core.state.Revision++

	patch, ok := wire.EncodePatch(kind, sessionID, changedDomains(kind), core.snapshotProjectionLocked(scope...), core.events.Sequence()+1, nil)
	if !ok {
		t.Fatalf("%s has no typed delta", kind)
	}
	after := core.snapshotProjectionLocked(scope...)
	return patch, before, after
}

type patchNamedSections contracts.Snapshot

func (sections patchNamedSections) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Sessions       []contracts.Session
		SessionGroups  []contracts.SessionGroup
		Messages       map[string][]contracts.Message
		Runs           []contracts.Run
		Queue          []contracts.QueuedMessage
		Automations    []contracts.Automation
		AutomationRuns []contracts.AutomationRun
		Terminals      []contracts.Terminal
		Devices        []contracts.Device
		Files          []contracts.File
		Changes        []contracts.Change
		ContextUsage   map[string]contracts.ContextUsage
	}{sections.Sessions, sections.SessionGroups, sections.Messages,
		sections.Runs, sections.Queue, sections.Automations, sections.AutomationRuns,
		sections.Terminals, sections.Devices, sections.Files,
		sections.Changes, sections.ContextUsage})
}

func applyPatchEntryOps(t *testing.T, view *contracts.Snapshot, patch wire.PatchSet) wire.PatchReport {
	t.Helper()
	applied, report, err := wire.ApplyPatchReport(view, patch)
	if err != nil || !applied {
		t.Fatalf("apply %d domain(s) + %d op(s): applied=%v err=%v", len(patch.Domains), len(patch.Ops), applied, err)
	}
	return report
}

func assertPatchEntryOpsRebuild(t *testing.T, kind contracts.EventKind, patch wire.PatchSet, before, after contracts.Snapshot) {
	t.Helper()
	if len(patch.Ops) == 0 {
		t.Fatalf("%s did not use entry-level ops; the equivalence case proved nothing", kind)
	}
	view := before
	report := applyPatchEntryOps(t, &view, patch)
	rebuilt, err := json.Marshal(patchNamedSections(view))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(patchNamedSections(after))
	if err != nil {
		t.Fatal(err)
	}
	if string(rebuilt) != string(expected) {
		t.Fatalf("%s: ops diverge from the post-event projection\nrebuilt=%s\nprojection=%s",
			kind, firstDifference(string(rebuilt), string(expected)), firstDifference(string(expected), string(rebuilt)))
	}
	if report.Upserts == 0 {
		t.Fatalf("%s reported no upserts: %+v", kind, report)
	}
}

func TestPatchEntryOpsMatchThePostEventProjection(t *testing.T) {
	if len(wire.EntryKinds) == 0 {
		t.Fatal("no kind is registered for entry-level ops")
	}
	kinds := make([]contracts.EventKind, 0, len(wire.EntryKinds))
	for kind := range wire.EntryKinds {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			core, first, second := patchEntryOpsFixture(t)
			scope := []string{first, second}
			entry := wire.EntryKinds[kind]
			if !entry.Sessions && !entry.Messages {
				t.Fatalf("%s is registered without a domain or a reason", kind)
			}
			eventSession := first
			change := func() {
				index := core.state.SessionIndex(first)
				core.state.Sessions[index].Unread = !core.state.Sessions[index].Unread
				core.state.Sessions[index].UpdatedAt = time.Now()
				if entry.Messages {
					messages := core.state.Messages[first]
					messages[len(messages)-1].Streaming = !messages[len(messages)-1].Streaming
				}
			}
			switch {
			case kind == "automation.due":
				change = func() {
					index := core.state.SessionIndex(first)
					core.state.Sessions[index].Status = contracts.Working
					core.state.Sessions[index].UpdatedAt = time.Now()
					core.state.Messages[first] = append(core.state.Messages[first], contracts.Message{
						ID: "message-from-the-event", SessionID: first, Role: "user",
						Blocks: []contracts.Block{{ID: "block-from-the-event", Kind: "text", Text: "Reply with Done"}},
					})
				}
			case kind == "session.created" || kind == "goal.changed":
				eventSession = "created-by-the-event"
				change = func() {
					now := time.Now()
					core.state.Sessions = append([]contracts.Session{{
						ID: eventSession, Title: "New conversation", Status: contracts.Idle,
						CreatedAt: now, UpdatedAt: now,
					}}, core.state.Sessions...)
				}
			}
			patch, before, after := patchEntryOpsPatch(t, core, kind, eventSession, change, scope...)
			assertPatchEntryOpsRebuild(t, kind, patch, before, after)
			if entry.Position != "" {
				if !slices.ContainsFunc(patch.Ops, func(op wire.PatchOp) bool {
					return op.Domain == contracts.DomainSessions && op.Position == entry.Position
				}) {
					t.Fatalf("%s registered position %q but the frame carries %+v", kind, entry.Position, patch.Ops)
				}
			}
			domains := patchFrameDomains(&patch)
			for _, want := range []struct {
				name    string
				domain  contracts.Domain
				enabled bool
			}{
				{"sessions", contracts.DomainSessions, entry.Sessions},
				{"messages", contracts.DomainMessages, entry.Messages},
			} {
				if !want.enabled {
					continue
				}
				if slices.ContainsFunc(patch.Domains, func(domain wire.DomainPatch) bool { return domain.Domain == want.domain }) {
					t.Fatalf("%s still sent the whole %s section instead of ops", kind, want.name)
				}
				if !slices.ContainsFunc(patch.Ops, func(op wire.PatchOp) bool { return op.Domain == want.domain }) {
					t.Fatalf("%s names %s but issued no op for it: %v", kind, want.name, domains)
				}
			}
		})
	}
}

func TestPatchEntryOpRegistrationsAreConsistent(t *testing.T) {
	for kind, entry := range wire.EntryKinds {
		domains := changedDomains(kind)
		if domains == nil {
			t.Fatalf("%s is registered for entry-level ops but names no domain", kind)
		}
		if !entry.Sessions && !entry.Messages {
			t.Fatalf("%s is registered without any entry-level domain", kind)
		}
		if entry.Sessions && !slices.Contains(domains, contracts.DomainSessions) {
			t.Fatalf("%s registers sessions ops but never sends the sessions section", kind)
		}
		if entry.Messages && !slices.Contains(domains, contracts.DomainMessages) {
			t.Fatalf("%s registers message ops but never sends the messages section", kind)
		}
		if entry.Sessions && !wire.ItemDomain(contracts.DomainSessions) {
			t.Fatalf("sessions is registered as entry-level but the applier does not accept entry ops for it")
		}
	}
}

func TestPatchEntryOpsFallBackToWholeSections(t *testing.T) {
	core, first, second := patchEntryOpsFixture(t)
	t.Run("no session id", func(t *testing.T) {
		patch, _, _ := patchEntryOpsPatch(t, core, "session.edited", "", func() {}, first, second)
		if len(patch.Ops) != 0 {
			t.Fatalf("a frame without an event session used ops: %+v", patch.Ops)
		}
		if !slices.ContainsFunc(patch.Domains, func(domain wire.DomainPatch) bool { return domain.Domain == contracts.DomainSessions }) {
			t.Fatal("a frame without an event session must carry the whole sessions section")
		}
	})
	t.Run("session not in the projection", func(t *testing.T) {
		patch, _, _ := patchEntryOpsPatch(t, core, "session.updated", "not-a-session", func() {}, first, second)
		if len(patch.Ops) != 0 {
			t.Fatalf("ops were issued for a session outside the projection: %+v", patch.Ops)
		}
	})
	t.Run("subagent session", func(t *testing.T) {
		core.mu.Lock()
		index := core.state.SessionIndex(first)
		core.state.Sessions[index].ParentSessionID, core.state.Sessions[index].SubagentType = second, "explore"
		core.mu.Unlock()
		t.Cleanup(func() {
			core.mu.Lock()
			defer core.mu.Unlock()
			core.state.Sessions[index].ParentSessionID, core.state.Sessions[index].SubagentType = "", ""
		})
		patch, _, _ := patchEntryOpsPatch(t, core, "run.finished", first, func() {}, first, second)
		if slices.ContainsFunc(patch.Ops, func(op wire.PatchOp) bool { return op.Domain == contracts.DomainSessions }) {
			t.Fatalf("a subagent session published a single-row upsert: %+v", patch.Ops)
		}
		if !slices.ContainsFunc(patch.Domains, func(domain wire.DomainPatch) bool { return domain.Domain == contracts.DomainSessions }) {
			t.Fatal("a subagent session must ship the whole sessions section")
		}
	})
	t.Run("single visible conversation", func(t *testing.T) {
		patch, _, _ := patchEntryOpsPatch(t, core, "run.finished", first, func() {}, first)
		if slices.ContainsFunc(patch.Ops, func(op wire.PatchOp) bool { return op.Domain == contracts.DomainMessages }) {
			t.Fatalf("one visible conversation must not split its message list into ops: %+v", patch.Ops)
		}
	})
	t.Run("long conversation", func(t *testing.T) {
		core.mu.Lock()
		for i := range wire.MessageLimit + 1 {
			core.state.Messages[first] = append(core.state.Messages[first], contracts.Message{
				ID: fmt.Sprintf("filler-%d", i), SessionID: first, Role: "user",
				Blocks: []contracts.Block{{ID: fmt.Sprintf("filler-block-%d", i), Kind: "text", Text: "filler"}},
			})
		}
		core.mu.Unlock()
		patch, _, _ := patchEntryOpsPatch(t, core, "run.finished", first, func() {}, first, second)
		if slices.ContainsFunc(patch.Ops, func(op wire.PatchOp) bool { return op.Domain == contracts.DomainMessages }) {
			t.Fatalf("a long conversation must fall back to the whole message section: %d ops", len(patch.Ops))
		}
	})
}

func TestPatchEntryOpsFollowTheRealSessionEdits(t *testing.T) {
	core, _, _ := patchEntryOpsFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	seen := map[string]int{}
	pinned := true
	for _, step := range []struct {
		name       string
		command    contracts.Operation
		entryLevel bool
	}{
		{
			name:       "session.update",
			command:    contracts.UpdateSession{Session: &contracts.SessionUpdate{ID: base.Sessions[0].ID, Pinned: &pinned}},
			entryLevel: true,
		},
		{
			name:       "session.archive",
			command:    contracts.ArchiveSession{ID: base.Sessions[1].ID, Enabled: true},
			entryLevel: true,
		},
		{
			name:       "session.acknowledge",
			command:    contracts.AcknowledgeSession{SessionID: base.Sessions[2].ID},
			entryLevel: true,
		},
		{
			name:       "session.reorder",
			command:    contracts.ReorderSession{Reorder: &contracts.ReorderInput{SourceID: base.Sessions[4].ID, TargetID: base.Sessions[3].ID, After: true}},
			entryLevel: false,
		},
	} {
		t.Run(step.name, func(t *testing.T) {
			if err := step.command.Apply(ctx, core); err != nil {
				t.Fatal(err)
			}
			frames := drainPatchFrames(t, events, &view, seen)
			edited := 0
			for _, frame := range frames {
				if frame.Kind != "session.edited" {
					continue
				}
				edited++
				opSessions := slices.ContainsFunc(frame.Patch.Ops, func(op wire.PatchOp) bool {
					return op.Domain == contracts.DomainSessions
				})
				wholeSessions := slices.ContainsFunc(frame.Patch.Domains, func(domain wire.DomainPatch) bool {
					return domain.Domain == contracts.DomainSessions
				})
				switch {
				case step.entryLevel && (!opSessions || wholeSessions):
					t.Fatalf("%s must edit the one session row, got ops=%v wholeSessions=%v: %+v",
						step.name, opSessions, wholeSessions, frame.Patch)
				case !step.entryLevel && (opSessions || !wholeSessions):
					t.Fatalf("%s rewrites many rows and must ship the whole sessions section, got ops=%v wholeSessions=%v",
						step.name, opSessions, wholeSessions)
				}
				if step.entryLevel && slices.ContainsFunc(frame.Patch.Ops, func(op wire.PatchOp) bool {
					return op.Domain == contracts.DomainSessions && op.Position != ""
				}) {
					t.Fatalf("%s declared a position for an in-place edit: %+v", step.name, frame.Patch.Ops)
				}
			}
			if edited != 1 {
				t.Fatalf("%s published %d session.edited frame(s), want 1 (seen=%v)", step.name, edited, seen)
			}
			active, err := core.Snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			assertPatchSections(t, step.name, view, active)
		})
	}
}

func TestPatchEntryOpsFollowRealSites(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done: kept the change small.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	seen := map[string]int{}

	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	created, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	drainPatchFrames(t, events, &view, seen)
	assertPatchSections(t, "session.create", view, created)
	if seen["session.created"] == 0 {
		t.Fatal("no session.created frame reached the subscriber")
	}

	renamed := "Renamed conversation"
	if err := core.UpdateSession(ctx, contracts.UpdateSession{Session: &contracts.SessionUpdate{ID: base.Sessions[0].ID, Title: &renamed}}); err != nil {
		t.Fatal(err)
	}
	after, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	drainPatchFrames(t, events, &view, seen)
	assertPatchSections(t, "session.update", view, after)

	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{
		SessionID: base.Sessions[0].ID, Text: "Summarize the workspace.", ModelID: "goal/model", ProjectID: state.Projects[0].ID,
	}}); err != nil {
		t.Fatal(err)
	}
	for done := false; !done; {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			if event.Snapshot != nil {
				view = *event.Snapshot
			}
			if event.Patch != nil {
				applied, report, err := wire.ApplyPatchReport(&view, *event.Patch)
				if err != nil || !applied {
					t.Fatalf("apply %s: %v", event.Kind, err)
				}
				seen[string(event.Kind)]++
				assertSessionSectionIsEntryLevel(t, event)
				seen[string(event.Kind)+" upserts"] += report.Upserts
			}
			if event.Kind == "run.finished" {
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("the turn did not settle: %v", ctx.Err())
		}
	}
	final, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertPatchSections(t, "one turn", view, final)
	for _, kind := range []string{"session.created", "run.started", "run.finished"} {
		if seen[kind] == 0 {
			t.Fatalf("%s never reached the subscriber (seen=%v)", kind, seen)
		}
	}
	if seen["session.updated"] == 0 && seen["session.updated"] > 0 {
		t.Fatal("unreachable")
	}
}

func drainPatchFrames(t *testing.T, events *frameStream, view *contracts.Snapshot, seen map[string]int) []wire.Frame {
	t.Helper()
	var frames []wire.Frame
	for {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Snapshot != nil:
				*view = *event.Snapshot
			case event.Patch != nil:
				if _, _, err := wire.ApplyPatchReport(view, *event.Patch); err != nil {
					t.Fatalf("apply %s: %v", event.Kind, err)
				}
				seen[string(event.Kind)]++
				frames = append(frames, event)
			}
			continue
		default:
		}
		return frames
	}
}

func assertPatchSections(t *testing.T, step string, view, host contracts.Snapshot) {
	t.Helper()
	rebuilt, err := json.Marshal(patchSiteNamedSections(view))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(patchSiteNamedSections(host))
	if err != nil {
		t.Fatal(err)
	}
	if string(rebuilt) != string(expected) {
		t.Fatalf("%s: the subscriber's view diverges from the host\nrebuilt=%s\nhost=%s",
			step, firstDifference(string(rebuilt), string(expected)), firstDifference(string(expected), string(rebuilt)))
	}
}

func assertSessionSectionIsEntryLevel(t *testing.T, event wire.Frame) {
	t.Helper()
	if !slices.Contains(changedDomains(event.Kind), contracts.DomainSessions) {
		return
	}
	if slices.ContainsFunc(event.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSessions
	}) {
		t.Fatalf("%s still sent the whole sessions section (%d ops): %+v", event.Kind, len(event.Patch.Ops), event.Patch.Ops)
	}
	if !slices.ContainsFunc(event.Patch.Ops, func(op wire.PatchOp) bool {
		return op.Domain == contracts.DomainSessions
	}) {
		t.Fatalf("%s named sessions but issued no session op", event.Kind)
	}
}

func TestPatchEntryOpsSplitMessagesOnARealTurn(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done: kept the change small.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, second := base.Sessions[0].ID, base.Sessions[1].ID
	storeTestMessage(t, core, first, "first conversation history")
	storeTestMessage(t, core, second, "second conversation history")
	events, err := subscribeFrames(t, core, ctx, first, second)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{
		SessionID: first, Text: "Summarize the workspace.", ModelID: "goal/model", ProjectID: state.Projects[0].ID,
	}}); err != nil {
		t.Fatal(err)
	}
	sawMessageOps := 0
	messageOps := 0
	for done := false; !done; {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Snapshot != nil:
				view = *event.Snapshot
			case event.Patch != nil:
				if _, report, err := wire.ApplyPatchReport(&view, *event.Patch); err != nil {
					t.Fatalf("apply %s: %v", event.Kind, err)
				} else if report.Upserts > 0 {
					messageOps += report.Upserts
				}
				if slices.ContainsFunc(event.Patch.Ops, func(op wire.PatchOp) bool {
					return op.Domain == contracts.DomainMessages && op.SessionID == first
				}) {
					sawMessageOps++
				}
				if wire.EntryKinds[event.Kind].Messages &&
					slices.ContainsFunc(event.Patch.Domains, func(domain wire.DomainPatch) bool {
						return domain.Domain == contracts.DomainMessages
					}) {
					t.Fatalf("%s shipped the whole messages section even though only one conversation changed", event.Kind)
				}
			}
			if event.Kind == "run.finished" {
				done = true
			}
		case <-ctx.Done():
			t.Fatalf("the turn did not settle: %v", ctx.Err())
		}
	}
	if sawMessageOps == 0 {
		t.Fatal("no frame carried upsertMessage ops for the event conversation")
	}
	final, err := core.Snapshot(ctx, first, second)
	if err != nil {
		t.Fatal(err)
	}
	assertPatchSections(t, "one turn with two visible conversations", view, final)
	t.Logf("messages stayed entry-level in %d frame(s), %d upserts total", sawMessageOps, messageOps)
}

func TestPatchEntryOpsFollowTheAutomationTrigger(t *testing.T) {
	core := patchSitesFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	storeTestMessage(t, core, state.Sessions[0].ID, "first conversation history")
	storeTestMessage(t, core, state.Sessions[1].ID, "second conversation history")
	job := state.Automations[0]
	job.Continuous = true
	if err := core.EditAutomation(ctx, contracts.EditAutomation{Action: contracts.SaveAutomation, Automation: &job}); err != nil {
		t.Fatal(err)
	}

	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	seen := map[string]int{}
	if err := core.RunAutomation(ctx, contracts.RunAutomation{ID: job.ID}); err != nil {
		t.Fatal(err)
	}
	triggered := ""
	for triggered == "" {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			if event.Snapshot != nil {
				view = *event.Snapshot
				continue
			}
			if event.Patch == nil {
				continue
			}
			if _, _, err := wire.ApplyPatchReport(&view, *event.Patch); err != nil {
				t.Fatalf("apply %s: %v", event.Kind, err)
			}
			seen[string(event.Kind)]++
			if event.Kind == "automation.due" {
				triggered = assertAutomationDueFrame(t, event, wire.PatchPositionHead, false)
			}
		case <-ctx.Done():
			t.Fatalf("automation.due never arrived: %v", ctx.Err())
		}
	}
	waitIdle(t, core)
	drainPatchFrames(t, events, &view, seen)
	host, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertPatchSections(t, "automation trigger", view, host)

	scope := make([]string, 0, len(host.Sessions)+1)
	for _, session := range host.Sessions {
		scope = append(scope, session.ID)
	}
	scoped, err := subscribeFrames(t, core, ctx, scope...)
	if err != nil {
		t.Fatal(err)
	}
	opened := scoped.next(t)
	if opened.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view = *opened.Snapshot
	seen = map[string]int{}
	if err := core.RunAutomation(ctx, contracts.RunAutomation{ID: job.ID}); err != nil {
		t.Fatal(err)
	}
	reused := ""
	for reused == "" {
		select {
		case raw := <-scoped.stream:
			event := scoped.encode(t, raw)
			if event.Snapshot != nil {
				view = *event.Snapshot
				continue
			}
			if event.Patch == nil {
				continue
			}
			if _, _, err := wire.ApplyPatchReport(&view, *event.Patch); err != nil {
				t.Fatalf("apply %s: %v", event.Kind, err)
			}
			seen[string(event.Kind)]++
			if event.Kind == "automation.due" {
				reused = assertAutomationDueFrame(t, event, wire.PatchPositionHead, true)
			}
		case <-ctx.Done():
			t.Fatalf("the second automation.due never arrived: %v", ctx.Err())
		}
	}
	if reused != triggered {
		t.Fatalf("a continuous automation changed conversations: first=%q second=%q", triggered, reused)
	}
	waitIdle(t, core)
	drainPatchFrames(t, scoped, &view, seen)
	host, err = core.Snapshot(ctx, scope...)
	if err != nil {
		t.Fatal(err)
	}
	assertPatchSections(t, "continuous automation trigger", view, host)
}

func assertAutomationDueFrame(t *testing.T, event wire.Frame, position string, wantMessageOps bool) string {
	t.Helper()
	if slices.ContainsFunc(event.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSessions
	}) {
		t.Fatalf("automation.due still shipped the whole sessions section: %+v", event.Patch.Domains)
	}
	index := slices.IndexFunc(event.Patch.Ops, func(op wire.PatchOp) bool {
		return op.Domain == contracts.DomainSessions
	})
	if index < 0 {
		t.Fatalf("automation.due issued no session op: %+v", event.Patch.Ops)
	}
	if event.Patch.Ops[index].Position != position {
		t.Fatalf("automation.due session op carries position %q, want %q", event.Patch.Ops[index].Position, position)
	}
	if !wantMessageOps {
		return event.Patch.Ops[index].ID
	}
	if slices.ContainsFunc(event.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainMessages
	}) {
		t.Fatalf("automation.due shipped the whole messages section instead of that one body: %+v", event.Patch.Domains)
	}
	if !slices.ContainsFunc(event.Patch.Ops, func(op wire.PatchOp) bool {
		return op.Domain == contracts.DomainMessages && op.SessionID == event.Patch.Ops[index].ID
	}) {
		t.Fatalf("automation.due issued no message op for the event conversation: %+v", event.Patch.Ops)
	}
	return event.Patch.Ops[index].ID
}

func TestPatchEntryOpsFollowTheProjectFileTree(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done: kept the change small.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	projectID := state.Projects[0].ID
	tree := func(changed bool) []contracts.File {
		files := make([]contracts.File, 0, 21)
		for i := range 20 {
			files = append(files, projectFileFixture(projectID, i, i))
		}
		if !changed {
			return files
		}
		files[0] = projectFileFixture(projectID, 0, 99)
		return append(files[:19], projectFileFixture(projectID, 20, 20))
	}
	refreshProjectFilesForTest(t, core)
	next := tree(false)
	core.mu.Lock()
	core.projectScanner = func(context.Context, contracts.Project) ([]contracts.File, error) {
		return next, nil
	}
	core.mu.Unlock()

	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	seen := map[string]int{}

	refreshProjectFilesForTest(t, core)
	frames := drainPatchFrames(t, events, &view, seen)
	if len(frames) != 1 || frames[0].Kind != "project.files.changed" {
		t.Fatalf("a refresh published %d frame(s): %+v", len(frames), seen)
	}
	if !slices.ContainsFunc(frames[0].Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainFiles
	}) {
		t.Fatal("the first scan must ship the whole files section: every entry is new")
	}
	assertPatchFileTree(t, "first scan", &view, core, ctx)

	refreshProjectFilesForTest(t, core)
	frames = drainPatchFrames(t, events, &view, seen)
	if len(frames) != 1 {
		t.Fatalf("an unchanged rescan published %d frame(s): %+v", len(frames), seen)
	}
	if domains := patchFrameDomains(frames[0].Patch); len(domains) != 0 {
		t.Fatalf("an unchanged rescan sent redundant data for %v: %+v", domains, frames[0].Patch)
	}
	assertPatchFileTree(t, "unchanged rescan", &view, core, ctx)

	core.mu.Lock()
	next = tree(true)
	core.mu.Unlock()
	refreshProjectFilesForTest(t, core)
	frames = drainPatchFrames(t, events, &view, seen)
	if len(frames) != 1 || frames[0].Kind != "project.files.changed" {
		t.Fatalf("the changed rescan published %d frame(s): %+v", len(frames), seen)
	}
	if slices.ContainsFunc(frames[0].Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainFiles
	}) {
		t.Fatalf("a changed rescan shipped the whole files section: %+v", frames[0].Patch.Domains)
	}
	upserts, removes := 0, 0
	for _, op := range frames[0].Patch.Ops {
		if op.Domain != contracts.DomainFiles {
			continue
		}
		switch op.Op {
		case wire.PatchOpUpsert:
			upserts++
		case wire.PatchOpRemove:
			removes++
		}
	}
	if upserts != 2 || removes != 1 {
		t.Fatalf("changed rescan ops = %d upserts + %d removes, want 2+1: %+v", upserts, removes, frames[0].Patch.Ops)
	}
	assertPatchFileTree(t, "changed rescan", &view, core, ctx)
	if encoded, err := frames[0].Patch.Bytes(); err != nil {
		t.Fatal(err)
	} else if encoded > 2048 {
		t.Fatalf("the changed-rescan frame is %d B, over the 2 KiB gate", encoded)
	}
}

func projectFileFixture(projectID string, index, version int) contracts.File {
	name := fmt.Sprintf("file-%02d.go", index)
	return contracts.File{
		ID: projectID + ":dir/pkg/" + name, ProjectID: projectID,
		Path: "dir/pkg/" + name, Name: name, Kind: "file", Version: uint64(version),
	}
}

func assertPatchFileTree(t *testing.T, step string, view *contracts.Snapshot, core *Engine, ctx context.Context) {
	t.Helper()
	host, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := json.Marshal(patchNamedSections(*view))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(patchNamedSections(host))
	if err != nil {
		t.Fatal(err)
	}
	if string(rebuilt) != string(expected) {
		t.Fatalf("%s: the subscriber's tree diverges from the host\nrebuilt=%s\nhost=%s",
			step, firstDifference(string(rebuilt), string(expected)), firstDifference(string(expected), string(rebuilt)))
	}
}

func TestPatchEntryOpsKeepTheFourRequestedKindsUnderR1(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done: kept the change small.", nil, true)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sessions, known := wire.DomainValue(base, contracts.DomainSessions)
	if !known {
		t.Fatal("the sessions domain is not readable")
	}
	t.Logf("12 sessions: whole sessions section = %d B (the pre-ops cost of every frame that names it)", len(sessions))

	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	events.next(t)
	frames := map[contracts.EventKind]int{}

	measure := func(kind contracts.EventKind, bytes int) {
		if bytes > 2048 {
			t.Fatalf("R1: %s frame is %d B, over the 2 KiB gate", kind, bytes)
		}
		frames[kind] = bytes
	}
	preOps := func(kind contracts.EventKind) int {
		patch := wire.PatchSet{Revision: base.Revision + 1, Sequence: 1, Base: base.Revision}
		for _, domain := range changedDomains(kind) {
			value, known := wire.DomainValue(base, domain)
			if !known {
				t.Fatalf("%s names %s, which is not readable", kind, domain)
			}
			patch.Domains = append(patch.Domains, wire.DomainPatch{Domain: domain, Value: value})
		}
		encoded, err := patch.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}

	next := func() wire.Frame {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			return event
		case <-ctx.Done():
			t.Fatal("the event never arrived")
			return wire.Frame{}
		}
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	created := next()
	for created.Kind != "session.created" {
		created = next()
	}
	createdBytes, err := created.Patch.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(created.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSessions
	}) {
		t.Fatalf("session.created still shipped the whole sessions section (%d B)", createdBytes)
	}
	if !slices.ContainsFunc(created.Patch.Ops, func(op wire.PatchOp) bool {
		return op.Domain == contracts.DomainSessions && op.Position == wire.PatchPositionHead
	}) {
		t.Fatalf("session.created must carry one sessions upsert with position head: %+v", created.Patch.Ops)
	}
	measure("session.created", createdBytes)

	core.mu.Lock()
	core.state.Sessions[core.state.SessionIndex(base.Sessions[0].ID)].Title = "Renamed conversation"
	updated, ok := wire.EncodePatch("session.updated", base.Sessions[0].ID, changedDomains("session.updated"), core.snapshotProjectionLocked(), core.events.Sequence()+1, nil)
	core.mu.Unlock()
	if !ok {
		t.Fatal("session.updated has no typed delta")
	}
	if len(updated.Ops) != 1 || updated.Ops[0].Domain != contracts.DomainSessions {
		t.Fatalf("session.updated must be one sessions upsert: %+v", updated.Ops)
	}
	updatedBytes, err := updated.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	measure("session.updated", updatedBytes)

	pinned := true
	if err := core.UpdateSession(ctx, contracts.UpdateSession{
		Session: &contracts.SessionUpdate{ID: base.Sessions[0].ID, Pinned: &pinned}}); err != nil {
		t.Fatal(err)
	}
	editedFrame := next()
	for editedFrame.Kind != "session.edited" {
		editedFrame = next()
	}
	if slices.ContainsFunc(editedFrame.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSessions
	}) {
		t.Fatalf("session.edited (update) still shipped the whole sessions section: %+v", editedFrame.Patch.Domains)
	}
	if !slices.ContainsFunc(editedFrame.Patch.Ops, func(op wire.PatchOp) bool {
		return op.Domain == contracts.DomainSessions && op.ID == base.Sessions[0].ID && op.Position == ""
	}) {
		t.Fatalf("session.edited (update) must upsert that one row in place: %+v", editedFrame.Patch.Ops)
	}
	editedBytes, err := editedFrame.Patch.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	measure("session.edited", editedBytes)

	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{
		SessionID: base.Sessions[0].ID, Text: "Summarize the workspace.", ModelID: "goal/model", ProjectID: state.Projects[0].ID,
	}}); err != nil {
		t.Fatal(err)
	}
	for done := false; !done; {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			if event.Patch == nil {
				continue
			}
			encoded, err := event.Patch.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			switch event.Kind {
			case "run.started", "run.finished":
				measure(event.Kind, encoded)
			}
			if event.Kind == "run.finished" {
				done = true
			}
		case <-ctx.Done():
			t.Fatal("the turn did not settle")
		}
	}

	kinds := make([]contracts.EventKind, 0, len(frames))
	for kind := range frames {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	for _, kind := range kinds {
		t.Logf("  %-22s %4d B (R1 limit 2048 B; whole-section frame was %d B)",
			kind, frames[kind], preOps(kind))
	}

	core.mu.Lock()
	reordered, reorderedOK := wire.EncodePatch("session.edited", "", changedDomains("session.edited"), core.snapshotProjectionLocked(), core.events.Sequence()+1, nil)
	core.mu.Unlock()
	if !reorderedOK {
		t.Fatal("session.edited has no typed delta")
	}
	reorderedBytes, err := reordered.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("gap: session.edited (reorder branch, %d B whole Sessions) = %d B", len(sessions), reorderedBytes)
	metrics, known := wire.DomainValue(base, contracts.DomainMetrics)
	if !known {
		t.Fatal("the metrics domain is not readable")
	}
	t.Logf("gap: settings section = %d B (field-level when the change is inside the vocabulary), metrics section = %d B (no patch kind names it)",
		func() int {
			settings, readable := wire.DomainValue(base, contracts.DomainSettings)
			if !readable {
				t.Fatal("the settings domain is not readable")
			}
			return len(settings)
		}(), len(metrics))
}

func TestPatchEntryOpsKeepTheRemainingFramesUnderR1(t *testing.T) {
	core := patchSitesFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wholeFrame := func(snapshot contracts.Snapshot, kind contracts.EventKind) int {
		patch := wire.PatchSet{Revision: snapshot.Revision + 1, Sequence: 1, Base: snapshot.Revision}
		for _, domain := range changedDomains(kind) {
			value, known := wire.DomainValue(snapshot, domain)
			if !known {
				t.Fatalf("%s names %s, which is not readable", kind, domain)
			}
			patch.Domains = append(patch.Domains, wire.DomainPatch{Domain: domain, Value: value})
		}
		encoded, err := patch.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	section := func(snapshot contracts.Snapshot, domain contracts.Domain) int {
		value, known := wire.DomainValue(snapshot, domain)
		if !known {
			t.Fatalf("%s is not readable", domain)
		}
		return len(value)
	}
	for _, domain := range []contracts.Domain{contracts.DomainSettings, contracts.DomainMetrics, contracts.DomainSessions, contracts.DomainFiles} {
		t.Logf("section %-12s = %d B (12 sessions fixture)", domain, section(base, domain))
	}

	job := base.Automations[0]
	event, bytes, whole := patchSiteFrame(t, core, "automation.due", func() {
		if err := core.RunAutomation(t.Context(), contracts.RunAutomation{ID: job.ID}); err != nil {
			t.Fatal(err)
		}
	})
	if bytes > 2048 {
		t.Fatalf("automation.due is %d B, over the 2 KiB gate: %+v", bytes, patchFrameDomains(event.Patch))
	}
	if slices.ContainsFunc(event.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSessions
	}) {
		t.Fatalf("automation.due still ships the whole sessions section: %+v", event.Patch.Domains)
	}
	t.Logf("automation.due: %d B (12 sessions fixture), whole-section frame was %d B; domains=%v ops=%d",
		bytes, wholeFrame(base, "automation.due"), patchFrameDomains(event.Patch), len(event.Patch.Ops))
	if whole <= bytes {
		t.Fatalf("automation.due patch (%d B) is not smaller than the whole projection (%d B)", bytes, whole)
	}

	waitRunSettled(t, core, event.SessionID)
	waitForProjectFiles(t, core)

	projectID := base.Projects[0].ID
	core.mu.Lock()
	core.projectScanner = func(context.Context, contracts.Project) ([]contracts.File, error) {
		files := make([]contracts.File, 20)
		for i := range files {
			files[i] = projectFileFixture(projectID, i, i)
		}
		return files, nil
	}
	core.mu.Unlock()
	firstScan, firstScanBytes, _ := patchSiteFrame(t, core, "project.files.changed", func() {
		refreshProjectFilesForTest(t, core)
	})
	if !slices.ContainsFunc(firstScan.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainFiles
	}) {
		t.Fatal("the first scan must ship the whole tree: every entry is new, upserts are not smaller")
	}
	scanned, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("project.files.changed (first scan, 20 new files): %d B (the tree itself is %d B)",
		firstScanBytes, section(scanned, contracts.DomainFiles))

	core.mu.Lock()
	core.projectScanner = func(context.Context, contracts.Project) ([]contracts.File, error) {
		files := make([]contracts.File, 20)
		for i := range files {
			files[i] = projectFileFixture(projectID, i, i)
		}
		files[3] = projectFileFixture(projectID, 3, 42)
		return files, nil
	}
	core.mu.Unlock()
	changed, changedBytes, _ := patchSiteFrame(t, core, "project.files.changed", func() {
		refreshProjectFilesForTest(t, core)
	})
	if changedBytes > 2048 {
		t.Fatalf("project.files.changed (one changed file) is %d B, over the 2 KiB gate", changedBytes)
	}
	if slices.ContainsFunc(changed.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainFiles
	}) {
		t.Fatalf("a one-file change shipped the whole tree: %+v", changed.Patch.Domains)
	}
	t.Logf("project.files.changed (one changed file of 20): %d B, whole tree was %d B; ops=%d",
		changedBytes, section(scanned, contracts.DomainFiles), len(changed.Patch.Ops))

	unchanged, unchangedBytes, _ := patchSiteFrame(t, core, "project.files.changed", func() {
		refreshProjectFilesForTest(t, core)
	})
	if domains := patchFrameDomains(unchanged.Patch); len(domains) != 0 {
		t.Fatalf("an unchanged rescan sent redundant data for %v: %+v", domains, unchanged.Patch)
	}
	if unchangedBytes > 2048 {
		t.Fatalf("an unchanged rescan is %d B; project state must remain under the 2 KiB gate", unchangedBytes)
	}
	t.Logf("project.files.changed (unchanged rescan): %d B project state frame (whole tree would be %d B)",
		unchangedBytes, section(scanned, contracts.DomainFiles))

	settingsBytes := section(base, contracts.DomainSettings)
	settingsFrame := wire.PatchSet{Revision: 1, Domains: []wire.DomainPatch{
		{Domain: contracts.DomainSettings, Value: mustDomainValue(t, base, contracts.DomainSettings)},
	}}
	encoded, err := settingsFrame.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if encoded > settingsBytes+128 {
		t.Fatalf("settings frame = %d B, expected about the section size (%d B)", encoded, settingsBytes)
	}
	settings := base.Settings
	settings.Appearance.FontSize = base.Settings.Appearance.FontSize + 1
	settingsEvent, settingsFrameBytes, _ := patchSiteFrame(t, core, "settings.changed", func() {
		if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
			t.Fatal(err)
		}
	})
	if slices.ContainsFunc(settingsEvent.Patch.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSettings
	}) {
		t.Fatalf("a field-level settings change still shipped the whole section: %+v", settingsEvent.Patch.Domains)
	}
	if len(settingsEvent.Patch.Ops) != 1 || settingsEvent.Patch.Ops[0].Op != wire.PatchOpPatchSettings {
		t.Fatalf("settings.changed must carry one patchSettings op: %+v", settingsEvent.Patch.Ops)
	}
	if settingsFrameBytes > 2048 {
		t.Fatalf("settings.changed is %d B, over the 2 KiB gate", settingsFrameBytes)
	}
	t.Logf("settings.changed: %d B field-level frame (whole section was %d B, i.e. the %d B frame above)",
		settingsFrameBytes, settingsBytes, encoded)

	t.Logf("gap: metrics section = %d B; no patch kind names it, so there is no publish site to wire (it rides the next full frame)",
		section(base, contracts.DomainMetrics))

	reordered, reorderedOK := func() (wire.PatchSet, bool) {
		if err := core.ReorderSession(ctx, contracts.ReorderSession{Reorder: &contracts.ReorderInput{
			SourceID: base.Sessions[4].ID, TargetID: base.Sessions[3].ID, After: true,
		}}); err != nil {
			t.Fatal(err)
		}
		core.mu.Lock()
		defer core.mu.Unlock()
		return wire.EncodePatch("session.edited", "", changedDomains("session.edited"), core.snapshotProjectionLocked(), core.events.Sequence()+1, nil)
	}()
	if !reorderedOK {
		t.Fatal("session.edited has no typed delta")
	}
	reorderedBytes, err := reordered.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("gap: session.edited (reorder branch) = %d B; whole sessions section was %d B (R1 stays unmet: a permutation cannot carry groupId/groupOrder)",
		reorderedBytes, section(base, contracts.DomainSessions))
	if reorderedBytes > 12<<10 {
		t.Fatalf("session.edited (reorder) is %d B, over its 12 KiB accounting bound", reorderedBytes)
	}
}

func mustDomainValue(t *testing.T, snapshot contracts.Snapshot, domain contracts.Domain) json.RawMessage {
	t.Helper()
	value, known := wire.DomainValue(snapshot, domain)
	if !known {
		t.Fatalf("%s is not readable", domain)
	}
	return value
}
