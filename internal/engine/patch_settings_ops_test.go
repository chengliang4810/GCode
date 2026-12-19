package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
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

func TestPatchReorderCannotExpressTheSessionReorderBranch(t *testing.T) {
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
	beforeSessions, known := wire.DomainValue(view, contracts.DomainSessions)
	if !known {
		t.Fatal("the sessions domain is not readable")
	}

	if err := core.ReorderSession(ctx, contracts.ReorderSession{Reorder: &contracts.ReorderInput{
		SourceID: base.Sessions[4].ID, TargetID: base.Sessions[3].ID, After: true,
	}}); err != nil {
		t.Fatal(err)
	}
	var frame *wire.PatchSet
	for frame == nil {
		select {
		case <-ctx.Done():
			t.Fatal("session.reorder published no typed delta")
		case raw, ok := <-events.stream:
			event := events.encode(t, raw)
			if !ok {
				t.Fatal("subscription closed before session.reorder")
			}
			if event.Snapshot != nil {
				view = *event.Snapshot
			}
			if event.Patch == nil {
				continue
			}
			if _, _, err := wire.ApplyPatchReport(&view, *event.Patch); err != nil {
				t.Fatalf("apply %s: %v", event.Kind, err)
			}
			if event.Kind == "session.edited" {
				frame = event.Patch
			}
		}
	}
	if !slices.ContainsFunc(frame.Domains, func(domain wire.DomainPatch) bool {
		return domain.Domain == contracts.DomainSessions
	}) {
		t.Fatalf("session.reorder must ship the whole sessions section: %+v", frame)
	}
	if slices.ContainsFunc(frame.Ops, func(op wire.PatchOp) bool {
		return op.Op == wire.PatchOpReorder
	}) {
		t.Fatalf("session.reorder mixed a reorder op with the whole section: %+v", frame.Ops)
	}

	after, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	afterSessions, known := wire.DomainValue(after, contracts.DomainSessions)
	if !known {
		t.Fatal("the sessions domain is not readable")
	}
	var afters []contracts.Session
	if err := json.Unmarshal(afterSessions, &afters); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(afters))
	for _, session := range afters {
		ids = append(ids, session.ID)
	}
	replayed, replayErr := wire.VerifyEntryOps(contracts.DomainSessions, beforeSessions,
		[]wire.PatchOp{{Domain: contracts.DomainSessions, Op: wire.PatchOpReorder, IDs: ids}})
	if replayErr != nil {
		t.Logf("replay of the host's reorder was rejected (%v), so the shape cannot carry this branch either", replayErr)
	} else if bytes.Equal(replayed, afterSessions) {
		t.Fatalf("a reorder op expressed the host's group reorder; wire it and drop the whole section")
	}
	encoded, err := frame.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("session.edited (reorder branch): %d B frame; the whole sessions section is %d B; R1 (2048 B) is unmet because a permutation cannot carry groupId/groupOrder",
		encoded, len(afterSessions))
	if encoded > 12<<10 {
		t.Fatalf("session.edited (reorder) is %d B, over its 12 KiB accounting bound", encoded)
	}
	assertPatchSections(t, "session.reorder", view, after)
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
			local, _, err = contracts.FoldEvent(local, event)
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
		remote, _, err = contracts.FoldEvent(remote, delta.Native())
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
