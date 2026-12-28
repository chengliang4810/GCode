package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

func TestWindowCloseSettlesFileSaveAfterDiskWriteBeforeUIResult(t *testing.T) {
	for _, when := range []string{"close", "switch-close", "switch-result", "switch-conflict", "running-job"} {
		t.Run(when, func(t *testing.T) {
			a := fileProjectApp(t)
			a.fileDraftRoot = t.TempDir()
			session := a.state.Sessions[0].ID
			second := addDesktopProject(t, a)
			a.sidebar, a.right, a.files = false, false, false
			a.selectSession(session)
			tt := ui.NewTester(a.View, 1900, 900)
			tt.Frame()
			id := a.projectID + ":internal/layout.go"
			path := filepath.Join(projectBy(t, a, a.projectID).Path, "internal/layout.go")
			pane, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "file", ID: id})
			if !ok {
				t.Fatal("opening workspace leaf")
			}
			tt.Frame()
			enableWorkspaceAutosave(a)
			state := a.leafWorkspaces[pane]
			a.jobs = make(chan appJob, 128)
			editWorkspaceTypes(t, tt, "B", id, "layout.go", state)
			state.FlushAutosaves()
			if len(a.jobs) != 1 {
				t.Fatalf("queued %d jobs for first edit", len(a.jobs))
			}
			job := <-a.jobs
			if when != "running-job" {
				if _, err, snapshotErr := a.runJob(job); err != nil || snapshotErr != nil {
					t.Fatalf("saving B: %v, %v", err, snapshotErr)
				}
			}
			tt.Type("C")
			want := state.PendingAutosaves()[0].Text
			if want == job.Operation.(contracts.ChangeFile).Text {
				t.Fatal("second edit did not reach the editor")
			}
			if when != "close" && when != "running-job" {
				a.selectComposerProject(projectBy(t, a, second))
				if a.projectID != second {
					t.Fatal("project did not switch")
				}
			}
			switch when {
			case "switch-result":
				a.finishDispatchedCommand(job, nil)
				for len(a.jobs) != 0 {
					next := <-a.jobs
					if cmd, ok := next.Operation.(contracts.ChangeFile); ok && cmd.Action == contracts.FileSave {
						_, err, _ := a.runJob(next)
						if err != nil {
							t.Fatal(err)
						}
						a.finishDispatchedCommand(next, nil)
					}
				}
			case "switch-conflict":
				if err := os.WriteFile(path, []byte("external D"), 0600); err != nil {
					t.Fatal(err)
				}
				a.Close()
				files, err := filepath.Glob(filepath.Join(a.fileDraftRoot, "file-recovery", "local", "*.json"))
				if err != nil || len(files) != 1 {
					t.Fatalf("missing or duplicate recovery: %v %v", files, err)
				}
				data, err := os.ReadFile(files[0])
				var draft struct{ Text, Path string }
				if err != nil || json.Unmarshal(data, &draft) != nil || draft.Text != want || draft.Path != "internal/layout.go" {
					t.Fatalf("wrong recovered edit: %+v %v", draft, err)
				}
				want = "external D"
			case "running-job":
				a.jobsDone = make(chan struct{})
				a.startClose()
				if err := job.Operation.Apply(t.Context(), a.service); err != nil {
					close(a.jobsDone)
					t.Fatal(err)
				}
				close(a.jobsDone)
				a.Close()
			default:
				a.Close()
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != want {
				t.Fatalf("latest edit lost: got %q, want %q, err=%v", got, want, err)
			}
			a.Close()
			if _, err := os.Stat(filepath.Join(a.fileDraftRoot, "file-recovery")); when != "switch-conflict" && !os.IsNotExist(err) {
				t.Fatalf("confirmed edits created a recovery file: %v", err)
			}
		})
	}
}

func TestFileSaveRestartFrameSupersedesHigherRevisionJob(t *testing.T) {
	a := fileProjectApp(t)
	old := a.state
	id := old.Projects[0].ID + ":internal/theme.go"
	a.workspace.OpenFile(id)
	restarted := old
	restarted.FileEpoch = contracts.NewID("files")
	restarted.Revision = 1
	if !a.applyEventState(contracts.Event{Snapshot: &restarted}) || a.state.FileEpoch != restarted.FileEpoch {
		t.Fatal("restart was suppressed by the previous host revision")
	}
	old.Revision += 100
	a.apply(old)
	if a.state.FileEpoch != restarted.FileEpoch || !a.workspace.HoldsTab("file", id) {
		t.Fatal("late result restored a stale file identity")
	}
}
