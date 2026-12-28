package resources

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func projectSkillAllowlist(dir string, warnings *[]string) map[string]bool {
	path := filepath.Join(dir, "skills.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var input struct {
		Allow []string `json:"allow"`
	}
	if err == nil && info.Mode().IsRegular() {
		var data string
		data, err = readText(path)
		if err == nil {
			err = json.Unmarshal([]byte(data), &input)
		}
	}
	if err != nil || input.Allow == nil {
		*warnings = append(*warnings, fmt.Sprintf("%s: expected an allow array; project skills disabled", path))
		return map[string]bool{}
	}
	allow := make(map[string]bool, len(input.Allow))
	for _, name := range input.Allow {
		allow[name] = true
	}
	return allow
}

// Discover only ancestors of files actually used within the workspace.
func (c *Catalog) Discover(cwd string, paths []string, visited map[string]bool) {
	if cwd == "" || len(paths) == 0 {
		return
	}
	s := scanner{out: c, names: map[string]string{}, visited: map[string]bool{}}
	for _, m := range c.Skills {
		s.names[m.Name] = m.Path
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		dir := filepath.Dir(path)
		rel, err := filepath.Rel(cwd, dir)
		if err != nil || !filepath.IsLocal(rel) || rel == "." || visited[dir] {
			continue
		}
		for dir != cwd && rel != "." {
			if visited[dir] {
				break
			}
			visited[dir] = true
			for _, layout := range []string{".gcode", ".agents"} {
				root := filepath.Join(dir, layout, "skills")
				if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
					continue
				}
				real, err := filepath.Rel(key(cwd), key(root))
				if err == nil && filepath.IsLocal(real) {
					s.scan(root, layout == ".agents", 0, nil)
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
			rel = filepath.Dir(rel)
		}
	}
}

// Budget is measured after escaping, so long descriptions cannot crowd out the catalog.
func (c Catalog) SkillLines(query string, fork bool, budget int) (pinned, regular []string) {
	skills := slices.Clone(c.Skills)
	slices.SortFunc(skills, func(a, b Markdown) int {
		if a.Always != b.Always {
			if a.Always {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	query = strings.ToLower(strings.TrimSpace(query))
	lineLimit := budget

	for _, m := range skills {
		if m.Manual || (m.Fork && !fork) || (query != "" && !strings.Contains(strings.ToLower(m.Name+" "+m.Description), query)) {
			continue
		}
		desc := []rune(strings.Join(strings.Fields(m.Description), " "))
		if len(desc) > 240 {
			desc = append(desc[:239], '…')
		}
		tag := ""
		if m.Fork {
			tag = " (fork)"
		}

		prefix := "<name>" + html.EscapeString(m.Name) + "</name> "
		line := prefix + html.EscapeString(string(desc)) + tag
		for len(line)+1 > lineLimit && len(desc) > 1 {
			desc = desc[:len(desc)/2]
			line = prefix + html.EscapeString(string(desc)) + "…" + tag
		}
		if len(line)+1 > budget {
			continue
		}
		budget -= len(line) + 1
		if m.Always {
			pinned = append(pinned, line)
		} else {
			regular = append(regular, line)
		}
	}
	return pinned, regular
}
