package browser

import (
	_ "embed"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

//go:embed script_common.js
var commonJS string

//go:embed script_input.js
var inputJS string

//go:embed script_read.js
var readJS string

// Chrome serializes each function separately when executing it in the
// isolated world. Keep the same fixed code as the embedded browser and
// recheck the document inside the target frame, immediately before use.
func ChromePageScript() string {
	const guard = `
"use strict";
if (window !== top || location.origin !== origin || !/^https?:$/.test(location.protocol) ||
    location.username || location.password) throw new Error('Page changed');
`
	return "function gcodeRead(origin, dom) {" + guard + commonJS + readJS + "\n}\n" +
		"function gcodeInput(origin, input) {" + guard + commonJS + inputJS + "\n}\n"
}

// InputScript produces a single expression for Page.EvalContext. Only JSON
// literals cross the boundary between caller data and the fixed function.
func InputScript(in Input) (string, error) {
	if len(in.Selector) > 4096 || len(in.Text) > 64<<10 || len(in.Key) > 32 ||
		!utf8.ValidString(in.Selector) || !utf8.ValidString(in.Text) ||
		strings.ContainsRune(in.Selector, 0) || strings.ContainsRune(in.Text, 0) {
		return "", errors.New("invalid or oversized browser input")
	}
	if in.Selector != "" && strings.TrimSpace(in.Selector) == "" {
		return "", errors.New("empty browser selector")
	}
	switch in.Kind {
	case "click", "scroll":
		if (in.Kind == "scroll" || in.Selector == "") && !(in.X >= 0 && in.X <= 1 && in.Y >= 0 && in.Y <= 1) {
			return "", errors.New("browser coordinates must be between 0 and 1")
		}
		if in.Kind == "scroll" && (math.Abs(in.DX) > 100 || math.Abs(in.DY) > 100 || in.DX == 0 && in.DY == 0) {
			return "", errors.New("invalid browser scroll distance")
		}
	case "type":
	case "key":
		switch in.Key {
		case "Enter", "Tab", "Backspace", "Delete", "Escape", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown",
			"Home", "End", "PageUp", "PageDown", " ":
		case "Space":
			in.Key = " "
		default:
			return "", errors.New("unsupported browser key")
		}
	default:
		return "", errors.New("unsupported browser action")
	}
	data, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	return "((input) => {\n" + commonJS + inputJS + "\n})(" + string(data) + ")", nil
}

// ReadScript returns visible Markdown or a list of actionable CSS selectors.
func ReadScript(dom bool) string {
	return "((dom) => {\n" + commonJS + readJS + "\n})(" + strconv.FormatBool(dom) + ")"
}
