package wire

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/projection"
)

func settingsBeforeAfter() (contracts.Settings, contracts.Settings) {
	before := contracts.Settings{
		SidebarWidth: 320,
		Appearance: contracts.AppearanceSettings{
			MotionPreference:  "system",
			PauseInBackground: true,
			Mode:              "system",
			ThemeID:           "day",
			Font:              "Inter",
			FontSize:          15,
			CodeFontSize:      13,
			ReduceMotion:      false,
		},
		General: contracts.GeneralSettings{Language: "zh-CN", SendBehavior: "enter"},
	}
	after := before
	after.Appearance.Mode = "night"
	after.Appearance.FontSize = 17
	after.Appearance.ReduceMotion = true
	return before, after
}

func TestPatchSettingsFieldPathsMatchTheClient(t *testing.T) {
	want := []string{
		"revision",
		"appearance.mode",
		"appearance.themeId",
		"appearance.fontSize",
		"appearance.codeFontSize",
		"appearance.reduceMotion",
		"appearance.pauseInBackground",
	}
	if got := SettingsFieldPaths(); !slices.Equal(got, want) {
		t.Fatalf("patchSettings paths = %v, want the client's %v", got, want)
	}
	values := SettingsFieldValues(settingsBeforeAfterFixture())
	if len(values) != len(want) {
		t.Fatalf("SettingsFieldValues returned %d paths, want %d: %v", len(values), len(want), values)
	}
	for _, path := range want {
		if _, ok := values[path]; !ok {
			t.Fatalf("SettingsFieldValues misses %q", path)
		}
	}
}

func settingsBeforeAfterFixture() contracts.Settings {
	before, _ := settingsBeforeAfter()
	return before
}

func settingsSection(t *testing.T, settings contracts.Settings) []byte {
	t.Helper()
	encoded, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func patchSettingsOp(t *testing.T, fields map[string]any) PatchOp {
	t.Helper()
	value, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return PatchOp{Domain: contracts.DomainSettings, Op: PatchOpPatchSettings, Value: value}
}

func TestPatchSettingsReplaysThePostEventSection(t *testing.T) {
	before, after := settingsBeforeAfter()
	ops := []PatchOp{patchSettingsOp(t, map[string]any{
		"appearance.mode":         after.Appearance.Mode,
		"appearance.fontSize":     after.Appearance.FontSize,
		"appearance.reduceMotion": after.Appearance.ReduceMotion,
	})}
	replayed, err := VerifyEntryOps(contracts.DomainSettings, settingsSection(t, before), ops)
	if err != nil {
		t.Fatal(err)
	}
	if want := settingsSection(t, after); string(replayed) != string(want) {
		t.Fatalf("replay = %s, want %s", replayed, want)
	}

	snapshot := contracts.Snapshot{Revision: 1, Settings: before}
	applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2, ops...))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 1 || report.Removes != 0 || report.NoopRemovals != 0 {
		t.Fatalf("report = %+v, want one upsert", report)
	}
	if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, after)) {
		t.Fatalf("settings = %s, want %s", got, settingsSection(t, after))
	}
}

func TestPatchSettingsWritesOnlyTheNamedFields(t *testing.T) {
	before, _ := settingsBeforeAfter()
	snapshot := contracts.Snapshot{Revision: 1, Settings: before}
	applied, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		patchSettingsOp(t, map[string]any{"appearance.themeId": "night"})))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	want := before
	want.Appearance.ThemeID = "night"
	if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, want)) {
		t.Fatalf("settings = %s, want only themeId changed: %s", got, settingsSection(t, want))
	}
}

func TestPatchSettingsNumberOfPathsAgreeWithTheClient(t *testing.T) {
	for _, raw := range []string{`{"appearance.fontSize":17}`, `{"appearance.fontSize":17.0}`} {
		snapshot := contracts.Snapshot{Revision: 1, Settings: settingsBeforeAfterFixture()}
		patch := opsFixture(2, PatchOp{Domain: contracts.DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(raw)})
		if _, _, err := ApplyPatchReport(&snapshot, patch); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if got := snapshot.Settings.Appearance.FontSize; got != 17 {
			t.Fatalf("%s wrote fontSize %v, want 17", raw, got)
		}
	}
}

func TestPatchSettingsEmptyObjectChangesNothing(t *testing.T) {
	before, _ := settingsBeforeAfter()
	snapshot := contracts.Snapshot{Revision: 1, Settings: before}
	applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: contracts.DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(`{}`)}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 0 {
		t.Fatalf("an empty field set counted %+v", report)
	}
	if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, before)) {
		t.Fatalf("an empty field set changed settings: %s", got)
	}
}

func TestPatchSettingsRejectsUnknownPathsAndKinds(t *testing.T) {
	for _, value := range []string{
		`{"revision":0}`,
		`{"revision":null}`,
		`{"revision":1.5}`,
		`{"revision":18446744073709551616}`,
		`{"appearance.notAField":"x"}`,
		`{"appearance":"system"}`,
		`{"":"system"}`,
		`{"appearance.fontSize":"big"}`,
		`{"appearance.mode":5}`,
		`{"appearance.reduceMotion":"yes"}`,
		`{"appearance.themeId":null}`,
	} {
		before, _ := settingsBeforeAfter()
		snapshot := contracts.Snapshot{Revision: 1, Settings: before}
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: contracts.DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(value)}))
		if !errors.Is(err, ErrPatchSettingsField) {
			t.Fatalf("patchSettings %s = %v, want ErrPatchSettingsField", value, err)
		}
		if snapshot.Revision != 1 {
			t.Fatalf("a rejected patchSettings %s advanced the revision", value)
		}
		if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, before)) {
			t.Fatalf("a rejected patchSettings %s changed settings: %s", value, got)
		}
	}
	for _, value := range []string{`[]`, `"appearance.mode"`, `5`, `null`} {
		_, _, err := ApplyPatchReport(&contracts.Snapshot{Revision: 1}, opsFixture(2,
			PatchOp{Domain: contracts.DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(value)}))
		if err == nil {
			t.Fatalf("patchSettings with a non-object value %s was accepted", value)
		}
	}
}

func TestPatchSettingsIsOnlyForSettings(t *testing.T) {
	for _, domain := range []contracts.Domain{contracts.DomainMetrics, contracts.DomainSessions, contracts.DomainModels} {
		_, _, err := ApplyPatchReport(&contracts.Snapshot{Revision: 1}, opsFixture(2,
			PatchOp{Domain: domain, Op: PatchOpPatchSettings, Value: json.RawMessage(`{"appearance.mode":"night"}`)}))
		if !errors.Is(err, ErrPatchOpDomain) {
			t.Fatalf("patchSettings on %s = %v, want ErrPatchOpDomain", domain, err)
		}
	}
}

func metricsEntry(t *testing.T, requests int) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(contracts.ConversationMetrics{Summary: contracts.ExecutionMetrics{Totals: contracts.ModelRequestTotals{Requests: requests}}})
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func metricsSnapshot(t *testing.T, ids ...string) contracts.Snapshot {
	t.Helper()
	metrics := make(map[string]contracts.ConversationMetrics, len(ids))
	for i, id := range ids {
		var entry contracts.ConversationMetrics
		if err := json.Unmarshal(metricsEntry(t, i+1), &entry); err != nil {
			t.Fatal(err)
		}
		metrics[id] = entry
	}
	return contracts.Snapshot{Revision: 1, Metrics: metrics}
}

func TestPatchMetricsMapOps(t *testing.T) {
	snapshot := metricsSnapshot(t, "s_1", "s_2")
	patch := opsFixture(2,
		PatchOp{Domain: contracts.DomainMetrics, Op: PatchOpUpsert, ID: "s_1", Value: metricsEntry(t, 9)},
		PatchOp{Domain: contracts.DomainMetrics, Op: PatchOpUpsert, ID: "s_3", Value: metricsEntry(t, 4)},
		PatchOp{Domain: contracts.DomainMetrics, Op: PatchOpRemove, ID: "s_2"},
		PatchOp{Domain: contracts.DomainMetrics, Op: PatchOpRemove, ID: "gone"},
	)
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 || report.Removes != 1 || report.NoopRemovals != 1 {
		t.Fatalf("report = %+v, want 2 upserts / 1 remove / 1 no-op", report)
	}
	if got := snapshot.Metrics["s_1"].Summary.Totals.Requests; got != 9 {
		t.Fatalf("s_1 requests = %d, want the rewritten 9", got)
	}
	if snapshot.Metrics["s_3"].Summary.Totals.Requests != 4 {
		t.Fatalf("s_3 was not written: %+v", snapshot.Metrics)
	}
	if _, exists := snapshot.Metrics["s_2"]; exists {
		t.Fatalf("s_2 survived its removal: %+v", snapshot.Metrics)
	}
}

func TestPatchMetricsReplaysThePostEventSection(t *testing.T) {
	before := metricsSnapshot(t, "s_1", "s_2")
	after := metricsSnapshot(t, "s_1", "s_3")
	beforeEncoded, known := DomainValue(before, contracts.DomainMetrics)
	if !known {
		t.Fatal("the metrics domain is not readable")
	}
	ops := []PatchOp{
		{Domain: contracts.DomainMetrics, Op: PatchOpRemove, ID: "s_2"},
		{Domain: contracts.DomainMetrics, Op: PatchOpUpsert, ID: "s_3", Value: metricsEntry(t, 2)},
	}
	replayed, err := VerifyEntryOps(contracts.DomainMetrics, beforeEncoded, ops)
	if err != nil {
		t.Fatal(err)
	}
	afterEncoded, _ := DomainValue(after, contracts.DomainMetrics)
	if string(replayed) != string(afterEncoded) {
		t.Fatalf("replay = %s, want %s", replayed, afterEncoded)
	}
}

func TestPatchMetricsIgnoresThePosition(t *testing.T) {
	snapshot := metricsSnapshot(t, "s_1")
	applied, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: contracts.DomainMetrics, Op: PatchOpUpsert, ID: "s_2", Position: "middle", Value: metricsEntry(t, 1)}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if _, exists := snapshot.Metrics["s_2"]; !exists {
		t.Fatalf("s_2 was not written: %+v", snapshot.Metrics)
	}
}

func TestPatchMetricsRequiresAnObjectEntry(t *testing.T) {
	for _, value := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`5`), json.RawMessage(`[]`)} {
		snapshot := metricsSnapshot(t, "s_1")
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: contracts.DomainMetrics, Op: PatchOpUpsert, ID: "s_1", Value: value}))
		if err == nil {
			t.Fatalf("metrics upsert with value %s was accepted", value)
		}
		if snapshot.Revision != 1 || len(snapshot.Metrics) != 1 {
			t.Fatalf("a rejected metrics op changed state: %+v", snapshot)
		}
	}
}

func TestSessionOrderPreservesRowsAndClearsOldRanks(t *testing.T) {
	before := []contracts.Session{
		{ID: "s_1", Title: "First", GroupID: "old", GroupOrder: 2, ProjectOrder: 1},
		{ID: "s_2", Title: "Second", GroupOrder: 1},
		{ID: "s_3", Title: "Third", Pinned: true},
	}
	view := contracts.Snapshot{Revision: 1, Sessions: before}
	op := PatchOp{Domain: contracts.DomainSessions, Op: PatchOpSessionOrder, Ranks: []SessionRank{
		{ID: "s_2", GroupID: "new", GroupOrder: 3, ProjectOrder: 2}, {ID: "s_1"},
	}}
	frame := opsFixture(2, op)
	applied, report, err := ApplyPatchReport(&view, frame)
	if err != nil || !applied || report != (PatchReport{}) {
		t.Fatalf("apply = %v, %+v, %v", applied, report, err)
	}
	expected := []contracts.Session{{ID: "s_1", Title: "First"}, {ID: "s_2", Title: "Second", GroupID: "new", GroupOrder: 3, ProjectOrder: 2}, before[2]}
	if !reflect.DeepEqual(view.Sessions, expected) || before[0].GroupID != "old" || before[1].ProjectOrder != 0 {
		t.Fatal("order modified an unrelated field or mutated the previous snapshot")
	}
	if _, err := ApplyPatch(&view, frame); !errors.Is(err, ErrStalePatch) {
		t.Fatalf("replay = %v", err)
	}
}

func TestSessionOrderRequiresAnExactReplay(t *testing.T) {
	before := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{
		{ID: "s", Title: "before", UpdatedAt: time.Now(), SourceContext: &contracts.ConversationSourceContext{Branch: "main"}},
		{ID: "other"},
	}}
	after := contracts.CloneSnapshot(before)
	after.Revision++
	after.Sessions[0].GroupOrder = 2
	after.Sessions[0].UpdatedAt = before.Sessions[0].UpdatedAt.Round(0)
	order := func(s contracts.Snapshot) contracts.Event {
		return contracts.Event{Kind: contracts.EventSessionsReordered, Sequence: s.Revision,
			Update: &projection.Sections{State: s, Domains: []contracts.Domain{contracts.DomainSessions}}}
	}
	var e Encoder
	check := func(event contracts.Event, wantDomains, wantOps int) {
		t.Helper()
		frame, err := e.Encode(event)
		if err != nil {
			t.Fatal(err)
		}
		if frame.Patch == nil || len(frame.Patch.Domains) != wantDomains || len(frame.Patch.Ops) != wantOps {
			t.Fatalf("revision %d: wanted %d domains, %d ops", event.Sequence, wantDomains, wantOps)
		}
	}
	check(order(after), 1, 0)
	if _, err := e.Encode(contracts.Event{Snapshot: &before}); err != nil {
		t.Fatal(err)
	}
	check(order(after), 0, 1)
	unchanged := contracts.CloneSnapshot(after)
	unchanged.Revision++
	check(order(unchanged), 0, 0)
	changed := contracts.CloneSnapshot(unchanged)
	changed.Revision++
	changed.Sessions[0].GroupID = "g"
	changed.Sessions[0].SourceContext.Branch = "other"
	check(order(changed), 1, 0)
	changedTime := contracts.CloneSnapshot(changed)
	changedTime.Revision++
	changedTime.Sessions[0].UpdatedAt = changedTime.Sessions[0].UpdatedAt.Add(time.Nanosecond)
	check(order(changedTime), 1, 0)
	moved := contracts.CloneSnapshot(changedTime)
	moved.Revision++
	slices.Reverse(moved.Sessions)
	check(order(moved), 1, 0)
}

func TestSessionOrderRejectsInvalidOrMixedRanksAtomically(t *testing.T) {
	change := func(rows ...SessionRank) PatchOp {
		return PatchOp{Domain: contracts.DomainSessions, Op: PatchOpSessionOrder, Ranks: rows}
	}
	valid := SessionRank{ID: "s_1", GroupOrder: 1}
	for _, ops := range [][]PatchOp{
		{change()}, {change(SessionRank{})}, {change(valid, valid)}, {change(valid, SessionRank{ID: "unknown"})},
		{change(SessionRank{ID: "s_1", GroupOrder: -1})}, {change(SessionRank{ID: "s_2", ProjectOrder: -1})},
		{change(valid), change(valid)},
		{{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "s_2"}, change(valid)},
	} {
		view := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s_1"}, {ID: "s_2"}}}
		if ok, err := ApplyPatch(&view, opsFixture(2, ops...)); ok || !errors.Is(err, ErrSessionOrder) {
			t.Fatalf("ops=%v: %t %v", ops, ok, err)
		}
		if view.Revision != 1 || len(view.Sessions) != 2 || view.Sessions[0].GroupOrder != 0 {
			t.Fatal("invalid ranks changed the snapshot")
		}
	}
	view := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s_1"}, {ID: "s_1"}}}
	if ok, err := ApplyPatch(&view, opsFixture(2, change(valid))); ok || !errors.Is(err, ErrSessionOrder) {
		t.Fatalf("duplicate base ids: %t %v", ok, err)
	}
	wrong := change(valid)
	wrong.Domain = contracts.DomainProjects
	if ok, err := ApplyPatch(&view, opsFixture(2, wrong)); ok || !errors.Is(err, ErrPatchOpDomain) {
		t.Fatalf("wrong domain: %t %v", ok, err)
	}
}

func TestPatchSettingsRejectsAWholeFrameWithOneBadField(t *testing.T) {
	before, _ := settingsBeforeAfter()
	snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s_1"}}, Settings: before}
	_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "s_1"},
		PatchOp{Domain: contracts.DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(`{"appearance.nope":1}`)}))
	if !errors.Is(err, ErrPatchSettingsField) {
		t.Fatalf("a frame with one unknown field = %v, want ErrPatchSettingsField", err)
	}
	if len(snapshot.Sessions) != 1 {
		t.Fatalf("the accepted op of a rejected frame was written: %+v", snapshot.Sessions)
	}
	if got := settingsSection(t, snapshot.Settings); string(got) != string(settingsSection(t, before)) {
		t.Fatalf("a rejected frame changed settings: %s", got)
	}
}

func TestPatchRejectedFrameWritesNothing(t *testing.T) {
	sessions, err := json.Marshal([]contracts.Session{{ID: "s_0", Title: "Whole section"}})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s_1"}, {ID: "s_2"}}}
	patch := opsFixture(2, PatchOp{Domain: contracts.DomainSessions, Op: PatchOpSessionOrder, Ranks: []SessionRank{{ID: "s_1", GroupOrder: 1}}})
	patch.Domains = []DomainPatch{{Domain: contracts.DomainSessions, Value: sessions}}
	_, _, err = ApplyPatchReport(&snapshot, patch)
	if !errors.Is(err, ErrSessionOrder) {
		t.Fatalf("apply = %v, want ErrSessionOrder", err)
	}
	if got, want := sessionIDs(snapshot), []string{"s_1", "s_2"}; !slices.Equal(got, want) {
		t.Fatalf("a rejected frame wrote the whole section: %v", got)
	}
	if snapshot.Revision != 1 {
		t.Fatalf("a rejected frame advanced the revision to %d", snapshot.Revision)
	}
}

func TestExtendedPatchOpWireShapes(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   PatchOp
		want string
	}{
		{
			name: "session order",
			op:   PatchOp{Domain: contracts.DomainSessions, Op: PatchOpSessionOrder, Ranks: []SessionRank{{ID: "s_2", GroupID: "g", GroupOrder: 1}, {ID: "s_1", ProjectOrder: 2}}},
			want: `{"domain":"sessions","op":"sessionOrder","ranks":[{"id":"s_2","groupId":"g","groupOrder":1},{"id":"s_1","groupOrder":0,"projectOrder":2}]}`,
		},
		{
			name: "metrics upsert",
			op:   PatchOp{Domain: contracts.DomainMetrics, Op: PatchOpUpsert, ID: "s_1", Value: json.RawMessage(`{"summary":{"totals":{"requests":2}}}`)},
			want: `{"domain":"metrics","op":"upsert","id":"s_1","value":{"summary":{"totals":{"requests":2}}}}`,
		},
		{
			name: "metrics remove",
			op:   PatchOp{Domain: contracts.DomainMetrics, Op: PatchOpRemove, ID: "s_1"},
			want: `{"domain":"metrics","op":"remove","id":"s_1"}`,
		},
		{
			name: "patchSettings",
			op:   PatchOp{Domain: contracts.DomainSettings, Op: PatchOpPatchSettings, Value: json.RawMessage(`{"appearance.themeId":"night"}`)},
			want: `{"domain":"settings","op":"patchSettings","value":{"appearance.themeId":"night"}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := json.Marshal(tc.op)
			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != tc.want {
				t.Fatalf("wire shape = %s, want %s", encoded, tc.want)
			}
		})
	}
}

func TestPatchFrameDecodesTheClientShapes(t *testing.T) {
	frame := `{"revision":2,"sequence":1,"baseRevision":1,"domains":[],"ops":[
		{"domain":"settings","op":"patchSettings","value":{"appearance.mode":"night"}},
		{"domain":"metrics","op":"upsert","id":"s_1","value":{"summary":{"totals":{"requests":2}}}},
		{"domain":"sessions","op":"sessionOrder","ranks":[{"id":"s_2","groupId":"g","groupOrder":1},{"id":"s_1","groupOrder":0,"projectOrder":2}]}
	]}`
	var patch PatchSet
	if err := json.Unmarshal([]byte(frame), &patch); err != nil {
		t.Fatal(err)
	}
	if len(patch.Ops) != 3 {
		t.Fatalf("decoded %d ops, want 3: %+v", len(patch.Ops), patch.Ops)
	}
	snapshot := contracts.Snapshot{
		Revision: 1,
		Sessions: []contracts.Session{{ID: "s_1", Title: "First"}, {ID: "s_2", Title: "Second"}},
		Settings: settingsBeforeAfterFixture(),
		Metrics:  map[string]contracts.ConversationMetrics{"s_1": {}},
	}
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 {
		t.Fatalf("report = %+v, want the settings and the metrics upsert", report)
	}
	if snapshot.Sessions[0].ID != "s_1" || snapshot.Sessions[0].ProjectOrder != 2 || snapshot.Sessions[1].GroupID != "g" || snapshot.Sessions[1].GroupOrder != 1 {
		t.Fatal("wrong session ranks")
	}
	if snapshot.Settings.Appearance.Mode != "night" {
		t.Fatalf("the settings field was not written: %+v", snapshot.Settings.Appearance)
	}
	if snapshot.Metrics["s_1"].Summary.Totals.Requests != 2 {
		t.Fatalf("the metrics entry was not written: %+v", snapshot.Metrics["s_1"])
	}
}
