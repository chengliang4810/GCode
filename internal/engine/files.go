package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/filepreview"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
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

func (e *Engine) fileCommandLocked(command contracts.Command) error {
	return e.fileCommandWithIOLocked(command, e.executeFileCommand)
}

func (e *Engine) fileCommandWithIOLocked(command contracts.Command, operation func(contracts.Command, contracts.Project, contracts.File, bool) (fileCommandResult, error)) error {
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
func (e *Engine) executeFileCommand(command contracts.Command, project contracts.Project, file contracts.File, exists bool) (fileCommandResult, error) {
	result := fileCommandResult{}
	root, err := os.OpenRoot(project.Path)
	if err != nil {
		return result, err
	}
	defer root.Close()
	switch command.Kind {
	case "file.open":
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
	case "file.save":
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
	case "file.create":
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
	case "file.rename":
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
	case "file.delete":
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
		return result, fmt.Errorf("unknown file command %s", command.Kind)
	}
	result.refresh = true
	return result, nil
}

const workspaceSearchBytes = 32 << 20
const workspaceSearchTimeout = 2 * time.Second

func (e *Engine) SearchWorkspace(ctx context.Context, request contracts.WorkspaceSearchRequest) (contracts.WorkspaceSearchResult, error) {
	return e.searchWorkspace(ctx, request, workspaceSearchBytes, workspaceSearchTimeout)
}

func (e *Engine) searchWorkspace(ctx context.Context, request contracts.WorkspaceSearchRequest, byteBudget int64, timeout time.Duration) (contracts.WorkspaceSearchResult, error) {
	e.mu.Lock()
	files := slices.Clone(e.state.Files)
	projects := slices.Clone(e.state.Projects)
	revision := e.state.Revision
	e.mu.Unlock()
	result := contracts.WorkspaceSearchResult{Revision: revision}
	query := strings.ToLower(request.Query)
	fileLimit, contentLimit := request.FileLimit, request.ContentLimit
	if fileLimit <= 0 {
		fileLimit = 50
	}
	if contentLimit <= 0 {
		contentLimit = 50
	}
	roots := make(map[string]string, len(projects))
	for _, project := range projects {
		roots[project.ID] = project.Path
	}
	var eligible []int
	// Names are cheap and remain complete up to their result limit even if the
	// independently bounded content scan exhausts its budget.
	for index, file := range files {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if request.ProjectID != "" && file.ProjectID != request.ProjectID {
			continue
		}
		if !request.IncludeHidden && (strings.HasPrefix(file.Name, ".") || hiddenWorkspacePath(file.Path)) {
			continue
		}
		if strings.Contains(strings.ToLower(file.Path), query) {
			if len(result.Files) < fileLimit {
				result.Files = append(result.Files, contracts.FileSearchMatch{FileID: file.ID, Path: file.Path, Kind: file.Kind})
			} else {
				result.Truncated = true
				if request.NamesOnly || query == "" {
					break
				}
			}
		}
		if !request.NamesOnly && query != "" && file.Kind != "directory" {
			eligible = append(eligible, index)
		}
	}
	if request.NamesOnly || query == "" {
		return result, nil
	}
	scanCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for _, index := range eligible {
		file := files[index]
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if scanCtx.Err() != nil || byteBudget <= 0 {
			result.Truncated = true
			break
		}
		if len(result.Content) >= contentLimit {
			result.Truncated = true
			break
		}
		rootPath := roots[file.ProjectID]
		if rootPath == "" {
			continue
		}
		root, err := os.OpenRoot(rootPath)
		if err != nil {
			continue
		}
		// Indexed paths come from the host filesystem, not the browse API.
		f, _, err := e.openWorkspaceFile(root, filepath.FromSlash(file.Path))
		if err != nil {
			_ = root.Close()
			continue
		}
		data, err := readWorkspaceSearchBytes(scanCtx, f, min(byteBudget, 2<<20))
		if info, statErr := f.Stat(); statErr == nil && info.Size() > int64(len(data)) {
			result.Truncated = true
		}
		_ = f.Close()
		_ = root.Close()
		byteBudget -= int64(len(data))
		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if scanCtx.Err() != nil {
				result.Truncated = true
				break
			}
			continue
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			continue
		}
		matches := 0
		for index, line := range strings.Split(string(data), "\n") {
			if scanCtx.Err() != nil {
				result.Truncated = true
				break
			}
			column := strings.Index(strings.ToLower(line), query)
			if column < 0 {
				continue
			}
			result.Content = append(result.Content, contracts.ContentSearchMatch{FileID: file.ID, Path: file.Path, Line: index + 1, Column: column, Text: line, Ranges: []contracts.MatchRange{{Start: column, End: column + len(query)}}})
			matches++
			if len(result.Content) >= contentLimit || request.MatchesPerFile > 0 && matches >= request.MatchesPerFile {
				break
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, nil
}

func readWorkspaceSearchBytes(ctx context.Context, file *os.File, limit int64) ([]byte, error) {
	var out bytes.Buffer
	chunk := make([]byte, 32<<10)
	for int64(out.Len()) < limit {
		if err := ctx.Err(); err != nil {
			return out.Bytes(), err
		}
		n, err := file.Read(chunk[:min(int64(len(chunk)), limit-int64(out.Len()))])
		_, _ = out.Write(chunk[:n])
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out.Bytes(), err
		}
	}
	return out.Bytes(), nil
}

func hiddenWorkspacePath(path string) bool {
	for _, part := range strings.Split(strings.ReplaceAll(path, "\\", "/"), "/") {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." {
			return true
		}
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
