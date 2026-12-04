package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"

	"gcode/internal/contracts"
	"gcode/internal/plugins"
)

func globalSkillID(relative string) string {
	digest := sha256.Sum256([]byte(filepath.ToSlash(relative)))
	return hex.EncodeToString(digest[:16])
}

func walkGlobalSkills(disabled map[string]bool, visit func(string, plugins.MarkdownComponent)) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil
	}
	var warnings []string
	err = walkMarkdownResources(filepath.Join(home, ".agents", "skills"), "skills", false,
		func(relative string) bool { return disabled[globalSkillID(relative)] },
		func(relative string, component plugins.MarkdownComponent) {
			visit(globalSkillID(relative), component)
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

func discoverGlobalSkills() ([]contracts.GlobalSkill, error) {
	var skills []contracts.GlobalSkill
	_, err := walkGlobalSkills(nil, func(id string, component plugins.MarkdownComponent) {
		skills = append(skills, contracts.GlobalSkill{
			ID: id, Name: component.Name, Description: component.Metadata.Description, Path: component.Path,
		})
	})
	return skills, err
}
