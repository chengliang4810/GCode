package workbench

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/testenv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func workspaceWithTerminal(t *testing.T) (*State, *gcodehost.Host, contracts.Snapshot) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Setenv("SHELL", "/bin/sh")
		t.Setenv("PS1", testenv.ShellPrompt())
		t.Setenv("ENV", "")
	}
	s, core, snapshot := testWorkspace(t)
	s.ProjectID = snapshot.Projects[0].ID
	if err := core.CreateTerminal(t.Context(), contracts.CreateTerminal{ProjectID: s.ProjectID}); err != nil {
		t.Fatal(err)
	}
	snapshot = projectSnapshot(t, core)
	if len(snapshot.Terminals) != 1 || snapshot.Terminals[0].Status != "running" {
		t.Fatal("host did not start a terminal")
	}
	s.Update(snapshot)
	return s, core, snapshot
}

func TestTerminalDisplaysStorageFailure(t *testing.T) {
	s, _, _ := testWorkspace(t)
	message := "The latest terminal output could not be saved."
	v := &terminalView{meta: contracts.Terminal{ID: "history", StorageError: message}}
	s.terminals["history"] = v
	s.choose("terminal", "history", "Terminal")
	tt := ui.NewTester(s.Body, 640, 400)
	defer tt.Close()
	if !tt.HasText(message) {
		t.Fatal("terminal storage failure was hidden")
	}
	v.fail("Terminal stream closed.")
	tt.Frame()
	if !tt.HasText(v.err) || !tt.HasText(message) {
		t.Fatal("the active terminal did not replace the spinner after loading")
	}
}

func TestTerminalReportsLateConnectionFailureWithoutReselectingTab(t *testing.T) {
	s, _, _ := testWorkspace(t)
	v := &terminalView{meta: contracts.Terminal{ID: "pending"}}
	s.terminals[v.meta.ID] = v
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.terminalView(v.meta.ID) })
	}, 420, 280)
	tt.Frame()
	v.fail(io.ErrClosedPipe.Error())
	tt.Frame()
	if !tt.HasText(io.ErrClosedPipe.Error()) {
		t.Fatal("terminal stayed on the loading view after the connection failed")
	}
}

func TestTerminalResourceClosesAcrossLateDelivery(t *testing.T) {
	for _, name := range []string{"before delivery", "after delivery", "concurrent delivery"} {
		t.Run(name, func(t *testing.T) {
			var slot closeSlot
			resource, peer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer peer.Close()
			defer resource.Close()
			switch name {
			case "before delivery":
				slot.close()
				if slot.install(resource) {
					t.Fatal("closed owner accepted a late resource")
				}
			case "after delivery":
				if !slot.install(resource) {
					t.Fatal("live owner rejected a resource")
				}
			case "concurrent delivery":
				var jobs sync.WaitGroup
				jobs.Go(func() { slot.install(resource) })
				jobs.Go(slot.close)
				jobs.Wait()
			}
			slot.close()
			slot.close()
			if _, err := peer.Write([]byte("x")); err == nil {
				t.Fatal("closing a terminal did not release the reader")
			}
		})
	}
}

func TestTerminalSnapshotRemovalClosesAndPreservesActiveTab(t *testing.T) {
	s, core, snapshot := workspaceWithTerminal(t)
	id := snapshot.Terminals[0].ID
	s.OpenSurface("terminal")
	v := s.terminals[id]
	if v == nil {
		t.Fatal("terminal view did not open")
	}
	stream, err := core.OpenTerminal(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !v.resource.install(stream) {
		t.Fatal("active tab rejected the terminal")
	}
	s.OpenSurface("history")
	if err := core.CloseTerminal(t.Context(), contracts.CloseTerminal{ID: id}); err != nil {
		t.Fatal(err)
	}
	s.Update(projectSnapshot(t, core))
	if s.ActiveKind() != "history" || s.TabCount() != 1 || len(s.terminals) != 0 {
		t.Fatalf("stale terminal remains or active tab changed: %s, %d, %d", s.ActiveKind(), s.TabCount(), len(s.terminals))
	}
	if _, err := stream.Write([]byte("x")); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("removed stream remained open: %v", err)
	}
}

func TestTerminalRejectsInvalidResizeAndSuppressesDuplicates(t *testing.T) {
	_, core, snapshot := workspaceWithTerminal(t)
	stream, err := core.OpenTerminal(t.Context(), snapshot.Terminals[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if err := stream.Resize(0, 24); err == nil {
		t.Fatal("zero columns accepted")
	}
	if err := stream.Resize(123, 37); err != nil {
		t.Fatal(err)
	}
	after := projectSnapshot(t, core)
	if after.Terminals[0].Columns != 123 || after.Terminals[0].Rows != 37 {
		t.Fatal("the host did not publish the new size")
	}
	if err := stream.Resize(123, 37); err != nil {
		t.Fatal(err)
	}
	if got := projectSnapshot(t, core).Revision; got != after.Revision {
		t.Fatalf("duplicate resize changed revision %d to %d", after.Revision, got)
	}
}

func TestTerminalOutsideProjectDoesNotReuseProjectWorkingDirectory(t *testing.T) {
	s, core, snapshot := workspaceWithTerminal(t)
	project := snapshot.Terminals[0]
	s.ProjectID = ""
	s.OpenSurface("terminal")
	if s.HoldsTab("terminal", project.ID) {
		t.Fatal("a standalone workspace reused a project terminal")
	}
	for _, terminal := range projectSnapshot(t, core).Terminals {
		if terminal.ProjectID == "" && terminal.SessionID == "" && terminal.CWD != project.CWD && s.HoldsTab("terminal", terminal.ID) {
			return
		}
	}
	t.Fatalf("standalone terminal missing, pending=%t err=%q", s.pendingTerminal, s.Error)
}

func TestTerminalScopesKeepSeparateHostProcesses(t *testing.T) {
	s, core, snapshot := workspaceWithTerminal(t)
	canvas := snapshot.Terminals[0].ID
	s.OpenSurface("terminal")
	if !s.HoldsTab("terminal", canvas) {
		t.Fatal("project terminal was not reused")
	}
	id := snapshot.Sessions[0].ID
	s.SwitchSession(id)
	s.OpenSurface("terminal")
	updated, err := core.Snapshot(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var scoped string
	for _, terminal := range updated.Terminals {
		if terminal.SessionID == id {
			scoped = terminal.ID
			break
		}
	}
	view := s.terminals[scoped]
	if view == nil || scoped == canvas || !s.HoldsTab("terminal", scoped) || s.HoldsTab("terminal", canvas) {
		t.Fatalf("session terminal missing or shared with project, pending=%t err=%q", s.pendingTerminal, s.Error)
	}

	s.SwitchSession("")
	s.Update(projectSnapshot(t, core))
	if !s.HoldsTab("terminal", canvas) || s.HoldsTab("terminal", scoped) {
		t.Fatal("switching back lost the project terminal or carried over a session tab")
	}
	s.SwitchSession(id)
	s.Update(updated)
	if !s.HoldsTab("terminal", scoped) || s.terminals[scoped] != view {
		t.Fatal("a project-only snapshot detached the session terminal")
	}
	if err := core.CloseTerminal(t.Context(), contracts.CloseTerminal{ID: scoped}); err != nil {
		t.Fatal(err)
	}
	closed, err := core.Snapshot(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	s.Update(closed)
	if s.HoldsTab("terminal", scoped) || s.terminals[scoped] != nil {
		t.Fatal("session snapshot retained the closed terminal")
	}
}

func TestTerminalStreamDeliversUnicodeAndClosesTheReader(t *testing.T) {
	_, core, snapshot := workspaceWithTerminal(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	stream, err := core.OpenTerminal(ctx, snapshot.Terminals[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if err := testenv.InitializeShell(stream.Write); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	readUntil := func(marker string) {
		t.Helper()
		buf := make([]byte, 4096)
		for !bytes.Contains(output.Bytes(), []byte(marker)) {
			n, err := stream.Read(buf)
			if err != nil {
				t.Fatalf("terminal did not emit %q: %v", marker, err)
			}
			output.Write(buf[:n])
			if bytes.Contains(output.Bytes(), []byte("\x1b[6n")) {
				if _, err := stream.Write([]byte("\x1b[1;1R")); err != nil {
					t.Fatal(err)
				}
				output.Reset()
			}
		}
	}
	readUntil(testenv.ShellPrompt())
	command := "printf '%s%s\\n' '测试' '完成'"
	if runtime.GOOS == "windows" {
		command = "Write-Output ('测试'+'完成')"
	}
	if _, err := stream.Write([]byte(command + "\r")); err != nil {
		t.Fatal(err)
	}
	readUntil("测试完成")
	done := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, stream); done <- err }()
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("terminal reader did not finish on close")
	}
	if _, err := stream.Write([]byte("x")); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("write after close returned %v", err)
	}
}
