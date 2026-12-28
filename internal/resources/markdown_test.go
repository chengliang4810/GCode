package resources

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestEmptyFrontmatterPreservesTemplateAndAgentBody(t *testing.T) {
	const body = "普通正文\n"
	for _, test := range []struct{ name, header, body string }{
		{"absent", "", body},
		{"blank line", "---\n\n---\n", body},
		{"adjacent", "---\n---\n", body},
		{"windows", "\ufeff---\r\n---\r\n", body},
		{"separator in body", "---\n---\n", "\n正文\n---\n保留这一行\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"prompts", "agents"} {
				put(t, root, dir+"/inspect.md", test.header+test.body)
				put(t, root, dir+"/broken.md", "---\n---extra\n")
			}
			catalog := Load(Paths{Config: root})
			got, err := catalog.Expand("/inspect")
			if err != nil || got != test.body || len(catalog.Templates) != 1 {
				t.Errorf("template body = %q, err = %v, warnings = %v", got, err, catalog.Warnings)
			}
			files, warnings := globalAgents(root)
			profiles, issues := agentProfiles("", Settings{}, files)
			if len(issues) != 0 || len(profiles) != 1 || profiles[0].ID != "inspect" || profiles[0].Prompt != test.body {
				t.Errorf("agent profiles = %+v, issues = %v", profiles, issues)
			}
			for _, got := range [][]string{catalog.Warnings, warnings} {
				if len(got) != 1 || !strings.Contains(got[0], "broken.md: unclosed YAML frontmatter") {
					t.Errorf("warnings = %v", got)
				}
			}
		})
	}
}

func TestEmptyFrontmatterAtEOF(t *testing.T) {
	m, err := markdown(put(t, t.TempDir(), "empty.md", "---\n---"))
	if err != nil || m.Body != "" || len(m.Fields) != 0 {
		t.Fatalf("empty document = %+v, err = %v", m, err)
	}
}

func TestSkillIgnoreDoubleStarDiscoveryAndInstructions(t *testing.T) {
	root := t.TempDir()
	put(t, root, ".gitignore", "packs/**/private/\n!packs/allowed/**/private/\n**/cache/tmp/\nlogs/**\n!logs/keep/\n!logs/keep/SKILL.md\n")
	put(t, root, "nested/.ignore", "/packs/**/private/\n")
	put(t, root, "nested/.fdignore", "!packs/free/private/\n")
	cases := []struct {
		path    string
		visible bool
	}{
		{"packs/private", false},
		{"packs/one/private", false},
		{"packs/one/two/private", false},
		{"packs/one/two/public", true},
		{"packs/allowed/private", true},
		{"packs/allowed/one/two/private", true},
		{"other/packs/private", true},
		{"cache/tmp", false},
		{"deep/inside/cache/tmp", false},
		{"deep/inside/cache/tmp2", true},
		{"logs/keep", true},
		{"logs/skip", false},
		{"nested/packs/private", false},
		{"nested/packs/free/private", true},
		{"nested/other/packs/private", true},
	}
	for _, test := range cases {
		name := strings.ReplaceAll(test.path, "/", "-")
		put(t, root, filepath.Join(test.path, "SKILL.md"), "---\nname: "+name+"\ndescription: sample\n---\nBody")
	}
	catalog := Load(Paths{SkillRoots: []string{root}})
	if len(catalog.Warnings) != 0 {
		t.Fatal(catalog.Warnings)
	}
	_, regular := catalog.SkillLines("", true, 16000)
	summary := strings.Join(regular, "\n")
	for _, test := range cases {
		t.Run(test.path, func(t *testing.T) {
			name := strings.ReplaceAll(test.path, "/", "-")
			_, found := catalog.Skill(name)
			listed := strings.Contains(summary, "<name>"+name+"</name>")
			if found != test.visible || listed != test.visible {
				t.Fatalf("discovered = %t, in instructions = %t, want %t", found, listed, test.visible)
			}
		})
	}
}
