package resources

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Markdown struct {
	Name         string
	Description  string
	Path         string
	ArgumentHint string
	Manual       bool
	Body         string
	Fields       map[string]any
}

func markdown(file string) (Markdown, error) {
	m := Markdown{Path: file}
	if !strings.EqualFold(filepath.Ext(key(file)), ".md") {
		return m, fmt.Errorf("%s: expected Markdown", file)
	}
	body, err := readText(file)
	if err != nil {
		return m, err
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	if text, ok := strings.CutPrefix(body, "---\n"); ok {
		metadata, rest, found := strings.Cut(text+"\n", "\n---\n")
		if !found {
			return m, fmt.Errorf("%s: unclosed YAML frontmatter", file)
		}
		if err := yaml.Unmarshal([]byte(metadata), &m.Fields); err != nil {
			return m, fmt.Errorf("%s: invalid YAML frontmatter: %w", file, err)
		}
		body = strings.TrimSuffix(rest, "\n")
	}
	m.Body = body
	m.Name = field(m.Fields, "name")
	m.Description = field(m.Fields, "description")
	m.ArgumentHint = field(m.Fields, "argument-hint")
	m.Manual, _ = m.Fields["disable-model-invocation"].(bool)
	return m, nil
}

func field(fields map[string]any, name string) string {
	value, _ := fields[name].(string)
	return strings.TrimSpace(value)
}

func (m Markdown) valid() bool {
	return m.Name != "" && !strings.ContainsAny(m.Name, "\\/\t\r\n ") && len(m.Name) <= 256
}

func MarkdownDir(dir string, templates bool) ([]Markdown, []string) {
	var entries []Markdown
	var warnings []string
	files, err := os.ReadDir(dir)
	if err != nil {
		warn(&warnings, err)
		return nil, warnings
	}
	var ignores []ignoreRule
	if templates {
		ignores = appendIgnores(nil, dir)
	}
	for _, file := range files {
		name := file.Name()
		if file.IsDir() || !strings.HasSuffix(name, ".md") || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		if ignored(ignores, path, false) {
			continue
		}
		m, err := markdown(path)
		if err != nil {
			warn(&warnings, err)
			continue
		}
		if templates || m.Name == "" {
			m.Name = strings.TrimSuffix(name, ".md")
		}
		if !m.valid() {
			warn(&warnings, fmt.Errorf("%s: invalid name", m.Path))
			continue
		}
		if templates && m.Description == "" {
			m.Description, _, _ = strings.Cut(strings.TrimSpace(m.Body), "\n")
			if s := []rune(m.Description); len(s) > 60 {
				m.Description = string(s[:60]) + "..."
			}
		}
		entries = append(entries, m)
	}
	return entries, warnings
}

type ignoreRule struct {
	base, pattern     string
	directory, negate bool
}

func appendIgnores(rules []ignoreRule, dir string) []ignoreRule {
	for _, name := range []string{".gitignore", ".ignore", ".fdignore"} {
		text, err := readText(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line, negate := strings.CutPrefix(line, "!")
			line, dirOnly := strings.CutSuffix(line, "/")
			rules = append(rules, ignoreRule{dir, line, dirOnly, negate})
		}
	}
	return rules
}

func ignored(rules []ignoreRule, p string, dir bool) bool {
	for i := len(rules) - 1; i >= 0; i-- {
		rule := rules[i]
		if rule.directory && !dir {
			continue
		}
		target := filepath.Base(p)
		pattern := strings.TrimPrefix(rule.pattern, "**/")
		if strings.Contains(pattern, "/") {
			rel, err := filepath.Rel(rule.base, p)
			if err != nil {
				continue
			}
			target = filepath.ToSlash(rel)
			pattern = strings.TrimPrefix(pattern, "/")
		}
		if matches, _ := path.Match(pattern, target); matches {
			return !rule.negate
		}
	}
	return false
}
