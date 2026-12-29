package remote

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
	"gcode/internal/testenv"
)

func terminalStreamRequest(t *testing.T, ctx context.Context, finished bool) (http.Handler, *http.Request, *Devices, string) {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	if err := core.CreateTerminal(ctx, contracts.CreateTerminal{}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(ctx)
	if err != nil || len(snapshot.Terminals) != 1 {
		t.Fatalf("no terminal: %v", err)
	}
	tid := snapshot.Terminals[0].ID
	stream, err := core.OpenTerminal(ctx, tid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	if err := testenv.AwaitShell(ctx, stream); err != nil {
		t.Fatal(err)
	}
	if finished {
		events, err := core.Subscribe(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Write([]byte("exit 0\r")); err != nil {
			t.Fatal(err)
		}
		for {
			select {
			case event, ok := <-events:
				if !ok {
					t.Fatal("terminal subscription closed")
				}
				if event.Kind != contracts.EventTerminalExited {
					continue
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			break
		}
	}
	devices, token := testPairedDevices(t, hostauth.Control)
	id := devices.List()[0].ID
	devices.SetTerminalDevices(map[string]bool{id: true})
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/terminals/"+tid+"/stream", nil)
	request.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
	request.Header.Set("Authorization", "Bearer "+token)
	return handler, request, devices, id
}

func TestTerminalStreamClearsWriteDeadlineAfterFlush(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	handler, request, _, _ := terminalStreamRequest(t, ctx, true)
	writer := &eventDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(writer, request)
	if writer.Code != http.StatusOK || !bytes.Contains(writer.Body.Bytes(), []byte(testenv.ShellPrompt())) {
		t.Fatalf("terminal history status=%d size=%d", writer.Code, writer.Body.Len())
	}
	deadlines := writer.deadlines
	if len(deadlines) == 0 || len(deadlines)%2 != 0 {
		t.Fatalf("unexpected deadlines: %v", deadlines)
	}
	for i := 0; i < len(deadlines); i += 2 {
		if deadlines[i].IsZero() || !deadlines[i+1].IsZero() {
			t.Fatalf("write deadline was not reset: %v", deadlines)
		}
	}
}

func TestTerminalStreamDetachesOnDeviceRevocation(t *testing.T) {
	t.Run("remove device", func(t *testing.T) { checkTerminalDetach(t, true) })
	t.Run("turn off terminal", func(t *testing.T) { checkTerminalDetach(t, false) })
}

func checkTerminalDetach(t *testing.T, remove bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	handler, request, devices, id := terminalStreamRequest(t, ctx, false)
	server := httptest.NewServer(handler)
	defer server.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+request.URL.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = request.Header
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("open stream: %v", response.Status)
	}
	if !devices.List()[0].Online {
		t.Fatal("terminal stream is missing from the device's connection state")
	}
	if remove {
		if err := devices.Revoke(id); err != nil {
			t.Fatal(err)
		}
	} else {
		devices.SetTerminalDevices(nil)
		if len(devices.List()) != 1 {
			t.Fatal("changing terminal access unpaired the device")
		}
		rejected, err := server.Client().Do(req.Clone(ctx))
		if err != nil {
			t.Fatal(err)
		}
		rejected.Body.Close()
		if rejected.StatusCode != http.StatusForbidden {
			t.Fatalf("new stream after terminal access disabled: %v", rejected.Status)
		}
		devices.SetTerminalDevices(map[string]bool{id: true})
	}
	read := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, response.Body); read <- err }()
	select {
	case err := <-read:
		if err != nil || ctx.Err() != nil {
			t.Fatalf("revocation: %v, %v", err, ctx.Err())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the stream stayed open after revocation")
	}
	if !remove && devices.List()[0].Online {
		t.Fatal("closed stream still marked online")
	}
}

func TestRealRemoteTerminalSurvivesDisconnect(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	directory := t.TempDir()
	if err = core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: directory, Name: "PTY"}}); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(ctx)
	project := state.Projects[0].ID
	if err = core.CreateSession(ctx, contracts.CreateSession{ProjectID: project}); err != nil {
		t.Fatal(err)
	}
	state, _ = core.Snapshot(ctx)
	session := state.Sessions[0].ID
	devices, token := testPairedDevices(t, hostauth.Control)
	devices.SetTerminalDevices(map[string]bool{devices.List()[0].ID: true})
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	connect := func() *Client {
		client, connectErr := NewClient(host.URL, token)
		if connectErr != nil {
			t.Fatal(connectErr)
		}
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
	first := connect()
	otherCode, _, err := devices.IssueCode()
	if err != nil {
		t.Fatal(err)
	}
	_, otherToken, err := devices.Pair(otherCode, "Unapproved phone")
	if err != nil {
		t.Fatal(err)
	}
	unapproved, err := NewClient(host.URL, otherToken)
	if err != nil {
		t.Fatal(err)
	}
	defer unapproved.Close()
	if err := unapproved.CreateTerminal(ctx, contracts.CreateTerminal{ProjectID: project}); err == nil {
		t.Fatal("paired device created a terminal without explicit permission")
	}
	if err = first.CreateTerminal(ctx, contracts.CreateTerminal{ProjectID: project, SessionID: session}); err != nil {
		t.Fatal(err)
	}
	state, err = first.Snapshot(ctx, session)
	if err != nil || len(state.Terminals) != 1 {
		t.Fatalf("terminal creation failed: %v", err)
	}
	meta := state.Terminals[0]
	deniedState, err := unapproved.Snapshot(ctx, session)
	if err != nil || len(deniedState.Terminals) != 0 {
		t.Fatalf("unapproved device received terminal state: %v", err)
	}
	if deniedStream, err := unapproved.OpenTerminal(ctx, meta.ID); err == nil {
		_ = deniedStream.Close()
		t.Fatal("unapproved device opened a terminal stream")
	}
	if meta.CWD != directory || meta.SessionID != session || meta.Status != "running" {
		t.Fatalf("incorrect terminal metadata: %+v", meta)
	}
	attach := func(client *Client) contracts.TerminalStream {
		stream, attachErr := client.OpenTerminal(ctx, meta.ID)
		if attachErr != nil {
			t.Fatal(attachErr)
		}
		t.Cleanup(func() { _ = stream.Close() })
		if err := testenv.AwaitShell(ctx, stream); err != nil {
			t.Fatalf("remote shell did not become ready: %v", err)
		}
		return stream
	}
	stream := attach(first)
	if err = stream.Resize(111, 39); err != nil {
		t.Fatal(err)
	}
	state, _ = first.Snapshot(ctx, session)
	if state.Terminals[0].Columns != 111 || state.Terminals[0].Rows != 39 {
		t.Fatal("resize did not reach the host")
	}
	writeProof := func(stream contracts.TerminalStream, name, content string, delayed bool) {
		t.Helper()
		command := "printf '%s' '" + content + "' > '" + name + "'"
		delay := "sleep 1; "
		if runtime.GOOS == "windows" {
			command = "[IO.File]::WriteAllText((Join-Path (Get-Location) '" + name + "'), '" + content + "')"
			delay = "Start-Sleep -Milliseconds 500; "
		}
		if delayed {
			command = delay + command
		}
		if _, writeErr := stream.Write([]byte(command + "\r")); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	waitProof := func(name, expected string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			data, readErr := os.ReadFile(filepath.Join(directory, name))
			if readErr == nil && string(data) == expected {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("real remote shell did not write %s", name)
	}
	writeProof(stream, "remote.txt", "远程终端", false)
	waitProof("remote.txt", "远程终端")
	writeProof(stream, "disconnected.txt", "host-owned", true)
	_ = stream.Close()
	_ = first.Close()
	waitProof("disconnected.txt", "host-owned")
	second := connect()
	resumed := attach(second)
	writeProof(resumed, "reconnected.txt", "same-process", false)
	waitProof("reconnected.txt", "same-process")
	if err = second.UpdateTerminal(ctx, contracts.UpdateTerminal{Action: contracts.TerminalClear, ID: meta.ID}); err != nil {
		t.Fatal(err)
	}
	if err = second.CloseTerminal(ctx, contracts.CloseTerminal{ID: meta.ID}); err != nil {
		t.Fatal(err)
	}
	state, _ = second.Snapshot(ctx, session)
	if len(state.Terminals) != 0 {
		t.Fatal("closed terminal remained in snapshot")
	}
	if _, err = second.OpenTerminal(ctx, meta.ID); err == nil {
		t.Fatal("closed process accepted a new connection")
	}
	if err := os.Mkdir(filepath.Join(directory, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	command := contracts.CreateTerminal{ProjectID: project, Path: "../outside"}
	if err := command.Apply(ctx, second); err == nil {
		t.Fatal("terminal accepted a directory outside the project")
	}
	command.Path = "nested"
	command.ID = "terminal_ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if err := command.Apply(ctx, second); err != nil {
		t.Fatal(err)
	}
	state, err = second.Snapshot(ctx)
	if err != nil || len(state.Terminals) != 1 || state.Terminals[0].ID != command.ID {
		t.Fatalf("nested terminal was not created: %+v, %v", state.Terminals, err)
	}
	wantCWD, err := filepath.EvalSymlinks(filepath.Join(directory, "nested"))
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Clean(state.Terminals[0].CWD); got != filepath.Clean(wantCWD) {
		t.Fatalf("nested terminal CWD = %q, want %q", got, wantCWD)
	}
	if err := second.CloseTerminal(ctx, contracts.CloseTerminal{ID: command.ID}); err != nil {
		t.Fatal(err)
	}
}
