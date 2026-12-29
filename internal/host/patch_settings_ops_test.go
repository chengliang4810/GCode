package host

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
)

func wholeDomainFrameBytes(t *testing.T, snapshot contracts.Snapshot, kind contracts.EventKind) int {
	t.Helper()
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

func TestPatchSettingsFrameCarriesOnlyTheChangedFields(t *testing.T) {
	core := patchSitesFixture(t)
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

	updated := base.Settings
	updated.Appearance.FontSize = base.Settings.Appearance.FontSize + 2
	updated.Appearance.ReduceMotion = !base.Settings.Appearance.ReduceMotion
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &updated}); err != nil {
		t.Fatal(err)
	}
	frames := drainPatchFrames(t, events, &view, map[string]int{})
	if len(frames) != 1 || frames[0].Kind != "settings.changed" {
		t.Fatalf("settings.update published %d frame(s): %+v", len(frames), frames)
	}
	frame := frames[0].Patch
	if slices.ContainsFunc(frame.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSettings
	}) {
		t.Fatalf("settings.changed shipped the whole 4 KB settings object: %+v", frame.Domains)
	}
	if len(frame.Ops) != 1 || frame.Ops[0].Op != wire.PatchOpPatchSettings {
		t.Fatalf("settings.changed must carry one patchSettings op: %+v", frame.Ops)
	}
	var fields map[string]any
	if err := json.Unmarshal(frame.Ops[0].Value, &fields); err != nil {
		t.Fatal(err)
	}
	want := []string{"appearance.fontSize", "appearance.reduceMotion", "revision"}
	got := make([]string, 0, len(fields))
	for path := range fields {
		got = append(got, path)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("patchSettings carried %v, want exactly the changed fields %v", got, want)
	}

	encoded, err := frame.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	before := wholeDomainFrameBytes(t, base, "settings.changed")
	t.Logf("settings.changed: %d B field-level patch (was %d B whole section; R1 limit 2048 B)", encoded, before)
	if encoded > 2048 {
		t.Fatalf("settings.changed is %d B, over the 2 KiB gate", encoded)
	}

	after, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertPatchSections(t, "settings.update", view, after)
}

func TestPatchSettingsFallsBackOutsideTheFieldVocabulary(t *testing.T) {
	core := patchSitesFixture(t)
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

	updated := base.Settings
	updated.ShowIcons = !base.Settings.ShowIcons
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &updated}); err != nil {
		t.Fatal(err)
	}
	frames := drainPatchFrames(t, events, &view, map[string]int{})
	if len(frames) != 1 || frames[0].Kind != "settings.changed" {
		t.Fatalf("settings.update published %d frame(s): %+v", len(frames), frames)
	}
	frame := frames[0].Patch
	if !slices.ContainsFunc(frame.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSettings
	}) {
		t.Fatalf("a field outside the vocabulary must ship the whole settings section: %+v", frame)
	}
	if len(frame.Ops) != 0 {
		t.Fatalf("the fallback frame still carried ops: %+v", frame.Ops)
	}
	encoded, err := frame.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	whole := 0
	if initial.Snapshot != nil {
		projected, err := json.Marshal(*initial.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		whole = len(projected)
	}
	t.Logf("settings.changed (field outside the patchSettings vocabulary): %d B whole section (whole projection %d B)", encoded, whole)
	if encoded >= whole {
		t.Fatalf("the fallback frame (%d B) is not smaller than the whole projection (%d B)", encoded, whole)
	}

	after, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertPatchSections(t, "settings.update (outside the vocabulary)", view, after)
}

func TestPatchSessionOrderReplaysOnlyTheChangedRanks(t *testing.T) {
	core := patchSitesFixture(t)
	ctx := t.Context()
	if err := core.CreateGroup(ctx, contracts.CreateGroup{Text: "Review"}); err != nil {
		t.Fatal(err)
	}
	snapshot := func(t *testing.T) contracts.Snapshot {
		t.Helper()
		state, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	base := snapshot(t)
	first, second := base.Sessions[4].ID, base.Sessions[3].ID
	group := base.SessionGroups[0].ID
	for _, step := range []struct {
		name    string
		command contracts.Operation
	}{
		{"group", contracts.ReorderSession{Reorder: &contracts.ReorderInput{SourceID: first, TargetID: second, After: true}}},
		{"cross-group", contracts.ReorderSession{Reorder: &contracts.ReorderInput{SourceID: first, GroupID: group}}},
		{"append", contracts.ReorderSession{Reorder: &contracts.ReorderInput{SourceID: second, GroupID: group}}},
		{"swap", contracts.ReorderSession{Reorder: &contracts.ReorderInput{SourceID: first, TargetID: second, GroupID: group, After: true}}},
		{"ungroup", contracts.ReorderSession{Reorder: &contracts.ReorderInput{SourceID: first, TargetID: base.Sessions[0].ID}}},
		{"project", contracts.ReorderProjectSession{Reorder: &contracts.ReorderInput{SourceID: first, TargetID: second, After: true}}},
	} {
		t.Run(step.name, func(t *testing.T) {
			before := snapshot(t)
			frame, size, whole := patchSiteFrame(t, core, contracts.EventSessionsReordered, func() {
				if err := step.command.Apply(ctx, core); err != nil {
					t.Fatal(err)
				}
			})
			checkPatchSiteBudget(t, string(frame.Kind), size, whole)
			patch := frame.Patch
			if len(patch.Domains) != 0 || len(patch.Ops) != 1 || patch.Ops[0].Op != wire.PatchOpSessionOrder {
				t.Fatalf("unexpected reorder patch: %d domains, %d ops, %d bytes", len(patch.Domains), len(patch.Ops), size)
			}
			after := snapshot(t)
			var changed int
			for i := range after.Sessions {
				a, b := before.Sessions[i], after.Sessions[i]
				if a.GroupID != b.GroupID || a.GroupOrder != b.GroupOrder || a.ProjectOrder != b.ProjectOrder {
					changed++
				}
			}
			if n := len(patch.Ops[0].Ranks); n != changed || changed == 0 {
				t.Fatalf("sent %d ranks for %d changes", n, changed)
			}
			view := before
			if ok, err := wire.ApplyPatch(&view, *patch); !ok || err != nil {
				t.Fatalf("apply %v: %v", ok, err)
			}
			assertPatchSections(t, step.name, view, after)
			t.Logf("changed=%d patch=%d B whole=%d B", changed, size, len(mustDomainValue(t, after, contracts.DomainSessions)))
		})
	}
}

func TestPatchReorderKeepsGitSourceContextOutOfTheFrame(t *testing.T) {
	ctx := t.Context()
	core := projectFilesTestCore(t)
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: temporaryGitRepository(t)}}); err != nil {
		t.Fatal(err)
	}
	state := waitForProjectFiles(t, core)
	project := state.Projects[0].ID
	for range 12 {
		if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: project}); err != nil {
			t.Fatal(err)
		}
	}
	before, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range before.Sessions {
		if s.SourceContext == nil || s.SourceContext.HeadSHA == "" {
			t.Fatal("Git source missing before reorder")
		}
	}
	frame, n, whole := patchSiteFrame(t, core, contracts.EventSessionsReordered, func() {
		if err := core.ReorderSession(ctx, contracts.ReorderSession{Reorder: &contracts.ReorderInput{
			SourceID: before.Sessions[4].ID, TargetID: before.Sessions[3].ID, After: true,
		}}); err != nil {
			t.Fatal(err)
		}
	})
	checkPatchSiteBudget(t, string(frame.Kind), n, whole)
	if len(frame.Patch.Domains) > 0 || len(frame.Patch.Ops) != 1 || frame.Patch.Ops[0].Op != wire.PatchOpSessionOrder {
		t.Fatalf("expected only session ranks, got %d domains and %d ops in %d B", len(frame.Patch.Domains), len(frame.Patch.Ops), n)
	}
	view := before
	if applied, err := wire.ApplyPatch(&view, *frame.Patch); !applied || err != nil {
		t.Fatalf("apply %v: %v", applied, err)
	}
	after, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mustDomainValue(t, view, contracts.DomainSessions), mustDomainValue(t, after, contracts.DomainSessions)) {
		t.Fatal("replayed sessions differ from the Git project snapshot")
	}
	t.Logf("%d Git sessions, %d B frame, %d B whole", len(before.Sessions), n, len(mustDomainValue(t, after, contracts.DomainSessions)))
}

func TestDeleteSessionRemovesOnlyItsMetricsFromLocalAndRemoteViews(t *testing.T) {
	core := patchSitesFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	native, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	local := *(<-native).Snapshot
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	remote := *events.next(t).Snapshot
	target, keep := local.Sessions[0].ID, local.Sessions[1].ID
	for _, id := range []string{target, keep} {
		if _, ok := local.Metrics[id]; !ok {
			t.Fatalf("missing initial metrics for %s", id)
		}
	}
	if err := core.DeleteSession(ctx, contracts.DeleteSession{ID: target}); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case event, open := <-native:
			if !open {
				t.Fatal("subscription closed")
			}
			local, _, err = projection.FoldEvent(local, event)
			if err != nil {
				t.Fatal(err)
			}
			if event.Kind != contracts.EventSessionDeleted {
				continue
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		break
	}
	var delta wire.Frame
	for {
		delta = events.next(t)
		remote, _, err = projection.FoldEvent(remote, delta.Native())
		if err != nil {
			t.Fatal(err)
		}
		if delta.Kind == contracts.EventSessionDeleted {
			break
		}
	}
	saved, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for name, state := range map[string]contracts.Snapshot{"host": saved, "local": local, "remote": remote} {
		if _, ok := state.Metrics[target]; ok {
			t.Fatalf("%s retained deleted metrics", name)
		}
		if _, ok := state.Metrics[keep]; !ok {
			t.Fatalf("%s lost unrelated metrics", name)
		}
		got, _ := wire.DomainValue(state, contracts.DomainMetrics)
		want, _ := wire.DomainValue(saved, contracts.DomainMetrics)
		if !bytes.Equal(got, want) {
			t.Fatalf("%s metrics diverged from host after deletion", name)
		}
	}
	if delta.Patch == nil || !slices.ContainsFunc(delta.Patch.Ops, func(op wire.PatchOp) bool {
		return op.Domain == contracts.DomainMetrics && op.Op == wire.PatchOpRemove && op.ID == target
	}) {
		t.Fatal("deleting one session resent all conversation metrics")
	}
}
