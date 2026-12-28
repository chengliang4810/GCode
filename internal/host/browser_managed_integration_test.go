//go:build integration

package host

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/workbench"
)

func TestManagedBrowserLifetimes(t *testing.T) {
	pinched := os.Getenv("GCODE_TEST_PINCHTAB")
	if pinched == "" {
		t.Skip("set GCODE_TEST_PINCHTAB to an official release")
	}
	t.Setenv("GCODE_PINCHTAB", pinched)
	t.Setenv("GCODE_CHROME", os.Getenv("GCODE_TEST_CHROME"))
	e := openStorageTestCore(t, t.TempDir())
	defer e.Close()
	embedded := new(workbench.State).BrowserController(e.HasBrowserSession)
	first := e.BindBrowser(embedded)
	ctx := t.Context()
	if err := e.CreateSession(ctx, contracts.CreateSession{Name: "Local browser"}); err != nil {
		t.Fatal(err)
	}
	sessions, err := e.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := sessions.Sessions[0].ID
	begin := func(managed bool) browserRoute {
		t.Helper()
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.browserRouteLocked(id, managed)
	}
	finish := func(r browserRoute) {
		t.Helper()
		e.mu.Lock()
		defer e.mu.Unlock()
		e.finishBrowserLocked(r)
	}
	if got := begin(false); got.driver != embedded || got.engine != browser.Embedded {
		t.Fatal("regular desktop conversation did not start in the embedded browser")
	}
	if err := e.SelectBrowser(id, browser.Chrome); !errors.Is(err, browser.ErrUnsupported) {
		t.Fatal("selected Chrome without an invitation")
	}
	if _, err := e.InviteChrome(id); err != nil {
		t.Fatal(err)
	}
	managed := begin(true)
	if status := e.BrowserStatus(id); status.Pending || status.Selected == browser.Chrome || managed.engine != browser.Isolated || managed.target.Grant != 0 {
		t.Fatal("managed task inherited a personal browser selection")
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<!doctype html><title>Managed</title><main>New page</main>")
	}))
	defer site.Close()
	if _, err := managed.driver.Open(ctx, managed.target, site.URL); err != nil {
		t.Fatal(err)
	}
	finish(managed)
	if !errors.Is(managed.check(), browser.ErrEngineChanged) {
		t.Fatal("task completion did not release the browser")
	}
	if got := begin(false); got.driver != embedded {
		t.Fatal("managed task changed normal routing")
	}
	if err := e.SelectBrowser(id, browser.Isolated); err != nil {
		t.Fatal(err)
	}
	personal := begin(false)
	if _, err := personal.driver.Open(ctx, personal.target, site.URL); err != nil {
		t.Fatal(err)
	}
	finish(personal)
	finish(managed)
	resumed := begin(false)
	if resumed.driver != personal.driver || resumed.check() != nil {
		t.Fatal("ordinary foreground turn lost its browser")
	}
	if _, err := resumed.driver.Read(ctx, resumed.target, false); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectBrowser(id, browser.Embedded); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(resumed.check(), browser.ErrEngineChanged) {
		t.Fatal("earlier turn kept access after a change")
	}
	if _, err := e.InviteChrome(id); err != nil {
		t.Fatal(err)
	}
	second := e.BindBrowser(embedded)
	defer second()
	if e.BrowserStatus(id).Pending {
		t.Fatal("replacement window inherited the invitation")
	}
	if _, err := e.InviteChrome(id); err != nil {
		t.Fatal(err)
	}
	first()
	if !e.BrowserStatus(id).Pending {
		t.Fatal("detaching a stale window affected the new window")
	}
	if err := e.ArchiveSession(ctx, contracts.ArchiveSession{ID: id, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if s := e.BrowserStatus(id); s.Pending || s.CanSelect || s.Selected == browser.Chrome {
		t.Fatal("archive retained an invitation")
	}
}
