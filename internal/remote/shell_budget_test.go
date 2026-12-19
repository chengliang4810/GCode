package remote

import (
	"errors"
	"gcode/internal/remote/wire"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A host whose conversation list alone does not fit a shell snapshot answers
// 500 with the typed cause the client can act on. The client takes the full
// snapshot the host names, so the phone still gets a conversation list; a
// plain 500 stays a plain error and is not mistaken for that case.
func TestShellOverBudgetIsTypedForTheClient(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{
			name:   "the host's own over-budget answer",
			status: http.StatusInternalServerError,
			body:   `{"error":"shell-over-budget","message":"the shell itself is over budget"}`,
			want:   wire.ErrShellOverBudget,
		},
		{
			name:   "an unrelated message quotes the code",
			status: http.StatusInternalServerError,
			body:   `{"error":"storage","message":"shell-over-budget"}`,
		},
		{
			name:   "another internal failure is not that case",
			status: http.StatusInternalServerError,
			body:   `{"error":"storage","message":"disk"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := NewClient(server.URL, "0123456789abcdef0123456789abcdef")
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			_, shellErr := client.Shell(t.Context())
			if shellErr == nil {
				t.Fatal("Shell accepted a failing host")
			}
			if tc.want != nil {
				if !errors.Is(shellErr, tc.want) {
					t.Fatalf("Shell error = %v, want %v", shellErr, tc.want)
				}
				return
			}
			if errors.Is(shellErr, wire.ErrShellOverBudget) {
				t.Fatalf("Shell error = %v, a plain failure must not read as over budget", shellErr)
			}
		})
	}
}
