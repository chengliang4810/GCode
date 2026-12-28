package workbench

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/linktarget"
	"gcode/internal/linkui"
	"github.com/egoist/mygo/ui"
)

func TestFileActionRetainsTheNameUntilTheHostAcceptsIt(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.ProjectID = snapshot.Projects[0].ID
	var submitted []contracts.ChangeFile
	var finish []func(error) bool
	s.Dispatch = func(command contracts.Operation, done func(error) bool) {
		submitted = append(submitted, command.(contracts.ChangeFile))
		finish = append(finish, done)
	}
	s.requestFileAction("create", "", "workspace")
	tt := ui.NewTester(s.FilesView, 500, 400)
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("report.md")
	if err := tt.Click("Create"); err != nil {
		t.Fatal(err)
	}
	s.performFileAction()
	if len(submitted) != 1 || submitted[0].Path != "report.md" || !s.fileActionOpen.Peek() {
		t.Fatalf("pending operation lost the dialog or duplicated the write: %+v", submitted)
	}
	if _, ok := tt.Find("Close"); !ok {
		t.Fatal("an already submitted operation still offers cancellation")
	}
	const message = "File already exists"
	if !finish[0](errors.New(message)) {
		t.Fatal("the dialog did not consume its own result")
	}
	tt.Frame()
	if s.fileActionName.Peek() != "report.md" || !tt.HasText(message) {
		t.Fatalf("the dialog discarded the name or error: %q", s.fileActionName.Peek())
	}
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("report-edited.md")
	if err := tt.Click("Create"); err != nil {
		t.Fatal(err)
	}
	if len(submitted) != 2 || submitted[1].Path != "report-edited.md" {
		t.Fatalf("retry did not submit the corrected name as a separate request: %+v", submitted)
	}
	if finish[0](nil) || !s.fileActionOpen.Peek() {
		t.Fatal("an old result closed the corrected form")
	}
	if !finish[1](nil) || s.fileActionOpen.Peek() {
		t.Fatal("a successful retry did not close the dialog")
	}
}

func TestFileContextRevealsOnlyLocalFiles(t *testing.T) {
	for _, local := range []bool{true, false} {
		t.Run(fmt.Sprint(local), func(t *testing.T) {
			s := linkWorkspace(t)
			s.ProjectID = "project"
			s.snapshot.Files = []contracts.File{{ID: "file", ProjectID: "project", Path: "report.xlsx", Name: "report.xlsx", Kind: "file"}}
			var revealed string
			s.OnLinkConfig = func(string, string) linkui.Config {
				return linkui.Config{
					Resolve: func(raw string) (linkui.Destination, bool) {
						return linkui.Destination{Kind: linktarget.File, Local: local}, true
					},
					Reveal: func(raw string) { revealed = raw },
				}
			}
			tt := ui.NewTester(s.FilesView, 400, 600)
			if err := tt.RightClick("report.xlsx"); err != nil {
				t.Fatal(err)
			}
			if slices.Contains(tt.Menu(), "Show in folder") != local {
				t.Fatalf("incorrect reveal availability: %v", tt.Menu())
			}
			if local {
				if err := tt.ChooseMenuItem("Show in folder"); err != nil {
					t.Fatal(err)
				}
				if revealed != "report.xlsx" {
					t.Fatalf("reveal targeted wrong file: %q", revealed)
				}
			}
		})
	}
}

func TestCreateNeedsOriginalDirectory(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.ProjectID = snapshot.Projects[0].ID
	for _, kind := range []string{"create", "mkdir"} {
		s.requestFileAction(kind, s.ProjectID+":removed", "workspace")
		s.fileActionName.Set("keep.txt")
		s.performFileAction()
		if !s.fileActionOpen.Peek() || s.fileActionError.Peek() == "" || s.fileActionName.Peek() != "keep.txt" || s.fileActionPending.Peek() != nil {
			t.Fatal("missing parent was treated as project root")
		}
	}
}
