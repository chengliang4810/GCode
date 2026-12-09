package remote

import "testing"

func TestParseWorkspaceDownloadQuery(t *testing.T) {
	for _, scope := range []string{"projectId", "sessionId"} {
		t.Run(scope, func(t *testing.T) {
			for _, test := range []struct {
				name  string
				query string
				valid bool
			}{
				{"encoded path", scope + "=fixture&path=notes%2Ffile+name.txt", true},
				{"missing scope", "path=file.txt", false},
				{"empty path", scope + "=fixture&path=", false},
				{"duplicate scope", scope + "=fixture&" + scope + "=other&path=file.txt", false},
				{"duplicate path", scope + "=fixture&path=file.txt&path=other.txt", false},
				{"unknown field", scope + "=fixture&path=file.txt&unused=value", false},
				{"invalid escape", scope + "=fixture&path=%ZZ", false},
			} {
				t.Run(test.name, func(t *testing.T) {
					id, path, ok := parseWorkspaceDownloadQuery(test.query, scope)
					if ok != test.valid {
						t.Fatalf("valid = %v, want %v", ok, test.valid)
					}
					if ok && (id != "fixture" || path != "notes/file name.txt") {
						t.Fatalf("decoded ID and path = %q, %q", id, path)
					}
				})
			}
		})
	}
}
