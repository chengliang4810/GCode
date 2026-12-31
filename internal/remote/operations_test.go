package remote

import (
	"encoding/json"
	"reflect"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

func TestOperationRouteRoundTrip(t *testing.T) {
	for name, route := range operationRoutes {
		t.Run(name, func(t *testing.T) {
			value, err := route.decode(map[string]json.RawMessage{})
			if err != nil {
				t.Fatal(err)
			}
			if got := operationName(value); got != name {
				t.Fatalf("route %s decoded as %s", name, got)
			}
			if route.scope != hostauth.Control && route.scope != hostauth.Admin {
				t.Fatalf("missing mutation scope: %s", route.scope)
			}
			if _, err = route.decode(map[string]json.RawMessage{"action": json.RawMessage("9")}); err == nil {
				t.Fatal("remote input overrode the selected action")
			}
		})
	}
	input := &contracts.ReorderInput{SourceID: "a", TargetID: "b", After: true}
	for _, op := range []contracts.Operation{
		contracts.ReorderProvider{Action: contracts.MoveProvider, Reorder: input},
		contracts.ReorderProjectSession{Reorder: input},
		contracts.ChangeFile{Action: contracts.FileSave, ID: "f", Text: "世界", Version: 3},
		contracts.UpdateGoal{Action: contracts.GoalPause, SessionID: "s", ID: "g"},
		contracts.EditQueuedMessage{ID: "queued", SessionID: "s", ExpectedText: new(""), Text: "edited"},
		contracts.SteerQueuedMessage{ID: "queued", SessionID: "s", RunID: "r"},
		contracts.RunQueuedMessage{ID: "queued", SessionID: "s"},
		contracts.ResumeQueue{SessionID: "s", PauseID: "pause"},
		contracts.StopMessage{SessionID: "s", RunID: "r"},
		contracts.RetryMessage{SessionID: "s", RunID: "r"},
		contracts.AnswerQuestion{ID: "request", SessionID: "session", QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{"A", "B"}}}},
	} {
		data, err := encodeOperation(op)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		var name string
		if err = json.Unmarshal(fields["kind"], &name); err != nil {
			t.Fatal(err)
		}
		decoded, err := operationRoutes[name].decode(fields)
		if err != nil || !reflect.DeepEqual(decoded, op) {
			t.Fatalf("%T round trip: %+v %v", op, decoded, err)
		}
	}
}

func TestOperationRoutesRejectMixedPayloads(t *testing.T) {
	for _, tc := range []struct{ name, field string }{
		{"queue.edit", "name"}, {"message.send", "git"}, {"message.send", "resource"}, {"session.create", "send"},
		{"catalog.retry", "reorder"}, {"resource.refresh", "reorder"}, {"provider.reorder", "settings"},
		{"resource.mcp.save", "settings"}, {"git.refs.load", "send"}, {"git.ref.switch", "session"},
		{"git.refs.load", "settings"}, {"git.ref.switch", "projectCreate"}, {"git.refs.load", "adjustment"},
		{"git.refs.load", "terminalSize"},
	} {
		route := operationRoutes[tc.name]
		if _, err := route.decode(map[string]json.RawMessage{tc.field: json.RawMessage("{}")}); err == nil {
			t.Errorf("route %q unexpectedly accepted field %q", tc.name, tc.field)
		}
	}
}
