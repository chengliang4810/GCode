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
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.AccentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Spinner().Style(s.Width(size), s.Height(size), s.TextColor(k.AccentInk), s.NoShrink(true)).AccessHidden(true)
		return
	case statusProblem:
		glyph, tone = "danger-triangle", k.Danger
	case statusInactive:
		glyph = "close"
	case statusOnline, statusOffline:
		// TODO(mygo 1.0): .Size(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		dot := ui.Box().Style(s.Width(k.GapMid), s.Height(k.GapMid), s.Radius(k.GapSmall), s.NoShrink(true)).AccessHidden(true)
		if status.kind == statusOnline {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			dot.Style(s.Background(k.AccentInk))
		} else {
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			dot.Style(s.BorderWidth(k.Hairline), s.BorderColor(k.Muted))
		}
		return
	}
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(tone) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Icon(icon(glyph)).Style(s.Width(size), s.Height(size), s.TextColor(tone), s.NoShrink(true)).AccessHidden(true)
}

func cardStatus(k tokens, status statusIndicator) {
	// TODO(mygo 1.0): .MinHeight(k.RowHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.CardPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.RowHeight), s.Padding(0, k.CardPadX, 0, k.CardPadX), s.Align(s.Center)).
		Role(ui.RoleStatus).Label(status.label).Children(func() { statusGlyph(k, status) })
}

func cardError(k tokens, message string) {
	cardNote(k, message, k.Danger).Role(ui.RoleAlert).Label(message)
}
