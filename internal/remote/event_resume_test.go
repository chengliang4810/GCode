package remote

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestEventResumeServerAcceptsZeroAndRejectsPriorEpoch(t *testing.T) {
	core := openTestHost(t)
	client := openTestClient(t, core)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	read := func(cursor string) (string, contracts.Event) {
		t.Helper()
		response, err := client.requestWithCursor(ctx, http.MethodGet, "/v1/events", nil, cursor)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var id string
		var event contracts.Event
		scanner := bufio.NewScanner(response.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "id: ") {
				id = strings.TrimPrefix(line, "id: ")
			}
			if strings.HasPrefix(line, "data: ") {
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event); err != nil {
					t.Fatal(err)
				}
				return id, event
			}
		}
		t.Fatalf("missing stream event: %v", scanner.Err())
		return "", event
	}
	id, event := read("")
	if event.Kind != "snapshot" || !strings.HasSuffix(id, ":0") {
		t.Fatalf("missing initial zero cursor: %s %+v", id, event)
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	next, event := read(id)
	if event.Kind != contracts.EventSessionCreated || event.Sequence != 1 || !strings.HasSuffix(next, ":1") {
		t.Fatalf("expected first real event after zero cursor, got %s %+v", next, event)
	}
	_, event = read("prior-host:7")
	if event.Kind != "snapshot" || event.Snapshot == nil || len(event.Snapshot.Sessions) != 1 {
		t.Fatal("prior epoch incorrectly replayed events from a new host")
	}
}
