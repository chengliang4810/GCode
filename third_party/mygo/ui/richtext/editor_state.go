package richtext

// publishState copies current display data without changing the document, its
// selection or its undo history. The editor's layout remains private.
func (v *view) publishState() {
	if state := v.opts.State; state != nil {
		state.Composing = v.compose != ""
		if !v.publishedValid || !v.publishedText.Same(v.shown) || v.publishedCompose != v.compose || v.compose != "" && v.publishedCaret != v.caret {
			text := v.shown.String()
			if v.compose != "" {
				runes := []rune(text)
				at := min(max(v.caret, 0), len(runes))
				text = string(runes[:at]) + v.compose + string(runes[at:])
			}
			v.publishedText, v.publishedCompose, v.publishedCaret, v.publishedDisplay, v.publishedValid = v.shown, v.compose, v.caret, text, true
		}
		state.DisplayText = v.publishedDisplay
	}
}
