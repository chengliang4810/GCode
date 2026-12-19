package session

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestEverySessionOwnsItsExecution(t *testing.T) {
	var first, second Runtime
	a, run, err := first.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	b, other, err := second.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Finish(nil)
	var starts atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if first.FirstTurn() {
				starts.Add(1)
			}
			if _, duplicate, err := first.Begin(t.Context()); err == nil || duplicate != nil {
				t.Error("duplicate task admitted")
			}
		})
	}
	wg.Wait()
	if starts.Load() != 1 || !second.FirstTurn() {
		t.Fatal("session start crossed conversation boundaries")
	}
	run.Stop()
	if !errors.Is(a.Err(), context.Canceled) || b.Err() != nil {
		t.Fatal("stop crossed conversation boundaries")
	}
	if _, _, err := first.Begin(t.Context()); err == nil {
		t.Fatal("stop allowed a new turn before settlement")
	}
	run.Finish(a.Err())
	if !errors.Is(run.Wait(), context.Canceled) {
		t.Fatal("lost cancellation")
	}
	_, next, err := first.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	run.Finish(nil)
	if _, _, err := first.Begin(t.Context()); err == nil {
		t.Fatal("stale completion released the next task")
	}
	next.Finish(nil)
	if err := next.Wait(); err != nil {
		t.Fatal(err)
	}
}
