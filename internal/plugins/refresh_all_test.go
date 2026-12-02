package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefreshAllKeepsFailedCatalogAndUpdatesOtherSources(t *testing.T) {
	ctx := t.Context()
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range m.Sources() {
		if err := m.RemoveSource(ctx, source.ID); err != nil {
			t.Fatal(err)
		}
	}
	const manifest = ".claude-plugin/marketplace.json"
	catalog := func(name, plugin string) string {
		return `{"name":"` + name + `","owner":{"name":"Tests"},"plugins":[{"name":"` + plugin + `","source":"./plugin"}]}`
	}
	broken := t.TempDir()
	healthy := t.TempDir()
	for _, source := range []struct{ id, root string }{{"broken", broken}, {"healthy", healthy}} {
		writeTestFile(t, source.root, manifest, catalog(source.id, "old"))
		if err := m.PutSource(ctx, MarketplaceSource{ID: source.id, Name: source.id, Enabled: true, Source: Source{Source: "directory", Path: source.root}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	before := m.Catalogs()[0]
	if err := os.Remove(filepath.Join(broken, manifest)); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, healthy, manifest, catalog("healthy", "new"))
	if err := m.RefreshAll(ctx); err == nil || !strings.Contains(err.Error(), "broken:") {
		t.Fatalf("expected an error naming the failed source, got %v", err)
	}
	got := map[string]Catalog{}
	for _, entry := range m.Catalogs() {
		got[entry.SourceID] = entry
	}
	if failed := got["broken"]; failed.Root != before.Root || !failed.RefreshedAt.Equal(before.RefreshedAt) {
		t.Fatalf("failed source replaced its catalog: %+v", failed)
	}
	if entries := got["healthy"].Marketplace.Plugins; len(entries) != 1 || entries[0].Name != "new" {
		t.Fatalf("healthy source was not updated: %+v", entries)
	}
}
