package workbench

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Both workspace file drag sources - the explorer tree and the search results -
// report their drag starting and ending through OnFileDrag, so a host with drop
// targets over its own hit areas, like the shell's seam handles, steps them
// aside while a file or directory travels.
func TestFileRowsReportDragActivity(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	s.SwitchSession("first")
	var heard []bool
	s.OnFileDrag = func(held bool) { heard = append(heard, held) }
	tt := ui.NewTester(s.FilesView, 286, 600)
	tt.Frame()
	drag := func(name string) {
		t.Helper()
		row, ok := tt.Find(name)
		if !ok {
			t.Fatalf("file row %q missing", name)
		}
		from := row.Center()
		heard = nil
		tt.Press(from, 0)
		tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
		tt.Frame()
		if len(heard) != 1 || !heard[0] {
			t.Fatalf("dragging %q reported %v, want [true] while held", name, heard)
		}
		tt.Release(ui.Point{X: from.X + 8, Y: from.Y + 8})
		tt.Frame()
		if len(heard) != 2 || heard[1] {
			t.Fatalf("releasing %q reported %v, want true then false", name, heard)
		}
	}
	drag("README.md")
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Type("layout")
	tt.Frame()
	if len(s.search.rows) != 2 {
		t.Fatalf("fixture search returned %d rows, want 2", len(s.search.rows))
	}
	drag("layout.go")
}

// beginFileDrag presses one file row and moves past the drag threshold, so the
// drag is in flight, and returns the point the pointer now holds.
func beginFileDrag(t *testing.T, tt *ui.Tester, name string) ui.Point {
	t.Helper()
	row, ok := tt.Find(name)
	if !ok {
		t.Fatalf("file row %q missing", name)
	}
	from := row.Center()
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.Frame()
	return ui.Point{X: from.X + 8, Y: from.Y + 8}
}

// A file drag reports its end however the gesture finishes: Escape cancels
// it, the pointer is let go outside the window, or the explorer rebuilds its
// rows while the drag is held. A host listening to OnFileDrag steps its seam
// handles aside on true and brings them back on false, so a missing false
// would hide them for good.
func TestFileDragEndsReported(t *testing.T) {
	for _, mode := range []string{"escape", "outside window", "row rebuilt"} {
		t.Run(mode, func(t *testing.T) {
			s, _, _ := testWorkspace(t)
			s.ProjectID = s.snapshot.Projects[0].ID
			s.SwitchSession("first")
			var heard []bool
			s.OnFileDrag = func(held bool) { heard = append(heard, held) }
			tt := ui.NewTester(s.FilesView, 286, 600)
			tt.Frame()
			at := beginFileDrag(t, tt, "README.md")
			if len(heard) != 1 || !heard[0] {
				t.Fatalf("starting the drag reported %v, want [true]", heard)
			}
			switch mode {
			case "escape":
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
			case "outside window":
				tt.MoveTo(ui.Point{X: 500, Y: 800})
				tt.Frame()
				tt.Release(ui.Point{X: 500, Y: 800})
				tt.Frame()
			case "row rebuilt":
				s.refreshExplorer()
				tt.Frame()
				if _, ok := tt.Find("README.md"); !ok {
					t.Fatal("the rebuilt explorer lost the dragged row")
				}
				tt.Release(at)
				tt.Frame()
			}
			if len(heard) != 2 || heard[1] {
				t.Fatalf("the drag ended reported %v, want [true false]", heard)
			}
		})
	}
}
