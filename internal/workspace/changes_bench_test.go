package workspace

import (
	"fmt"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkBatchChangeEvent(b *testing.B) {
	for _, size := range []struct{ existing, batch, hits int }{
		{100, 1, 1}, {100, 4, 2}, {512, 512, 512},
		{5000, 128, 64}, {20000, 1, 1}, {20000, 512, 256},
	} {
		b.Run(fmt.Sprintf("existing%d/batch%d/hits%d", size.existing, size.batch, size.hits), func(b *testing.B) {
			session := contracts.Session{ID: "active"}
			orig := make([]contracts.Change, size.existing)
			batch := make([]contracts.Change, size.batch)
			for i := range batch {
				batch[i] = contracts.Change{ID: "edit", SessionID: session.ID, Path: fmt.Sprintf("src/file%04d.go", i), Status: "modified", OldContent: "var n = 2\n", NewContent: "var n = 3\n"}
			}
			// Other sessions can edit the same paths. Spread prior edits throughout the snapshot.
			for i := range orig {
				orig[i] = contracts.Change{ID: fmt.Sprint(i), SessionID: fmt.Sprintf("other%d", i/512), Path: fmt.Sprintf("src/file%04d.go", i%512), Status: "modified", OldContent: "var n = 1\n", NewContent: "var n = 2\n"}
			}
			for i := range size.hits {
				row := &orig[(i+1)*len(orig)/size.hits-1]
				row.SessionID, row.Path = session.ID, batch[i].Path
			}
			state := contracts.Snapshot{Changes: make([]contracts.Change, len(orig), len(orig)+len(batch))}
			b.ReportAllocs()
			for b.Loop() {
				state.Changes = state.Changes[:len(orig)]
				copy(state.Changes, orig)
				plans := PlanChanges(state.Changes, session.ID, batch)
				plans.Compute()
				if !plans.Current(state.Changes, session.ID) {
					b.Fatal("stale")
				}
				plans.Apply(&state, session)
				if len(state.Changes) != len(orig)+len(batch)-size.hits || state.Changes[len(orig)-1].NewContent != batch[0].NewContent {
					b.Fatal("bad merge")
				}
			}
		})
	}
}
