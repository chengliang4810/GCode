package engine

import (
	"errors"
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/resources"
)

func (e *Engine) expandPromptLocked(cwd, text string) (string, error) {
	var prompt string
	err := e.withStateUnlocked(false, func() error {
		var err error
		prompt, err = resources.ExpandPrompt(e.storage.ConfigDirectory(), cwd, text)
		return err
	})
	if err != nil {
		return "", err
	}
	references, err := e.promptSessionMetadataLocked(text)
	return resources.JoinContext(prompt, references), err
}

func (e *Engine) promptResourcesLocked(cwd, text string) (string, string, error) {
	var plain, additions string
	err := e.withStateUnlocked(false, func() error {
		var err error
		plain, additions, err = resources.ResolvePrompt(e.storage.ConfigDirectory(), cwd, text)
		return err
	})
	if err != nil {
		return "", "", err
	}
	references, err := e.promptSessionMetadataLocked(text)
	return plain, resources.JoinContext(additions, references), err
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
