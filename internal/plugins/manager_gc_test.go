package plugins

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagerGCCollectsCatalogsAndOnlyStartupCollectsOldVersions(t *testing.T) {
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sourceRoot := t.TempDir()
	writeTestFile(t, sourceRoot, ".claude-plugin/marketplace.json", `{"name":"test-market","owner":{"name":"Tests"},"plugins":[{"name":"one","source":"./plugins/one"}]}`)
	writeTestFile(t, sourceRoot, "plugins/one/.claude-plugin/plugin.json", `{"name":"one","version":"1.0.0"}`)
	if err := m.PutSource(t.Context(), MarketplaceSource{ID: "test", Name: "test-market", Enabled: true, Source: Source{Source: "directory", Path: sourceRoot}}); err != nil {
		t.Fatal(err)
	}
	first, err := m.Refresh(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	old, err := m.Install(t.Context(), "test-market", "one")
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Refresh(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first.Root); !os.IsNotExist(err) {
		t.Fatalf("obsolete catalog retained: %v", err)
	}
	if _, err := os.Stat(second.Root); err != nil {
		t.Fatal("current catalog was removed", err)
	}
	current, err := m.Update(t.Context(), old.ID)
	if err != nil {
		t.Fatal(err)
	}
	unknown := filepath.Join(m.root, "versions", "user-directory")
	if err := os.MkdirAll(unknown, 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.PruneUnused(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old.Path); err != nil {
		t.Fatal("live old bundle was removed", err)
	}
	if err := m.PruneUnused(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old.Path); !os.IsNotExist(err) {
		t.Fatalf("startup retained unreachable old version: %v", err)
	}
	for _, preserved := range []string{current.Path, second.Root, unknown} {
		if _, err := os.Stat(preserved); err != nil {
			t.Fatalf("GC removed referenced/unknown directory %s: %v", preserved, err)
		}
	}
}
