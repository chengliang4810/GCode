package engine

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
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
	"gcode/internal/filepreview"
	"gcode/internal/processutil"
	"gcode/internal/ripgrep"
)

func collectProjectFiles(ctx context.Context, project contracts.Project) ([]contracts.File, error) {
	ignored, err := ignoredProjectEntries(ctx, project.Path)
	if err != nil {
		return nil, err
	}
	var files []contracts.File
	err = filepath.WalkDir(project.Path, func(path string, entry os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if path == project.Path {
			return nil
		}
		if entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == "target") {
			return filepath.SkipDir
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		relative, err := filepath.Rel(project.Path, path)
		if err != nil {
			return err
		}
		if ignored[relative] {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if len(files) >= 50000 {
			return errors.New("file list reached its 50000 entry limit; only part of the project is shown")
		}
		relative = filepath.ToSlash(relative)
		kind := "file"
		if entry.IsDir() {
			kind = "directory"
		}
		// These immutable fields can share the ID's storage. Keeping the walk's
		// absolute path and allocating a parent ID per entry duplicates the tree.
		fileID := project.ID + ":" + relative
		relative = fileID[len(project.ID)+1:]
		name, parent := relative, ""
		if slash := strings.LastIndexByte(relative, '/'); slash >= 0 {
			name = relative[slash+1:]
			parent = fileID[:len(project.ID)+1+slash]
		}
		files = append(files, contracts.File{ID: fileID, ProjectID: project.ID, Path: relative, Name: name, Kind: kind, ParentID: parent})
		return nil
	})
	return files, err
}

// applyProjectFilesLocked 用一次枚举结果重写某个项目的文件行，并返回这一段“条目增量
// 与事件前状态”的自证（见 patch.go 的 patchEntryDelta）。证不出来时返回的 ops 会让
// 重放校验失败，发布路径就退回整域。
func (e *Engine) applyProjectFilesLocked(project contracts.Project, files []contracts.File) patchEntryDelta {
	before := slices.Clone(e.state.Files)
	// Keep already opened, unmodified buffers while refreshing tree metadata.
	opened := make(map[string]contracts.File)
	for _, existing := range e.state.Files {
		if existing.ProjectID == project.ID && existing.Loaded {
			opened[existing.ID] = existing
		}
	}
	for i := range files {
		if existing, ok := opened[files[i].ID]; ok {
			files[i] = existing
			delete(opened, files[i].ID)
		}
	}
	// A file opened on demand may be absent from the pending enumeration
	// (including ignored files). Never discard its loaded editor buffer.
	for _, file := range e.state.Files {
		if _, keep := opened[file.ID]; keep {
			files = append(files, file)
		}
	}
	// Replace this project's rows **where they are**. An entry-level delta can
	// only insert and edit, never move a retained row, so deleting the block and
	// appending it would make every rescan of a non-last project a reorder the
	// frame cannot express — and the honest fallback for that is the whole tree.
	e.state.Files = replaceProjectFiles(e.state.Files, project.ID, files)
	return fileTreeEntryDelta(before, e.state.Files)
}

// replaceProjectFiles 把 projectID 的那一段换成 files，保持这一段在列表里的位置
// （第一个旧行的下标）。项目在列表里还没有行时追加到尾部。
func replaceProjectFiles(current []contracts.File, projectID string, files []contracts.File) []contracts.File {
	first := slices.IndexFunc(current, func(file contracts.File) bool { return file.ProjectID == projectID })
	if first < 0 {
		return append(slices.Clone(current), files...)
	}
	replaced := make([]contracts.File, 0, len(current)-countProjectFiles(current, projectID)+len(files))
	replaced = append(replaced, current[:first]...)
	replaced = append(replaced, files...)
	rest := slices.Clone(current[first:])
	rest = slices.DeleteFunc(rest, func(file contracts.File) bool { return file.ProjectID == projectID })
	return append(replaced, rest...)
}

func countProjectFiles(files []contracts.File, projectID string) int {
	kept := 0
	for _, file := range files {
		if file.ProjectID == projectID {
			kept++
		}
	}
	return kept
}

// fileTreeEntryDelta 把“文件树从 before 变成 after”表达成条目增量：删掉的条目发
// remove，值变了的条目原地 upsert，新条目按**事件后的下标**插入（position:index）。
//
// 顺序声明靠重放校验兜底：保留条目的相对顺序变了（例如枚举顺序不同）时，这组 ops
// 重放不出事件后的树，patchVerifiedEntryOps 会把整段退回 Files。所以这里不需要、也
// 不应该声称“文件树永远只是增删改”。
func fileTreeEntryDelta(before, after []contracts.File) patchEntryDelta {
	encodedBefore, err := json.Marshal(before)
	if err != nil {
		return nil
	}
	return patchEntryDelta{contracts.DomainFiles: {Before: encodedBefore, Ops: fileTreeEntryOps(before, after)}}
}

// projectMetadataEntryDelta carries the non-file projection changed by a
// completed scan. The event names the project in ResourceID, so this delta is
// restricted to one project row and its existing repository scopes.
func projectMetadataEntryDelta(projectID string, beforeProjects []contracts.Project, beforeRefs map[string]contracts.RepoRefs, afterProjects []contracts.Project, afterRefs map[string]contracts.RepoRefs) patchEntryDelta {
	encodedProjects, projectErr := json.Marshal(beforeProjects)
	encodedRefs, refsErr := json.Marshal(beforeRefs)
	if projectErr != nil || refsErr != nil {
		return nil
	}
	return patchEntryDelta{
		contracts.DomainProjects: {
			Before: encodedProjects,
			Ops:    projectEntryOps(projectID, beforeProjects, afterProjects),
		},
		contracts.DomainRepoRefs: {
			Before: encodedRefs,
			Ops:    repoRefsEntryOps(projectID, beforeRefs, afterRefs),
		},
	}
}

func projectEntryOps(projectID string, before, after []contracts.Project) []contracts.PatchOp {
	beforeIndex := slices.IndexFunc(before, func(project contracts.Project) bool { return project.ID == projectID })
	afterIndex := slices.IndexFunc(after, func(project contracts.Project) bool { return project.ID == projectID })
	if beforeIndex < 0 || afterIndex < 0 {
		// A project scan only updates an existing project row. If that invariant
		// is violated, replay must fail and the encoder will send the whole domain.
		return nil
	}
	beforeValue, beforeErr := json.Marshal(before[beforeIndex])
	afterValue, afterErr := json.Marshal(after[afterIndex])
	if beforeErr != nil || afterErr != nil || bytes.Equal(beforeValue, afterValue) {
		return nil
	}
	return []contracts.PatchOp{{
		Domain: contracts.DomainProjects,
		Op:     contracts.PatchOpUpsert,
		ID:     projectID,
		Value:  afterValue,
	}}
}

func repoRefsEntryOps(projectID string, before, after map[string]contracts.RepoRefs) []contracts.PatchOp {
	keys := make(map[string]struct{}, len(before)+len(after))
	for key, refs := range before {
		if refs.Scope.ProjectID == projectID {
			keys[key] = struct{}{}
		}
	}
	for key, refs := range after {
		if refs.Scope.ProjectID == projectID {
			keys[key] = struct{}{}
		}
	}
	ops := make([]contracts.PatchOp, 0, len(keys))
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		afterValue, afterExists := after[key]
		if !afterExists {
			ops = append(ops, contracts.PatchOp{Domain: contracts.DomainRepoRefs, Op: contracts.PatchOpRemove, ID: key})
			continue
		}
		value, err := json.Marshal(afterValue)
		if err != nil {
			return nil
		}
		if beforeValue, ok := before[key]; ok {
			previous, err := json.Marshal(beforeValue)
			if err != nil {
				return nil
			}
			if bytes.Equal(previous, value) {
				continue
			}
		}
		ops = append(ops, contracts.PatchOp{Domain: contracts.DomainRepoRefs, Op: contracts.PatchOpUpsert, ID: key, Value: value})
	}
	return ops
}

// fileTreeEntryOps 列出“从 before 变成 after”要发的条目 ops。调用方的重放校验会把
// 证不出来的结果整段退回，所以这里可以按字节便宜行事：
//
// 累计估算一旦超过整棵树的编码大小就提前放弃（返回 nil）。首扫一棵大树就是这个形态：
// 上万条 upsert 只会比整段更大，没必要先把它堆出来再比一次大小。
func fileTreeEntryOps(before, after []contracts.File) []contracts.PatchOp {
	previous := make(map[string]string, len(before))
	for _, file := range before {
		encoded, err := json.Marshal(file)
		if err != nil {
			return nil
		}
		previous[file.ID] = string(encoded)
	}
	index := make(map[string]int, len(after))
	budget := 0
	encodedAfter := make([]json.RawMessage, len(after))
	for i, file := range after {
		index[file.ID] = i
		encoded, err := json.Marshal(file)
		if err != nil {
			return nil
		}
		encodedAfter[i] = encoded
		budget += len(encoded)
	}
	// perOp 是 ops 信封的固定开销（domain + op + id + 引号与逗号）的保守估计。
	const perOp = 96
	used := 0
	ops := make([]contracts.PatchOp, 0, len(after))
	for _, file := range before {
		if _, keep := index[file.ID]; keep {
			continue
		}
		used += perOp + len(file.ID)
		if used > budget {
			return nil
		}
		ops = append(ops, contracts.PatchOp{Domain: contracts.DomainFiles, Op: contracts.PatchOpRemove, ID: file.ID})
	}
	for i, file := range after {
		was, existed := previous[file.ID]
		if existed && was == string(encodedAfter[i]) {
			// 值与位置都没变：一条 op 都不发。
			continue
		}
		used += perOp + len(file.ID) + len(encodedAfter[i])
		if used > budget {
			return nil
		}
		op := contracts.PatchOp{
			Domain: contracts.DomainFiles, Op: contracts.PatchOpUpsert, ID: file.ID, Value: encodedAfter[i],
		}
		if !existed {
			op.Position = contracts.PatchPositionIndexPrefix + strconv.Itoa(i)
		}
		ops = append(ops, op)
	}
	return ops
}
func fileVersion(data []byte) uint64 {
	hash := sha256.Sum256(data)
	return binary.LittleEndian.Uint64(hash[:8])
}

func (e *Engine) fileCommandLocked(command contracts.ChangeFile) error {
	return e.fileCommandWithIOLocked(command, e.executeFileCommand)
}

func (e *Engine) fileCommandWithIOLocked(command contracts.ChangeFile, operation func(contracts.ChangeFile, contracts.Project, contracts.File, bool) (fileCommandResult, error)) error {
	index := slices.IndexFunc(e.state.Files, func(file contracts.File) bool { return file.ID == command.ID })
	projectID := command.ProjectID
	if index >= 0 {
		projectID = e.state.Files[index].ProjectID
	}
	projectIndex := slices.IndexFunc(e.state.Projects, func(project contracts.Project) bool { return project.ID == projectID })
	if projectIndex < 0 {
		return errors.New("project not found")
	}
	project := e.state.Projects[projectIndex]
	var file contracts.File
	if index >= 0 {
		file = e.state.Files[index]
	}
	var result fileCommandResult
	err := e.withStateUnlocked(true, func() error {
		var err error
		result, err = operation(command, project, file, index >= 0)
		return err
	})
	if err != nil {
		return err
	}
	if result.updated {
		e.state.Files[index] = result.file
	}
	if result.removed {
		e.state.Files = slices.DeleteFunc(e.state.Files, func(candidate contracts.File) bool {
			return candidate.ID == file.ID || (file.Kind == "directory" && candidate.ProjectID == project.ID &&
				strings.HasPrefix(candidate.Path, file.Path+"/"))
		})
	}
	if result.refresh {
		e.startProjectFilesLocked(project)
	}
	return nil
}

type fileCommandResult struct {
	file                      contracts.File
	updated, removed, refresh bool
}

// The transaction gate pins project/file identities while disk work runs without
// the view lock. Readers see the previous state until the result is installed.
func (e *Engine) executeFileCommand(command contracts.ChangeFile, project contracts.Project, file contracts.File, exists bool) (fileCommandResult, error) {
	result := fileCommandResult{}
	root, err := os.OpenRoot(project.Path)
	if err != nil {
		return result, err
	}
	defer root.Close()
	switch command.Action {
	case contracts.FileOpen:
		if !exists || file.Kind == "directory" {
			return result, errors.New("file not found")
		}
		f, size, err := e.openWorkspaceFile(root, filepath.FromSlash(file.Path))
		if err != nil {
			return result, err
		}
		data, readErr := readEditorFile(f, size)
		_ = f.Close()
		if readErr != nil {
			return result, readErr
		}
		if filepreview.Builtin(file.Name) || filepreview.External(file.Name, data) {
			file.Kind, file.Content, file.Loaded = contracts.FileExternal, "", true
			if filepreview.Builtin(file.Name) {
				file.Kind = contracts.FilePreview
			}
			result.file, result.updated = file, true
			return result, nil
		}
		file.Content = string(data)
		file.Version = fileVersion(data)
		file.Loaded = true
		result.file, result.updated = file, true
		return result, nil
	case contracts.FileSave:
		if !exists {
			return result, errors.New("file not found")
		}
		name := filepath.FromSlash(file.Path)
		if err := saveEditorFile(root, name, []byte(command.Text), command.Version, fileSaveIO{checkPath: e.checkWorkspaceMutation}); err != nil {
			return result, err
		}
		file.Content = command.Text
		file.Version = fileVersion([]byte(command.Text))
		file.Loaded = true
		result.file, result.updated = file, true
		return result, nil
	case contracts.FileCreate:
		if command.Path == "" {
			return result, errors.New("file path is required")
		}
		name := filepath.FromSlash(command.Path)
		if err := e.checkWorkspaceMutation(root, name); err != nil {
			return result, err
		}
		if command.Enabled {
			if err := root.Mkdir(name, 0755); err != nil {
				return result, err
			}
			result.refresh = true
			return result, nil
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return result, err
		}
		if _, err = f.WriteString(command.Text); err != nil {
			_ = f.Close()
			return result, err
		}
		if err = f.Close(); err != nil {
			return result, err
		}
	case contracts.FileRename:
		if !exists || command.Name == "" {
			return result, errors.New("file and new name are required")
		}
		name := filepath.FromSlash(file.Path)
		target := filepath.Join(filepath.Dir(name), command.Name)
		for _, path := range []string{name, target} {
			if err := e.checkWorkspaceMutation(root, path); err != nil {
				return result, err
			}
		}
		if _, err = root.Lstat(target); err == nil {
			return result, errors.New("destination already exists")
		} else if !errors.Is(err, fs.ErrNotExist) {
			return result, err
		}
		if err = root.Rename(name, target); err != nil {
			return result, err
		}
		result.removed = true
	case contracts.FileDelete:
		if !exists {
			return result, errors.New("file not found")
		}
		name := filepath.FromSlash(file.Path)
		if err := e.checkWorkspaceMutation(root, name); err != nil {
			return result, err
		}
		if err = root.Remove(name); err != nil {
			return result, err
		}
		result.removed = true
	default:
		return result, fmt.Errorf("unknown file operation %d", command.Action)
	}
	result.refresh = true
	return result, nil
}

const (
	workspaceSearchBytes     = 32 << 20
	workspaceSearchFileBytes = 2 << 20
	workspaceSearchTimeout   = 2 * time.Second
)

type workspaceSearchFile struct {
	contracts.FileSearchMatch
	project string
}

func (e *Engine) SearchWorkspace(ctx context.Context, request contracts.WorkspaceSearchRequest) (contracts.WorkspaceSearchResult, error) {
	return e.searchWorkspace(ctx, request, workspaceSearchBytes, workspaceSearchTimeout)
}

func (e *Engine) searchWorkspace(ctx context.Context, request contracts.WorkspaceSearchRequest, byteBudget int64, timeout time.Duration) (contracts.WorkspaceSearchResult, error) {
	if request.FileLimit <= 0 {
		request.FileLimit = 50
	}
	if request.ContentLimit <= 0 {
		request.ContentLimit = 50
	}
	if err := ctx.Err(); err != nil {
		return contracts.WorkspaceSearchResult{}, err
	}
	e.mu.Lock()
	result := contracts.WorkspaceSearchResult{Revision: e.state.Revision}
	roots := make(map[string]string, len(e.state.Projects))
	for _, p := range e.state.Projects {
		roots[p.ID] = p.Path
	}
	files := make([]workspaceSearchFile, 0, len(e.state.Files))
	for i := range e.state.Files {
		f := &e.state.Files[i]
		if request.ProjectID != "" && f.ProjectID != request.ProjectID {
			continue
		}
		if !request.IncludeHidden && strings.HasPrefix(f.Name, ".") {
			continue
		}
		files = append(files, workspaceSearchFile{FileSearchMatch: contracts.FileSearchMatch{FileID: f.ID, Path: f.Path, Kind: f.Kind}, project: f.ProjectID})
	}
	e.mu.Unlock()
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

func (e *Engine) searchIndexedText(ctx context.Context, request contracts.WorkspaceSearchRequest, files []workspaceSearchFile, roots map[string]string, byteBudget int64, result *contracts.WorkspaceSearchResult) error {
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

func (e *Engine) streamSearchFiles(ctx context.Context, input io.Writer, spans chan<- workspaceSearchSpan, files []workspaceSearchFile, roots map[string]string, budget int64) (bool, error) {
	const batchSize = 4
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
			group.Go(func() { handles[index], sizes[index], _ = e.openWorkspaceFile(root, name) })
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

var errWorkspaceCredentialMutation = errors.New("application credential paths cannot be changed by workspace commands")

func (e *Engine) checkWorkspaceMutation(root *os.Root, name string) error {
	if !filepath.IsLocal(name) || (runtime.GOOS == "windows" && strings.Contains(name, ":")) {
		return errors.New("file path must stay within the project")
	}
	parent, err := filepath.EvalSymlinks(filepath.Join(root.Name(), filepath.Dir(name)))
	if err != nil {
		return err
	}
	absolute := filepath.Join(parent, filepath.Base(name))
	info, err := root.Lstat(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if info != nil && e.workspaceFileCredential(info) {
		return errWorkspaceCredentialMutation
	}
	// Paths are reserved even while no credential file exists. Moving a parent
	// directory would also move the credentials or change where they are saved.
	if e.anyCredentialPath(func(candidate string) bool {
		if pathContains(absolute, candidate) {
			return true
		}
		for dir := filepath.Dir(candidate); ; dir = filepath.Dir(dir) {
			if resolved, err := filepath.EvalSymlinks(dir); err == nil {
				suffix, relErr := filepath.Rel(dir, candidate)
				return relErr == nil && pathContains(absolute, filepath.Join(resolved, suffix))
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
		return false
	}) {
		return errWorkspaceCredentialMutation
	}
	return nil
}

func pathContains(parent, candidate string) bool {
	relative, err := filepath.Rel(parent, candidate)
	return err == nil && filepath.IsLocal(relative)
}
