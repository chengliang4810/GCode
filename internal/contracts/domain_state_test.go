package contracts

import (
	"bytes"
	"testing"
)

// 域→字段表只有一张：按域取回的值必须能原样写回同名的域。任何一边漏接线，
// 这个往返都会当场失败，而不是等到客户端拿到一份"读不出"的补丁。
func TestDomainValueAndApplyPatchShareOneTable(t *testing.T) {
	source := Snapshot{
		Revision: 7,
		Sessions: []Session{{ID: "s1", Title: "Source"}},
		Messages: map[string][]Message{"s1": {{ID: "m1", SessionID: "s1", Role: "user"}}},
		Settings: Settings{WorkflowMode: "onDemand", SidebarWidth: 320},
		Devices:  []Device{{ID: "d1", Name: "Device"}},
	}
	for _, domain := range AllPatchDomains {
		value, known := DomainValue(source, domain)
		if !known {
			t.Fatalf("domain %s is appliable but not readable", domain)
		}
		target := Snapshot{Revision: 7}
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
	if _, known := DomainValue(Snapshot{Revision: 3}, "not-a-domain"); known {
		t.Fatal("an unknown domain was reported as readable")
	}
}

// 域名清单就是 accept 列表的来源：顺序稳定、与 AllPatchDomains 一一对应，
// 且调用方拿到的副本改不动下一次的结果。
func TestDomainNamesFollowsTheDomainList(t *testing.T) {
	names := DomainNames()
	if len(names) != len(AllPatchDomains) {
		t.Fatalf("DomainNames returned %d names for %d domains", len(names), len(AllPatchDomains))
	}
	for i, domain := range AllPatchDomains {
		if names[i] != string(domain) {
			t.Fatalf("DomainNames[%d] = %q, want %q", i, names[i], domain)
		}
	}
	names[0] = "mutated by the caller"
	if got := DomainNames(); got[0] != string(AllPatchDomains[0]) {
		t.Fatalf("DomainNames exposed the shared list: %q", got[0])
	}
}
