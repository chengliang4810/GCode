package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"

	"gcode/internal/contracts"
	"gcode/internal/plugins"
)

func globalResourceID(relative string) string {
	digest := sha256.Sum256([]byte(filepath.ToSlash(relative)))
	return hex.EncodeToString(digest[:16])
}

func globalSkillsDirectory() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".agents", "skills")
}

func walkGlobalSkills(disabled map[string]bool, visit func(string, plugins.MarkdownComponent)) ([]string, error) {
	return walkGlobalMarkdownResources(globalSkillsDirectory(), "skills", disabled, visit)
}

func walkGlobalMarkdownResources(directory, kind string, disabled map[string]bool, visit func(string, plugins.MarkdownComponent)) ([]string, error) {
	if directory == "" {
		return nil, nil
	}
	var warnings []string
	err := walkMarkdownResources(directory, kind, false,
		func(relative string) bool { return disabled[globalResourceID(relative)] },
		func(relative string, component plugins.MarkdownComponent) {
			visit(globalResourceID(relative), component)
		}, &warnings)
	return warnings, err
}

// The home directory is a shared skill source even when a conversation uses
// it as its working directory. Loading it twice would bypass its settings.
func isHomeWorkspace(cwd string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	if relative, err := filepath.Rel(home, cwd); err == nil && relative == "." {
		return true
	}
	homeInfo, err := os.Stat(home)
	if err != nil {
		return false
	}
	cwdInfo, err := os.Stat(cwd)
	return err == nil && os.SameFile(homeInfo, cwdInfo)
}

func discoverGlobalSkills() ([]contracts.GlobalResource, error) {
	return discoverGlobalMarkdownResources(globalSkillsDirectory(), "skills")
}

func discoverGlobalMarkdownResources(directory, kind string) ([]contracts.GlobalResource, error) {
	var items []contracts.GlobalResource
	_, err := walkGlobalMarkdownResources(directory, kind, nil, func(id string, component plugins.MarkdownComponent) {
		items = append(items, contracts.GlobalResource{
			ID: id, Name: component.Name, Description: component.Metadata.Description, Path: component.Path,
		})
	})
	return items, err
}
