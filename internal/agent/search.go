package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gcode/internal/model"
	"gcode/internal/processutil"
	"gcode/internal/ripgrep"
)

type searchTool struct {
	name       string
	openOutput func(context.Context) (io.WriteCloser, string, error)
}

func (searchTool) Concurrent() bool { return true }

func (t searchTool) Definition() model.Tool {
	fields := map[string]any{
		"pattern": map[string]any{"type": "string", "minLength": 1},
		"path":    map[string]any{"type": "string", "minLength": 1, "description": "Search root (default: working directory)"},
	}
	if t.name == "glob" {
		return toolDefinition("glob", "Find files by glob pattern (e.g. **/*.go), newest first. Use path to scope the search.", fields, "pattern")
	}
	fields["glob"] = map[string]any{"type": "string", "minLength": 1, "description": "File filter, e.g. *.go"}
	fields["type"] = map[string]any{"type": "string", "minLength": 1, "description": "ripgrep file type"}
	fields["output_mode"] = map[string]any{"type": "string", "enum": []string{"files_with_matches", "content", "count"}, "description": "Default: files_with_matches"}
	fields["context"] = map[string]any{"type": "integer", "minimum": 0, "description": "Surrounding lines in content mode"}
	fields["-i"] = map[string]any{"type": "boolean", "description": "Ignore case"}
	fields["multiline"] = map[string]any{"type": "boolean", "description": "Match across lines, including with dot"}
	return toolDefinition("grep", "Search file contents with a ripgrep regex. Return matching paths, numbered lines or counts per file.", fields, "pattern")
}

type searchInput struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
}

func globArgs(raw json.RawMessage) (searchInput, []string, error) {
	var in searchInput
	if err := decodeToolInput(raw, &in); err != nil {
		return searchInput{}, nil, err
	}
	pattern := filepath.ToSlash(in.Pattern)
	if filepath.IsAbs(in.Pattern) {
		if in.Path != "" {
			return searchInput{}, nil, errors.New("use a relative pattern with path")
		}
		end := strings.IndexAny(pattern, "*?[{")
		if end < 0 {
			end = len(pattern)
		}
		split := strings.LastIndexByte(pattern[:end], '/') + 1
		in.Path, pattern = pattern[:split], pattern[split:]
		if pattern != "" {
			// A bare basename glob would also match descendants of this absolute directory.
			pattern = "/" + pattern
		}
	}
	if pattern == "" {
		return searchInput{}, nil, errors.New("glob pattern is required")
	}
	in.Pattern = pattern
	return in, []string{"--files", "--sortr=modified", "--glob", pattern}, nil
}

func grepArgs(raw json.RawMessage) (searchInput, []string, error) {
	var grep struct {
		searchInput
		Glob       string `json:"glob"`
		Type       string `json:"type"`
		Mode       string `json:"output_mode"`
		Context    int    `json:"context"`
		IgnoreCase bool   `json:"-i"`
		Multiline  bool   `json:"multiline"`
	}
	if err := decodeToolInput(raw, &grep); err != nil {
		return searchInput{}, nil, err
	}
	var args []string
	if grep.Pattern == "" || grep.Context < 0 {
		return searchInput{}, nil, errors.New("grep requires a pattern and nonnegative context")
	}
	switch grep.Mode {
	case "", "files_with_matches":
		args = append(args, "--files-with-matches")
	case "count":
		args = append(args, "--count", "--with-filename")
	case "content":
		args = append(args, "--line-number", "--with-filename", "--no-heading", "--context", strconv.Itoa(grep.Context))
	default:
		return searchInput{}, nil, errors.New("invalid grep output_mode")
	}
	if grep.Glob != "" {
		args = append(args, "--glob", filepath.ToSlash(grep.Glob))
	}
	if grep.Type != "" {
		args = append(args, "--type", grep.Type)
	}
	if grep.IgnoreCase {
		args = append(args, "--ignore-case")
	}
	if grep.Multiline {
		args = append(args, "--multiline", "--multiline-dotall")
	}
	return grep.searchInput, append(args, "--regexp", grep.Pattern), nil
}

// Keep rg's working directory at the original root for anchored glob matching.
// Passing a symlink as a search root would make rg follow it.
func globWalkRoot(root, pattern string) string {
	if strings.HasPrefix(pattern, "!") {
		return root
	}
	for {
		part, rest, ok := strings.Cut(pattern, "/")
		if !ok || part == "" || part == "." || part == ".." || strings.ContainsAny(part, `*?[{\`) {
			return root
		}
		next := filepath.Join(root, part)
		info, err := os.Lstat(next)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return root
		}
		root, pattern = next, rest
	}
}

func (t searchTool) Execute(ctx context.Context, cwd string, raw json.RawMessage) (model.ToolOutput, error) {
	parse := grepArgs
	if t.name == "glob" {
		parse = globArgs
	}
	input, args, err := parse(raw)
	if err != nil {
		return model.ToolOutput{}, err
	}
	root := input.Path
	if root == "" {
		root = "."
	}
	path, err := toolPath(cwd, root, true)
	if err != nil {
		return model.ToolOutput{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return model.ToolOutput{}, err
	}
	dir := path
	if !info.IsDir() {
		if t.name == "glob" || !info.Mode().IsRegular() {
			return model.ToolOutput{}, errors.New("expected a directory for glob or a file or directory for grep")
		}
		dir = filepath.Dir(path)
	}
	if t.name == "glob" {
		path = globWalkRoot(dir, input.Pattern)
	}
	return t.run(ctx, dir, append(args, "--", path))
}

func (t searchTool) run(ctx context.Context, dir string, args []string) (model.ToolOutput, error) {
	binary, err := ripgrep.Path()
	if err != nil {
		return model.ToolOutput{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	args = append([]string{"--no-config", "--color=never", "--path-separator", "/"}, args...)
	cmd := exec.CommandContext(ctx, binary, args...)
	processutil.HideConsole(cmd)
	cmd.Dir = dir
	cmd.Env = processutil.ToolEnvironment(os.Environ())
	stdout := boundedOutput{ctx: ctx, openOutput: t.openOutput, keepFirst: true}
	var stderr boundedOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if closeErr := stdout.Close(); closeErr != nil {
		return model.ToolOutput{}, closeErr
	}
	if ctx.Err() != nil {
		return model.ToolOutput{}, ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return model.ToolOutput{Text: "No matches found."}, nil
		}
		return model.ToolOutput{}, fmt.Errorf("ripgrep: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	return model.ToolOutput{Text: stdout.String(), OutputFile: stdout.OutputPath()}, nil
}
