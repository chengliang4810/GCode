package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"

	"gcode/internal/model"
)

const fileMutationLimit = 32 << 20

// Two sessions may edit the same file. Hold the same lock from read through rename.
var fileMutationLocks [128]sync.Mutex

type writeTool struct{ versions *fileVersions }

func (writeTool) Definition() model.Tool {
	return toolDefinition("write", "Create or overwrite a file in the workspace, including missing directories.", map[string]any{
		"path":    map[string]any{"type": "string", "minLength": 1},
		"content": map[string]any{"type": "string"},
	}, "path", "content")
}

func (writeTool) Concurrent() bool { return false }

func (t writeTool) Execute(ctx context.Context, cwd string, raw json.RawMessage) (model.ToolOutput, error) {
	var args struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
	}
	if err := decodeToolInput(raw, &args); err != nil {
		return model.ToolOutput{}, err
	}
	if args.Content == nil {
		return model.ToolOutput{}, errors.New("content is required")
	}
	if len(*args.Content) > fileMutationLimit || strings.IndexByte(*args.Content, 0) >= 0 {
		return model.ToolOutput{}, errors.New("content must be UTF-8 text up to 32 MiB")
	}
	return t.versions.mutateFile(ctx, cwd, args.Path, args.Content, nil)
}

func (v *fileVersions) mutateFile(ctx context.Context, cwd, path string, write *string, edits []textEdit) (model.ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	if cwd == "" {
		return model.ToolOutput{}, errors.New("file tools require a working directory")
	}
	target, err := toolPath(cwd, path, write == nil)
	if err != nil {
		return model.ToolOutput{}, err
	}
	base, err := filepath.Abs(cwd)
	if err != nil {
		return model.ToolOutput{}, err
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || !filepath.IsLocal(rel) || runtime.GOOS == "windows" && strings.Contains(rel, ":") {
		return model.ToolOutput{}, fmt.Errorf("%s is outside the session working directory", path)
	}
	key := versionKey(target)
	lock := &fileMutationLocks[crc32.ChecksumIEEE([]byte(key))%uint32(len(fileMutationLocks))]
	lock.Lock()
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return model.ToolOutput{}, err
	}
	defer root.Close()
	dir, name := filepath.Dir(rel), filepath.Base(rel)
	if write != nil && dir != "." {
		if err := root.MkdirAll(dir, 0755); err != nil {
			return model.ToolOutput{}, err
		}
	}
	parent, err := root.OpenRoot(dir)
	if err != nil {
		return model.ToolOutput{}, err
	}
	defer parent.Close()
	info, original, err := mutationSource(parent, name)
	if err != nil {
		return model.ToolOutput{}, err
	}
	full, err := v.check(key, info != nil, original, write != nil)
	if err != nil {
		return model.ToolOutput{}, err
	}
	var updated string
	var count int
	var hunks []map[string]any
	if write != nil {
		updated = *write
		hunks = appendHunk(nil, original, updated, 1, 1)
	} else {
		if info == nil {
			return model.ToolOutput{}, fmt.Errorf("%s: %w", path, os.ErrNotExist)
		}
		updated, hunks, count, err = applyTextEdits(ctx, original, edits)
		if err != nil {
			return model.ToolOutput{}, err
		}
	}
	if len(updated) > fileMutationLimit {
		return model.ToolOutput{}, errors.New("output exceeds the 32 MiB file edit limit")
	}
	if info == nil || updated != original {
		if err := commitMutation(ctx, parent, name, info, updated); err != nil {
			return model.ToolOutput{}, err
		}
	}
	v.updated(key, updated, full)
	kind := "update"
	var previous any = original
	if info == nil {
		kind, previous = "create", nil
	}
	message := "Wrote " + target
	if write == nil {
		message = fmt.Sprintf("Edited %s (%d replacements)", target, count)
	}
	if hunks == nil {
		hunks = []map[string]any{}
	}
	return model.ToolOutput{Text: message, Data: map[string]any{
		"type": kind, "filePath": target, "originalFile": previous, "content": updated, "structuredPatch": hunks,
	}}, nil
}

func mutationSource(root *os.Root, name string) (os.FileInfo, string, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", errors.New("file editing requires a regular file, not a symlink or directory")
	}
	if info.Size() > fileMutationLimit {
		return nil, "", errors.New("input exceeds the 32 MiB file edit limit")
	}
	f, err := root.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	loaded, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	if !os.SameFile(info, loaded) {
		return nil, "", errors.New("file changed before it could be read")
	}
	if err := checkMutationLinks(f, loaded); err != nil {
		return nil, "", err
	}
	data, err := io.ReadAll(io.LimitReader(f, fileMutationLimit+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > fileMutationLimit || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, "", errors.New("file editing requires UTF-8 text up to 32 MiB")
	}
	return loaded, string(data), nil
}

func commitMutation(ctx context.Context, root *os.Root, name string, initial os.FileInfo, data string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if initial != nil {
		mode = 0600
	}
	temp := ".gcode-edit-" + rand.Text()
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if _, err = file.WriteString(data); err == nil && initial != nil {
		err = file.Chmod(initial.Mode().Perm())
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if initial == nil {
		// Never overwrite a file created by another process while staging.
		return root.Link(temp, name)
	}
	latest, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !os.SameFile(initial, latest) || initial.Size() != latest.Size() || initial.Mode() != latest.Mode() || !initial.ModTime().Equal(latest.ModTime()) {
		return errors.New("file changed during edit; read it again")
	}
	return root.Rename(temp, name)
}
