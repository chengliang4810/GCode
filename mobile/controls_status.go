package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type statusKind uint8

const (
	statusNeutral statusKind = iota
	statusPositive
	statusPending
	statusProblem
	statusInactive
	statusOnline
	statusOffline
)

type statusIndicator struct {
	label string
	kind  statusKind
}

// statusGlyph draws the mark. Its containing row supplies the accessible label.
func statusGlyph(k tokens, status statusIndicator) {
	if status.label == "" {
		return
	}
	size := k.RowIcon * 5 / 6
	glyph, tone := "info-circle", k.Muted
	switch status.kind {
	case statusPositive:
		glyph, tone = "check", k.AccentInk
	case statusPending:
		ui.Spinner().Style(s.Width(size), s.Height(size), s.TextColor(k.AccentInk), s.NoShrink(true)).AccessHidden(true)
		return
	case statusProblem:
		glyph, tone = "danger-triangle", k.Danger
	case statusInactive:
		glyph = "close"
	case statusOnline, statusOffline:
		dot := ui.Box().Style(s.Width(k.GapMid), s.Height(k.GapMid), s.Radius(k.GapSmall), s.NoShrink(true)).AccessHidden(true)
		if status.kind == statusOnline {
			dot.Style(s.Background(k.AccentInk))
		} else {
			dot.Style(s.BorderWidth(k.Hairline), s.BorderColor(k.Muted))
		}
		return
	}
	ui.Icon(icon(glyph)).Style(s.Width(size), s.Height(size), s.TextColor(tone), s.NoShrink(true)).AccessHidden(true)
}

func cardStatus(k tokens, status statusIndicator) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.RowHeight), s.Padding(0, k.CardPadX, 0, k.CardPadX), s.Align(s.Center)).
		Role(ui.RoleStatus).Label(status.label).Children(func() { statusGlyph(k, status) })
}

func cardError(k tokens, message string) {
	cardNote(k, message, k.Danger).Role(ui.RoleAlert).Label(message)
}
