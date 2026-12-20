package resources

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type Runtime struct {
	Profiles    []contracts.SubagentProfile
	Hooks       []contracts.HookRule
	Environment map[string]string
	EnvFile     string
	Warnings    []string
	Catalog     Catalog
}

func (r Runtime) Instructions() string { return r.Catalog.Instructions() }

func Prepare(configRoot, runtimeRoot, cwd, sessionID string, profiles []contracts.SubagentProfile) (Runtime, error) {
	var r Runtime
	settings, err := ReadSettings(configRoot)
	if err != nil {
		return r, err
	}
	r.Catalog = settings.Catalog(configRoot, cwd)
	r.Hooks, r.Warnings = SkillHooks(configRoot, settings.HookRoots)
	r.Warnings = append(r.Warnings, r.Catalog.Warnings...)
	var globals []Markdown
	if !settings.GlobalAgentsDisabled {
		var warnings []string
		globals, warnings = globalAgents(configRoot)
		r.Warnings = append(r.Warnings, warnings...)
	}
	files, issues := agentProfiles(storage.ProjectConfigDirectory(configRoot, cwd), settings, globals)
	r.Warnings = append(r.Warnings, issues...)
	r.Profiles = mergeAgentProfiles(files, profiles)
	r.EnvFile, err = HookEnvironmentFile(runtimeRoot, sessionID)
	return r, err
}

func HookEnvironmentName(sessionID string) string {
	digest := sha256.Sum256([]byte(sessionID))
	return hex.EncodeToString(digest[:16]) + ".env"
}

func HookEnvironmentFile(runtimeRoot, sessionID string) (string, error) {
	root, err := os.OpenRoot(runtimeRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	dir := filepath.Join("hooks", "sessions")
	if err := root.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, HookEnvironmentName(sessionID))
	for _, part := range []string{"hooks", dir, path} {
		info, err := root.Lstat(part)
		if errors.Is(err, os.ErrNotExist) && part == path {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 || (part == path && !info.Mode().IsRegular()) {
			return "", errors.New("invalid hook session path")
		}
	}
	return filepath.Join(runtimeRoot, path), nil
}
