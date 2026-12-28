package pinchtab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/browser"
	"gcode/internal/processutil"
)

func testEngine(t *testing.T) *Engine {
	t.Helper()
	path := os.Getenv("GCODE_TEST_PINCHTAB")
	if path == "" {
		t.Skip("set GCODE_TEST_PINCHTAB to the PinchTab v0.15.2 executable")
	}
	tmp := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, tmp)
	}
	t.Setenv("PINCHTAB_CONFIG", filepath.Join(tmp, "unrelated.json"))
	t.Setenv("PINCHTAB_TOKEN", "unrelated")
	t.Setenv("PINCHTAB_PORT", "1")
	e := New(path, os.Getenv("GCODE_TEST_CHROME"))
	t.Cleanup(e.Shutdown)
	return e
}

func TestRealConfig(t *testing.T) {
	e := testEngine(t)
	dir := t.TempDir()
	chrome, err := FindChrome(e.chrome)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), e.executable, "config", "validate")
	cmd.Dir = dir
	cmd.Env = bridgeEnvironment(dir)
	processutil.HideConsole(cmd)
	binary, err := browserExecutable(cmd, chrome)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeConfig(dir, binary, "test-local-validation-only-abcdefghijklmnopqrstuvwxyz"); err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("pinchtab config validate: %v %s", err, out)
	}
}

func TestRealSharedLimitAndSwitch(t *testing.T) {
	root := testEngine(t)
	root.slots = make(chan struct{}, 1)
	old, current := root.Fork(), root.Fork()
	defer old.Shutdown()
	defer current.Shutdown()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>isolated</title>") }))
	defer srv.Close()
	ctx := t.Context()
	target := browser.Target{SessionID: "same", Automated: true}
	if _, err := old.Open(ctx, target, srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := current.Open(ctx, target, srv.URL); !errors.Is(err, browser.ErrCapacity) {
		t.Fatalf("shared limit bypassed: %v", err)
	}
	old.Shutdown()
	if _, err := current.Open(ctx, target, srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Open(ctx, target, srv.URL); !errors.Is(err, browser.ErrUnavailable) {
		t.Fatalf("old request reopened: %v", err)
	}
	if len(root.slots) != 1 || len(old.sessions) != 0 {
		t.Fatal("incorrect slot ownership")
	}
	current.Release(target.SessionID)
	if len(root.slots) != 0 {
		t.Fatal("slot not released")
	}
}

func TestRealIsolation(t *testing.T) {
	e := testEngine(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><p id=v></p><script>
        document.getElementById("v").textContent="previous "+(localStorage.item||"empty");
        localStorage.item=location.pathname.slice(1);
        </script>`)
	}))
	defer srv.Close()
	a := browser.Target{SessionID: "A", Automated: true}
	b := browser.Target{SessionID: "B", Automated: true}
	ctx := t.Context()
	opened := make(chan error, 2)
	for _, target := range []browser.Target{a, b} {
		go func() {
			_, err := e.Open(ctx, target, srv.URL+"/"+target.SessionID)
			opened <- err
		}()
	}
	if err := errors.Join(<-opened, <-opened); err != nil {
		t.Fatal(err)
	}
	pa, pb := e.sessions["A"].page, e.sessions["B"].page
	if pa.dir == pb.dir || pa.token == pb.token || pa.base == pb.base || pa.tab.ID == pb.tab.ID {
		t.Fatal("shared session state")
	}
	for _, p := range []*page{pa, pb} {
		if _, err := os.Stat(filepath.Join(p.dir, "profiles", "isolated", "Default", "Preferences")); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(p.base, "http://127.0.0.1:") {
			t.Fatal("not on loopback")
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pb.base+"/tabs", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+pa.token)
	resp, err := pb.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong session token accepted: HTTP %d", resp.StatusCode)
	}
	if err := e.Close(ctx, browser.Target{SessionID: a.SessionID, TabID: pb.tab.ID, Automated: true}); !errors.Is(err, browser.ErrTab) {
		t.Fatalf("cross-session close: %v", err)
	}
	for _, target := range []browser.Target{a, b} {
		waitText(t, e, target, "previous empty")
		if _, err := e.Open(ctx, target, srv.URL+"/again"); err != nil {
			t.Fatal(err)
		}
		waitText(t, e, target, "previous "+target.SessionID)
	}
	e.Release(a.SessionID)
	if _, err := os.Stat(pa.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("old profile survived Release", err)
	}
	waitText(t, e, b, "previous B")
	if _, err := e.Open(ctx, a, srv.URL+"/new"); err != nil {
		t.Fatal(err)
	}
	waitText(t, e, a, "previous empty")
	e.Shutdown()
	if _, err := os.Stat(pb.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("profile survived Shutdown", err)
	}
	if _, err := e.Open(ctx, b, srv.URL); !errors.Is(err, browser.ErrUnavailable) {
		t.Fatalf("restart after Shutdown: %v", err)
	}
}

func TestRealCrashAndIdle(t *testing.T) {
	e := testEngine(t)
	e.idle = 2 * time.Second
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>test</title>ready")
	}))
	defer srv.Close()
	ctx := t.Context()
	target := browser.Target{SessionID: "crash", Automated: true}
	if _, err := e.Open(ctx, target, srv.URL); err != nil {
		t.Fatal(err)
	}
	first := e.sessions[target.SessionID].page
	if err := first.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-first.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("bridge did not exit")
	}
	if _, err := e.Open(ctx, target, srv.URL); err != nil {
		t.Fatal(err)
	}
	second := e.sessions[target.SessionID].page
	if second.dir == first.dir || second.cmd.Process.Pid == first.cmd.Process.Pid {
		t.Fatal("did not recover in a fresh browser")
	}
	if _, err := os.Stat(first.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("crashed profile remains", err)
	}
	if err := second.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-second.exited
	if _, err := e.Read(ctx, target, false); !errors.Is(err, browser.ErrTab) {
		t.Fatalf("read restarted crashed browser: %v", err)
	}
	if _, err := e.Open(ctx, target, srv.URL); err != nil {
		t.Fatal(err)
	}
	last := e.sessions[target.SessionID].page
	select {
	case <-last.exited:
	case <-time.After(8 * time.Second):
		t.Fatal("idle process still running")
	}
	e.Release(target.SessionID)
	if _, err := os.Stat(last.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("idle profile remains", err)
	}
}

func TestRealCancellation(t *testing.T) {
	e := testEngine(t)
	reached := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/held" {
			select {
			case reached <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
			case <-time.After(15 * time.Second):
			}
			return
		}
		fmt.Fprint(w, "<title>loaded</title>")
	}))
	defer srv.Close()
	target := browser.Target{SessionID: "busy", Automated: true}
	for _, how := range []string{"cancel", "release", "shutdown"} {
		if _, err := e.Open(t.Context(), target, srv.URL); err != nil {
			t.Fatal(err)
		}
		p := e.sessions[target.SessionID].page
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := e.Open(ctx, target, srv.URL+"/held")
			done <- err
		}()
		select {
		case <-reached:
		case err := <-done:
			cancel()
			t.Fatalf("navigation finished early: %v", err)
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatal("navigation did not arrive")
		}
		pending, stop := context.WithTimeout(t.Context(), 80*time.Millisecond)
		_, err := e.Read(pending, target, false)
		stop()
		if !errors.Is(err, context.DeadlineExceeded) {
			cancel()
			t.Fatalf("queued cancellation: %v", err)
		}
		switch how {
		case "cancel":
			cancel()
		case "release":
			e.Release(target.SessionID)
		case "shutdown":
			e.Shutdown()
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("%s: %v", how, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not interrupt navigation", how)
		}
		if _, err := os.Stat(p.dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s left temporary data", how)
		}
	}
}

func TestRealBridge(t *testing.T) {
	e := testEngine(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/next" {
			fmt.Fprint(w, "<title>Next</title><p>Second page</p>")
			return
		}
		fmt.Fprint(w, `<!doctype html><title>PinchTab test</title><p id="msg">Hello GCode</p>
        <input id=q aria-label="Search"><button id=show>Show</button><input type=password aria-label="Private">
        <input type=text autocomplete=one-time-code aria-label="Code"><a href="/next" download>File</a>
        <p id=out></p><div style="height:5000px"></div><p id=scrollresult>Top</p>
        <script>
        document.getElementById('msg').textContent+=' automated='+navigator.webdriver;
        const q=document.getElementById("q"),out=document.getElementById("out");
        document.getElementById("show").onclick=()=>out.textContent="clicked "+q.value;
        q.onkeydown=(e)=>out.textContent="key "+(e.key===" "?"Space":e.key)+" "+q.value;
        window.onscroll=()=>document.getElementById('scrollresult').textContent="moved "+scrollY;
        </script>`)
	}))
	defer srv.Close()
	target := browser.Target{SessionID: "test", Automated: true}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	tab, err := e.Open(ctx, target, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	if tab.ID == "" || !tab.Automated || !tab.Active || tab.Title != "PinchTab test" {
		t.Fatalf("tab=%+v", tab)
	}
	target.TabID = tab.ID
	text, err := e.Read(ctx, target, false)
	if err != nil || !strings.Contains(text, "Hello GCode automated=true") {
		t.Fatalf("read text %q: %v", text, err)
	}
	dom, err := e.Read(ctx, target, true)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Selector, Role, Name string }
	if err := json.Unmarshal([]byte(dom), &rows); err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{}
	for _, row := range rows {
		refs[row.Name] = row.Selector
	}
	for _, name := range []string{"Search", "Show", "Private", "Code", "File"} {
		if !strings.HasPrefix(refs[name], "e") {
			t.Fatalf("missing %q in %s", name, dom)
		}
	}
	data, err := e.Capture(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	for _, in := range []browser.Input{
		{Kind: "type", Selector: refs["Private"], Text: "denied"},
		{Kind: "type", Selector: refs["Code"], Text: "denied"},
		{Kind: "click", Selector: refs["File"]},
	} {
		if _, err := e.Input(ctx, target, in); !errors.Is(err, errProtected) {
			t.Fatalf("protected %+v: %v", in, err)
		}
	}
	for _, tc := range []struct {
		in   browser.Input
		want string
	}{
		{browser.Input{Kind: "type", Selector: refs["Search"], Text: "中文 test", PressEnter: true}, "key Enter 中文 test"},
		{browser.Input{Kind: "key", Key: "Space"}, "key Space 中文 test"},
		{browser.Input{Kind: "key", Key: "ArrowLeft"}, "key ArrowLeft 中文 test"},
		{browser.Input{Kind: "click", Selector: refs["Show"]}, "clicked 中文 test"},
		{browser.Input{Kind: "scroll", X: 0.5, Y: 0.5, DY: 0.75}, "moved "},
	} {
		res, err := e.Input(ctx, target, tc.in)
		if err != nil {
			t.Fatalf("%+v: %v", tc.in, err)
		}
		if res.Tab.ID != tab.ID || res.Scrolled != (tc.in.Kind == "scroll") {
			t.Fatalf("input result %+v", res)
		}
		waitText(t, e, target, tc.want)
	}
	for _, want := range []bool{true, false} {
		res, err := e.Input(ctx, target, browser.Input{Kind: "scroll", X: 0.5, Y: 0.5, DY: 30})
		if err != nil || res.Scrolled != want {
			t.Fatalf("scroll to bottom = %t, want %t: %v", res.Scrolled, want, err)
		}
	}
	if _, err := e.Input(ctx, target, browser.Input{Kind: "type", Selector: refs["Search"], Text: ""}); err != nil {
		t.Fatalf("clear field after scroll: %v", err)
	}
	next, err := e.Open(ctx, target, srv.URL+"/next")
	if err != nil || next.ID != tab.ID || next.Title != "Next" {
		t.Fatalf("reopen %+v: %v", next, err)
	}
	if _, err := e.Input(ctx, target, browser.Input{Kind: "click", Selector: refs["Show"]}); !errors.Is(err, browser.ErrPageChanged) {
		t.Fatalf("stale refs: %v", err)
	}
	for _, step := range []struct {
		op   browser.Navigation
		want string
	}{
		{browser.Back, "Hello GCode"}, {browser.Forward, "Second page"}, {browser.Reload, "Second page"},
	} {
		if _, err := e.Navigate(ctx, target, step.op); err != nil {
			t.Fatalf("%s: %v", step.op, err)
		}
		waitText(t, e, target, step.want)
	}
	if err := e.Close(ctx, target); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Read(ctx, target, false); !errors.Is(err, browser.ErrTab) {
		t.Fatal("read after close", err)
	}
}

func TestRealProtectedInputAndDownloads(t *testing.T) {
	e := testEngine(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><input id=f aria-label="Field"><button id=change>Change</button>
		<button id=save>Save</button><p id=o></p>
		<script>
		const field=document.getElementById("f"), output=document.getElementById("o");
		document.getElementById("change").onclick=()=>{field.type="password";field.focus();output.textContent="changed"};
		document.getElementById("save").onclick=()=>{
			const link=document.createElement("a");
			link.href=URL.createObjectURL(new Blob(["test"],{type:"text/plain"}));
			link.download="local-only.txt";
			link.click();
			setTimeout(()=>output.textContent="download requested",600);
		};
		</script>`)
	}))
	defer srv.Close()
	target := browser.Target{SessionID: "protected", Automated: true}
	ctx := t.Context()
	if _, err := e.Open(ctx, target, srv.URL); err != nil {
		t.Fatal(err)
	}
	dom, err := e.Read(ctx, target, true)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Selector, Name string }
	if err := json.Unmarshal([]byte(dom), &rows); err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{}
	for _, row := range rows {
		refs[row.Name] = row.Selector
	}
	if _, err := e.Input(ctx, target, browser.Input{Kind: "click", Selector: refs["Change"]}); err != nil {
		t.Fatal(err)
	}
	waitText(t, e, target, "changed")
	for _, in := range []browser.Input{{Kind: "type", Selector: refs["Field"], Text: "blocked"}, {Kind: "key", Key: "Space"}} {
		if _, err := e.Input(ctx, target, in); !errors.Is(err, errProtected) && !errors.Is(err, browser.ErrPageChanged) {
			t.Fatalf("changed input %s: %v", in.Kind, err)
		}
	}
	if _, err := e.Input(ctx, target, browser.Input{Kind: "click", Selector: refs["Save"]}); err != nil {
		t.Fatal(err)
	}
	waitText(t, e, target, "download requested")
	files, err := os.ReadDir(filepath.Join(e.sessions[target.SessionID].page.dir, "downloads"))
	if !errors.Is(err, os.ErrNotExist) && (err != nil || len(files) != 0) {
		t.Fatalf("unexpected downloads: %v %v", files, err)
	}
}

func waitText(t *testing.T, e *Engine, target browser.Target, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	for {
		text, err := e.Read(ctx, target, false)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, want) {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("want %q in %q", want, text)
		case <-time.After(40 * time.Millisecond):
		}
	}
}
