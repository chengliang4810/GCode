package applog

import "testing"

func BenchmarkPerformanceSample(b *testing.B) {
	r := newPerformanceRecorder()
	b.ReportAllocs()
	for b.Loop() {
		_ = r.read("sample")
	}
}
