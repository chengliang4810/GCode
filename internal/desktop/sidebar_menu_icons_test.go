package desktop

import "testing"

func TestSessionMenuIconsAreReusable(t *testing.T) {
	for _, name := range []string{"pen", "pin", "folder", "minus", "git-branch", "laptop", "worktree", "copy", "document", "tag", "archive-minimalistic", "trash-bin-minimalistic", "clock-circle"} {
		icon := sessionMenuIcon(name)
		if icon == nil || sessionMenuIcon(name) != icon {
			t.Fatalf("menu icon %q missing or rebuilt", name)
		}
	}
}
