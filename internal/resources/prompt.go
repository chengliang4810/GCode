package resources

import (
	"errors"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/mcp"
)

func NeedsPromptExpansion(text string) bool {
	return strings.HasPrefix(text, "/") || strings.Contains(text, "gcode://")
}

func ExpandPrompt(root, cwd, text string) (string, error) {
	prompt, additions, err := ResolvePrompt(root, cwd, text)
	return JoinContext(prompt, additions), err
}

func ResolvePrompt(root, cwd, text string) (string, string, error) {
	if !NeedsPromptExpansion(text) {
		return text, "", nil
	}
	plain := contracts.PlainPrompt(text)
	var catalog Catalog
	if strings.HasPrefix(plain, "/") || strings.Contains(text, "gcode://skill/") {
		settings, err := ReadSettings(root)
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
				if skill.Manual && !skill.Fork {
					body, err := skill.Load("", true)
					if err != nil {
						return "", "", err
					}
					additions = append(additions, body)
				} else {
					additions = append(additions, "Use the skill tool to load the selected skill: "+skill.Name)
				}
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
		plain = JoinContext("Inspect the workspace. Create or update AGENTS.md with verified build, test and development instructions. Preserve existing guidance.", strings.TrimSpace(strings.TrimPrefix(plain, "/init")))
	} else {
		expanded, err := catalog.Expand(plain)
		if err != nil {
			return "", "", err
		}
		plain = expanded
	}
	return plain, strings.Join(additions, "\n\n"), nil
}

func JoinContext(prompt, extra string) string {
	if prompt == "" {
		return extra
	}
	if extra == "" {
		return prompt
	}
	return prompt + "\n\n" + extra
}
