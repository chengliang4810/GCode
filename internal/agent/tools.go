package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/model"
)

type fileTool struct {
	name, description string
	properties        map[string]any
	required          []string
	memoryRoot        *os.Root
	resourceRoot      *os.Root
}

func (t fileTool) Definition() model.Tool {
	description := t.description
	if t.name == "Write" || t.name == "Edit" {
		scopes := []string{"the session working directory"}
		if t.memoryRoot != nil {
			scopes = append(scopes, "the project memory directory specified in the system prompt")
		}
		if t.resourceRoot != nil {
			scopes = append(scopes, "the host's resource directory specified in the skill")
		}
		description += " Paths must stay inside " + strings.Join(scopes, " or ") + "."
	}
	return model.Tool{Name: t.name, Description: description, Parameters: map[string]any{"type": "object", "properties": t.properties, "required": t.required, "additionalProperties": false}}
}
func (t fileTool) Concurrent() bool {
	return t.name == "ListDirectory"
}

func CoreTools() []Tool {
	text := func(description string) any { return map[string]any{"type": "string", "description": description} }
	tools := []Tool{
		readTool{},
		fileTool{name: "Write", description: "Create or replace a file with the supplied complete content.", properties: map[string]any{"file_path": text("File path"), "content": text("Complete content")}, required: []string{"file_path", "content"}},
		fileTool{name: "Edit", description: "Replace an exact old_string with new_string. Read the file first. The match must be unique unless replace_all is true. CRLF and LF match equivalently.", properties: map[string]any{"file_path": text("File path"), "old_string": text("Exact old text"), "new_string": text("Replacement"), "replace_all": map[string]any{"type": "boolean", "default": false}}, required: []string{"file_path", "old_string", "new_string"}},
		fileTool{name: "ListDirectory", description: "List directory entries. GCode extension.", properties: map[string]any{"path": text("Directory path")}, required: []string{"path"}},
		globTool{},
		grepTool{},
		fileTool{name: "Bash", description: shellDescription(), properties: map[string]any{
			"command": text("Bash script"), "description": text("Short, user-facing description of what the command does"),
			"timeout":                   map[string]any{"type": "integer", "minimum": 1, "maximum": 600000, "description": "Timeout in milliseconds, default 120000"},
			"run_in_background":         map[string]any{"type": "boolean", "description": "Background execution is currently unsupported"},
			"dangerouslyDisableSandbox": map[string]any{"type": "boolean", "description": "Sandbox override is currently unsupported"},
		}, required: []string{"command", "description"}},
		todoWriteTool{},
		webFetchTool{},
	}
	return tools
}

// ScopeResourceWrites binds a host-owned resource directory to Write and Edit
// for one run. The caller owns the root and its lifetime.
func ScopeResourceWrites(tools []Tool, root *os.Root) []Tool {
	return scopeFileWrites(tools, func(t *fileTool) { t.resourceRoot = root })
}

// ScopeMemoryWrites binds the engine-owned memory directory to the existing
// writing tools for one run. The caller owns the root and its lifetime.
func ScopeMemoryWrites(tools []Tool, root *os.Root) []Tool {
	return scopeFileWrites(tools, func(t *fileTool) { t.memoryRoot = root })
}

func scopeFileWrites(tools []Tool, change func(*fileTool)) []Tool {
	tools = slices.Clone(tools)
	for i, tool := range tools {
		if t, ok := tool.(fileTool); ok && (t.name == "Write" || t.name == "Edit") {
			change(&t)
			tools[i] = t
		}
	}
	return tools
}

func shellDescription() string {
	return shellExecutionDescription() + " Background execution and sandbox overrides return explicit unsupported errors."
}

func shellExecutionDescription() string {
	shell := "Run a non-interactive Bash script using Unix syntax and paths."
	if runtime.GOOS == "windows" {
		shell += " On Windows, Git Bash is required; Windows paths may be passed to file tools, while scripts use Git Bash paths such as /c/work. RCODE_GIT_BASH_PATH selects its executable."
	}
	return shell + " Commands run in the configured working directory by default. Use cd only when the command needs to run in a different directory. Each invocation starts a fresh shell in the configured working directory; profiles, directory changes and variables do not persist between calls. Prefer the dedicated file tools for file operations. Timeout is in milliseconds (default 120000, maximum 600000). Cancellation terminates the command process tree. Nonzero exit codes and command errors are returned to the model."
}

// EnvironmentInstructions describes the actual host shell independently of its tool name.
func EnvironmentInstructions(cwd string) string {
	return fmt.Sprintf("Host operating system: %s.\nWorking directory: %q.\nShell execution: %s", runtime.GOOS, cwd, shellExecutionDescription())
}

// fileEffectRoot confines a writing file tool to the session working directory
// and any explicitly configured write roots. The relative name is opened
// through os.Root, so a symlink inside an allowed root cannot redirect the
// effect outside that root.
func (t fileTool) effectRoot(cwd, path string) (*os.Root, string, error) {
	if cwd == "" {
		return nil, "", errors.New("file tools require a session working directory")
	}
	base, err := filepath.Abs(cwd)
	if err != nil {
		return nil, "", err
	}
	target, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}
	for _, allowedRoot := range []*os.Root{t.memoryRoot, t.resourceRoot} {
		if allowedRoot == nil {
			continue
		}
		relative, err := filepath.Rel(allowedRoot.Name(), target)
		if err != nil || relative == "." || !filepath.IsLocal(relative) {
			continue
		}
		root, err := allowedRoot.OpenRoot(".")
		return root, relative, err
	}
	relative, err := filepath.Rel(base, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, "", fmt.Errorf("%s is outside the session working directory %s", path, base)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, "", err
	}
	return root, relative, nil
}

type fileToolArgs struct {
	FilePath        string  `json:"file_path"`
	Path            string  `json:"path"`
	Content         *string `json:"content"`
	OldString       *string `json:"old_string"`
	NewString       *string `json:"new_string"`
	ReplaceAll      bool    `json:"replace_all"`
	Command         string  `json:"command"`
	Timeout         *int    `json:"timeout"`
	Description     string  `json:"description"`
	RunInBackground bool    `json:"run_in_background"`
	DisableSandbox  bool    `json:"dangerouslyDisableSandbox"`
}

func (t fileTool) Execute(ctx context.Context, cwd string, raw json.RawMessage) (model.ToolOutput, error) {
	allowed := map[string]bool{}
	for _, tool := range CoreTools() {
		if definition := tool.Definition(); definition.Name == t.name {
			for key := range definition.Parameters["properties"].(map[string]any) {
				allowed[key] = true
			}
			break
		}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return model.ToolOutput{}, err
	}
	for key := range fields {
		if !allowed[key] {
			return model.ToolOutput{}, fmt.Errorf("unknown %s parameter %q", t.name, key)
		}
	}
	var args fileToolArgs
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return model.ToolOutput{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	path := args.FilePath
	if t.name == "ListDirectory" {
		path = args.Path
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	switch t.name {
	case "Write":
		return t.executeFileWrite(args, cwd, path)
	case "Edit":
		return t.executeFileEdit(args, cwd, path)
	case "ListDirectory":
		return executeDirectoryList(path)
	case "Bash":
		return executeBash(ctx, args, cwd)
	}
	return model.ToolOutput{}, errors.New("unknown tool")
}

func (t fileTool) executeFileWrite(args fileToolArgs, cwd, path string) (model.ToolOutput, error) {
	if args.FilePath == "" || args.Content == nil {
		return model.ToolOutput{}, errors.New("file_path and content are required")
	}
	root, relative, err := t.effectRoot(cwd, path)
	if err != nil {
		return model.ToolOutput{}, err
	}
	defer root.Close()
	previous, readErr := root.ReadFile(relative)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return model.ToolOutput{}, readErr
	}
	if err := createParentDirectories(root, relative); err != nil {
		return model.ToolOutput{}, err
	}
	err = root.WriteFile(relative, []byte(*args.Content), 0644)
	kind := "update"
	var original any = string(previous)
	if errors.Is(readErr, os.ErrNotExist) {
		kind = "create"
		original = nil
	}
	return model.ToolOutput{Text: "Wrote " + path, Data: map[string]any{"type": kind, "filePath": path, "content": *args.Content, "originalFile": original, "structuredPatch": filePatch(string(previous), *args.Content)}}, err
}

func (t fileTool) executeFileEdit(args fileToolArgs, cwd, path string) (model.ToolOutput, error) {
	if args.FilePath == "" || args.OldString == nil || args.NewString == nil {
		return model.ToolOutput{}, errors.New("file_path, old_string and new_string are required")
	}
	if *args.OldString == *args.NewString {
		return model.ToolOutput{}, errors.New("old_string and new_string must differ")
	}
	root, relative, err := t.effectRoot(cwd, path)
	if err != nil {
		return model.ToolOutput{}, err
	}
	defer root.Close()
	data, err := root.ReadFile(relative)
	if errors.Is(err, os.ErrNotExist) && *args.OldString == "" {
		if err := createParentDirectories(root, relative); err != nil {
			return model.ToolOutput{}, err
		}
		err = root.WriteFile(relative, []byte(*args.NewString), 0644)
		return model.ToolOutput{Text: "Created " + path, Data: map[string]any{"filePath": path, "oldString": "", "newString": *args.NewString, "originalFile": nil, "replaceAll": args.ReplaceAll, "structuredPatch": filePatch("", *args.NewString)}}, err
	}
	if err != nil {
		return model.ToolOutput{}, err
	}
	content := string(data)
	old := *args.OldString
	normalized, indices := normalizeLines(content)
	old = strings.ReplaceAll(old, "\r\n", "\n")
	count := strings.Count(normalized, old)
	if old == "" && content != "" {
		return model.ToolOutput{}, errors.New("empty old_string requires an empty or missing file")
	}
	if count == 0 || (!args.ReplaceAll && count != 1) {
		return model.ToolOutput{}, errors.New("old_string must match; use replace_all only when replacing all occurrences")
	}
	replacement := strings.ReplaceAll(*args.NewString, "\r\n", "\n")
	result := content
	// Apply matches from right to left so byte offsets stay valid. Preserve
	// the newline style of each matched region independently.
	if old == "" {
		result = replacement
	} else {
		positions := []int{}
		for next := 0; next <= len(normalized)-len(old); {
			at := strings.Index(normalized[next:], old)
			if at < 0 {
				break
			}
			at += next
			positions = append(positions, at)
			next = at + len(old)
			if !args.ReplaceAll {
				break
			}
		}
		for i := len(positions) - 1; i >= 0; i-- {
			start, end := indices[positions[i]], indices[positions[i]+len(old)]
			insert := replacement
			if strings.Contains(content[start:end], "\r\n") {
				insert = strings.ReplaceAll(insert, "\n", "\r\n")
			}
			result = result[:start] + insert + result[end:]
		}
	}
	info, err := root.Stat(relative)
	if err != nil {
		return model.ToolOutput{}, err
	}
	err = root.WriteFile(relative, []byte(result), info.Mode().Perm())
	return model.ToolOutput{Text: "Edited " + path, Data: map[string]any{"filePath": path, "oldString": *args.OldString, "newString": *args.NewString, "originalFile": content, "replaceAll": args.ReplaceAll, "structuredPatch": filePatch(content, result)}}, err
}

func executeDirectoryList(path string) (model.ToolOutput, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return model.ToolOutput{}, err
	}
	var out strings.Builder
	for i, entry := range entries {
		if i >= 1000 {
			out.WriteString("[directory truncated]")
			break
		}
		out.WriteString(entry.Name())
		if entry.IsDir() {
			out.WriteByte('/')
		}
		out.WriteByte('\n')
	}
	return model.ToolOutput{Text: out.String()}, nil
}

func executeBash(ctx context.Context, args fileToolArgs, cwd string) (model.ToolOutput, error) {
	if strings.TrimSpace(args.Command) == "" {
		return model.ToolOutput{}, errors.New("command is required")
	}
	if strings.TrimSpace(args.Description) == "" {
		return model.ToolOutput{}, errors.New("description is required")
	}
	if args.RunInBackground {
		return model.ToolOutput{}, errors.New("run_in_background is not supported by this host")
	}
	if args.DisableSandbox {
		return model.ToolOutput{}, errors.New("dangerouslyDisableSandbox is not supported by this host")
	}
	milliseconds := 120000
	if args.Timeout != nil {
		milliseconds = *args.Timeout
	}
	if milliseconds < 1 || milliseconds > 600000 {
		return model.ToolOutput{}, errors.New("timeout must be 1..600000 milliseconds")
	}
	return RunShell(ctx, cwd, "bash", args.Command, nil, time.Duration(milliseconds)*time.Millisecond, nil)
}

func createParentDirectories(root *os.Root, relative string) error {
	if directory := filepath.Dir(relative); directory != "." {
		if err := root.MkdirAll(directory, 0755); err != nil {
			return err
		}
	}
	return nil
}

func normalizeLines(s string) (string, []int) {
	var out strings.Builder
	indices := make([]int, 0, len(s)+1)
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			continue
		}
		indices = append(indices, i)
		out.WriteByte(s[i])
	}
	return out.String(), append(indices, len(s))
}

func filePatch(before, after string) []map[string]any {
	if before == after {
		return []map[string]any{}
	}
	lines := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	old, next := lines(before), lines(after)
	patch := make([]string, 0, len(old)+len(next))
	for _, line := range old {
		patch = append(patch, "-"+line)
	}
	for _, line := range next {
		patch = append(patch, "+"+line)
	}
	return []map[string]any{{"oldStart": 1, "oldLines": len(old), "newStart": 1, "newLines": len(next), "lines": patch}}
}

type boundedOutput struct {
	mu         sync.Mutex
	data       []byte
	truncated  bool
	openOutput func() (io.WriteCloser, string, error)
	stream     io.WriteCloser
	outputPath string
	streamErr  error
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if b.openOutput != nil && b.stream == nil && b.streamErr == nil && len(b.data)+len(p) > 64000 {
		b.stream, b.outputPath, b.streamErr = b.openOutput()
		if b.streamErr == nil && (b.stream == nil || b.outputPath == "") {
			b.streamErr = errors.New("output storage returned no stream or path")
		}
		if b.streamErr == nil {
			_, b.streamErr = b.stream.Write(b.data)
		}
	}
	if b.streamErr != nil {
		return 0, b.streamErr
	}
	if b.stream != nil {
		if _, err := b.stream.Write(p); err != nil {
			b.streamErr = err
			return 0, err
		}
	}
	space := 64000 - len(b.data)
	if len(p) > space {
		p = p[:space]
		b.truncated = true
	}
	b.data = append(b.data, p...)
	return n, nil
}

func (b *boundedOutput) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stream != nil {
		b.streamErr = errors.Join(b.streamErr, b.stream.Close())
		b.stream = nil
	}
	return b.streamErr
}

func (b *boundedOutput) OutputPath() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.streamErr != nil {
		return ""
	}
	return b.outputPath
}
func (b *boundedOutput) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := string(b.data)
	if b.truncated {
		s += "\n[output truncated]"
	}
	return s
}
