package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestBrowserHistoryRanking(t *testing.T) {
	h := OpenBrowserHistory("")
	for _, invalid := range []string{"file:///local", "about:blank", "invalid", "https://user@example.test", "javascript:void(0)"} {
		h.visit(invalid)
	}
	if len(h.visits) != 0 {
		t.Fatal(h.visits)
	}
	const first = "https://www.Alpha.test/Docs"
	const second = "http://docs.test/alpha"
	const third = "https://elsewhere.test/"
	h.visit(first)
	h.visit(second)
	h.visit(third)
	h.title(third, "ALPHA 资料")
	rows, _ := h.suggestions("alpha", "")
	if len(rows) != 3 || rows[0].URL != first || rows[1].URL != third || rows[2].URL != second {
		t.Fatalf("prefix and recency order: %v", rows)
	}
	if rows, _ = h.suggestions("资料", ""); len(rows) != 1 || rows[0].URL != third {
		t.Fatal(rows)
	}
	if rows, _ = h.suggestions("alpha.test/docs/", ""); len(rows) != 0 {
		t.Fatalf("exact address offered again: %v", rows)
	}
	for _, q := range []string{"", third} {
		rows, clearable := h.suggestions(q, third)
		if !clearable || len(rows) != 2 || rows[0].URL != second || rows[1].URL != first {
			t.Fatal(rows)
		}
	}
	h.visit(first)
	h.title(third, "updated")
	if len(h.visits) != 3 || h.visits[0].URL != first || h.visits[1].Title != "updated" {
		t.Fatal(h.visits)
	}
}

func TestBrowserHistoryPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local", "history.json")
	h := OpenBrowserHistory(path)
	reopen := func() {
		t.Helper()
		if err := h.Flush(); err != nil {
			t.Fatal(err)
		}
		h = OpenBrowserHistory(path)
	}
	for i := range 305 {
		h.visit(fmt.Sprintf("https://example.test/%d", i))
	}
	const recent = "https://example.test/5"
	h.title(recent, "Title")
	h.visit(recent)
	reopen()
	rows, _ := h.suggestions("", "")
	if len(h.visits) != 300 || len(rows) != 8 || rows[0].URL != recent || rows[0].Title != "Title" || rows[0].At <= 0 || rows[1].URL != "https://example.test/304" {
		t.Fatalf("count=%d, recent=%v", len(h.visits), rows)
	}
	h.forget(recent)
	h.title(recent, "late")
	reopen()
	if len(h.visits) != 299 {
		t.Fatalf("after removal: %d", len(h.visits))
	}
	h.visit(recent)
	h.clear()
	h.title(recent, "late")
	reopen()
	if rows, ok := h.suggestions("", ""); len(rows) != 0 || ok {
		t.Fatal(rows)
	}
}

func TestBrowserHistoryConcurrentWorkbenches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	h := OpenBrowserHistory(path)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			address := fmt.Sprintf("https://page%d.test/", i)
			h.visit(address)
			h.title(address, "Page")
			h.suggestions("page", "")
			if i%2 == 0 {
				h.forget(address)
			}
		})
	}
	wg.Wait()
	if err := h.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := len(OpenBrowserHistory(path).visits); got != 6 {
		t.Fatalf("saved %d visits", got)
	}
}

func TestBrowserHistoryLoadAndWriteErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	if err := os.WriteFile(path, []byte(`[{"url":"file:///local"},{"url":"https://one.test"},{"url":"https://one.test"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	h := OpenBrowserHistory(path)
	if len(h.visits) != 1 || h.visits[0].URL != "https://one.test" {
		t.Fatal(h.visits)
	}
	bad := OpenBrowserHistory(filepath.Join(path, "invalid"))
	bad.visit("https://one.test")
	if err := bad.Flush(); err == nil {
		t.Fatal("expected write failure")
	}
}
