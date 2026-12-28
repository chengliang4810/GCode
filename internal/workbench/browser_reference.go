package workbench

import (
	"context"
	"errors"
	"strings"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo"
)

const (
	referencePage      = "Quote page"
	referenceSelection = "Quote selection"
	translateSelection = "Translate selection with current model"
	referenceImage     = "Quote image address"
	referenceLink      = "Quote link"
	referenceMedia     = "Quote media address"
)

type browserQuoteKind uint8

const (
	quotePage browserQuoteKind = iota
	quoteSelection
)

func (s *State) browserReferenceItems(b *browser, item func(key, label string, run func())) {
	if !b.personalEnvironment() || b.shared || s.OnAnnotation == nil {
		return
	}
	scope, address := s.scopeID, b.data.URL
	add := func(key, label string, kind browserQuoteKind) {
		item(key, label, func() {
			if s.scopeID == scope && b.data.URL == address {
				s.readBrowserReference(b, kind)
			}
		})
	}
	add("reference-page", referencePage, quotePage)
	add("reference-selection", referenceSelection, quoteSelection)
	if s.canTranslateBrowser(b) {
		item("translate-selection", translateSelection, func() {
			if s.scopeID == scope && b.data.URL == address {
				s.translateBrowserSelection(b, "")
			}
		})
	}
}

func (s *State) canQuoteBrowser(b *browser) bool {
	return s.localBrowserActive(b) && !b.shared && s.OnAnnotation != nil && !b.data.Loading &&
		b.data.Error == "" && historyWebURL(b.data.URL)
}

func (s *State) bindBrowserReferences(b *browser) {
	if !b.personalEnvironment() {
		return
	}
	view := b.view
	b.off = append(b.off, view.Page().OnContextMenu(func(e *mygo.ContextMenuEvent) {
		if e.Menu == nil || e.Editable || b.view != view || !s.canQuoteBrowser(b) {
			return
		}
		scope, address := s.scopeID, b.data.URL
		pos := 0
		add := func(label string, run func()) {
			e.Menu.Insert(pos, &mygo.MenuItem{Label: s.t(label), Click: func(*mygo.MenuItem, *mygo.Window) {
				s.win.Update(func() {
					if b.view == view && s.scopeID == scope && b.data.URL == address && s.canQuoteBrowser(b) {
						run()
					}
				})
			}})
			pos++
		}
		s.browserContextReferences(b, e, add)
		if pos < len(e.Menu.Items()) {
			e.Menu.Insert(pos, mygo.Separator())
		}
	}))
}

func (s *State) browserContextReferences(b *browser, e *mygo.ContextMenuEvent, add func(string, func())) {
	if text := strings.TrimSpace(e.SelectionText); text != "" {
		add(referenceSelection, func() { s.quoteBrowser(b, text) })
		if s.canTranslateBrowser(b) {
			add(translateSelection, func() { s.translateBrowserSelection(b, text) })
		}
	}
	for _, target := range []struct{ label, address string }{
		{referenceImage, e.ImageURL}, {referenceLink, e.LinkURL}, {referenceMedia, e.MediaURL},
	} {
		if historyWebURL(target.address) {
			add(target.label, func() { s.quoteBrowser(b, target.address) })
		}
	}
	add(referencePage, func() { s.readBrowserReference(b, quotePage) })
}

func (s *State) readBrowserReference(b *browser, kind browserQuoteKind) {
	if !s.canQuoteBrowser(b) || b.scripts == nil {
		s.reportLinkError(errors.New(s.t("Could not read this page.")))
		return
	}
	// Allow two UTF-16 code units per rune and one extra rune to detect truncation.
	code := `(document.body?.innerText || "").slice(0, 100002)`
	if kind != quotePage {
		code = `(() => {
			const sel = window.getSelection();
			if (!sel || sel.isCollapsed || document.activeElement?.matches("input, textarea") ||
				sel.anchorNode?.parentElement?.isContentEditable || sel.focusNode?.parentElement?.isContentEditable) return "";
			return sel.toString().slice(0, 100002);
		})()`
	}
	queue, scope, address := b.scripts, s.scopeID, b.data.URL
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
		defer cancel()
		value, err := queue.EvalContext(ctx, code)
		s.win.Update(func() {
			if b.scripts != queue || s.scopeID != scope || b.data.URL != address || !s.canQuoteBrowser(b) {
				return
			}
			text, ok := value.(string)
			if err != nil || !ok {
				s.reportLinkError(errors.New(s.t("Could not read this page.")))
				return
			}
			if kind != quotePage && strings.TrimSpace(text) == "" {
				s.reportLinkError(errors.New(s.t("Select text on the page first.")))
				return
			}
			s.quoteBrowser(b, text)
		})
	}()
}

func (s *State) quoteBrowser(b *browser, text string) {
	title := strings.Join(strings.Fields(b.data.Title), " ")
	source := b.data.URL
	if title != "" && title != source {
		source = title + " — " + source
	}
	text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
	if chars := []rune(text); len(chars) > 50000 {
		text = string(chars[:50000]) + "…"
	}
	draft := "> " + source
	if text != "" {
		draft += "\n> " + strings.ReplaceAll(text, "\n", "\n> ")
	}
	// A quoted page cannot supply an active composer reference.
	draft = strings.ReplaceAll(draft, "](gcode", "]\\(gcode")
	// Index zero is an editable quotation. Only element picks have numbered markers.
	s.OnAnnotation(contracts.Annotation{Text: draft})
}
