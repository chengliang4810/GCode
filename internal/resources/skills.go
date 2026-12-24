package resources

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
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
	Warnings  []string
}

func Load(paths Paths) Catalog {
	var catalog Catalog
	seen := map[string]bool{}
	projectDir := storage.ProjectConfigDirectory(paths.Config, paths.CWD)
	if projectDir != "" {
		catalog.Templates, catalog.Warnings = MarkdownDir(filepath.Join(projectDir, "prompts"), true)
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

func (c Catalog) Instructions() string {
	skills := slices.Clone(c.Skills)
	slices.SortFunc(skills, func(a, b Markdown) int { return strings.Compare(a.Name, b.Name) })
	var b strings.Builder
	for _, m := range skills {
		if m.Manual {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("<available_skills>")
		}
		fmt.Fprintf(&b, "\n  <skill>\n    <name>%s</name>\n    <description>%s</description>\n    <location>%s</location>\n  </skill>", html.EscapeString(m.Name), html.EscapeString(m.Description), html.EscapeString(m.Path))
	}
	if b.Len() > 0 {
		b.WriteString("\n</available_skills>")
	}
	return b.String()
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
			return text, nil
		}
		md, err := markdown(skill.Path)
		if err != nil {
			return "", err
		}
		block := fmt.Sprintf("<skill name=\"%s\" location=\"%s\">\nReferences are relative to %s.\n\n%s\n</skill>", html.EscapeString(skill.Name), html.EscapeString(skill.Path), filepath.Dir(skill.Path), strings.TrimSpace(md.Body))
		if args != "" {
			block += "\n\n" + args
		}
		return block, nil
	}
	for _, template := range c.Templates {
		if token == template.Name {
			return substitute(template.Body, parseArgs(args)), nil
		}
	}
	return text, nil
}
