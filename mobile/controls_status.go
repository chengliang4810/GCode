package main

import "github.com/egoist/mygo/ui"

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
func statusGlyph(c *ui.Context, k tokens, status statusIndicator) {
	if status.label == "" {
		return
	}
	size := k.RowIcon * 5 / 6
	glyph, tone := "info-circle", k.Muted
	switch status.kind {
	case statusPositive:
		glyph, tone = "check", k.AccentInk
	case statusPending:
		ui.Spinner(c).Size(size, size).TextColor(k.AccentInk).Shrink(0).AccessHidden(true)
		return
	case statusProblem:
		glyph, tone = "danger-triangle", k.Danger
	case statusInactive:
		glyph = "close"
	case statusOnline, statusOffline:
		dot := ui.Box(c).Size(k.GapMid, k.GapMid).Radius(k.GapSmall).Shrink(0).AccessHidden(true)
		if status.kind == statusOnline {
			dot.Background(k.AccentInk)
		} else {
			dot.Border(k.Hairline, k.Muted)
		}
		return
	}
	ui.Icon(c, icon(glyph)).Size(size, size).TextColor(tone).Shrink(0).AccessHidden(true)
}

func cardStatus(c *ui.Context, k tokens, status statusIndicator) {
	ui.Row(c).FillWidth().MinHeight(k.RowHeight).PaddingX(k.CardPadX).AlignItems(ui.Center).
		Role(ui.RoleStatus).Label(status.label).Children(func() { statusGlyph(c, k, status) })
}

func cardError(c *ui.Context, k tokens, message string) {
	cardNote(c, k, message, k.Danger).Role(ui.RoleAlert).Label(message)
}
