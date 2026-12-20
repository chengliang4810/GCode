package gitworkspace

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOperationsIsolateProjectsAndRejectDuplicateCheckouts(t *testing.T) {
	var jobs Operations
	defer jobs.Close()
	_, finish, err := jobs.Begin(t.Context(), "one", Prepare, "request")
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	if _, end, err := jobs.Begin(t.Context(), "two", Prepare, "request"); err == nil {
		end()
		t.Fatal("duplicate request accepted")
	}
	if _, end, err := jobs.Begin(t.Context(), "one", Exclusive, ""); !errors.Is(err, ErrBusy) {
		if end != nil {
			end()
		}
		t.Fatalf("simultaneous switch: %v", err)
	}
	_, end, err := jobs.Begin(t.Context(), "two", Exclusive, "")
	if err != nil {
		t.Fatal(err)
	}
	defer end()
	if _, finish, err := jobs.Begin(t.Context(), "two", Prepare, "other"); !errors.Is(err, ErrBusy) {
		if finish != nil {
			finish()
		}
		t.Fatalf("checkout during switch: %v", err)
	}
}

func TestOperationsShutdownCancelsAndJoinsRunningJobs(t *testing.T) {
	var jobs Operations
	ctx, end, err := jobs.Begin(t.Context(), "one", Read, "")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { jobs.Close(); close(done) }()
	select {
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
		end()
		t.Fatal("operation not cancelled")
	}
	select {
	case <-done:
		t.Fatal("shutdown did not wait for operation")
	default:
	}
	end()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("terminated operation not released")
	}
	if _, end, err := jobs.Begin(t.Context(), "two", Read, ""); !errors.Is(err, context.Canceled) {
		if end != nil {
			end()
		}
		t.Fatal("operation accepted after shutdown")
	}
}

func TestOperationsWaitForSameProjectPreparation(t *testing.T) {
	var jobs Operations
	defer jobs.Close()
	_, first, err := jobs.Begin(t.Context(), "one", Prepare, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer first()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, parallel, err := jobs.Begin(ctx, "two", Prepare, "parallel")
	if err != nil {
		t.Fatal(err)
	}
	parallel()
	wait, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	if _, end, err := jobs.Begin(wait, "one", Prepare, "next"); !errors.Is(err, context.DeadlineExceeded) {
		if end != nil {
			end()
		}
		t.Fatalf("second checkout did not wait: %v", err)
	}
}
