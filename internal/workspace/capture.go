package workspace

import (
	"errors"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type Before struct {
	path, content string
	existed       bool
	tree          *treeSnapshot
}

const (
	changeScanDirectories = 1024
	changeScanDepth       = 8       // directory levels below the session working directory
	changeScanFiles       = 512     // files recorded per snapshot
	changeScanFile        = 1 << 20 // largest file whose bytes feed a change diff
	changeScanBytes       = 4 << 20 // total bytes cached as before content per snapshot
	changeScanNotes       = 4       // distinct caps reported per snapshot
)

var changeScanSkip = map[string]bool{
	".git": true, ".cache": true, ".venv": true, "__pycache__": true,
	"node_modules": true, "output": true, "dist": true, "build": true, "target": true,
}

type treeFile struct {
	size    int64
	modTime time.Time
	content string
	known   bool
}

type treeSnapshot struct {
	start  time.Time
	files  map[string]treeFile
	bytes  int
	cutOff bool
	notes  []string
}

func (tree *treeSnapshot) note(text string) {
	if slices.Contains(tree.notes, text) || len(tree.notes) >= changeScanNotes {
		return
	}
	tree.notes = append(tree.notes, text)
}

func (tree *treeSnapshot) cut(format string, args ...any) {
	tree.cutOff = true
	tree.note(fmt.Sprintf(format, args...))
}

func captureTree(root string) treeSnapshot {
	tree := treeSnapshot{start: time.Now(), files: map[string]treeFile{}}
	if root == "" {
		tree.cut("the session has no working directory")
		return tree
	}
	directories := 0
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				tree.cut("%q cannot be read: %v", root, err)
			}
			return nil
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		key := filepath.ToSlash(relative)
		depth := strings.Count(key, "/") + 1
		if depth > changeScanDepth {
			tree.cut("the depth limit of %d levels was reached", changeScanDepth)
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			directories++
			if directories > changeScanDirectories {
				tree.cut("the limit of %d directories was reached", changeScanDirectories)
				return fs.SkipAll
			}
			if changeScanSkip[entry.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if len(tree.files) >= changeScanFiles {
			tree.cut("the limit of %d files per snapshot was reached", changeScanFiles)
			return fs.SkipAll
		}
		info, err := entry.Info()
		if err != nil {
			tree.cut("%q cannot be inspected: %v", key, err)
			return nil
		}
		file := treeFile{size: info.Size(), modTime: info.ModTime()}
		if file.size <= changeScanFile && tree.bytes+int(file.size) <= changeScanBytes {
			content, err := readDiffText(path)
			if err != nil {
				tree.cut("%q cannot be read: %v", key, err)
			} else {
				file.content, file.known = content, true
				tree.bytes += len(content)
			}
		}
		tree.files[key] = file
		return nil
	})
	if walkErr != nil {
		tree.cut("%q cannot be walked: %v", root, walkErr)
	}
	return tree
}

func readDiffText(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 2<<20+1))
	if err != nil {
		return "", err
	}
	if len(data) > 2<<20 || !utf8.Valid(data) {
		return "", errors.New("diff text exceeds the size or encoding limit")
	}
	return string(data), nil
}

func (before Before) Changes(session contracts.Session, call model.Call) []contracts.Change {
	if before.tree != nil {
		return treeChanges(session, call, *before.tree)
	}
	content, err := readDiffText(before.path)
	if err != nil || (before.existed && content == before.content) {
		return nil
	}
	change := contracts.Change{ID: call.ID, SessionID: session.ID, ProjectID: session.ProjectID, Path: changePath(session.CWD, before.path), Status: "modified", OldContent: before.content, NewContent: content}
	if !before.existed {
		change.Status = "added"
	}
	change.Additions, change.Deletions, change.Hunks = lineDiff(before.content, content)
	return []contracts.Change{change}
}

func treeChanges(session contracts.Session, call model.Call, before treeSnapshot) []contracts.Change {
	after := captureTree(session.CWD)
	for _, note := range append(slices.Clone(before.notes), after.notes...) {
		log.Printf("change tracking for %s in %q is incomplete: %s", call.Name, session.CWD, note)
	}
	paths := make([]string, 0, len(after.files))
	for path := range after.files {
		paths = append(paths, path)
	}
	for path := range before.files {
		if _, ok := after.files[path]; !ok {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	changes := []contracts.Change{}
	untracked := []string{}
	for _, path := range paths {
		previous, existedBefore := before.files[path]
		next, existsAfter := after.files[path]
		status := "modified"
		switch {
		case existedBefore && existsAfter:
			if previous.known && next.known {
				if previous.content == next.content {
					continue
				}
			} else if previous.size == next.size && previous.modTime.Equal(next.modTime) {
				continue
			}
		case existsAfter:
			if before.cutOff && next.modTime.Before(before.start) {
				continue
			}
			if !before.cutOff {
				status = "added"
			}
		case after.cutOff:
			continue
		default:
			status = "deleted"
		}
		tracked := (!existedBefore || previous.known) && (!existsAfter || next.known)
		oldContent, newContent := "", ""
		if tracked {
			if existedBefore {
				oldContent = previous.content
			}
			if existsAfter {
				newContent = next.content
			}
		} else {
			untracked = append(untracked, fmt.Sprintf("%q (%s, content over the tracking limits)", path, status))
		}
		change := contracts.Change{ID: call.ID + ":" + path, SessionID: session.ID, ProjectID: session.ProjectID, Path: path, Status: status, OldContent: oldContent, NewContent: newContent}
		if tracked {
			change.Additions, change.Deletions, change.Hunks = lineDiff(oldContent, newContent)
			if change.Additions == 0 && change.Deletions == 0 && status == "modified" {
				continue
			}
		}
		changes = append(changes, change)
	}
	if len(untracked) > 0 {
		log.Printf("change tracking for %s in %q reports no content for %d changed files: %s", call.Name, session.CWD, len(untracked), strings.Join(untracked, "; "))
	}
	return changes
}

func lineDiff(oldText, newText string) (int, int, []contracts.DiffHunk) {
	old := splitDiffLines(oldText)
	next := splitDiffLines(newText)
	prefix := 0
	for prefix < len(old) && prefix < len(next) && old[prefix] == next[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(old)-prefix && suffix < len(next)-prefix && old[len(old)-1-suffix] == next[len(next)-1-suffix] {
		suffix++
	}
	deletions, additions := len(old)-prefix-suffix, len(next)-prefix-suffix
	if deletions == 0 && additions == 0 {
		return 0, 0, nil
	}
	lines := []contracts.DiffLine{}
	for i := prefix; i < len(old)-suffix; i++ {
		lines = append(lines, contracts.DiffLine{Kind: "deletion", Text: old[i], OldLine: i + 1})
	}
	for i := prefix; i < len(next)-suffix; i++ {
		lines = append(lines, contracts.DiffLine{Kind: "addition", Text: next[i], NewLine: i + 1})
	}
	header := fmt.Sprintf("@@ -%d,%d +%d,%d @@", prefix+1, deletions, prefix+1, additions)
	return additions, deletions, []contracts.DiffHunk{{Header: header, OldStart: prefix + 1, NewStart: prefix + 1, Lines: lines}}
}

func changePath(cwd, path string) string {
	if relative, err := filepath.Rel(cwd, path); err == nil && filepath.IsLocal(relative) {
		return filepath.ToSlash(relative)
	}
	return path
}

func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func BeforeShell(cwd string) *Before {
	tree := captureTree(cwd)
	return &Before{tree: &tree}
}

func BeforeEdit(path string) *Before {
	content, err := readDiffText(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return &Before{path: path, content: content, existed: err == nil}
}
