package appusage

import (
	"fmt"
	"gcode/internal/model"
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
			ledger := make(Ledger)
			for i := range 20000 {
				id := fmt.Sprint(i / 200)
				s := ledger[id]
				s.Requests = append(s.Requests, Record{At: now.Add(-time.Duration(i) * time.Minute), ModelID: "p/m", Usage: model.Usage{Input: 100, Output: 20}, Turn: i%10 == 0, Cost: model.Cost{Amount: .0001}})
				ledger[id] = s
			}
			ledger.Report(now)
			value := 0
			b.ReportAllocs()
			for b.Loop() {
				value++
				if !incremental {
					for id, v := range ledger {
						v.cached = nil
						ledger[id] = v
					}
				}
				entry := ledger["0"]
				entry.Requests[199].Usage.Input = 100 + value%2
				entry.cached = nil
				ledger["0"] = entry
				if got := ledger.Report(now).Report.Summary.Total; got != 2400000+int64(value%2) {
					b.Fatal(got)
				}
			}
		})
	}
}
