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
	"weak"

	"gcode/internal/contracts"
	"gcode/internal/processutil"
	"gcode/internal/ripgrep"
)

const (
	workspaceSearchBytes     = 32 << 20
	workspaceSearchFileBytes = 2 << 20
	workspaceSearchTimeout   = 2 * time.Second
)

type SearchIndex struct {
	revision uint64
	files    []contracts.File
	roots    map[string]string
}

// Keep only bounds for the last project, without retaining an obsolete file
// list. Linked files may be interleaved, so still check every ID in the range.
type projectSearchRange struct {
	list             weak.Pointer[contracts.File]
	size, start, end int
}

func (e *Files) searchBounds(files []contracts.File, project string) (int, int) {
	if project != "" && len(files) > 0 {
		r := e.searchRange.Load()
		if r != nil && r.size == len(files) && r.list.Value() == &files[0] && files[r.start].ProjectID == project {
			return r.start, r.end
		}
	}
	return 0, len(files)
}

func namesOnly(request contracts.WorkspaceSearchRequest) bool {
	return request.NamesOnly || request.Query == "" || strings.ContainsAny(request.Query, "\n\x00")
}

// IndexFiles borrows the host's copy-on-write file list. Project records can
// change in place, so capture their roots before releasing the state lock.
func IndexFiles(state *contracts.Snapshot, request contracts.WorkspaceSearchRequest) SearchIndex {
	index := SearchIndex{revision: state.Revision, files: state.Files}
	if !namesOnly(request) {
		index.roots = make(map[string]string, len(state.Projects))
		for _, p := range state.Projects {
			index.roots[p.ID] = p.Path
		}
	}
	return index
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
	onlyNames := namesOnly(request)
	var eligible []*contracts.File
	lo, hi := e.searchBounds(files, request.ProjectID)
	first, end := hi, lo
	for i := lo; i < hi; i++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		file := &files[i]
		if request.ProjectID != "" && file.ProjectID != request.ProjectID {
			continue
		}
		first = min(first, i)
		end = i + 1
		match := strings.Contains(strings.ToLower(file.Path), query)
		if onlyNames && !match {
			continue
		}
		if !request.IncludeHidden && (strings.HasPrefix(file.Name, ".") || hiddenWorkspacePath(file.Path)) {
			continue
		}
		if !onlyNames && file.Kind != "directory" && roots[file.ProjectID] != "" {
			eligible = append(eligible, file)
		}
		if !match {
			continue
		}
		if len(result.Files) == request.FileLimit {
			result.Truncated = true
			if onlyNames {
				end = hi // The unvisited suffix may contain more files from this project.
				break
			}
			continue
		}
		if result.Files == nil {
			result.Files = make([]contracts.FileSearchMatch, 0, min(request.FileLimit, hi-lo, 200))
		}
		result.Files = append(result.Files, contracts.FileSearchMatch{FileID: file.ID, Path: file.Path, Kind: file.Kind})
	}
	if request.ProjectID != "" && first < end && (first != lo || end != hi) {
		e.searchRange.Store(&projectSearchRange{list: weak.Make(&files[0]), size: len(files), start: first, end: end})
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

func (e *Files) searchIndexedText(ctx context.Context, request contracts.WorkspaceSearchRequest, files []*contracts.File, roots map[string]string, byteBudget int64, result *contracts.WorkspaceSearchResult) error {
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

func (e *Files) streamSearchFiles(ctx context.Context, input io.Writer, spans chan<- workspaceSearchSpan, files []*contracts.File, roots map[string]string, budget int64) (bool, error) {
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
			root, ok := opened[file.ProjectID]
			if !ok {
				root, _ = os.OpenRoot(roots[file.ProjectID])
				opened[file.ProjectID] = root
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

func collectSearchMatches(ctx context.Context, output io.Reader, spans <-chan workspaceSearchSpan, files []*contracts.File, request contracts.WorkspaceSearchRequest, result *contracts.WorkspaceSearchResult) error {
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
		result.Content = append(result.Content, contracts.ContentSearchMatch{FileID: file.ID, Path: file.Path, Line: line - startLine, Column: column, Text: string(text), Ranges: []contracts.MatchRange{{Start: column, End: end}}})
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
