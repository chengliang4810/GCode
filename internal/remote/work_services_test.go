package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

func TestWorkScopesAndMemoryProjection(t *testing.T) {
	f := newAuthzHost(t)
	server := httptest.NewServer(f.handler)
	defer server.Close()
	client := func(scope hostauth.Scope) *Client {
		c, err := NewClient(server.URL, f.tokens[scope])
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	admin, control, viewer := client(hostauth.Admin), client(hostauth.Control), client(hostauth.Read)
	defer admin.Close()
	defer control.Close()
	defer viewer.Close()
	stream, err := control.Subscribe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	waitRestricted := func(until uint64) {
		t.Helper()
		timeout := time.After(8 * time.Second)
		for {
			select {
			case event, ok := <-stream:
				if !ok || event.Kind == contracts.EventError {
					t.Fatalf("stream closed: %v", event.Error)
				}
				s := control.LocalSnapshot()
				if s.Revision >= until && s.Revision > 0 {
					if !s.Memory.Restricted || len(s.Memory.Entries) != 0 {
						t.Fatalf("memory exposed in control stream: %+v", s.Memory)
					}
					return
				}
			case <-timeout:
				t.Fatal("no updated work snapshot")
			}
		}
	}
	waitRestricted(1)
	const private = "Only the administrator sees tangerine-memo-419"
	save := contracts.EditMemory{Action: contracts.SaveMemory, Content: private}
	if err := control.EditMemory(t.Context(), save); err == nil {
		t.Fatal("control wrote to memory settings")
	}
	if err := admin.EditMemory(t.Context(), save); err != nil {
		t.Fatal(err)
	}
	s, err := admin.Snapshot(t.Context())
	if err != nil || len(s.Memory.Entries) != 1 || s.Memory.Restricted {
		t.Fatalf("admin memory: %+v %v", s.Memory, err)
	}
	waitRestricted(s.Revision)
	for _, scope := range []hostauth.Scope{hostauth.Control, hostauth.Read, hostauth.Admin} {
		for _, path := range []string{"/v1/snapshot", "/v1/state/memory"} {
			res := f.call(scope, http.MethodGet, path, "")
			if res.Code != http.StatusOK || strings.Contains(res.Body.String(), private) != (scope == hostauth.Admin) {
				t.Fatalf("invalid memory projection for %s %s (%d)", scope, path, res.Code)
			}
		}
	}
	if err := f.core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	s, _ = f.core.Snapshot(t.Context())
	newBoard := contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{Name: "Test", ProjectID: s.Projects[0].ID, Parallel: 1}}
	newSquad := contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: s.Projects[0].ID, Template: contracts.LegionLight, Name: "Crew"}
	if viewer.EditBoard(t.Context(), newBoard) == nil || viewer.EditLegion(t.Context(), newSquad) == nil {
		t.Fatal("read-only device changed work")
	}
	if err := control.EditBoard(t.Context(), newBoard); err != nil {
		t.Fatal(err)
	}
	if err := control.EditLegion(t.Context(), newSquad); err != nil {
		t.Fatal(err)
	}
	s, _ = f.core.Snapshot(t.Context())
	waitRestricted(s.Revision)
	v := control.LocalSnapshot()
	if len(v.Boards) != 1 || len(v.Legion.Squads) != 1 {
		t.Fatalf("missing work updates: %+v %+v", v.Boards, v.Legion)
	}
}
