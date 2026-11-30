package appusage

import (
	"fmt"
	"gcode/internal/contracts"
	"testing"
	"time"
)

func BenchmarkUsageSessionUpdate(b *testing.B) {
	for _, incremental := range []bool{false, true} {
		name := "rebuild"
		if incremental {
			name = "incremental"
		}
		b.Run(name, func(b *testing.B) {
			now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
			records := make(map[string][]contracts.UsageRecord)
			for i := range 20000 {
				session := fmt.Sprint(i / 200)
				records[session] = append(records[session], contracts.UsageRecord{ID: fmt.Sprint(i), TurnID: fmt.Sprint(i / 10), Role: "assistant", CreatedAt: now.Add(-time.Duration(i) * time.Minute), ModelID: "p/m", Usage: contracts.Usage{InputTokens: 100, OutputTokens: 20}})
			}
			var a *Aggregator
			if incremental {
				a = NewAggregator(records, nil, now)
			}
			value := 0
			b.ReportAllocs()
			for b.Loop() {
				value++
				records["0"][199].Usage.InputTokens = 100 + value%2
				if incremental {
					a.ReplaceSession("0", records["0"])
					_ = a.Report(now)
				} else {
					_ = BuildRecords(records, nil, now)
				}
			}
		})
	}
}
