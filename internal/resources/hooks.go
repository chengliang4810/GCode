package resources

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"gcode/internal/contracts"
)

type hookGroup struct {
	Matcher string `json:"matcher"`
	Hooks   []struct {
		Type       string   `json:"type"`
		Command    string   `json:"command"`
		PowerShell string   `json:"powershell"`
		Args       []string `json:"args"`
		Shell      string   `json:"shell"`
		Timeout    float64  `json:"timeout"`
		Status     string   `json:"statusMessage"`
		Async      bool     `json:"async"`
	} `json:"hooks"`
}

func SkillHooks(configRoot string, trustedRoots []string) ([]contracts.HookRule, []string) {
	var rules []contracts.HookRule
	var warnings []string
	seen := map[string]bool{}
	for _, root := range trustedRoots {
		if !filepath.IsAbs(root) {
			warnings = append(warnings, "hookRoots requires absolute paths")
			continue
		}
		canonical := key(root)
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		group, err := loadHooks(configRoot, filepath.Clean(root))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("load hooks at %s: %s", root, err))
			continue
		}
		rules = append(rules, group...)
	}
	return rules, warnings
}

func loadHooks(configRoot, root string) ([]contracts.HookRule, error) {
	var file struct {
		Hooks map[contracts.HookEvent][]hookGroup `json:"hooks"`
	}
	data, err := readText(filepath.Join(root, "hooks", "hooks.json"))
	if errors.Is(err, os.ErrNotExist) {
		data, err = readText(filepath.Join(root, "hooks", "claude-codex-hooks.json"))
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal([]byte(data), &file); err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(key(root)))
	id := fmt.Sprintf("%x", digest[:16])
	runtimeDir := filepath.Join(configRoot, "skill-data", id)
	base, err := os.OpenRoot(configRoot)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	if err = base.MkdirAll(filepath.Join("skill-data", id), 0700); err != nil {
		return nil, err
	}
	var rules []contracts.HookRule
	for _, event := range []contracts.HookEvent{contracts.HookSessionStart, contracts.HookSubagentStart, contracts.HookUserPromptSubmit} {
		for i, group := range file.Hooks[event] {
			for j, entry := range group.Hooks {
				if entry.Type != "command" {
					continue
				}
				command, shell := entry.Command, entry.Shell
				if runtime.GOOS == "windows" && entry.PowerShell != "" {
					command, shell = entry.PowerShell, "powershell"
				}
				rules = append(rules, contracts.HookRule{
					ID:   fmt.Sprintf("skill/%s/%s/%d/%d", id, event, i, j),
					Name: filepath.Base(root), Event: event, Matcher: group.Matcher,
					Source: "skill", SkillRoot: root, SkillData: runtimeDir,
					Enabled: true, Type: "command", Command: command, Shell: shell, Args: entry.Args,
					TimeoutSeconds: entry.Timeout, StatusMessage: entry.Status, Async: entry.Async,
				})
			}
		}
	}
	return rules, contracts.ValidateHookRules(rules)
}
