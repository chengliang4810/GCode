// Package design maps Zeron's resolved, versioned semantic palette onto native MyGo widgets.
package design

import (
	_ "embed"
	"encoding/json"
	"maps"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SourceCommit identifies the frozen palette and geometry reference.
// GCode default colors follow docs/alma-reference.md.
const SourceCommit = "ab189159f10cf8e63c0502be75a59bbc487e0eaf"

// Dimensions are logical pixels, extracted from crates/ui/src/{settings,theme,lib}.rs.
const (
	WindowWidth        float32 = 1320
	WindowHeight       float32 = 880
	WindowMinWidth     float32 = 900
	WindowMinHeight    float32 = 600
	TitlebarHeight     float32 = 38
	TitlebarTopPadding float32 = 4
	StatusHeight       float32 = 24
	SidebarWidth       float32 = 256
	SidebarMin         float32 = 242
	SidebarMax         float32 = 400
	FilesWidth         float32 = 286
	FilesMin           float32 = 220
	FilesMax           float32 = 440
	RightWidth         float32 = 520
	RightMin           float32 = 360
	ChatMin            float32 = 300
	TranscriptWidth    float32 = 736
	TranscriptMin      float32 = 560
	TranscriptMax      float32 = 1200
	BubbleRadius       float32 = 18
	PanelRadius        float32 = 12
	DialogRadius       float32 = 16
	SpaceXS            float32 = 4
	SpaceSM            float32 = 8
	SpaceMD            float32 = 12
	SpaceLG            float32 = 16
	UIFontSize         float32 = 13
	CodeFontSize       float32 = 13
	TerminalFontSize   float32 = 13
)

//go:embed themes.json
var registryJSON []byte

// Source records the provenance that accompanies each curated Zeron theme.
type Source struct {
	Format    string `json:"format"`
	URL       string `json:"url"`
	Revision  string `json:"revision"`
	License   string `json:"license"`
	AssetHash string `json:"assetHash"`
}

type accent struct {
	Primary   string    `json:"primary"`
	Strong    string    `json:"strong"`
	On        string    `json:"on"`
	Selection string    `json:"selection"`
	Caret     string    `json:"caret"`
	Glyph     [3]string `json:"glyph"`
}

type terminal struct {
	Background string     `json:"background"`
	Foreground string     `json:"foreground"`
	Selection  string     `json:"selection"`
	ANSI       [16]string `json:"ansi"`
}

// Variant contains an unmodified resolved source palette and its provenance.
type Variant struct {
	ID                          string            `json:"id"`
	FamilyID                    string            `json:"familyId"`
	Name                        string            `json:"name"`
	Appearance                  string            `json:"appearance"`
	RecommendedSurfaceTreatment string            `json:"recommendedSurfaceTreatment"`
	Colors                      map[string]string `json:"colors"`
	Accent                      accent            `json:"accent"`
	Syntax                      map[string]string `json:"syntax"`
	Terminal                    terminal          `json:"terminal"`
	Source                      Source            `json:"source"`
}

var once sync.Once
var variants []Variant

func load() {
	once.Do(func() {
		var registry struct {
			Families []struct {
				Variants []Variant `json:"variants"`
			} `json:"families"`
		}
		if err := json.Unmarshal(registryJSON, &registry); err != nil {
			panic("invalid embedded GCode theme registry: " + err.Error())
		}
		for _, family := range registry.Families {
			variants = append(variants, family.Variants...)
		}
	})
}

// Themes returns independent copies of all thirty source variants.
func Themes() []Variant {
	load()
	result := append([]Variant(nil), variants...)
	for i := range result {
		result[i].Colors = maps.Clone(result[i].Colors)
		result[i].Syntax = maps.Clone(result[i].Syntax)
	}
	return result
}

// Tokens names the semantic surfaces used by the replica, without losing original roles.
type Tokens struct {
	ID, Name                                                          string
	Dark                                                              bool
	Frosted                                                           bool
	Background, Shell, Raised, Card, Dialog, Overlay                  s.Color
	Text, Muted, Faint, Solid, OnSolid                                s.Color
	Accent, AccentStrong, AccentOn, Selection, Caret                  s.Color
	Border, BorderStrong, Hover, Active, Input, CodeWash              s.Color
	Danger, DangerMuted, Warning, WarningMuted, Success, SuccessMuted s.Color
	DiffAdd, DiffDelete                                               s.Color
	TerminalBackground, TerminalForeground, TerminalSelection         s.Color
	Glyph                                                             [3]s.Color
	ANSI                                                              [16]s.Color
	Syntax                                                            map[string]s.Color
}

// Palette resolves a variant id or family id, falling back to GCode in the requested appearance.
func Palette(themeID string, dark bool) Tokens {
	if strings.HasPrefix(themeID, "base46-") {
		for _, b := range schemes() {
			if themeID == "base46-"+b.Name {
				return b.palette()
			}
		}
	}
	load()
	appearance := "light"
	if dark {
		appearance = "dark"
	}
	var chosen *Variant
	for i := range variants {
		v := &variants[i]
		if v.ID == themeID {
			chosen = v
			break
		}
		if v.FamilyID == themeID && v.Appearance == appearance {
			chosen = v
		}
	}
	if chosen == nil {
		for i := range variants {
			if variants[i].ID == "gcode-"+appearance {
				chosen = &variants[i]
				break
			}
		}
	}
	if chosen == nil {
		panic("GCode palette is missing from the embedded registry")
	}
	v := chosen
	c := func(role string) s.Color { return s.Hex(v.Colors[role]) }
	t := Tokens{ID: v.ID, Name: v.Name, Dark: v.Appearance == "dark", Frosted: v.RecommendedSurfaceTreatment == "frosted",
		Background: c("background"), Shell: c("shell"), Raised: c("raised"), Card: c("card"), Dialog: c("dialog"), Overlay: c("overlay"),
		Text: c("text"), Muted: c("textMuted"), Faint: c("textFaint"), Solid: c("solid"), OnSolid: c("onSolid"),
		Accent: s.Hex(v.Accent.Primary), AccentStrong: s.Hex(v.Accent.Strong), AccentOn: s.Hex(v.Accent.On), Selection: s.Hex(v.Accent.Selection), Caret: s.Hex(v.Accent.Caret),
		Border: c("border"), BorderStrong: c("borderStrong"), Hover: c("hover"), Active: c("active"), Input: c("input"), CodeWash: c("codeWash"),
		Danger: c("danger"), DangerMuted: c("dangerMuted"), Warning: c("warning"), WarningMuted: c("warningMuted"), Success: c("success"), SuccessMuted: c("successMuted"), DiffAdd: c("diffAdd"), DiffDelete: c("diffDelete"),
		TerminalBackground: s.Hex(v.Terminal.Background), TerminalForeground: s.Hex(v.Terminal.Foreground), TerminalSelection: s.Hex(v.Terminal.Selection), Syntax: make(map[string]s.Color)}
	for i, color := range v.Terminal.ANSI {
		t.ANSI[i] = s.Hex(color)
	}
	for i, color := range v.Accent.Glyph {
		t.Glyph[i] = s.Hex(color)
	}
	for name, color := range v.Syntax {
		t.Syntax[name] = s.Hex(color)
	}
	return t
}

// UI builds a fresh native theme with the semantic palette and shared font base.
func (t Tokens) UI() *ui.Theme {
	return &ui.Theme{Dark: t.Dark, Background: t.Background, Surface: t.Input, SurfaceHover: t.Hover.Over(t.Input), SurfacePressed: t.Active.Over(t.Input),
		Border: t.Border, Text: t.Text, TextMuted: t.Muted, Accent: t.Accent, AccentHover: t.AccentStrong, AccentPressed: t.AccentStrong, AccentText: t.AccentOn,
		Danger: t.Danger, Warning: t.Warning, Success: t.Success, Selection: t.Selection, Focus: t.Accent, Inverse: t.Solid, InverseText: t.OnSolid,
		Scrollbar: t.Muted.Alpha(.35), ScrollbarWidth: 6, Radius: Controls().InputRadius, Spacing: SpaceXS, FontSize: UIFontSize}
}

// Font normalizes persisted source font identifiers into native family names.
func Font(name string) string {
	switch strings.ToLower(name) {
	case "geist":
		return "Geist"
	case "geistmono", "geist mono":
		return "Geist Mono"
	case "", "system":
		return ""
	default:
		return strings.TrimPrefix(name, "installed:")
	}
}

func MonoFont(name string) string {
	if name == "" {
		return "Ioskeley Mono"
	}
	if strings.EqualFold(name, "system") {
		return "monospace"
	}
	return Font(name)
}

// TerminalFont selects Alma's first available platform face.
func TerminalFont(name string) string {
	if name != "" && name != "system" {
		return MonoFont(name)
	}
	return systemTerminalFont()
}

var systemTerminalFont = sync.OnceValue(func() string {
	for _, preferred := range []string{"Menlo", "Monaco", "Courier New"} {
		for _, family := range ui.FontFamilies() {
			if strings.EqualFold(family.Name, preferred) {
				return family.Name
			}
		}
	}
	return "monospace"
})
