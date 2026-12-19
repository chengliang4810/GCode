package resources

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

const maxText = 256 << 10

func readText(path string) (string, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !stat.Mode().IsRegular() || stat.Size() > maxText {
		return "", fmt.Errorf("%s: expected a regular file up to 256 KiB", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxText+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxText || !utf8.Valid(data) {
		return "", fmt.Errorf("%s: expected UTF-8 up to 256 KiB", path)
	}
	return strings.TrimPrefix(string(data), "\ufeff"), nil
}

func key(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return filepath.Clean(path)
}

func ancestors(cwd string) []string {
	var list []string
	if cwd == "" {
		return nil
	}
	dir, err := filepath.Abs(cwd)
	if err != nil {
		return nil
	}
	for {
		list = append(list, dir)
		parent := filepath.Dir(dir)
		if parent == dir {
			return list
		}
		dir = parent
	}
}

func repoRoot(dirs []string) int {
	for i, dir := range dirs {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return i
		}
	}
	return len(dirs) - 1
}

func instruction(dir string) (string, string) {
	if dir == "" {
		return "", ""
	}
	for _, name := range []string{"AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"} {
		p := filepath.Join(dir, name)
		if info, err := os.Lstat(p); err != nil || (info.Mode()&os.ModeSymlink != 0 && !strings.EqualFold(filepath.Ext(key(p)), ".md")) {
			continue
		}
		if text, err := readText(p); err == nil {
			return p, text
		}
	}
	return "", ""
}

func shadowedRepo(dirs []string) string {
	root := repoRoot(dirs)
	if root < 0 {
		return ""
	}
	worktree := dirs[root]
	gitFile, err := readText(filepath.Join(worktree, ".git"))
	if err != nil {
		return ""
	}
	gitDir, ok := strings.CutPrefix(gitFile, "gitdir:")
	if !ok {
		return ""
	}
	gitDir = strings.TrimSpace(gitDir)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(worktree, gitDir)
	}
	common, err := readText(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return ""
	}
	common = strings.TrimSpace(common)
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitDir, common)
	}
	common = key(common)
	if filepath.Base(common) != ".git" {
		return ""
	}
	path, _ := instruction(worktree)
	if path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(common), filepath.Base(path))
}

func Instructions(configRoot, cwd string) string {
	dirs := ancestors(cwd)
	shadow := shadowedRepo(dirs)
	seen := map[string]bool{}
	var b strings.Builder
	add := func(dir string, global bool) {
		path, content := instruction(dir)
		if path == "" || (!global && filepath.Join(key(dir), filepath.Base(path)) == shadow) {
			return
		}
		id := key(path)
		if seen[id] {
			return
		}
		seen[id] = true
		fmt.Fprintf(&b, "\n\n## %s\n%s", path, content)
	}
	add(configRoot, true)
	for i := len(dirs) - 1; i >= 0; i-- {
		add(dirs[i], false)
	}
	return b.String()
}

func warn(warnings *[]string, err error) {
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		*warnings = append(*warnings, err.Error())
	}
}
