package resources

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"gcode/internal/storage"
)

const File = "resources.json"

type Settings struct {
	SkillRoots           []string        `json:"skillRoots,omitempty"`
	HookRoots            []string        `json:"hookRoots,omitempty"`
	GlobalAgentsDisabled bool            `json:"globalAgentsDisabled,omitempty"`
	DisabledGlobalAgents map[string]bool `json:"disabledGlobalAgents,omitempty"`
}

func ReadSettings(root string) (Settings, error) {
	var settings Settings
	path := filepath.Join(root, File)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	if !info.Mode().IsRegular() {
		return settings, fmt.Errorf("%s requires a regular file", File)
	}
	text, err := readText(path)
	if err != nil {
		return settings, err
	}
	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		return settings, fmt.Errorf("%s: %w", File, err)
	}
	return settings, settings.validate()
}

func (s Settings) validate() error {
	for _, path := range s.SkillRoots {
		if !filepath.IsAbs(path) {
			return errors.New("skillRoots requires absolute paths")
		}
	}
	return nil
}

func (s Settings) Save(root string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxText {
		return fmt.Errorf("%s exceeds 256 KiB", File)
	}
	if err := s.validate(); err != nil {
		return err
	}
	return storage.WriteJSONBytesRoot(dir, File, data)
}

func (s Settings) Catalog(root, cwd string) Catalog {
	home, _ := os.UserHomeDir()
	paths := Paths{Config: root, CWD: cwd, Home: home, SkillRoots: slices.Clone(s.SkillRoots)}
	for _, repo := range s.HookRoots {
		if filepath.IsAbs(repo) {
			paths.SkillRoots = append(paths.SkillRoots, filepath.Join(repo, "skills"))
		}
	}
	return Load(paths)
}

func ToggleRoot(roots []string, dir string, enabled bool) ([]string, error) {
	if dir == "" || !filepath.IsAbs(dir) {
		return roots, errors.New("a host directory must be an absolute path")
	}
	dir = filepath.Clean(dir)
	if enabled {
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return roots, err
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return roots, err
		}
		if !info.IsDir() {
			return roots, errors.New("expected a host directory")
		}
		dir = resolved
	}
	match := key(dir)
	same := func(existing string) bool { return key(existing) == match }
	if !enabled {
		return slices.DeleteFunc(roots, same), nil
	}
	if slices.ContainsFunc(roots, same) {
		return roots, nil
	}
	return append(roots, dir), nil
}
