package desktop

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *App) settingsPositiveInteger(c *ui.Context, key, label string, value int, save func(int)) {
	owner := ui.Column(c.Key(key)).Width(88).Shrink(0)
	type numberDraft struct {
		value int
		text  string
	}
	draft := ui.Local(owner, "draft", func() numberDraft {
		return numberDraft{value: value, text: strconv.Itoa(value)}
	})
	if draft.value != value {
		draft.value, draft.text = value, strconv.Itoa(value)
	}
	owner.Children(func() {
		commit := func() {
			number, err := strconv.Atoi(strings.TrimSpace(draft.text))
			draft.text = strconv.Itoa(value)
			if err != nil || number < 1 {
				a.notification(toastError, a.t("Enter a whole number of at least 1."))
				return
			}
			if number != value {
				draft.value, draft.text = number, strconv.Itoa(number)
				save(number)
			}
		}
		input := controlTextInput(c.Key(key+"-input"), &draft.text).FillWidth().Label(tr(c, label))
		if !input.FocusWithin() && draft.text != strconv.Itoa(value) {
			commit()
		}
		input.OnSubmit(commit)
	})
}

type settingsInputFocus struct {
	focused bool
	dirty   bool
	initial string
}

// settingsInputCommit owns focus tracking only; callers own persistence.
func settingsInputCommit(input ui.Element, value *string, commit func()) ui.Element {
	state := ui.Local(input, "settings-input-focus", func() settingsInputFocus {
		return settingsInputFocus{initial: *value}
	})
	focused := input.FocusWithin()
	if focused && !state.focused {
		state.initial = *value
	}
	changed := state.dirty && !focused && state.initial != *value
	state.focused = focused
	if changed {
		state.initial = *value
		state.dirty = false
		commit()
	}
	return input.OnChange(func() { state.dirty = true })
}
