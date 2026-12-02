package engine

import (
	"context"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// 健康计数必须能在忙碌状态下读取，而且与快照里的 revision 一致。
func TestHostStatusReadsCountersWithoutASnapshot(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := Open(Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	status, err := core.HostStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Revision != snapshot.Revision {
		t.Fatalf("host status revision = %d, snapshot = %d", status.Revision, snapshot.Revision)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := core.HostStatus(context.Background()); err == nil {
		t.Fatal("a closed engine must not report healthy")
	}
}

// 引擎在没有 HostStatus 实现时不应被当成不健康（服务层按接口探测）。
var _ contracts.HostStatusService = (*Engine)(nil)
