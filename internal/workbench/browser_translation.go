package workbench

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"gcode/internal/designsystem"
	"gcode/internal/i18n"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed browser_translation.js
var stageBrowserSelection string

type browserTranslator interface {
	TranslateBrowserSelection(ctx context.Context, sessionID, text, language string) (string, error)
}

type browserTranslation struct {
	key     string
	cancel  context.CancelFunc
	applied bool
}

func (s *State) canTranslateBrowser(b *browser) bool {
	_, ok := s.backend.(browserTranslator)
	return ok && s.scopeID != "" && s.Host == "" && b.translation == nil && s.canQuoteBrowser(b)
}

func (s *State) translateBrowserSelection(b *browser, expected string) {
	if !s.canTranslateBrowser(b) || b.scripts == nil {
		return
	}
	b.stopAnnotation()
	language := "zh"
	if i18n.Normalize(s.snapshot.Settings.General.Language) == i18n.English {
		language = "en"
	}
	ctx, cancel := context.WithCancel(s.ctx)
	job := &browserTranslation{key: "__gcode_" + rand.Text(), cancel: cancel}
	b.translation = job
	b.changed()
	host, session, scripts := s.backend.(browserTranslator), s.scopeID, b.scripts
	address, _ := json.Marshal(b.data.URL)
	go func() {
		defer cancel()
		message := job.translate(ctx, scripts, host, session, string(address), expected, language)
		s.win.Update(func() {
			if b.translation != job || s.closed.Load() {
				return
			}
			if b.scripts != scripts || s.scopeID != session || !s.canQuoteBrowser(b) {
				b.stopTranslation()
				return
			}
			if message != "" {
				b.stopTranslation()
				s.reportLinkError(errors.New(s.t(message)))
				return
			}
			job.applied = true
			b.changed()
		})
	}()
}

func (job *browserTranslation) translate(ctx context.Context, scripts *scriptQueue, host browserTranslator, session, address, expected, language string) string {
	const changed = "The selection changed. Select the text again."
	ref := `window["` + job.key + `"]`
	code := `(` + stageBrowserSelection + `)("` + job.key + `",` + address + `)`
	result, err := scripts.EvalContext(ctx, code)
	if err != nil {
		return "Could not read this page."
	}
	text, _ := result.(string)
	if strings.TrimSpace(text) == "" {
		return "Select text on the page first."
	}
	if utf8.RuneCountInString(text) > 8000 {
		return "Select up to 8,000 characters to translate."
	}
	if expected != "" && strings.Join(strings.Fields(expected), " ") != strings.Join(strings.Fields(text), " ") {
		return changed
	}
	translation, err := host.TranslateBrowserSelection(ctx, session, text, language)
	if err != nil || strings.TrimSpace(translation) == "" {
		return "Could not translate the selection. Check the current model and try again."
	}
	value, _ := json.Marshal(translation)
	applied, err := scripts.EvalContext(ctx, ref+`?.apply(`+string(value)+`) === true`)
	if err != nil || applied != true {
		return changed
	}
	return ""
}

func (b *browser) stopTranslation() {
	if job := b.translation; job != nil {
		b.translation = nil
		job.cancel()
		if b.scripts != nil {
			_ = b.scripts.post(`window["`+job.key+`"]?.clear()`, "")
		}
		b.changed()
	}
}

func (b *browser) translationRow() {
	type state struct{ visible, applied bool }
	ui.DynamicOn(func() state {
		b.revision.Get()
		return state{b.translation != nil, b.translation != nil && b.translation.applied}
	}, func(status state) {
		if !status.visible {
			return
		}
		ui.Row().Key("browser-translation:"+b.data.ID).Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(0, 8)).Children(func() {
			message := tr("Translating selection…")
			if status.applied {
				message = tr("Selection translated")
			}
			ui.Text(message).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TruncateMiddle().TooltipTruncated()
			if status.applied {
				designsystem.TextButton(tr("Show original text"), designsystem.ButtonPlain).Key("browser-original:" + b.data.ID).OnClick(b.stopTranslation)
			} else {
				browserActionButton(b, "translation-cancel", "close", "Cancel translation").OnClick(b.stopTranslation)
			}
		})
	})
}
