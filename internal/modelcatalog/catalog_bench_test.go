package modelcatalog

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkOpenFreshCatalog(b *testing.B) {
	dir := b.TempDir()
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		path := filepath.Join(dir, strconv.Itoa(i))
		cache, err := Open(Options{Directory: path})
		if err != nil {
			b.Fatal(err)
		}
		if cache.NeedsRefresh() {
			b.Fatal("unexpected first-run refresh")
		}
		i++
	}
}

func BenchmarkLookup(b *testing.B) {
	cache, err := Open(Options{Directory: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	query := contracts.ModelQuery{ID: "gpt-4o", BaseURL: "https://api.openai.com/v1"}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := cache.Lookup(ctx, query); err != nil {
			b.Fatal(err)
		}
	}
}
