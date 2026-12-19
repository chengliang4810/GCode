package wire

import (
	"bytes"
	"testing"

	"gcode/internal/contracts"
)

func TestDomainValueAndApplyPatchShareOneTable(t *testing.T) {
	source := contracts.Snapshot{
		Revision: 7,
		Sessions: []contracts.Session{{ID: "s1", Title: "Source"}},
		Messages: map[string][]contracts.Message{"s1": {{ID: "m1", SessionID: "s1", Role: "user"}}},
		Settings: contracts.Settings{SidebarWidth: 320},
		Devices:  []contracts.Device{{ID: "d1", Name: "Device"}},
	}
	for _, domain := range contracts.AllDomains {
		value, known := DomainValue(source, domain)
		if !known {
			t.Fatalf("domain %s is appliable but not readable", domain)
		}
		target := contracts.Snapshot{Revision: 7}
		if _, err := ApplyPatch(&target, PatchSet{Revision: 8,
			Domains: []DomainPatch{{Domain: domain, Value: value}}}); err != nil {
			t.Fatalf("domain %s cannot be written with its own value: %v", domain, err)
		}
		round, known := DomainValue(target, domain)
		if !known {
			t.Fatalf("domain %s became unreadable after being written", domain)
		}
		if !bytes.Equal(round, value) {
			t.Fatalf("domain %s did not round-trip: wrote %s, read %s", domain, value, round)
		}
	}
}

func TestDomainValueRejectsUnknownDomain(t *testing.T) {
	if _, known := DomainValue(contracts.Snapshot{Revision: 3}, "not-a-domain"); known {
		t.Fatal("an unknown domain was reported as readable")
	}
}

func TestDomainNamesFollowsTheDomainList(t *testing.T) {
	names := DomainNames()
	if len(names) != len(contracts.AllDomains) {
		t.Fatalf("DomainNames returned %d names for %d domains", len(names), len(contracts.AllDomains))
	}
	for i, domain := range contracts.AllDomains {
		if names[i] != string(domain) {
			t.Fatalf("DomainNames[%d] = %q, want %q", i, names[i], domain)
		}
	}
	names[0] = "mutated by the caller"
	if got := DomainNames(); got[0] != string(contracts.AllDomains[0]) {
		t.Fatalf("DomainNames exposed the shared list: %q", got[0])
	}
}
