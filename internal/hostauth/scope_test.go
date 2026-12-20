package hostauth

import "testing"

func TestUnknownScopeDeniesAccess(t *testing.T) {
	for _, scope := range []Scope{"", Pair, Read, Control, Admin, "invalid"} {
		if Allows(scope, "") || Allows(scope, "invalid") {
			t.Fatalf("unknown operation accepted for %q", scope)
		}
	}
	for _, scope := range []Scope{"", Pair, "invalid"} {
		if Allows(scope, Read) || Allows(scope, Control) || Allows(scope, Admin) {
			t.Fatalf("protected operation accepted for %q", scope)
		}
	}
}
