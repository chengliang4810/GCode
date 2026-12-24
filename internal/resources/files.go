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

func projectInstructionDir(cwd string) string {
	dirs := ancestors(cwd)
	if len(dirs) == 0 {
		return ""
	}
	dir := dirs[repoRoot(dirs)]
	data, err := readText(filepath.Join(dir, ".git"))
	if err != nil {
		return dirs[0]
	}
	gitDir, ok := strings.CutPrefix(data, "gitdir:")
	if !ok {
		return dirs[0]
	}
	gitDir = strings.TrimSpace(gitDir)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	common, err := readText(filepath.Join(gitDir, "commondir"))
	if err != nil || strings.TrimSpace(common) == "" {
		return dirs[0]
	}
	return dir
}

type Instruction struct {
	Path   string
	Text   string
	Global bool
}

func Instructions(configRoot, cwd string) []Instruction {
	var files []Instruction
	var global string
	if configRoot != "" {
		path := filepath.Join(configRoot, "AGENTS.md")
		if content, err := readText(path); err == nil {
			global = key(path)
			files = append(files, Instruction{Path: path, Text: content, Global: true})
		}
	}
	dir := projectInstructionDir(cwd)
	if dir == "" {
		return files
	}
	for _, name := range []string{"AGENTS.override.md", "AGENTS.md"} {
		path := filepath.Join(dir, name)
		content, err := readText(path)
		if err != nil {
			continue
		}
		if key(path) != global {
			files = append(files, Instruction{Path: path, Text: content})
		}
		break
	}
	return files
}

func warn(warnings *[]string, err error) {
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		*warnings = append(*warnings, err.Error())
	}
}
