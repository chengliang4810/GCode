package resources

import (
	"path"
	"path/filepath"
	"strings"
)

type ignoreRule struct {
	base              string
	parts             []string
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
			rule := ignoreRule{directory: dirOnly, negate: negate}
			if strings.Contains(line, "/") {
				rule.base = dir
				line = strings.TrimPrefix(line, "/")
			}
			rule.parts = strings.Split(line, "/")
			rules = append(rules, rule)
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
		if rule.base == "" {
			if ok, _ := path.Match(rule.parts[0], filepath.Base(p)); ok {
				return !rule.negate
			}
			continue
		}
		rel, err := filepath.Rel(rule.base, p)
		if err == nil && matchIgnorePath(rule.parts, strings.Split(filepath.ToSlash(rel), "/")) {
			return !rule.negate
		}
	}
	return false
}

func matchIgnorePath(pattern, parts []string) bool {
	// Try zero directories first. Only the latest ** needs to grow on a mismatch.
	star, retry := -1, 0
	i, j := 0, 0
	for j < len(parts) {
		if i < len(pattern) {
			if pattern[i] == "**" {
				if i+1 == len(pattern) {
					return true
				}
				i++
				star, retry = i, j
				continue
			}
			if ok, _ := path.Match(pattern[i], parts[j]); ok {
				i++
				j++
				continue
			}
		}
		if star < 0 {
			return false
		}
		retry++
		i, j = star, retry
	}
	return i == len(pattern)
}
