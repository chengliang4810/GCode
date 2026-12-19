package contracts

import "testing"

func TestCommandSpecCatalog(t *testing.T) {
	specs := CommandSpecs()
	if len(specs) < 100 {
		t.Fatalf("command spec table has only %d rows", len(specs))
	}
	seen := map[string]bool{}
	for _, spec := range specs {
		if spec.Kind == "" || seen[spec.Kind] {
			t.Fatalf("invalid or duplicate command spec %q", spec.Kind)
		}
		seen[spec.Kind] = true
		if got, ok := CommandSpecFor(spec.Kind); !ok || got.Kind != spec.Kind {
			t.Fatalf("lookup lost %q", spec.Kind)
		}
	}
	if err := (Command{Kind: "not.a.command"}).Validate(); err == nil {
		t.Fatal("unknown command accepted")
	}
	for kind, want := range map[string]string{
		"session.create":   "session.created",
		"session.sidechat": "session.forked",
		"session.archive":  "session.edited",
		"session.reorder":  "session.edited",
		"session.delete":   "session.deleted",
		"group.delete":     "session.groups.changed",
		"queue.remove":     "queue.changed",
		"settings.update":  "settings.changed",
		"device.rename":    "device.changed",
		"provider.save":    "state.changed",
	} {
		if got := CommandEvent(kind); got != want {
			t.Fatalf("CommandEvent(%q) = %q, want %q", kind, got, want)
		}
	}
	if got := CommandEvent("not.a.command"); got != "state.changed" {
		t.Fatalf("unknown command event = %q", got)
	}
	for kind, want := range map[string]bool{
		"session.create":   true,
		"session.archive":  true,
		"session.reorder":  false,
		"session.sidechat": false,
		"provider.save":    false,
	} {
		if got := CommandEventSession(kind); got != want {
			t.Fatalf("CommandEventSession(%q) = %v, want %v", kind, got, want)
		}
	}
	for _, test := range []struct {
		kind                      string
		reorder, git, integration bool
	}{
		{"session.reorder", true, false, false},
		{"queue.move", true, false, false},
		{"git.ref.switch", false, true, false},
		{"provider.login.start", false, false, true},
		{"device.rename", false, false, true},
		{"settings.update", false, false, false},
	} {
		if IsReorderCommand(test.kind) != test.reorder || IsComposerGitCommand(test.kind) != test.git || IsIntegrationCommand(test.kind) != test.integration {
			t.Fatalf("command classification mismatch for %q", test.kind)
		}
	}
}
