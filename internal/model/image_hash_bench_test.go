package model

import (
	"strings"
	"testing"
)

func BenchmarkImageHashes(b *testing.B) {
	for _, cached := range []bool{false, true} {
		name := "uncached"
		if cached {
			name = "cached"
		}
		b.Run(name, func(b *testing.B) {
			image := Image{MIME: "image/png", Data: strings.Repeat("x", 1<<20), Width: 1000, Height: 1000}
			if cached {
				image = image.WithCachedHashes()
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = image.DataSHA256()
				_ = image.DiagnosticSHA256()
			}
		})
	}
}
