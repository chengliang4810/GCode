package appusage

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func BenchmarkBuildRecordsHistory(b *testing.B) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	records := make(map[string][]contracts.UsageRecord)
	for i := range 20000 {
		session := fmt.Sprint(i / 200)
		records[session] = append(records[session], contracts.UsageRecord{ID: fmt.Sprint(i), TurnID: fmt.Sprint(i / 10), Role: "assistant", CreatedAt: now.Add(-time.Duration(i) * time.Minute), ModelID: "p/m", Usage: contracts.Usage{InputTokens: 100, OutputTokens: 20}})
	}
	b.ReportAllocs()
	for b.Loop() {
		BuildRecords(records, nil, now)
	}
}
