package wire

import (
	"bytes"
	"encoding/json"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/projection"
)

func TestLocalAndRemoteSectionUpdatesMatch(t *testing.T) {
	source := contracts.Snapshot{
		Revision:        12,
		CustomProviders: []contracts.ProviderConfiguration{{HasAPIKey: true}},
		Runtime:         &contracts.RuntimeInfo{DataDirectory: "data"},
		UserResources:   contracts.UserResourceState{SkillRoots: []string{"skills"}},
		BackgroundTasks: []contracts.BackgroundTask{{ID: "b", SessionID: "a"}},
		Automations:     []contracts.Automation{{ID: "au"}},
		Metrics:         map[string]contracts.ConversationMetrics{"a": {}},
		ModelCatalog:    contracts.ModelCatalogState{State: contracts.CatalogLoading},
		Projects:        []contracts.Project{{ID: "p"}},
		Devices:         []contracts.Device{{ID: "d"}},
		Sessions:        []contracts.Session{{ID: "a"}, {ID: "b"}},
		SessionGroups:   []contracts.SessionGroup{{ID: "g"}},
		Messages:        map[string][]contracts.Message{"a": {{ID: "m", SessionID: "a"}}},
		Models:          []contracts.Model{{ID: "mod"}},
		Providers:       []contracts.Provider{{ID: "pr"}},
		Settings:        contracts.DefaultSettings(),
		Files:           []contracts.File{{ID: "f"}},
		Changes:         []contracts.Change{{ID: "c"}},
		Commits:         []contracts.Commit{{SHA: "bb"}},
		RepoRefs:        map[string]contracts.RepoRefs{"p": {State: contracts.LoadReady}},
		Terminals:       []contracts.Terminal{{ID: "t"}},
		Queue:           []contracts.QueuedMessage{{ID: "q", SessionID: "a"}},
		Runs:            []contracts.Run{{ID: "r", SessionID: "a"}},
		Attachments:     []contracts.Attachment{{ID: "s"}},
		ContextUsage:    map[string]contracts.ContextUsage{"a": {}},
	}
	for _, domain := range contracts.AllDomains {
		t.Run(string(domain), func(t *testing.T) {
			event := contracts.Event{Kind: contracts.EventCommandApplied, Revision: source.Revision, Sequence: 23, Update: projection.SelectSections(source, []contracts.Domain{domain}, []string{"a"})}
			var encoder Encoder
			frame, err := encoder.Encode(event)
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(frame)
			if err != nil {
				t.Fatal(err)
			}
			var decoded Frame
			if err = json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			want, ok := DomainValue(source, domain)
			if !ok {
				t.Fatal(domain)
			}
			for _, ev := range []contracts.Event{event, decoded.Native()} {
				if !ev.Replaces(domain) {
					t.Fatalf("missing update for %s", domain)
				}
				got, changed, err := projection.FoldEvent(contracts.Snapshot{Revision: 11}, ev)
				if err != nil || !changed || got.Revision != source.Revision {
					t.Fatalf("event not applied: %v %t %d", err, changed, got.Revision)
				}
				value, _ := DomainValue(got, domain)
				if !bytes.Equal(value, want) {
					t.Fatalf("section %s got %s want %s", domain, value, want)
				}
				if _, changed, err := projection.FoldEvent(got, ev); changed || err != nil {
					t.Fatalf("duplicate event: %t %v", changed, err)
				}
			}
		})
	}
}
