package wire

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func patchFixture() PatchSet {
	sessions, _ := json.Marshal([]contracts.Session{{ID: "s1", Title: "Patched"}})
	return PatchSet{
		Revision: 9,
		Sequence: 41,
		Base:     8,
		Domains:  []DomainPatch{{Domain: contracts.DomainSessions, Value: sessions}},
	}
}

func TestApplyPatchReplacesOnlyNamedDomains(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 8, Sessions: []contracts.Session{{ID: "s0", Title: "Old"}}, Devices: []contracts.Device{{ID: "d1"}}}
	applied, err := ApplyPatch(&snapshot, patchFixture())
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if snapshot.Revision != 9 {
		t.Fatalf("revision = %d, want 9", snapshot.Revision)
	}
	if len(snapshot.Sessions) != 1 || snapshot.Sessions[0].ID != "s1" || snapshot.Sessions[0].Title != "Patched" {
		t.Fatalf("sessions were not replaced: %+v", snapshot.Sessions)
	}
	if len(snapshot.Devices) != 1 || snapshot.Devices[0].ID != "d1" {
		t.Fatalf("an unnamed domain changed: %+v", snapshot.Devices)
	}
}

func TestApplyPatchIsIdempotent(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 9, Sessions: []contracts.Session{{ID: "s1"}}}
	patch := patchFixture()
	if _, err := ApplyPatch(&snapshot, patch); !errors.Is(err, ErrStalePatch) {
		t.Fatalf("replaying the same revision = %v, want ErrStalePatch", err)
	}
	if snapshot.Sessions[0].ID != "s1" {
		t.Fatal("a stale patch changed state")
	}
	patch.Revision = 7
	if _, err := ApplyPatch(&snapshot, patch); !errors.Is(err, ErrStalePatch) {
		t.Fatalf("an older revision = %v, want ErrStalePatch", err)
	}
}

func TestApplyPatchRejectsUnknownDomain(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 1}
	patch := PatchSet{Revision: 2, Domains: []DomainPatch{{Domain: "not-a-section", Value: json.RawMessage(`[]`)}}}
	if _, err := ApplyPatch(&snapshot, patch); !errors.Is(err, ErrUnknownDomain) {
		t.Fatalf("unknown domain = %v, want ErrUnknownDomain", err)
	}
	if snapshot.Revision != 1 {
		t.Fatal("a rejected patch advanced the revision")
	}
}

func TestEveryPatchDomainIsAppliable(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 1}
	revision := uint64(1)
	for _, domain := range contracts.AllDomains {
		revision++
		patch := PatchSet{Revision: revision, Domains: []DomainPatch{{Domain: domain, Value: json.RawMessage(`null`)}}}
		if _, err := ApplyPatch(&snapshot, patch); err != nil {
			t.Fatalf("domain %s is not appliable: %v", domain, err)
		}
	}
}

func TestPatchBytesAreSmallForOneDomain(t *testing.T) {
	bytes, err := patchFixture().Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if bytes > 2048 {
		t.Fatalf("single-domain patch = %d bytes, over the 2 KiB frame budget", bytes)
	}
}

func TestApplyPatchRequiresASnapshot(t *testing.T) {
	if _, err := ApplyPatch(nil, patchFixture()); err == nil {
		t.Fatal("applying to a nil snapshot must fail")
	}
}

func opsFixture(revision uint64, ops ...PatchOp) PatchSet {
	return PatchSet{Revision: revision, Sequence: revision, Base: revision - 1, Ops: ops}
}

func sessionValue(t *testing.T, session contracts.Session) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestApplyPatchOpsUpsertOverwritesAndAppends(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{
		{ID: "s1", Title: "First"}, {ID: "s2", Title: "Second"}, {ID: "s3", Title: "Third"},
	}, Devices: []contracts.Device{{ID: "d1"}}}
	patch := opsFixture(2,
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s2", Value: sessionValue(t, contracts.Session{ID: "s2", Title: "Rewritten"})},
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s4", Value: sessionValue(t, contracts.Session{ID: "s4", Title: "Appended"})},
	)
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 || report.Removes != 0 || report.NoopRemovals != 0 {
		t.Fatalf("report = %+v", report)
	}
	want := []string{"s1", "s2", "s3", "s4"}
	if len(snapshot.Sessions) != len(want) {
		t.Fatalf("sessions = %+v", snapshot.Sessions)
	}
	for i, id := range want {
		if snapshot.Sessions[i].ID != id {
			t.Fatalf("sessions[%d] = %q, want %q: %+v", i, snapshot.Sessions[i].ID, id, snapshot.Sessions)
		}
	}
	if snapshot.Sessions[1].Title != "Rewritten" {
		t.Fatalf("in-place upsert did not overwrite: %+v", snapshot.Sessions[1])
	}
	if len(snapshot.Devices) != 1 || snapshot.Devices[0].ID != "d1" {
		t.Fatalf("an unnamed domain changed: %+v", snapshot.Devices)
	}
}

func TestApplyPatchOpsRemoveIsIdempotent(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}}
	patch := opsFixture(2,
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "s2"},
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "gone"},
	)
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Removes != 1 || report.NoopRemovals != 1 {
		t.Fatalf("report = %+v, want one remove and one no-op", report)
	}
	if len(snapshot.Sessions) != 2 || snapshot.Sessions[0].ID != "s1" || snapshot.Sessions[1].ID != "s3" {
		t.Fatalf("remove did not keep the surviving order: %+v", snapshot.Sessions)
	}
}

func sessionIDs(snapshot contracts.Snapshot) []string {
	ids := make([]string, 0, len(snapshot.Sessions))
	for _, session := range snapshot.Sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

func TestApplyPatchOpsPlaceNewEntriesByPosition(t *testing.T) {
	for _, tc := range []struct {
		name     string
		position string
		want     []string
	}{
		{name: "default appends", position: "", want: []string{"s1", "s2", "s3", "s4"}},
		{name: "tail appends", position: PatchPositionTail, want: []string{"s1", "s2", "s3", "s4"}},
		{name: "head inserts first", position: PatchPositionHead, want: []string{"s4", "s1", "s2", "s3"}},
		{name: "index zero inserts first", position: PatchPositionIndexPrefix + "0", want: []string{"s4", "s1", "s2", "s3"}},
		{name: "index in the middle", position: PatchPositionIndexPrefix + "2", want: []string{"s1", "s2", "s4", "s3"}},
		{name: "index at the end", position: PatchPositionIndexPrefix + "3", want: []string{"s1", "s2", "s3", "s4"}},
		{name: "index past the end appends", position: PatchPositionIndexPrefix + "99", want: []string{"s1", "s2", "s3", "s4"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}}
			applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2,
				PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s4", Position: tc.position,
					Value: sessionValue(t, contracts.Session{ID: "s4", Title: "Inserted"})}))
			if err != nil || !applied {
				t.Fatalf("apply = %v, %v", applied, err)
			}
			if report.Upserts != 1 {
				t.Fatalf("report = %+v", report)
			}
			if got := sessionIDs(snapshot); !slices.Equal(got, tc.want) {
				t.Fatalf("order = %v, want %v", got, tc.want)
			}
			index := slices.Index(sessionIDs(snapshot), "s4")
			if snapshot.Sessions[index].Title != "Inserted" {
				t.Fatalf("the inserted row lost its value: %+v", snapshot.Sessions[index])
			}
		})
	}
}

func TestApplyPatchOpsKeepThePositionOfExistingEntries(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}}
	applied, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s3", Position: PatchPositionHead,
			Value: sessionValue(t, contracts.Session{ID: "s3", Title: "Rewritten"})}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if got, want := sessionIDs(snapshot), []string{"s1", "s2", "s3"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if snapshot.Sessions[2].Title != "Rewritten" {
		t.Fatalf("the existing row was not overwritten in place: %+v", snapshot.Sessions[2])
	}
}

func TestApplyPatchOpsRemoveIgnoresThePosition(t *testing.T) {
	for _, position := range []string{"", PatchPositionHead, PatchPositionIndexPrefix + "2"} {
		snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s1"}, {ID: "s2"}, {ID: "s3"}}}
		applied, report, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "s2", Position: position}))
		if err != nil || !applied {
			t.Fatalf("apply %q = %v, %v", position, applied, err)
		}
		if report.Removes != 1 {
			t.Fatalf("report = %+v", report)
		}
		if got, want := sessionIDs(snapshot), []string{"s1", "s3"}; !slices.Equal(got, want) {
			t.Fatalf("position %q moved the survivors: %v", position, got)
		}
	}
}

func TestApplyPatchOpsRejectUnknownPositions(t *testing.T) {
	for _, position := range []string{"start", "HEAD", "index:", "index:x", "index:-1", "index:1.5", "index: 2", "head:0"} {
		snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s1"}}}
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s2", Position: position,
				Value: sessionValue(t, contracts.Session{ID: "s2"})}))
		if !errors.Is(err, ErrPatchOpPosition) {
			t.Fatalf("position %q = %v, want ErrPatchOpPosition", position, err)
		}
		if snapshot.Revision != 1 || len(snapshot.Sessions) != 1 {
			t.Fatalf("a rejected frame changed state for position %q: %+v", position, snapshot)
		}
	}
}

func TestApplyPatchOpsPlaceHeadOnTopOfTheWholeSectionsOfTheSameFrame(t *testing.T) {
	sessions, err := json.Marshal([]contracts.Session{{ID: "s1", Title: "Whole"}, {ID: "s2", Title: "Whole"}})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "stale-1"}, {ID: "stale-2"}, {ID: "stale-3"}}}
	patch := opsFixture(2, PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s9",
		Position: PatchPositionHead, Value: sessionValue(t, contracts.Session{ID: "s9", Title: "Head of the whole section"})})
	patch.Domains = []DomainPatch{{Domain: contracts.DomainSessions, Value: sessions}}
	applied, _, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if got, want := sessionIDs(snapshot), []string{"s9", "s1", "s2"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestApplyPatchOpsFollowTheWholeSectionsOfTheSameFrame(t *testing.T) {
	sessions, err := json.Marshal([]contracts.Session{{ID: "s1", Title: "Whole"}})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "old"}}}
	patch := opsFixture(2,
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s1", Value: sessionValue(t, contracts.Session{ID: "s1", Title: "Op"})},
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s2", Value: sessionValue(t, contracts.Session{ID: "s2", Title: "Tail"})},
	)
	patch.Domains = []DomainPatch{{Domain: contracts.DomainSessions, Value: sessions}}
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 {
		t.Fatalf("report = %+v", report)
	}
	if len(snapshot.Sessions) != 2 || snapshot.Sessions[0].ID != "s1" || snapshot.Sessions[0].Title != "Op" ||
		snapshot.Sessions[1].ID != "s2" || snapshot.Sessions[1].Title != "Tail" {
		t.Fatalf("ops were not applied on top of the whole section: %+v", snapshot.Sessions)
	}
}

func TestApplyPatchOpsRejectNonEntryDomains(t *testing.T) {
	for _, domain := range []contracts.Domain{contracts.DomainSettings, contracts.DomainSessionGroups, contracts.DomainContextUsage, contracts.DomainProviders} {
		snapshot := contracts.Snapshot{Revision: 1}
		_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
			PatchOp{Domain: domain, Op: PatchOpUpsert, ID: "x", Value: json.RawMessage(`{"id":"x"}`)}))
		if !errors.Is(err, ErrPatchOpDomain) {
			t.Fatalf("ops on %s = %v, want ErrPatchOpDomain", domain, err)
		}
		if snapshot.Revision != 1 {
			t.Fatalf("a rejected op on %s advanced the revision", domain)
		}
	}
	_, _, err := ApplyPatchReport(&contracts.Snapshot{Revision: 1}, opsFixture(2,
		PatchOp{Domain: contracts.DomainMessages, Op: PatchOpUpsert, ID: "m1", Value: json.RawMessage(`{"id":"m1"}`)}))
	if !errors.Is(err, ErrPatchOpDomain) {
		t.Fatalf("a list op on messages = %v, want ErrPatchOpDomain", err)
	}
}

func TestApplyPatchOpsRejectUnknownOpAndDomain(t *testing.T) {
	_, _, err := ApplyPatchReport(&contracts.Snapshot{Revision: 1}, opsFixture(2,
		PatchOp{Domain: contracts.DomainSessions, Op: "replace", ID: "s1", Value: json.RawMessage(`{"id":"s1"}`)}))
	if !errors.Is(err, ErrUnknownPatchOp) {
		t.Fatalf("unknown op = %v, want ErrUnknownPatchOp", err)
	}
	_, _, err = ApplyPatchReport(&contracts.Snapshot{Revision: 1}, opsFixture(2,
		PatchOp{Domain: "not-a-section", Op: PatchOpUpsert, ID: "s1", Value: json.RawMessage(`{"id":"s1"}`)}))
	if !errors.Is(err, ErrUnknownDomain) {
		t.Fatalf("unknown op domain = %v, want ErrUnknownDomain", err)
	}
}

func TestApplyPatchOpsRequireValueToCarryTheOpID(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s1"}}}
	_, _, err := ApplyPatchReport(&snapshot, opsFixture(2,
		PatchOp{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s1", Value: sessionValue(t, contracts.Session{ID: "s2"})}))
	if err == nil {
		t.Fatal("an upsert whose value carries another id must fail")
	}
	if snapshot.Revision != 1 || len(snapshot.Sessions) != 1 || snapshot.Sessions[0].ID != "s1" {
		t.Fatalf("a rejected frame changed state: %+v", snapshot)
	}
}

func TestApplyPatchMessageOps(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 1, Messages: map[string][]contracts.Message{
		"s1": {{ID: "m1", SessionID: "s1", Role: "user"}, {ID: "m2", SessionID: "s1", Role: "assistant"}},
	}}
	message := func(id, text string) json.RawMessage {
		encoded, err := json.Marshal(contracts.Message{ID: id, SessionID: "s1", Role: "assistant", Blocks: []contracts.Block{{ID: id + "-b", Kind: "text", Text: text}}})
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	patch := opsFixture(2,
		PatchOp{Domain: contracts.DomainMessages, Op: PatchOpUpsertMessage, SessionID: "s1", ID: "m2", Value: message("m2", "rewritten")},
		PatchOp{Domain: contracts.DomainMessages, Op: PatchOpUpsertMessage, SessionID: "s1", ID: "m3", Value: message("m3", "appended")},
		PatchOp{Domain: contracts.DomainMessages, Op: PatchOpRemoveMessage, SessionID: "s1", ID: "m1"},
		PatchOp{Domain: contracts.DomainMessages, Op: PatchOpRemoveMessage, SessionID: "s1", ID: "gone"},
		PatchOp{Domain: contracts.DomainMessages, Op: PatchOpRemoveMessage, SessionID: "s2", ID: "m9"},
	)
	applied, report, err := ApplyPatchReport(&snapshot, patch)
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if report.Upserts != 2 || report.Removes != 1 || report.NoopRemovals != 2 {
		t.Fatalf("report = %+v", report)
	}
	if len(snapshot.Messages["s1"]) != 2 || snapshot.Messages["s1"][0].ID != "m2" || snapshot.Messages["s1"][1].ID != "m3" {
		t.Fatalf("messages = %+v", snapshot.Messages["s1"])
	}
	if text := snapshot.Messages["s1"][0].Blocks[0].Text; text != "rewritten" {
		t.Fatalf("upsertMessage did not overwrite in place: %q", text)
	}
	if _, ok := snapshot.Messages["s2"]; ok {
		t.Fatalf("removing from an absent conversation created it: %+v", snapshot.Messages)
	}

	applied, _, err = ApplyPatchReport(&snapshot, opsFixture(3,
		PatchOp{Domain: contracts.DomainMessages, Op: PatchOpUpsertMessage, SessionID: "s1", ID: "m0",
			Position: PatchPositionHead, Value: message("m0", "prepended")}))
	if err != nil || !applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	if got := []string{snapshot.Messages["s1"][0].ID, snapshot.Messages["s1"][1].ID, snapshot.Messages["s1"][2].ID}; !slices.Equal(got, []string{"m0", "m2", "m3"}) {
		t.Fatalf("messages = %v, want [m0 m2 m3]", got)
	}
}

func TestMessageBatchKeepsPriorSnapshotIntact(t *testing.T) {
	backing := []contracts.Message{{ID: "a"}, {ID: "b"}, {ID: "spare"}}
	held := contracts.Snapshot{Messages: map[string][]contracts.Message{"left": backing[:2], "right": {{ID: "x"}}}}
	upsert := func(session, id string) PatchOp {
		data, err := json.Marshal(contracts.Message{SessionID: session, ID: id, Role: "new"})
		if err != nil {
			t.Fatal(err)
		}
		return PatchOp{Domain: contracts.DomainMessages, Op: PatchOpUpsertMessage, SessionID: session, ID: id, Value: data}
	}
	patch := opsFixture(1,
		upsert("left", "c"),
		upsert("right", "x"),
		PatchOp{Domain: contracts.DomainMessages, Op: PatchOpRemoveMessage, SessionID: "left", ID: "a"},
		upsert("left", "b"),
	)
	bad := upsert("left", "wrong")
	bad.ID = "c"
	rejected := held
	if _, err := ApplyPatch(&rejected, opsFixture(1, append(patch.Ops, bad)...)); err == nil || rejected.Revision != 0 {
		t.Fatal("invalid final op was committed")
	}
	next := held
	if _, err := ApplyPatch(&next, patch); err != nil {
		t.Fatal(err)
	}
	left := next.Messages["left"]
	if len(left) != 2 || left[0].ID != "b" || left[1].ID != "c" || left[0].Role != "new" || next.Messages["right"][0].Role != "new" {
		t.Fatalf("wrong batch result: %+v", next.Messages)
	}
	if backing[0].ID != "a" || backing[1].Role != "" || backing[2].ID != "spare" || held.Messages["right"][0].Role != "" {
		t.Fatalf("prior snapshot was modified: %+v %+v", backing, held.Messages)
	}
}

func TestApplyPatchOpsAreIdempotent(t *testing.T) {
	snapshot := contracts.Snapshot{Revision: 3, Sessions: []contracts.Session{{ID: "s1"}}}
	patch := opsFixture(3, PatchOp{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "s1"})
	if _, _, err := ApplyPatchReport(&snapshot, patch); !errors.Is(err, ErrStalePatch) {
		t.Fatalf("stale op frame = %v, want ErrStalePatch", err)
	}
	if len(snapshot.Sessions) != 1 {
		t.Fatal("a stale frame changed state")
	}
}

func TestPatchTypedEntriesKeepPriorSnapshotIntact(t *testing.T) {
	before := contracts.Snapshot{
		Projects: []contracts.Project{
			{ID: "old", Name: "old", Branches: []string{"dev"}},
			{ID: "keep", Branches: []string{"main"}},
		},
		RepoRefs: map[string]contracts.RepoRefs{
			"old":  {Generation: 2},
			"keep": {Rows: []contracts.RepoRef{{Name: "main"}}},
		},
	}
	patch := opsFixture(1,
		PatchOp{Domain: contracts.DomainProjects, Op: PatchOpUpsert, ID: "old", Value: json.RawMessage(`{"id":"old"}`)},
		PatchOp{Domain: contracts.DomainRepoRefs, Op: PatchOpRemove, ID: "old"},
		PatchOp{Domain: contracts.DomainCommits, Op: PatchOpUpsert, ID: "a", Value: json.RawMessage(`{"sha":"a","parents":["p"]}`)},
	)
	target := before
	for _, bad := range []PatchOp{
		{Domain: contracts.DomainCommits, Op: PatchOpUpsert, ID: "a", Value: json.RawMessage(`{"sha":"a","parents":5}`)},
		{Domain: contracts.DomainRepoRefs, Op: PatchOpUpsert, ID: "keep", Value: json.RawMessage(`{"rows":false}`)},
	} {
		broken := opsFixture(1, append(slices.Clone(patch.Ops), bad)...)
		applied, report, err := ApplyPatchReport(&target, broken)
		if err == nil || applied || report != (PatchReport{}) || target.Revision != 0 ||
			target.Projects[0].Name != "old" || target.RepoRefs["old"].Generation != 2 || target.Commits != nil {
			t.Fatalf("failed patch leaked changes on %s: %v, %+v", bad.Domain, err, report)
		}
	}
	applied, report, err := ApplyPatchReport(&target, patch)
	if err != nil || !applied || report != (PatchReport{Upserts: 2, Removes: 1}) ||
		target.Projects[0].Name != "" || target.Projects[0].Branches != nil || target.Commits[0].SHA != "a" {
		t.Fatalf("patch failed or merged stale fields: %v, %+v", err, report)
	}
	target.Projects[1].Branches[0] = "changed"
	target.RepoRefs["keep"].Rows[0].Name = "changed"
	if before.Projects[1].Branches[0] != "main" || before.RepoRefs["keep"].Rows[0].Name != "main" ||
		before.Projects[0].Name != "old" || before.RepoRefs["old"].Generation != 2 {
		t.Fatal("nested data in the new snapshot aliases the old one")
	}
}

func TestPatchEntryTypesMatchDomainFields(t *testing.T) {
	for _, domain := range contracts.AllDomains {
		if !ItemDomain(domain) && mapOpDomains[domain] == nil {
			continue
		}
		t.Run(string(domain), func(t *testing.T) {
			var target contracts.Snapshot
			value := json.RawMessage(`{"id":"key","sha":"key"}`)
			patch := opsFixture(1,
				PatchOp{Domain: domain, Op: PatchOpUpsert, ID: "key", Value: value},
				PatchOp{Domain: domain, Op: PatchOpRemove, ID: "key"},
			)
			applied, report, err := ApplyPatchReport(&target, patch)
			if err != nil || !applied || report != (PatchReport{Upserts: 1, Removes: 1}) {
				t.Fatalf("typed patch round trip: %v, %+v", err, report)
			}
		})
	}
}

func TestPatchQueuePreservesUnchangedAnnotations(t *testing.T) {
	note := contracts.Annotation{
		Text:   strings.Repeat("内容", 100),
		Path:   []string{"root", "1", "2", "3", "4", "5", "6", "7", "8"},
		Styles: [][2]string{{"color", "red"}},
	}
	before := contracts.Snapshot{Queue: []contracts.QueuedMessage{{
		ID: "keep", Annotations: []contracts.Annotation{note}, Attachments: []contracts.Attachment{{Name: "file"}},
	}}}
	next := before
	patch := opsFixture(1, PatchOp{Domain: contracts.DomainQueue, Op: PatchOpRemove, ID: "absent"})
	applied, report, err := ApplyPatchReport(&next, patch)
	if err != nil || !applied || report.NoopRemovals != 1 || len(next.Queue) != 1 {
		t.Fatalf("no-op removal: %v, %+v", err, report)
	}
	got := next.Queue[0].Annotations[0]
	if got.Text != note.Text || !slices.Equal(got.Path, note.Path) {
		t.Fatal("no-op removal truncated an existing annotation")
	}
	got.Path[0], got.Styles[0][0], next.Queue[0].Attachments[0].Name = "other", "other", "other"
	if note.Path[0] != "root" || note.Styles[0][0] != "color" || before.Queue[0].Attachments[0].Name != "file" {
		t.Fatal("queue entries borrowed mutable data from the old snapshot")
	}
}

func TestPatchRejectsConflictingEntryIDs(t *testing.T) {
	for _, op := range []PatchOp{
		{Domain: contracts.DomainFiles, Op: PatchOpUpsert, ID: "a", Value: json.RawMessage(`{"id":"a","ID":"b"}`)},
		{Domain: contracts.DomainCommits, Op: PatchOpUpsert, ID: "a", Value: json.RawMessage(`{"sha":"a","SHA":"b"}`)},
	} {
		var target contracts.Snapshot
		if applied, err := ApplyPatch(&target, opsFixture(1, op)); applied || err == nil || target.Revision != 0 {
			t.Errorf("accepted mismatched %s key: %v, %v", op.Domain, applied, err)
		}
	}
}

func TestMessagePatchAndPageUseFirstMatch(t *testing.T) {
	rows := []contracts.Message{{ID: "same", Role: "user"}, {ID: "next"}, {ID: "same", Role: "assistant"}}
	page, err := MessagePageOf(rows, "same", 1, "s", 1, 1)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].ID != "next" {
		t.Errorf("page did not use the first matching anchor: %+v, %v", page, err)
	}
	held := contracts.Snapshot{Messages: map[string][]contracts.Message{"s": rows}}
	patch := opsFixture(1, PatchOp{Domain: contracts.DomainMessages, Op: PatchOpRemoveMessage, SessionID: "s", ID: "same"})
	if _, err := ApplyPatch(&held, patch); err != nil || held.Messages["s"][0].ID != "next" {
		t.Errorf("patch did not use the first matching ID: %v", err)
	}
}

func TestMessageBatchUsesFirstMatchAndRespectsInsertions(t *testing.T) {
	var rows []contracts.Message
	var ops []PatchOp
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		rows = append(rows, contracts.Message{ID: id})
		value, err := json.Marshal(contracts.Message{ID: id, SessionID: "s", Role: "assistant"})
		if err != nil {
			t.Fatal(err)
		}
		ops = append(ops, PatchOp{Domain: contracts.DomainMessages, Op: PatchOpUpsertMessage, ID: id, SessionID: "s", Value: value})
	}
	rows = append(rows, contracts.Message{ID: "a", Role: "user"})
	before := contracts.Snapshot{Messages: map[string][]contracts.Message{"s": rows}}
	next := before
	if _, err := ApplyPatch(&next, opsFixture(1, ops...)); err != nil {
		t.Fatal(err)
	}
	if got := next.Messages["s"]; got[0].Role != "assistant" || got[8].Role != "user" || rows[0].Role != "" {
		t.Fatal("replacement moved or overwrote a duplicate message")
	}
	ops[0].ID, ops[0].Position = "new", PatchPositionHead
	ops[0].Value = json.RawMessage(`{"id":"new","sessionId":"s"}`)
	next = before
	if _, err := ApplyPatch(&next, opsFixture(1, ops...)); err != nil {
		t.Fatal(err)
	}
	if got := next.Messages["s"]; len(got) != 10 || got[0].ID != "new" || got[1].ID != "a" || got[2].Role != "assistant" {
		t.Fatal("insertion left stale message indices")
	}
}

func TestApplyPatchPrunesBodiesForDeletedSessions(t *testing.T) {
	snapshot := contracts.Snapshot{
		Revision: 1,
		Sessions: []contracts.Session{{ID: "kept"}, {ID: "deleted"}},
		Messages: map[string][]contracts.Message{
			"kept":    {{ID: "kept-message", SessionID: "kept"}},
			"deleted": {{ID: "deleted-message", SessionID: "deleted"}},
		},
	}
	sessions, err := json.Marshal([]contracts.Session{{ID: "kept"}})
	if err != nil {
		t.Fatal(err)
	}
	patch := PatchSet{Revision: 2, Domains: []DomainPatch{
		{Domain: contracts.DomainSessions, Value: sessions},
		{Domain: contracts.DomainMessages, Value: json.RawMessage(`{}`)},
	}}
	if _, err := ApplyPatch(&snapshot, patch); err != nil {
		t.Fatal(err)
	}
	if _, ok := snapshot.Messages["deleted"]; ok {
		t.Fatalf("deleted session body survived the sessions+messages patch: %+v", snapshot.Messages)
	}
	if len(snapshot.Messages["kept"]) != 1 || snapshot.Messages["kept"][0].ID != "kept-message" {
		t.Fatalf("kept session body changed: %+v", snapshot.Messages)
	}
}

func TestApplyPatchPrunesBodiesForRemovedSessionOp(t *testing.T) {
	messages := map[string][]contracts.Message{
		"kept":    {{ID: "kept-message", SessionID: "kept"}},
		"deleted": {{ID: "deleted-message", SessionID: "deleted"}},
	}
	snapshot := contracts.Snapshot{
		Revision: 1,
		Sessions: []contracts.Session{{ID: "kept"}, {ID: "deleted"}},
		Messages: messages,
	}
	patch := PatchSet{Revision: 2, Ops: []PatchOp{{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "deleted"}}}
	if _, err := ApplyPatch(&snapshot, patch); err != nil {
		t.Fatal(err)
	}
	if _, ok := snapshot.Messages["deleted"]; ok {
		t.Fatalf("removed session body survived a session remove op: %+v", snapshot.Messages)
	}
	if len(snapshot.Messages["kept"]) != 1 || snapshot.Messages["kept"][0].ID != "kept-message" {
		t.Fatalf("kept session body changed: %+v", snapshot.Messages)
	}
	if _, ok := messages["deleted"]; !ok {
		t.Fatal("session remove pruning mutated the caller's message map")
	}
}

func TestVerifyEntryOpsReplaysTheWholeDelta(t *testing.T) {
	before := contracts.Snapshot{Files: []contracts.File{
		{ID: "a", ProjectID: "p", Path: "a.go", Name: "a.go", Version: 1},
		{ID: "b", ProjectID: "p", Path: "b.go", Name: "b.go", Version: 1},
	}}
	beforeEncoded, known := DomainValue(before, contracts.DomainFiles)
	if !known {
		t.Fatal("the files domain is not readable")
	}
	after := contracts.Snapshot{Files: []contracts.File{
		{ID: "a", ProjectID: "p", Path: "a.go", Name: "a.go", Version: 2},
		{ID: "c", ProjectID: "p", Path: "c.go", Name: "c.go", Version: 1},
	}}
	afterEncoded, _ := DomainValue(after, contracts.DomainFiles)
	changed, err := json.Marshal(contracts.File{ID: "a", ProjectID: "p", Path: "a.go", Name: "a.go", Version: 2})
	if err != nil {
		t.Fatal(err)
	}
	added, err := json.Marshal(contracts.File{ID: "c", ProjectID: "p", Path: "c.go", Name: "c.go", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	ops := []PatchOp{
		{Domain: contracts.DomainFiles, Op: PatchOpRemove, ID: "b"},
		{Domain: contracts.DomainFiles, Op: PatchOpUpsert, ID: "a", Value: changed},
		{Domain: contracts.DomainFiles, Op: PatchOpUpsert, ID: "c", Position: PatchPositionIndexPrefix + "1", Value: added},
	}
	replayed, err := VerifyEntryOps(contracts.DomainFiles, beforeEncoded, ops)
	if err != nil {
		t.Fatal(err)
	}
	if string(replayed) != string(afterEncoded) {
		t.Fatalf("replay = %s, want %s", replayed, afterEncoded)
	}

	if _, err := VerifyEntryOps(contracts.DomainFiles, beforeEncoded, ops[1:]); err != nil {
		t.Fatal(err)
	} else if replayed, _ := VerifyEntryOps(contracts.DomainFiles, beforeEncoded, ops[1:]); string(replayed) == string(afterEncoded) {
		t.Fatal("an ops list that drops the removal still replayed to the post-event section")
	}

	if _, err := VerifyEntryOps(contracts.DomainFiles, beforeEncoded, []PatchOp{{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "s"}}); !errors.Is(err, ErrPatchOpDomain) {
		t.Fatalf("cross-domain verification = %v, want ErrPatchOpDomain", err)
	}
	if _, err := VerifyEntryOps(contracts.Domain("metrics2"), beforeEncoded, nil); !errors.Is(err, ErrUnknownDomain) {
		t.Fatalf("unknown domain = %v, want ErrUnknownDomain", err)
	}
	if _, err := VerifyEntryOps(contracts.DomainFiles, nil, nil); err == nil {
		t.Fatal("verification without a before value succeeded")
	}
}

func TestPatchOpPositionParityWithTheClient(t *testing.T) {
	base := func() contracts.Snapshot {
		return contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{{ID: "s_1"}, {ID: "s_2"}}}
	}
	snapshot := base()
	upsert, err := json.Marshal(contracts.Session{ID: "s_9"})
	if err != nil {
		t.Fatal(err)
	}
	patch := PatchSet{Revision: 2, Ops: []PatchOp{
		{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s_9", Position: "head", Value: upsert},
		{Domain: contracts.DomainSessions, Op: PatchOpRemove, ID: "s_2", Position: "middle"},
	}}
	if _, err := ApplyPatch(&snapshot, patch); err != nil {
		t.Fatalf("remove must ignore position: %v", err)
	}
	if len(snapshot.Sessions) != 2 || snapshot.Sessions[0].ID != "s_9" || snapshot.Sessions[1].ID != "s_1" {
		t.Fatalf("head upsert + remove = %+v", snapshot.Sessions)
	}

	messages := contracts.Snapshot{Revision: 1, Messages: map[string][]contracts.Message{"s_1": {{ID: "m_2"}}}}
	value, err := json.Marshal(contracts.Message{ID: "m_1"})
	if err != nil {
		t.Fatal(err)
	}
	messagePatch := PatchSet{Revision: 2, Ops: []PatchOp{
		{Domain: contracts.DomainMessages, Op: PatchOpUpsertMessage, SessionID: "s_1", ID: "m_1", Position: "head", Value: value},
	}}
	if _, err := ApplyPatch(&messages, messagePatch); err != nil {
		t.Fatal(err)
	}
	if got := messages.Messages["s_1"]; len(got) != 2 || got[0].ID != "m_1" {
		t.Fatalf("upsertMessage head = %+v", got)
	}

	for _, position := range []string{"index:+1", "index:-0", "index:", "HEAD"} {
		snapshot := base()
		bad := PatchSet{Revision: 2, Ops: []PatchOp{
			{Domain: contracts.DomainSessions, Op: PatchOpUpsert, ID: "s_9", Position: position, Value: upsert},
		}}
		if _, err := ApplyPatch(&snapshot, bad); !errors.Is(err, ErrPatchOpPosition) {
			t.Fatalf("position %q = %v, want ErrPatchOpPosition", position, err)
		}
	}
}
