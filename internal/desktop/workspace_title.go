package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type conversationTitleEdit struct {
	open    *ui.Signal[bool]
	x       float32
	restore bool
}

func newConversationTitleEdit() *conversationTitleEdit {
	return &conversationTitleEdit{open: ui.NewSignal(false)}
}

func (edit *conversationTitleEdit) start(x float32) {
	edit.x = x
	edit.open.Set(true)
}

func conversationTitleStyle() s.Attr {
	return s.Of(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500), s.SingleLine(true), s.MinWidth(0))
}

func (a *App) editableConversationTitle(id string, edit *conversationTitleEdit, display func(bool)) {
	if edit == nil || id == "" {
		display(false)
		return
	}
	ui.DynamicOn(edit.open.Get, func(open bool) {
		if !open {
			display(edit.restore)
			edit.restore = false
			return
		}
		original, _ := a.sessionByID(id)
		draft := ui.NewSignal(original.Title)
		finish := func(save, restore bool) {
			if !edit.open.Peek() {
				return
			}
			edit.restore = restore
			edit.open.Set(false)
			title := strings.TrimSpace(draft.Peek())
			if !save || title == "" || title == original.Title {
				return
			}
			if current, ok := a.sessionByID(id); ok && title != current.Title {
				a.dispatch(contracts.UpdateSession{ID: id, Title: &title})
			}
		}
		input := designsystem.TextInputSignal(draft)
		input.Key("conversation-rename:"+id).Label(tr("Rename session")).Style(s.Grow(1), s.MinWidth(0))
		input.OnSubmit(func() { finish(true, true) })
		input.OnShortcut(0, ui.KeyEscape, func() { finish(false, true) })
		input.OnFocusLeave(func() { finish(true, false) })
		input.AutoFocus()
		if edit.x < 0 {
			input.SetTextSelection(0, len([]rune(original.Title)))
		} else {
			caret := ui.Current().ShapeText(original.Title, conversationTitleStyle(), 0).IndexAt(edit.x, 0)
			input.SetTextSelection(caret, caret)
		}
	})
}
