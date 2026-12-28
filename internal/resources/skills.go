package resources

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/storage"
)

type Paths struct {
	Config     string
	Home       string
	CWD        string
	SkillRoots []string
}

type Catalog struct {
	Skills    []Markdown
	Templates []Markdown
	allow     map[string]bool
	Warnings  []string
}

func Load(paths Paths) Catalog {
	var catalog Catalog
	seen := map[string]bool{}
	projectDir := storage.ProjectConfigDirectory(paths.Config, paths.CWD)
	if projectDir != "" {
		catalog.Templates, catalog.Warnings = MarkdownDir(filepath.Join(projectDir, "prompts"), true)
		catalog.allow = projectSkillAllowlist(projectDir, &catalog.Warnings)
		for _, m := range catalog.Templates {
			seen[m.Name] = true
		}
	}
	if paths.Config != "" {
		templates, warnings := MarkdownDir(filepath.Join(paths.Config, "prompts"), true)
		catalog.Warnings = append(catalog.Warnings, warnings...)
		for _, m := range templates {
			if !seen[m.Name] {
				catalog.Templates = append(catalog.Templates, m)
			}
		}
	}
	s := scanner{out: &catalog, names: map[string]string{}, visited: map[string]bool{}}
	if projectDir != "" {
		s.scan(filepath.Join(projectDir, "skills"), false, 0, nil)
	}
	if paths.CWD != "" {
		dirs := ancestors(paths.CWD)
		for _, dir := range dirs[:repoRoot(dirs)+1] {
			s.scan(filepath.Join(dir, ".agents", "skills"), true, 0, nil)
		}
	}
	if paths.Config != "" {
		s.scan(filepath.Join(paths.Config, "skills"), false, 0, nil)
	}
	if paths.Home != "" {
		s.scan(filepath.Join(paths.Home, ".agents", "skills"), true, 0, nil)
	}
	for _, dir := range paths.SkillRoots {
		s.scan(dir, false, 0, nil)
	}
	return catalog
}

type scanner struct {
	out     *Catalog
	visited map[string]bool
	names   map[string]string
}

func (s *scanner) scan(dir string, agentsLayout bool, depth int, rules []ignoreRule) {
	if depth >= 64 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		warn(&s.out.Warnings, err)
		return
	}
	id := key(dir)
	if s.visited[id] {
		return
	}
	s.visited[id] = true
	rules = appendIgnores(rules, dir)
	for _, entry := range entries {
		if entry.Name() != "SKILL.md" || entry.IsDir() {
			continue
		}
		p := filepath.Join(dir, entry.Name())
		if ignored(rules, p, false) {
			continue
		}
		s.skill(p)
		return
	}
	includeMarkdown := depth == 0
	if agentsLayout {
		includeMarkdown = depth > 0
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" {
			continue
		}
		p := filepath.Join(dir, name)
		isDir := entry.IsDir()
		if entry.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(p)
			if err != nil {
				continue
			}
			isDir = info.IsDir()
		}
		if ignored(rules, p, isDir) {
			continue
		}
		if isDir {
			s.scan(p, agentsLayout, depth+1, rules)
			continue
		}
		if includeMarkdown && strings.HasSuffix(name, ".md") {
			s.skill(p)
		}
	}
}

func (s *scanner) skill(p string) {
	m, err := markdown(p)
	if filepath.Base(p) != "SKILL.md" && (err != nil || m.Description == "") {
		return
	}
	if err != nil {
		warn(&s.out.Warnings, err)
		return
	}
	if m.Name == "" {
		m.Name = filepath.Base(filepath.Dir(p))
	}
	if !m.valid() || m.Description == "" {
		warn(&s.out.Warnings, fmt.Errorf("%s: skill needs a valid name and description", p))
		return
	}
	if s.out.allow != nil && !s.out.allow[m.Name] {
		return
	}
	m.Always, _ = m.Fields["always-inject"].(bool)
	m.Fork = field(m.Fields, "context") == "fork"
	m.Agent = field(m.Fields, "agent")
	file := key(p)
	if s.visited[file] {
		return
	}
	if winner, exists := s.names[m.Name]; exists {
		warn(&s.out.Warnings, fmt.Errorf("%s: duplicate skill %q, using %s", p, m.Name, winner))
		return
	}
	s.visited[file] = true
	s.names[m.Name] = p
	m.Body = ""
	m.Fields = nil
	s.out.Skills = append(s.out.Skills, m)
}

func (c Catalog) Skill(name string) (Markdown, bool) {
	for _, m := range c.Skills {
		if m.Name == name {
			return m, true
		}
	}
	return Markdown{}, false
}

func (c Catalog) Expand(text string) (string, error) {
	command, ok := strings.CutPrefix(text, "/")
	if !ok {
		return text, nil
	}
	token := command
	args := ""
	if at := strings.IndexAny(command, " \t\r\n"); at >= 0 {
		token = command[:at]
		args = strings.TrimSpace(command[at:])
	}
	if name, isSkill := strings.CutPrefix(token, "skill:"); isSkill {
		skill, found := c.Skill(name)
		if !found {
			if c.allow != nil && !c.allow[name] {
				return "", fmt.Errorf("skill %q is not allowed in this project", name)
			}
			return text, nil
		}
		if skill.Fork {
			return fmt.Sprintf("Run the selected skill %q using the skill tool in its own subagent. Arguments: %s", skill.Name, args), nil
		}
		return skill.Load(args, true)
	}
	for _, template := range c.Templates {
		if token == template.Name {
			return substitute(template.Body, parseArgs(args)), nil
		}
	}
	return text, nil
}

func (skill Markdown) Load(args string, manual bool) (string, error) {
	md, err := markdown(skill.Path)
	if err != nil {
		return "", err
	}
	if !manual && (skill.Manual || md.Manual) {
		return "", fmt.Errorf("skill %q requires explicit user invocation", skill.Name)
	}
	if (md.Name != "" && md.Name != skill.Name) || (field(md.Fields, "context") == "fork") != skill.Fork || field(md.Fields, "agent") != skill.Agent {
		return "", fmt.Errorf("skill %q changed; retry in a new turn", skill.Name)
	}
	md.Body = strings.ReplaceAll(md.Body, "${CLAUDE_SKILL_DIR}", filepath.ToSlash(filepath.Dir(skill.Path)))
	if strings.Contains(md.Body, "$ARGUMENTS") {
		md.Body = strings.ReplaceAll(md.Body, "$ARGUMENTS", args)
		args = ""
	}
	block := fmt.Sprintf("<skill name=\"%s\" location=\"%s\">\nReferences are relative to %s.\n\n%s\n</skill>", html.EscapeString(skill.Name), html.EscapeString(skill.Path), filepath.Dir(skill.Path), strings.TrimSpace(md.Body))
	if args != "" {
		block += "\n\n" + args
	}
	return block, nil
}
