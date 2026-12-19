package workspace

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/processutil"
	"gcode/internal/ripgrep"
)

const (
	workspaceSearchBytes     = 32 << 20
	workspaceSearchFileBytes = 2 << 20
	workspaceSearchTimeout   = 2 * time.Second
)

type workspaceSearchFile struct {
	contracts.FileSearchMatch
	project string
}

type SearchIndex struct {
	revision uint64
	files    []workspaceSearchFile
	roots    map[string]string
}

func IndexFiles(state *contracts.Snapshot, request contracts.WorkspaceSearchRequest) SearchIndex {
	roots := make(map[string]string, len(state.Projects))
	for _, p := range state.Projects {
		roots[p.ID] = p.Path
	}
	files := make([]workspaceSearchFile, 0, len(state.Files))
	for i := range state.Files {
		f := &state.Files[i]
		if request.ProjectID != "" && f.ProjectID != request.ProjectID {
			continue
		}
		if !request.IncludeHidden && strings.HasPrefix(f.Name, ".") {
			continue
		}
		files = append(files, workspaceSearchFile{FileSearchMatch: contracts.FileSearchMatch{FileID: f.ID, Path: f.Path, Kind: f.Kind}, project: f.ProjectID})
	}

	return SearchIndex{revision: state.Revision, files: files, roots: roots}
}

func (e *Files) Search(ctx context.Context, index SearchIndex, request contracts.WorkspaceSearchRequest) (contracts.WorkspaceSearchResult, error) {
	return e.search(ctx, index, request, workspaceSearchBytes, workspaceSearchTimeout)
}

func (e *Files) search(ctx context.Context, index SearchIndex, request contracts.WorkspaceSearchRequest, byteBudget int64, timeout time.Duration) (contracts.WorkspaceSearchResult, error) {
	if request.FileLimit <= 0 {
		request.FileLimit = 50
	}
	if request.ContentLimit <= 0 {
		request.ContentLimit = 50
	}
	if err := ctx.Err(); err != nil {
		return contracts.WorkspaceSearchResult{}, err
	}

	result := contracts.WorkspaceSearchResult{Revision: index.revision}
	files, roots := index.files, index.roots

	query := strings.ToLower(request.Query)
	namesOnly := request.NamesOnly || query == "" || strings.ContainsAny(query, "\n\x00")
	eligible := files[:0]
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if !request.IncludeHidden && hiddenWorkspacePath(file.Path) {
			continue
		}
		if strings.Contains(strings.ToLower(file.Path), query) {
			if len(result.Files) < request.FileLimit {
				result.Files = append(result.Files, file.FileSearchMatch)
			} else {
				result.Truncated = true
				if namesOnly {
					break
				}
			}
		}
		if !namesOnly && file.Kind != "directory" && roots[file.project] != "" {
			eligible = append(eligible, file)
		}
	}
	if len(eligible) == 0 {
		return result, nil
	}
	scanCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if scanCtx.Err() != nil || byteBudget <= 0 {
		result.Truncated = true
		return result, ctx.Err()
	}
	err := e.searchIndexedText(scanCtx, request, eligible, roots, byteBudget, &result)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if scanCtx.Err() != nil {
		result.Truncated = true
		return result, nil
	}
	return result, err
}

type workspaceSearchSpan struct{ index, end int }

func (e *Files) searchIndexedText(ctx context.Context, request contracts.WorkspaceSearchRequest, files []workspaceSearchFile, roots map[string]string, byteBudget int64, result *contracts.WorkspaceSearchResult) error {
	executable, err := ripgrep.Path()
	if err != nil {
		return err
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	// Only opened, authorized bytes reach rg. Passing paths would let it reopen changed links or walk beyond the index.
	args := []string{"--no-config", "--color=never", "--encoding=none", "--text", "--fixed-strings", "--ignore-case", "--column", "--line-number", "--no-heading", "--no-filename"}
	if request.MatchesPerFile <= 0 {
		args = append(args, "--max-count", strconv.Itoa(request.ContentLimit))
	}
	cmd := exec.CommandContext(run, executable, append(args, "--regexp", request.Query, "--", "-")...)
	processutil.HideConsole(cmd)
	cmd.Env = processutil.ToolEnvironment(os.Environ())
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	spans := make(chan workspaceSearchSpan, len(files))
	type feedResult struct {
		truncated bool
		err       error
	}
	done := make(chan feedResult, 1)
	go func() {
		truncated, err := e.streamSearchFiles(run, input, spans, files, roots, byteBudget)
		close(spans)
		done <- feedResult{truncated, errors.Join(err, input.Close())}
	}()
	scanErr := collectSearchMatches(run, output, spans, files, request, result)
	limitReached := len(result.Content) >= request.ContentLimit
	if limitReached || scanErr != nil {
		cancel()
	}
	feed := <-done
	waitErr := cmd.Wait()
	result.Truncated = result.Truncated || feed.truncated || limitReached
	if scanErr != nil {
		return scanErr
	}
	if limitReached {
		return nil
	}
	var exit *exec.ExitError
	if waitErr != nil && (!errors.As(waitErr, &exit) || exit.ExitCode() != 1) {
		return fmt.Errorf("rg workspace search: %w", waitErr)
	}
	return feed.err
}

func (e *Files) streamSearchFiles(ctx context.Context, input io.Writer, spans chan<- workspaceSearchSpan, files []workspaceSearchFile, roots map[string]string, budget int64) (bool, error) {
	const batchSize = 4
	credentials := e.credentialFiles()
	opened := map[string]*os.Root{}
	var handles [batchSize]*os.File
	defer func() {
		for _, file := range handles {
			if file != nil {
				_ = file.Close()
			}
		}
		for _, root := range opened {
			if root != nil {
				_ = root.Close()
			}
		}
	}()
	var buffer []byte
	truncated, end := false, 0
	for start := 0; start < len(files); start += batchSize {
		if err := ctx.Err(); err != nil {
			return true, err
		}
		if budget <= 0 {
			return true, nil
		}
		// Open in small batches, then stream in index order to preserve deterministic truncation.
		var sizes [batchSize]int64
		var group sync.WaitGroup
		for index, file := range files[start:min(start+batchSize, len(files))] {
			root, ok := opened[file.project]
			if !ok {
				root, _ = os.OpenRoot(roots[file.project])
				opened[file.project] = root
			}
			name := filepath.FromSlash(file.Path)
			if root == nil || !filepath.IsLocal(name) || runtime.GOOS == "windows" && strings.Contains(name, ":") {
				continue
			}
			group.Go(func() { handles[index], sizes[index], _ = e.openFile(root, name, credentials) })
		}
		group.Wait()
		for index, handle := range handles {
			if handle == nil {
				continue
			}
			if err := ctx.Err(); err != nil {
				return true, err
			}
			if budget <= 0 {
				return true, nil
			}
			count := int(min(budget, sizes[index], workspaceSearchFileBytes))
			truncated = truncated || sizes[index] > int64(count)
			buffer = slices.Grow(buffer[:0], count+1)[:count]
			n, err := io.ReadFull(linkedContextReader{ctx: ctx, reader: handle}, buffer)
			_ = handle.Close()
			handles[index] = nil
			budget -= int64(n)
			if err != nil || n == 0 || bytes.IndexByte(buffer, 0) >= 0 || !utf8.Valid(buffer) {
				continue
			}
			if buffer[n-1] != '\n' {
				buffer = append(buffer, '\n')
			}
			end += bytes.Count(buffer, []byte{'\n'})
			spans <- workspaceSearchSpan{index: start + index, end: end}
			if _, err := input.Write(buffer); err != nil {
				return truncated, err
			}
		}
	}
	return truncated, nil
}

func collectSearchMatches(ctx context.Context, output io.Reader, spans <-chan workspaceSearchSpan, files []workspaceSearchFile, request contracts.WorkspaceSearchRequest, result *contracts.WorkspaceSearchResult) error {
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 32<<10), workspaceSearchFileBytes+64)
	// Preserve CR bytes in the original line, including a match on the CR itself.
	scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	var span workspaceSearchSpan
	startLine, matches := 0, 0
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		lineText, rest, _ := bytes.Cut(scanner.Bytes(), []byte{':'})
		colText, text, _ := bytes.Cut(rest, []byte{':'})
		line, err := strconv.Atoi(string(lineText))
		if err != nil || line < 1 {
			return errors.New("invalid rg line number")
		}
		for line > span.end {
			startLine, matches = span.end, 0
			next, ok := <-spans
			if !ok {
				return errors.New("rg line outside workspace search input")
			}
			span = next
		}
		if request.MatchesPerFile > 0 && matches >= request.MatchesPerFile {
			continue
		}
		column, err := strconv.Atoi(string(colText))
		if err != nil || column < 1 || column > len(text) {
			return errors.New("invalid rg byte column")
		}
		column--
		end := column
		for range request.Query {
			_, width := utf8.DecodeRune(text[end:])
			end += width
		}
		file := files[span.index]
		result.Content = append(result.Content, contracts.ContentSearchMatch{FileID: file.FileID, Path: file.Path, Line: line - startLine, Column: column, Text: string(text), Ranges: []contracts.MatchRange{{Start: column, End: end}}})
		matches++
		if len(result.Content) >= request.ContentLimit {
			break
		}
	}
	return scanner.Err()
}

func hiddenWorkspacePath(path string) bool {
	for path != "" {
		n := strings.IndexAny(path, "/\\")
		if n < 0 {
			n = len(path)
		}
		if part := path[:n]; strings.HasPrefix(part, ".") && part != "." && part != ".." {
			return true
		}
		path = path[min(n+1, len(path)):]
	}
	return false
}
