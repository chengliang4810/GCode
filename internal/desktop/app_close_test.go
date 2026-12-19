package desktop

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWindowCloseStartsCleanupAndExplicitCloseJoins(t *testing.T) {
	a := testApp(t)
	var starts atomic.Int32
	a.onCloseStart = func() { starts.Add(1) }
	done := make(chan struct{})
	a.performanceDone = done
	finish := sync.OnceFunc(func() { close(done) })
	defer finish()
	a.startClose()
	a.startClose()
	if !a.closed || a.ctx.Err() == nil || starts.Load() != 1 {
		t.Fatal("shutdown did not cancel the window exactly once")
	}
	joined := make(chan struct{})
	go func() { a.Close(); close(joined) }()
	select {
	case <-joined:
		t.Fatal("close returned before the performance worker finished")
	default:
	}
	finish()
	select {
	case <-joined:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not join completed cleanup")
	}
	if _, err := a.service.Snapshot(t.Context()); err == nil {
		t.Fatal("backend remained open after the window joined shutdown")
	}
}
