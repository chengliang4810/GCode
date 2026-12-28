package resources

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func put(t *testing.T, root, path, body string) string {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestInstructionOrderingOverridesAndWorktree(t *testing.T) {
	config, project := t.TempDir(), t.TempDir()
	global := put(t, config, "AGENTS.md", "GLOBAL")
	put(t, config, "AGENTS.override.md", "IGNORED")
	put(t, project, "AGENTS.md", "PARENT")
	put(t, project, ".git/worktrees/topic/commondir", "../..\n")
	check := func(dir, path, body string) {
		t.Helper()
		want := []Instruction{{Path: global, Text: "GLOBAL", Global: true}}
		if path != "" {
			want = append(want, Instruction{Path: path, Text: body})
		}
		if got := Instructions(config, filepath.Join(project, dir)); !slices.Equal(got, want) {
			t.Fatalf("%s: got %#v, want %#v", dir, got, want)
		}
	}
	put(t, project, "pkg/CLAUDE.md", "IGNORED")
	check("pkg", "", "")
	check("pkg", put(t, project, "pkg/AGENTS.md", "LOCAL"), "LOCAL")
	check("pkg", put(t, project, "pkg/AGENTS.override.md", "\ufeffOVERRIDE"), "OVERRIDE")
	put(t, project, "topic/.git", "gitdir: ../.git/worktrees/topic\n")
	put(t, project, "topic/sub/AGENTS.md", "IGNORED")
	put(t, project, "topic/sub/AGENTS.override.md", "IGNORED")
	check("topic/sub", "", "")
	check("topic/sub", put(t, project, "topic/AGENTS.md", "ROOT"), "ROOT")
	check("topic/sub", put(t, project, "topic/AGENTS.override.md", "ROOT_OVERRIDE"), "ROOT_OVERRIDE")
	put(t, project, "global/CLAUDE.md", "IGNORED")
	if got := Instructions(filepath.Join(project, "global"), ""); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestProgressiveSkillsAndExplicitLoading(t *testing.T) {
	config, home, project := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(base, path, name, body string) {
		put(t, base, path, "---\nname: "+name+"\ndescription: '<sample & data>'\n---\n"+body)
	}
	put(t, project, "repo/.git/HEAD", "")
	write(project, ".agents/skills/no/SKILL.md", "outer", "outside-repo")
	write(project, "repo/.agents/skills/parent/SKILL.md", "parent", "PARENT_BODY")
	write(home, ".agents/skills/common/SKILL.md", "common", "COMMON_BODY")
	write(config, "skills/global/SKILL.md", "global", "GLOBAL_BODY")
	write(config, "skills/other/SKILL.md", "parent", "SHADOWED_BODY")
	write(config, "skills/global/nested/SKILL.md", "nested", "NESTED_BODY")
	write(config, "skills/node_modules/a/SKILL.md", "package", "PACKAGE_BODY")
	put(t, config, "skills/.ignore", "ignored/\n")
	write(config, "skills/ignored/SKILL.md", "ignored", "IGNORED_BODY")
	write(project, "repo/sub/.gcode/skills/test/SKILL.md", "test", "LOCAL_BODY")
	put(t, project, "repo/sub/.gcode/skills/manual/SKILL.md", "---\nname: private\ndescription: manual only\ndisable-model-invocation: true\n---\nMANUAL_BODY")
	catalog := Load(Paths{Config: config, Home: home, CWD: filepath.Join(project, "repo", "sub")})
	_, regular := catalog.SkillLines("", true, 16000)
	prompt := strings.Join(regular, "\n")
	if len(catalog.Skills) != 5 || len(catalog.Warnings) != 1 || strings.Contains(prompt, "_BODY") || strings.Contains(prompt, "manual only") || !strings.Contains(prompt, "&lt;sample &amp; data&gt;") {
		t.Fatalf("%q %v %v", prompt, catalog.Skills, catalog.Warnings)
	}
	for _, item := range catalog.Skills {
		if item.Body != "" || item.Fields != nil {
			t.Fatalf("eagerly kept skill body: %+v", item)
		}
	}
	for name, body := range map[string]string{"parent": "PARENT_BODY", "test": "LOCAL_BODY", "private": "MANUAL_BODY", "common": "COMMON_BODY", "global": "GLOBAL_BODY"} {
		got, err := catalog.Expand("/skill:" + name + " 中文问题")
		if err != nil || !strings.Contains(got, body) || !strings.HasSuffix(got, "中文问题") || strings.Contains(got, "description:") {
			t.Fatalf("%s: %s %v", name, got, err)
		}
	}
	if prompt, err := catalog.Expand("/skill:unknown task"); err != nil || prompt != "/skill:unknown task" {
		t.Fatalf("unknown command %q: %v", prompt, err)
	}
}

func TestTemplateArgumentsAndProjectPriority(t *testing.T) {
	config, project := t.TempDir(), t.TempDir()
	put(t, config, "prompts/review.md", "wrong")
	put(t, project, ".gcode/prompts/review.md", "---\r\ndescription: 检查\r\nargument-hint: '[topic]'\r\n---\r\n$1|$2|$\u007b3:-default}|$\u007b@:2:2}|$ARGUMENTS|$@|$\u007b5:-$1}")
	put(t, project, ".gcode/prompts/nested/private.md", "not discovered")
	put(t, config, "prompts/literal.md", "!`echo must-not-run`")
	catalog := Load(Paths{Config: config, CWD: project})
	if len(catalog.Templates) != 2 || catalog.Templates[0].ArgumentHint != "[topic]" {
		t.Fatalf("%+v", catalog)
	}
	actual, err := catalog.Expand(`/review "one two" "say \"hello\"" '' don't`)
	want := `one two|say "hello"|default|say "hello" |one two say "hello"  don't|one two say "hello"  don't|$1`
	if err != nil || actual != want {
		t.Fatalf("%q %v", actual, err)
	}
	if got, err := catalog.Expand("/literal"); err != nil || got != "!`echo must-not-run`" {
		t.Fatalf("%q %v", got, err)
	}
	for _, literal := range []string{"/tmp/file", "/review/obj", " /review", "/unknown", "/skill:../x", "/"} {
		if actual, err = catalog.Expand(literal); err != nil || actual != literal {
			t.Fatalf("%q %v", actual, err)
		}
	}
	if args := parseArgs(`'unclosed quote`); len(args) != 2 || args[0] != "'unclosed" {
		t.Fatal(args)
	}
}

func TestTrustedLifecycleHookManifests(t *testing.T) {
	config, superpowers, ponytail := t.TempDir(), t.TempDir(), t.TempDir()
	put(t, superpowers, "hooks/hooks.json", `{"hooks":{"SessionStart":[{"matcher":"startup|clear|compact","hooks":[{"type":"command","command":"\"$\u007bCLAUDE_PLUGIN_ROOT}/hooks/run-hook.cmd\" session-start","shell":"bash"}]}],"Stop":[{"hooks":[{"type":"command","command":"unused"}]}]}}`)
	put(t, ponytail, "hooks/claude-codex-hooks.json", `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"node ./activate.js","timeout":15}]}],"SubagentStart":[{"hooks":[{"type":"command","command":"node ./subagent.js"}]}],"UserPromptSubmit":[{"hooks":[{"type":"command","command":"node ./prompt.js"}]}]}}`)
	if rules, _ := SkillHooks(config, nil); len(rules) != 0 {
		t.Fatal("hooks enabled without configured roots")
	}
	rules, warnings := SkillHooks(config, []string{superpowers, ponytail, ponytail, "."})
	if len(rules) != 4 || len(warnings) != 1 || !contracts.HookMatches(rules[0].Event, rules[0].Matcher, "compact") || rules[1].TimeoutSeconds != 15 || rules[2].Event != contracts.HookSubagentStart || rules[3].Event != contracts.HookUserPromptSubmit {
		t.Fatalf("%+v %v", rules, warnings)
	}
	for _, rule := range rules {
		if rule.Source != "skill" || !filepath.IsAbs(rule.SkillRoot) || !strings.HasPrefix(rule.SkillData, config) || !rule.Enabled {
			t.Fatalf("%+v", rule)
		}
	}
}

func TestTrustedRootsAreExplicitAndReversible(t *testing.T) {
	root, repo := t.TempDir(), t.TempDir()
	put(t, repo, "skills/check/SKILL.md", "---\nname: check\ndescription: Run checks\n---\nCHECKS")
	put(t, repo, "hooks/hooks.json", `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo check"}]}]}}`)
	settings, err := ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ToggleRoot(nil, "relative", true); err == nil {
		t.Fatal("accepted relative directory")
	}
	if _, err = ToggleRoot(nil, filepath.Join(repo, "hooks", "hooks.json"), true); err == nil {
		t.Fatal("accepted file as directory")
	}
	for range 2 {
		settings.SkillRoots, err = ToggleRoot(settings.SkillRoots, filepath.Join(repo, "skills"), true)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(settings.SkillRoots) != 1 {
		t.Fatal("duplicate skill directory")
	}
	if rules, _ := SkillHooks(root, settings.HookRoots); len(rules) != 0 {
		t.Fatal("passive skill discovery activated hooks")
	}
	settings.SkillRoots = nil
	settings.HookRoots, err = ToggleRoot(settings.HookRoots, repo, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(root); err != nil {
		t.Fatal(err)
	}
	persisted, err := ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, found := persisted.Catalog(root, "").Skill("check"); !found {
		t.Fatal("trusted repository did not load its skills")
	}
	if rules, issues := SkillHooks(root, persisted.HookRoots); len(rules) != 1 || len(issues) != 0 {
		t.Fatalf("trusted hooks %v %v", rules, issues)
	}
	persisted.HookRoots, err = ToggleRoot(persisted.HookRoots, repo, false)
	if err != nil || len(persisted.HookRoots) != 0 {
		t.Fatal("stale trust", err)
	}
}

func TestPiSkillLayoutsAndTemplateIgnores(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	for _, dir := range []string{"skills", ".agents/skills"} {
		base, prefix := root, "pi-"
		if strings.HasPrefix(dir, ".agents") {
			base, prefix = home, "agent-"
		}
		for _, path := range []string{"top.md", "nested/part.md", "package/SKILL.md", "package/helper.md"} {
			put(t, base, dir+"/"+path, "---\nname: "+prefix+filepath.Base(path)+"\ndescription: sample\n---\nBody")
		}
		put(t, base, dir+"/nested/README.md", "Ordinary docs")
	}
	put(t, root, "prompts/.ignore", "*.md\n!visible.md\n")
	put(t, root, "prompts/invisible.md", "Do not show")
	put(t, root, "prompts/visible.md", strings.Repeat("文", 61))
	catalog := Load(Paths{Config: root, Home: home})
	if len(catalog.Templates) != 1 || catalog.Templates[0].Name != "visible" || catalog.Templates[0].Description != strings.Repeat("文", 60)+"..." {
		t.Fatalf("unexpected prompt templates: %+v", catalog.Templates)
	}
	top, ok := catalog.Skill("pi-top.md")
	nested, nestedOK := catalog.Skill("agent-part.md")
	if !ok || !nestedOK || len(catalog.Skills) != 4 || len(catalog.Warnings) > 0 || top.Path != filepath.Join(root, "skills", "top.md") ||
		nested.Path != filepath.Join(home, ".agents", "skills", "nested", "part.md") {
		t.Fatalf("unexpected skill layout: %+v", catalog.Skills)
	}
}

func TestDisabledGlobalAgentsStayDisabledInHomeWorkspace(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".gcode")
	put(t, root, "agents/reviewer.md", "---\nname: reviewer\ndescription: Review changes\n---\nRead carefully.")
	settings := Settings{GlobalAgentsDisabled: true}
	if err := settings.Save(root); err != nil {
		t.Fatal(err)
	}
	_, public, err := Refresh(root, home, nil, contracts.UserResourceState{}, true)
	if err != nil || len(public.GlobalAgents.Items) != 1 || len(public.FileAgents) != 0 {
		t.Fatalf("unexpected agent profiles %v: %v", public.FileAgents, err)
	}
	run, err := Prepare(root, root, home, "example", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range run.Profiles {
		if p.Name == "reviewer" {
			t.Fatalf("project re-enabled a disabled global agent: %s", p.Source)
		}
	}
}

func TestSettingsCannotSaveUnreadableResourceFile(t *testing.T) {
	root := t.TempDir()
	s := Settings{GlobalAgentsDisabled: true}
	if err := s.Save(root); err != nil {
		t.Fatal(err)
	}
	s.DisabledGlobalAgents = map[string]bool{strings.Repeat("x", maxText): true}
	if err := s.Save(root); err == nil {
		t.Fatal("saved oversized resources")
	}
	saved, err := ReadSettings(root)
	if err != nil || !saved.GlobalAgentsDisabled || len(saved.DisabledGlobalAgents) != 0 {
		t.Fatalf("previous settings lost: %v", err)
	}
}
