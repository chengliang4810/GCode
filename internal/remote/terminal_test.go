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
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/storage"
	"gcode/internal/testenv"
)

type terminalStreamFixture struct {
	io.Reader
}

func (terminalStreamFixture) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func (terminalStreamFixture) Close() error              { return nil }
func (terminalStreamFixture) Resize(int, int) error     { return nil }

type terminalServiceFixture struct {
	contracts.Service
	reader func(context.Context) io.Reader
}

func (f terminalServiceFixture) OpenTerminal(ctx context.Context, _ string) (contracts.TerminalStream, error) {
	return terminalStreamFixture{Reader: f.reader(ctx)}, nil
}

func terminalStreamRequest(t *testing.T, ctx context.Context, reader func(context.Context) io.Reader) (http.Handler, *http.Request, *Devices, string) {
	t.Helper()
	devices, token := testPairedDevices(t, ScopeControl)
	id := devices.List()[0].ID
	handler, err := (Server{Core: terminalServiceFixture{reader: reader}, Devices: devices, TerminalDevices: map[string]bool{id: true}}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/terminals/fixture/stream", nil)
	request.Header.Set(ProtocolHeader, "2")
	request.Header.Set("Authorization", "Bearer "+token)
	return handler, request, devices, id
}

func TestTerminalStreamClearsWriteDeadlineAfterFlush(t *testing.T) {
	handler, request, _, _ := terminalStreamRequest(t, t.Context(), func(context.Context) io.Reader {
		return bytes.NewBufferString("line\n")
	})
	writer := &eventDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(writer, request)
	if writer.Code != http.StatusOK || writer.Body.String() != "line\n" {
		t.Fatalf("terminal response status=%d body=%q", writer.Code, writer.Body.String())
	}
	if got := writer.deadlines; len(got) != 2 || got[0].IsZero() || !got[1].IsZero() {
		t.Fatalf("want a write deadline followed by a clear, got %v", got)
	}
}

type idleTerminalReader struct {
	ctx   context.Context
	ready chan struct{}
}

func (r idleTerminalReader) Read([]byte) (int, error) {
	close(r.ready)
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func TestTerminalStreamDetachesOnDeviceRevocation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ready := make(chan struct{})
	handler, request, devices, id := terminalStreamRequest(t, ctx, func(ctx context.Context) io.Reader {
		return idleTerminalReader{ctx: ctx, ready: ready}
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(httptest.NewRecorder(), request)
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("the terminal reader did not start")
	}
	if err := devices.Revoke(id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		if ctx.Err() != nil {
			t.Fatal("the stream waited for the request deadline")
		}
	case <-ctx.Done():
		t.Fatal("the idle stream did not detach after revocation")
	}
}

func TestRealRemoteTerminalSurvivesDisconnect(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	directory := t.TempDir()
	if err = core.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: directory, Name: "PTY"}}); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(ctx)
	project := state.Projects[0].ID
	if err = core.Execute(ctx, contracts.Command{Kind: "session.create", ProjectID: project}); err != nil {
		t.Fatal(err)
	}
	state, _ = core.Snapshot(ctx)
	session := state.Sessions[0].ID
	devices, token := testPairedDevices(t, ScopeControl)
	handler, err := (Server{Core: core, Devices: devices, TerminalDevices: map[string]bool{devices.List()[0].ID: true}}).Handler()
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
	if err := unapproved.Execute(ctx, contracts.Command{Kind: "terminal.create", ProjectID: project}); err == nil {
		t.Fatal("paired device created a terminal without explicit permission")
	}
	if err = first.Execute(ctx, contracts.Command{Kind: "terminal.create", ProjectID: project, SessionID: session}); err != nil {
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
		ready := make(chan struct{})
		go func() {
			announced := false
			buf := make([]byte, 4096)
			var tail []byte
			for {
				n, readErr := stream.Read(buf)
				tail = append(tail, buf[:n]...)
				if !announced && bytes.Contains(tail, []byte(testenv.ShellPrompt())) {
					close(ready)
					announced = true
				}
				if bytes.Contains(tail, []byte("\x1b[6n")) {
					_, _ = stream.Write([]byte("\x1b[1;1R"))
					tail = nil
				}
				if len(tail) > 32 {
					tail = tail[len(tail)-32:]
				}
				if readErr != nil {
					return
				}
			}
		}()
		if err := testenv.InitializeShell(stream.Write); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatalf("remote shell did not become ready: %v", ctx.Err())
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
	if err = second.Execute(ctx, contracts.Command{Kind: "terminal.clear", ID: meta.ID}); err != nil {
		t.Fatal(err)
	}
	if err = second.Execute(ctx, contracts.Command{Kind: "terminal.close", ID: meta.ID}); err != nil {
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
	command := contracts.Command{Kind: "terminal.create", ProjectID: project, Path: "../outside"}
	if err := second.Execute(ctx, command); err == nil {
		t.Fatal("terminal accepted a directory outside the project")
	}
	command.Path = "nested"
	command.ID = "terminal_ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if err := second.Execute(ctx, command); err != nil {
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
	if err := second.Execute(ctx, contracts.Command{Kind: "terminal.close", ID: command.ID}); err != nil {
		t.Fatal(err)
	}
}
