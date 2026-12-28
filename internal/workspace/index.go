package workspace

import (
	"context"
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
		file := contracts.File{ProjectID: project.ID, Kind: kind}
		setFilePath(&file, relative)
		files = append(files, file)
		return nil
	})
	return files, err
}

func setFilePath(file *contracts.File, relative string) {
	prefix := len(file.ProjectID) + 1
	file.ID = file.ProjectID + ":" + relative
	file.Path = file.ID[prefix:]
	file.Name, file.ParentID = file.Path, ""
	if slash := strings.LastIndexByte(file.Path, '/'); slash >= 0 {
		file.Name, file.ParentID = file.Path[slash+1:], file.ID[:prefix+slash]
	}
}

// RenameFiles publishes the whole move before the asynchronous scan. Loaded
// entries retain their document identity and their last accepted disk version.
func RenameFiles(files []contracts.File, source contracts.File, target string) {
	for i := range files {
		f := &files[i]
		if f.ProjectID != source.ProjectID {
			continue
		}
		if f.Path == source.Path || source.Kind == "directory" && strings.HasPrefix(f.Path, source.Path+"/") {
			setFilePath(f, target+f.Path[len(source.Path):])
		}
	}
}

func MergeFiles(current []contracts.File, project contracts.Project, files []contracts.File) []contracts.File {
	opened := make(map[string]contracts.File)
	for _, existing := range current {
		if existing.ProjectID == project.ID && existing.Loaded && existing.DocumentBranch == project.Branch {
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
