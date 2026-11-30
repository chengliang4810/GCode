package modelcatalog

import (
	"context"
	"testing"
)

func BenchmarkLookup(b *testing.B) {
	cache, err := Open(Options{Directory: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	query := Query{ID: "gpt-4o", BaseURL: "https://api.openai.com/v1"}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := cache.Lookup(ctx, query); err != nil {
			b.Fatal(err)
		}
	}
}
