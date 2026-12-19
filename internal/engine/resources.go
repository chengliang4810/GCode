package engine

import (
	"errors"
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/resources"
)

func expandPrompt(root, cwd, text string) (string, error) {
	prompt, additions, err := promptResources(root, cwd, text)
	return joinPromptContext(prompt, additions), err
}

func promptResources(root, cwd, text string) (string, string, error) {
	plain := contracts.PlainPrompt(text)
	var catalog resources.Catalog
	if strings.HasPrefix(plain, "/") || strings.Contains(text, "gcode://skill/") {
		settings, err := resources.ReadSettings(root)
		if err != nil {
			return "", "", err
		}
		catalog = settings.Catalog(root, cwd)
	}
	var additions []string
	seen := map[string]bool{}
	for _, part := range contracts.ParsePrompt(text) {
		ref := part.Reference
		if ref == nil || seen[ref.Kind+":"+ref.ID] {
			continue
		}
		seen[ref.Kind+":"+ref.ID] = true
		switch ref.Kind {
		case "file":
			additions = append(additions, "Referenced workspace file: "+ref.ID)
		case "skill":
			skill, ok := catalog.Skill(ref.ID)
			if !ok {
				return "", "", errors.New("referenced skill not found: " + ref.ID)
			}
			if strings.TrimSpace(text[:part.Start]) != "" {
				additions = append(additions, "Use read to load the selected skill: "+skill.Path)
			}
		case "mcp":
			settings, err := mcp.ReadSettings(root, cwd)
			if err != nil {
				return "", "", err
			}
			name := ""
			for _, server := range settings.Servers {
				if server.ID == ref.ID && !server.Disabled && server.Exposure != "hidden" {
					name = server.Name
					break
				}
			}
			if name == "" {
				return "", "", errors.New("referenced MCP server not found or disabled: " + ref.ID)
			}
			additions = append(additions, "Use the selected MCP server when relevant: "+name)
		}
	}
	if plain == "/init" || strings.HasPrefix(plain, "/init ") {
		plain = joinPromptContext("Inspect the workspace. Create or update AGENTS.md with verified build, test and development instructions. Preserve existing guidance.", strings.TrimSpace(strings.TrimPrefix(plain, "/init")))
	} else {
		expanded, err := catalog.Expand(plain)
		if err != nil {
			return "", "", err
		}
		plain = expanded
	}
	return plain, strings.Join(additions, "\n\n"), nil
}

func (e *Engine) expandPromptLocked(cwd, text string) (string, error) {
	var prompt string
	err := e.withStateUnlocked(false, func() error {
		var err error
		prompt, err = expandPrompt(e.storage.ConfigDirectory(), cwd, text)
		return err
	})
	if err != nil {
		return "", err
	}
	references, err := e.promptSessionMetadataLocked(text)
	return joinPromptContext(prompt, references), err
}

func (e *Engine) promptResourcesLocked(cwd, text string) (string, string, error) {
	var plain, additions string
	err := e.withStateUnlocked(false, func() error {
		var err error
		plain, additions, err = promptResources(e.storage.ConfigDirectory(), cwd, text)
		return err
	})
	if err != nil {
		return "", "", err
	}
	references, err := e.promptSessionMetadataLocked(text)
	return plain, joinPromptContext(additions, references), err
}

func joinPromptContext(prompt, extra string) string {
	if prompt == "" {
		return extra
	}
	if extra == "" {
		return prompt
	}
	return prompt + "\n\n" + extra
}

func (e *Engine) promptSessionMetadataLocked(text string) (string, error) {
	var references []string
	seen := make(map[string]bool)
	for _, part := range contracts.ParsePrompt(text) {
		ref := part.Reference
		if ref == nil || ref.Kind != "session" || seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		index := e.state.SessionIndex(ref.ID)
		if index < 0 || !e.state.Sessions[index].TopLevel() {
			return "", errors.New("referenced session not found: " + ref.ID)
		}
		session := e.state.Sessions[index]
		references = append(references, fmt.Sprintf("Referenced session: id=%q, name=%q, host working directory=%q. Use read_session to read its messages when needed.", session.ID, session.Title, session.CWD))
	}
	return strings.Join(references, "\n"), nil
}
