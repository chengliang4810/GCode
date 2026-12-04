package plugins

import (
	"path/filepath"
	"testing"
)

func TestManagedComponentIDsSurviveVersionRootAndHookOrderChanges(t *testing.T) {
	first := Hook{Type: "command", Command: "first fixture"}
	second := Hook{Type: "command", Command: "second fixture"}
	bundle := func(root string, handlers []Hook) Bundle {
		return Bundle{
			ID: "example@market", Root: root,
			Skills: []MarkdownComponent{{Name: "example:check", Path: filepath.Join(root, "skills", "check", "SKILL.md")}},
			Hooks:  map[string][]HookMatcher{"Stop": {{Hooks: handlers}}},
		}
	}
	old := bundle(t.TempDir(), []Hook{first, second})
	oldRows := old.ManagedComponents()
	updated := bundle(t.TempDir(), []Hook{second, first})
	newRows := updated.ManagedComponents()
	if newRows[0].ID != oldRows[0].ID || newRows[2].ID != oldRows[1].ID || newRows[1].ID != oldRows[2].ID {
		t.Fatal("changing the version directory or reordering distinct hooks changed component identities")
	}
	updated.Installation = &Installation{Enabled: true, DisabledComponents: map[string]bool{oldRows[1].ID: true}}
	filtered := updated.FilterComponents()
	if hooks := filtered.Hooks["Stop"][0].Hooks; len(hooks) != 1 || hooks[0].Command != second.Command {
		t.Fatal("saved preference filtered the wrong hook after reordering")
	}
	if len(updated.Hooks["Stop"][0].Hooks) != 2 {
		t.Fatal("runtime filtering mutated the parent's definitions")
	}
}
