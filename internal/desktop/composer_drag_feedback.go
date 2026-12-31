package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func composerHit(r ui.Rect, at ui.Point) bool {
	if r.W <= 0 || r.H <= 0 {
		return false
	}
	r.X -= 8
	r.Y -= 8
	r.W += 16
	r.H += 16
	return r.Contains(at)
}

func (a *App) composerDragFeedback(composer ui.Element, id worklayout.PaneID, p composerSurfaceProps) {
	state := func() (bool, bool, string) {
		drop := a.paneDropSignal().Get()
		over := drop.Target == id && drop.Intent.Kind == worklayout.IntentReference
		source := a.sidebarUI.conversationDrag().Get()
		if g := a.cardGestureSignal().Get(); g != nil && g.held {
			source = g.drag.session
		}
		if source == "" {
			return false, over && drop.Visible && !drop.Disabled, ""
		}
		if p.inputDisabled != nil && p.inputDisabled() {
			return false, false, ""
		}
		if source == p.controls.sessionID {
			return false, drop.Target == id && drop.Zone == worklayout.ZoneCenter, tr("Cannot reference this conversation from itself")
		}
		for _, part := range contracts.ParsePrompt(*p.draft) {
			if ref := part.Reference; ref != nil && ref.Kind == "session" && ref.ID == source {
				return false, over, tr("This reference is already in the draft")
			}
		}
		return true, over && !drop.Disabled, tr("Drop to reference this conversation")
	}
	composer.Style(s.Dynamic(func() s.Attr {
		valid, hover, label := state()
		if hover && (valid || label == "") {
			return s.BorderColor(a.palette.Accent)
		}
		if valid {
			return s.BorderColor(a.palette.Accent.Mix(a.palette.Border, 0.55))
		}
		return s.Of()
	}))
	composer.Children(func() {
		ui.DynamicOn(func() string {
			_, over, label := state()
			if over {
				return label
			}
			return ""
		}, func(label string) {
			if label != "" {
				ui.AttachTo(composer, ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 32}, func(tip ui.Element) {
					tip.PassThrough(true).Role(ui.RoleTooltip)
					controlResourceBadge(label).Key(p.keyPrefix + "prompt-drop-hint")
				})
			}
		})
	})
}
