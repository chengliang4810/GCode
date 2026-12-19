package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

func Scan(ctx context.Context, project contracts.Project) ([]contracts.File, error) {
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

func MergeFiles(current []contracts.File, project contracts.Project, files []contracts.File) []contracts.File {
	opened := make(map[string]contracts.File)
	for _, existing := range current {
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
	for _, file := range current {
		if _, keep := opened[file.ID]; keep {
			files = append(files, file)
		}
	}
	return replaceProjectFiles(current, project.ID, files)
}

func replaceProjectFiles(current []contracts.File, projectID string, files []contracts.File) []contracts.File {
	first := slices.IndexFunc(current, func(file contracts.File) bool { return file.ProjectID == projectID })
	if first < 0 {
		return append(slices.Clone(current), files...)
	}
	replaced := make([]contracts.File, 0, len(current)-countProjectFiles(current, projectID)+len(files))
	replaced = append(replaced, current[:first]...)
	replaced = append(replaced, files...)
	for _, file := range current[first:] {
		if file.ProjectID != projectID {
			replaced = append(replaced, file)
		}
	}
	return replaced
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

func Version(data []byte) uint64 {
	hash := sha256.Sum256(data)
	return binary.LittleEndian.Uint64(hash[:8])
}
