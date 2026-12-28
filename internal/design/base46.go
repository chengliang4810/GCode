package design

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
)

// Alma settings_themeconfig_data.go, e5e84ba58. Keep its display order and
// Base46 source tables separate from the original paired family registry.
//
//go:embed base46.json
var base46Data []byte

type Scheme struct {
	ID, Name string
	Dark     bool
	Swatches [6]s.Color
}

type base46 struct {
	Name, Display, Type string
	UI                  map[string]string `json:"base_30"`
	Syntax              map[string]string `json:"base_16"`
}

var schemes = sync.OnceValue(func() []base46 {
	var all []base46
	if err := json.Unmarshal(base46Data, &all); err != nil {
		panic(err)
	}
	return all
})

func Schemes() []Scheme {
	var result []Scheme
	for _, b := range schemes() {
		dark := b.Type == "dark"
		bg := "black"
		if dark {
			bg = "one_bg"
		}
		x := Scheme{ID: "base46-" + b.Name, Name: b.Display, Dark: dark}
		for i, key := range []string{bg, "blue", "green", "red", "purple", "white"} {
			x.Swatches[i] = s.Hex(b.UI[key])
		}
		result = append(result, x)
	}
	return result
}

func (b base46) palette() Tokens {
	dark := b.Type == "dark"
	t := Palette("", dark)
	t.ID, t.Name = "base46-"+b.Name, b.Display
	c := func(k string) s.Color { return s.Hex(b.UI[k]) }
	t.Text, t.Accent, t.AccentOn = c("white"), c("blue"), c("black")
	t.Background, t.Shell, t.Card, t.Input = c("black"), c("black"), c("black"), c("darker_black")
	t.Border, t.Muted = t.Text.Alpha(.125), c("grey_fg2")
	if dark {
		t.Background, t.Shell, t.Card, t.Input = c("one_bg"), c("darker_black"), c("black2"), c("one_bg2")
		t.Border, t.Muted = c("grey"), t.Text.Alpha(.6)
	}
	t.Raised, t.Dialog, t.CodeWash = t.Card, t.Card, t.Input
	t.AccentStrong, t.Caret, t.Selection = t.Accent, t.Accent, t.Accent.Alpha(.28)
	t.Faint, t.Solid, t.OnSolid = t.Text.Alpha(.48), t.Text, t.Background
	t.BorderStrong, t.Hover, t.Active = t.Text.Alpha(.26), t.Text.Alpha(.07), t.Accent.Alpha(.16)
	t.Danger, t.Success, t.Warning = c("red"), c("green"), c("yellow")
	t.DangerMuted, t.SuccessMuted, t.WarningMuted = t.Danger.Alpha(.15), t.Success.Alpha(.15), t.Warning.Alpha(.15)
	t.DiffAdd, t.DiffDelete = t.SuccessMuted, t.DangerMuted
	t.Glyph = [3]s.Color{t.Accent, c("green"), c("purple")}
	t.TerminalBackground, t.TerminalForeground, t.TerminalSelection = t.Background, t.Text, t.Selection
	for i, k := range []string{"black", "red", "green", "yellow", "blue", "purple", "cyan", "white", "grey_fg2", "baby_pink", "vibrant_green", "sun", "nord_blue", "pink", "teal", "white"} {
		t.ANSI[i] = c(k)
	}
	// Some upstream themes ship only a partial base_16 table.
	for _, group := range []struct{ key, fallback, roles string }{
		{"04", "grey_fg2", "comment"}, {"05", "white", "operator punctuation embedded"},
		{"08", "red", "variable variableSpecial property tag invalid"}, {"09", "orange", "number constant boolean attribute"},
		{"0A", "yellow", "type typeBuiltin constructor"}, {"0B", "green", "string"}, {"0C", "cyan", "escape stringSpecial"},
		{"0D", "blue", "function functionBuiltin label"}, {"0E", "purple", "keyword macro"}, {"0F", "pink", "parameter"},
	} {
		color := c(group.fallback)
		if hex := b.Syntax["base"+group.key]; hex != "" {
			color = s.Hex(hex)
		}
		for _, role := range strings.Fields(group.roles) {
			t.Syntax[role] = color
		}
	}
	return t
}
