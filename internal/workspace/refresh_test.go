package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestAutomaticProjectRefreshCoalescesWithoutCancelingActiveCollector(t *testing.T) {
	scans := Scans{}
	defer scans.Close()
	p := contracts.Project{ID: "active", Path: t.TempDir()}
	if err := os.WriteFile(filepath.Join(p.Path, "current"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	first := scans.Begin(t.Context(), p.ID, 0)
	ctx, cancel := first.Wait()
	defer cancel()
	for range 20 {
		if scans.Begin(t.Context(), p.ID, 100*time.Millisecond) != nil {
			t.Fatal("duplicate refresh during scan")
		}
	}
	rows, err := Scan(ctx, p)
	if err != nil || len(rows) != 1 || rows[0].Path != "current" {
		t.Fatalf("collector interrupted: %+v %v", rows, err)
	}
	if current, rescan := scans.Finish(p.ID, first); !current || !rescan {
		t.Fatal("missing trailing scan")
	}
	next := scans.Begin(t.Context(), p.ID, time.Millisecond)
	if scans.Begin(t.Context(), p.ID, time.Millisecond) != nil {
		t.Fatal("duplicate queued scan")
	}
	ctx, finish := next.Wait()
	defer finish()
	if _, err := Scan(ctx, p); err != nil {
		t.Fatal(err)
	}
	if current, rescan := scans.Finish(p.ID, next); !current || rescan {
		t.Fatal("burst triggered repeated trailing scans")
	}
}

func TestProjectRefreshRejectsLateResultsAndCancelsOnlyTheTarget(t *testing.T) {
	scans := Scans{}
	defer scans.Close()
	old := scans.Begin(t.Context(), "first", 0)
	oldCtx, cancel := old.Wait()
	defer cancel()
	second := scans.Begin(t.Context(), "second", 0)
	ctx, finish := second.Wait()
	defer finish()
	latest := scans.Begin(t.Context(), "first", 0)
	if oldCtx.Err() != context.Canceled || ctx.Err() != nil {
		t.Fatal("wrong refresh interrupted")
	}
	if current, _ := scans.Finish("first", old); current {
		t.Fatal("obsolete result published")
	}
	if current, _ := scans.Finish("first", latest); !current {
		t.Fatal("current result lost")
	}
	scans.Cancel("second")
	if ctx.Err() != context.Canceled {
		t.Fatal("deleted project still scanning")
	}
}
