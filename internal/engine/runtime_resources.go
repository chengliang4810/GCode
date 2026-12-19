package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/resources"
)

type runtimeResources struct {
	profiles []contracts.SubagentProfile
	hooks    []contracts.HookRule
	envFile  string
	warnings []string
	catalog  resources.Catalog
}

func (r runtimeResources) instructions() string { return r.catalog.Instructions() }

func (e *Engine) prepareRuntimeResources(root string, session contracts.Session, profiles []contracts.SubagentProfile) (runtimeResources, error) {
	runtimeRoot, err := e.storage.Resolve(session.StorageRootID)
	if err != nil {
		return runtimeResources{}, fmt.Errorf("session resources: %w", err)
	}
	return buildRuntimeResources(root, runtimeRoot, session.CWD, session.ID, profiles)
}

func buildRuntimeResources(configRoot, runtimeRoot, cwd, sessionID string, profiles []contracts.SubagentProfile) (runtimeResources, error) {
	var r runtimeResources
	settings, err := resources.ReadSettings(configRoot)
	if err != nil {
		return r, err
	}
	r.catalog = settings.Catalog(configRoot, cwd)
	r.hooks, r.warnings = resources.SkillHooks(configRoot, settings.HookRoots)
	r.warnings = append(r.warnings, r.catalog.Warnings...)
	files, issues := readAgentProfiles(configRoot, cwd, settings)
	r.warnings = append(r.warnings, issues...)
	r.profiles = mergeAgentProfiles(files, profiles)
	r.envFile, err = hookEnvironmentFile(runtimeRoot, sessionID)
	return r, err
}

func hookEnvironmentName(sessionID string) string {
	digest := sha256.Sum256([]byte(sessionID))
	return hex.EncodeToString(digest[:16]) + ".env"
}

func hookEnvironmentFile(runtimeRoot, sessionID string) (string, error) {
	root, err := os.OpenRoot(runtimeRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	dir := filepath.Join("hooks", "sessions")
	if err := root.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, hookEnvironmentName(sessionID))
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

func mergeAgentProfiles(files, profiles []contracts.SubagentProfile) []contracts.SubagentProfile {
	all := contracts.DefaultSubagentProfiles()
	for _, p := range files {
		all = contracts.MergeSubagentProfiles(all, []contracts.SubagentProfile{p})
	}
	settings := contracts.CloneSubagentProfiles(profiles)
	settings = slices.DeleteFunc(settings, func(profile contracts.SubagentProfile) bool {
		return contracts.IsFileSubagentProfile(profile) && !slices.ContainsFunc(all, func(discovered contracts.SubagentProfile) bool {
			return discovered.ID == profile.ID && discovered.Source == profile.Source
		})
	})
	for i := range settings {
		settings[i].Source = contracts.SubagentProfileSourceSettings
		if settings[i].Model != nil || settings[i].ModelSet {
			settings[i].ModelSource = contracts.SubagentModelSourceSettings
		}
	}
	return contracts.MergeSubagentProfiles(all, settings)
}
