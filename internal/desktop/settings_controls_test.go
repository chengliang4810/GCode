package desktop

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/model"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSettingsControlsSwitchGeometryAcrossPages(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, fontSize := range []float32{12, 14, 20} {
			app, _ := runtimeSettingsTestApp(t)
			app.palette = design.Palette("gcode", dark)
			app.state.Settings.Appearance.ReduceMotion = true
			app.state.CustomProviders = []contracts.ProviderConfiguration{{Provider: model.Provider{
				ID: "shared-controls", Name: "Shared provider", Protocol: model.Chat,
				BaseURL: "https://example.com/v1", Models: []model.Model{{ID: "shared-model"}},
			}}}
			app.state.UserResources.MCPServers = []contracts.MCPServer{{
				ID: "shared-mcp", Name: "Shared MCP", Transport: "stdio", Command: "local-tool", Enabled: true,
			}}
			theme := app.palette.UI()
			theme.FontSize = fontSize
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(theme)
				// TODO(mygo 1.0): .Font(theme.Font) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .FontSize(fontSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				c.Root().Style(style.Font(theme.Font), style.FontSize(fontSize), style.Background(theme.Background), style.TextColor(theme.Text))
				app.settingsView()
			}, 1100, 1400)
			for _, page := range []struct{ section, label string }{
				{"General", "Toggle Compact mode"},
				{"General", "Toggle Hierarchical context compression"},
				{"Model settings", "Enable provider Shared provider"},
				{"MCP servers", "Enable Shared MCP"},
				{"Subagents", "Enable " + app.state.Settings.Subagents[0].ID},
			} {
				app.selectSettingsSection(page.section)
				tt.Frame()
				r, ok := tt.Find(page.label)
				s := design.Controls()
				if !ok || math.Abs(float64(r.W-s.SwitchWidth)) > .1 ||
					math.Abs(float64(r.H-s.SwitchHeight)) > .1 {
					t.Fatalf("%s switch differs from shared geometry (dark=%v font=%v): %+v",
						page.section, dark, fontSize, r)
				}
			}
		}
	}
}

func TestSettingsControlsKeyboardAndDisabledState(t *testing.T) {
	app, _ := runtimeSettingsTestApp(t)
	app.state.Settings.Appearance.ReduceMotion = true
	var checked, enabled bool
	disabled := ui.NewSignal(false)
	var changes int
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.Checkbox(&checked, "Shared check").Key("check").Disabled(disabled.Get)
			// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
			app.controlSwitch(&enabled, "Shared switch", false, func(bool) { changes++ }).Disabled(disabled.Get)
		})
	}, 500, 300)
	if err := tt.Click("Shared check"); err != nil {
		t.Fatal(err)
	}
	if !checked {
		t.Fatal("shared checkbox lost pointer interaction")
	}
	tt.Key(0, ui.KeySpace)
	if checked {
		t.Fatal("shared checkbox lost keyboard interaction")
	}
	if err := tt.Click("Shared switch"); err != nil {
		t.Fatal(err)
	}
	if !enabled || changes != 1 {
		t.Fatal("shared switch did not publish its new value")
	}
	tt.Key(0, ui.KeySpace)
	if enabled || changes != 2 {
		t.Fatal("shared switch lost keyboard interaction")
	}
	disabled.Set(true)
	tt.Frame()
	if err := tt.Click("Shared switch"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Shared check"); err != nil {
		t.Fatal(err)
	}
	if enabled || checked || changes != 2 {
		t.Fatal("disabled shared controls changed state")
	}
}

func TestSettingsControlsCompactButtonGeometryAndInput(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, fontSize := range []float32{14, 20} {
			for _, width := range []int{240, 800} {
				theme := design.Palette("gcode", dark).UI()
				theme.FontSize = fontSize
				clicks := 0
				disabled := ui.NewSignal(false)
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(theme)
					// TODO(mygo 1.0): .Font(theme.Font) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .FontSize(fontSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					c.Root().Style(style.Font(theme.Font), style.FontSize(fontSize))
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12), style.Gap(8)).Children(func() {
						ui.Row().Style(style.Gap(4)).Children(func() {
							// TODO(mygo 1.0): chipDismissButton no longer takes a context: give the key to the element it makes with .Key
							chipDismissButton("Dismiss chip").Disabled(disabled.Get).OnClick(func() { clicks++ })
							// TODO(mygo 1.0): attachmentDismissButton no longer takes a context: give the key to the element it makes with .Key
							attachmentDismissButton("Dismiss attachment").Disabled(disabled.Get).OnClick(func() { clicks++ })
							// TODO(mygo 1.0): disclosureIconButton no longer takes a context: give the key to the element it makes with .Key
							disclosureIconButton("alt-arrow-up", "Fold message").Disabled(disabled.Get).OnClick(func() { clicks++ })
							// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
							inlineIconButton("pen", "Edit path").Disabled(disabled.Get).OnClick(func() { clicks++ })
						})
						// TODO(mygo 1.0): compactTextButton no longer takes a context: give the key to the element it makes with .Key
						compactTextButton("Folder").Style(style.AlignSelf(style.Start)).Label("Compact folder")
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton("Folder").Style(style.AlignSelf(style.Start)).Label("Regular folder")
					})
				}, float32(width), 240)
				s := design.Controls()
				for _, expected := range []struct {
					label string
					w, h  float32
				}{
					{"Dismiss chip", s.ChipDismissSize, s.ChipDismissSize},
					{"Dismiss attachment", s.AttachmentDismissSize, s.AttachmentDismissSize},
					{"Fold message", s.DisclosureWidth, s.DisclosureHeight},
					{"Edit path", s.InlineIconButtonSize, s.InlineIconButtonSize},
				} {
					r, ok := tt.Find(expected.label)
					if !ok || r.W != expected.w || r.H != expected.h || r.X+r.W > float32(width) {
						t.Fatalf("dark=%v font=%v width=%v %s geometry=%+v", dark, fontSize, width, expected.label, r)
					}
					before := clicks
					if err := tt.Click(expected.label); err != nil {
						t.Fatal(err)
					}
					tt.Key(0, ui.KeySpace)
					if clicks != before+2 {
						t.Fatalf("%s pointer/keyboard actions=%d", expected.label, clicks-before)
					}
				}
				compact, _ := tt.Find("Compact folder")
				regular, _ := tt.Find("Regular folder")
				if math.Abs(float64(regular.W-compact.W-2*(s.ButtonPaddingX-s.CompactButtonPaddingX))) > .1 || compact.H != regular.H {
					t.Fatalf("compact padding changed height or width: compact=%+v regular=%+v", compact, regular)
				}
				disabled.Set(true)
				tt.Frame()
				before := clicks
				if err := tt.Click("Dismiss chip"); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeySpace)
				if clicks != before {
					t.Fatal("disabled compact button handled input")
				}
			}
		}
	}
}

func TestSettingsControlsGallery(t *testing.T) {
	for _, dark := range []bool{false, true} {
		app, _ := runtimeSettingsTestApp(t)
		app.palette = design.Palette("gcode", dark)
		app.state.Settings.Appearance.ReduceMotion = true
		text, secret, selected := "Shared text input", "", "Choice"
		on, off, check := true, false, true
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(app.palette.UI())
			// TODO(mygo 1.0): .Background(app.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(app.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			c.Root().Style(style.Font("Geist"), style.FontSize(design.UIFontSize), style.Background(app.palette.Background), style.TextColor(app.palette.Text))
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Gap(16)).Children(func() {
				ui.Text("Shared settings controls").Style(style.FontSize(22), style.FontWeight(600))
				ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					textButton("Default")
					primaryButton("Primary")
					secondaryButton("Secondary")
					dangerButton("Remove")
					primaryButton("Disabled").Disabled(true)
					iconButton("refresh", "Refresh")
				})
				ui.Row().Style(style.Gap(16), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
					app.controlSwitch(&on, "Enabled switch", false, nil)
					// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
					app.controlSwitch(&off, "Off switch", false, nil)
					// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
					app.controlSwitch(&on, "Disabled switch", true, nil)
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					designsystem.Checkbox(&check, "Checkbox").Key("check")
				})
				designsystem.TextInput(&text).Element.Key("text").Style(style.Width(style.Fill)).Label("Text field")
				designsystem.TextInput(&text).Element.Key("disabled-input").Style(style.Width(style.Fill)).Label("Disabled field").Disabled(true)
				// TODO(mygo 1.0): controlSecretInput no longer takes a context: give the key to the element it makes with .Key
				controlSecretInput(&secret, false, secret != "", func(input *ui.TextInputElement) {
					input.Placeholder("API Key").Label("Secret field")
				}, func() {})
				sel := designsystem.Select(&selected)
				sel.Trigger.Key("select")
				sel.Trigger.Style(style.Width(style.Fill)).Label("Choice field").Children(func() {
					ui.Text(selected).Style(style.Grow(1))
					icon("alt-arrow-down", 13)
				})
				sel.Popup(func(panel ui.Element) {
					designsystem.SelectPopup(panel).Children(func() {
						designsystem.SelectItem(sel.Item("Choice")).Children(func() { ui.Text("Choice") })
					})
				})
			})
		}, 900, 520)
		if err := tt.Click("Text field"); err != nil {
			t.Fatal(err)
		}
		input, _ := tt.Find("Text field")
		choice, _ := tt.Find("Choice field")
		iconRect, _ := tt.Find("Refresh")
		if input.H != choice.H || iconRect.W != design.Controls().IconButtonSize ||
			iconRect.H != design.Controls().IconButtonSize {
			t.Fatalf("shared geometry differs: input=%+v choice=%+v icon=%+v", input, choice, iconRect)
		}
		for _, label := range []string{"Default", "Primary", "Secondary", "Remove", "Disabled"} {
			r, ok := tt.Find(label)
			if !ok || math.Abs(float64(r.H-max(design.Controls().ButtonHeight, design.UIFontSize*1.5+design.Controls().ButtonPaddingY*2))) > .1 {
				t.Fatalf("%s button variant differs from the shared height: %+v", label, r)
			}
		}
		if directory := os.Getenv("GCODE_CONTROL_EVIDENCE"); directory != "" {
			if err := os.MkdirAll(directory, 0755); err != nil {
				t.Fatal(err)
			}
			name := "controls-light.png"
			if dark {
				name = "controls-dark.png"
			}
			file, err := os.Create(filepath.Join(directory, name))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, tt.Image())
			closeErr := file.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("write control evidence: %v %v", err, closeErr)
			}
		}
	}
}

func TestSettingsControlsPrimaryUsesAccent(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, accent := range []string{"theme", "blue"} {
			app, _ := runtimeSettingsTestApp(t)
			app.palette = design.ApplyAccent(design.Palette("gcode", dark), accent)
			app.state.CustomProviders = []contracts.ProviderConfiguration{{Provider: model.Provider{
				ID: "accent-provider", Name: "Accent provider", Protocol: model.Chat,
			}}}
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				// TODO(mygo 1.0): .Background(app.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(app.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				c.Root().Style(style.Font("Geist"), style.FontSize(design.UIFontSize), style.Background(app.palette.Background), style.TextColor(app.palette.Text))
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() { app.customProviderSettings() })
			}, 1000, 800)
			for _, label := range []string{"Add provider", "Add model"} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %s", label)
				}
				pixel := tt.Image().RGBAAt(int(r.X+5), int(r.Y+r.H/2))
				expected := app.palette.Accent
				if pixel.R != expected.R || pixel.G != expected.G || pixel.B != expected.B {
					t.Fatalf("%s must follow theme accent (dark=%v accent=%s): got=%v expected=%v",
						label, dark, accent, pixel, expected)
				}
			}
		}
	}
}

func TestSettingsControlsSliderReservesNativeTickHeight(t *testing.T) {
	app, _ := runtimeSettingsTestApp(t)
	for _, fontSize := range []float32{6.5, 13, 16.25} {
		value := float64(1)
		theme := app.palette.UI()
		theme.FontSize = fontSize
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(theme)
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16)).Children(func() {
				designsystem.StepSlider(&value, 1, 4, .1).Style(style.Width(168)).Label("Ticked slider")
			})
		}, 400, 160)
		r, ok := tt.Find("Ticked slider")
		if !ok || r.H < theme.Space(7) {
			t.Fatalf("font %v clips the native slider tick area: %+v", fontSize, r)
		}
	}
}

// A shared danger button washes with the theme's own muted tone. The native
// theme does not carry that role, so the bridge has to resolve it from the
// running palette, whatever accent the user picked.
func TestDangerButtonResolvesTheThemesMutedTone(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, accent := range []string{"theme", "blue"} {
			app, _ := runtimeSettingsTestApp(t)
			app.palette = design.ApplyAccent(design.Palette("gcode", dark), accent)
			tones := design.SemanticTonesFor(app.palette.UI())
			if tones.Danger != app.palette.Danger || tones.DangerMuted != app.palette.DangerMuted {
				t.Fatalf("dark=%v accent=%s: danger %v/%v, want the palette's %v/%v", dark, accent,
					tones.Danger, tones.DangerMuted, app.palette.Danger, app.palette.DangerMuted)
			}
		}
	}
}

// The horizontal scrollbar hides the native ring to paint its own thumb, so
// the keyboard focus has to ring that thumb: without it the focused control
// shows nothing.
func TestHorizontalScrollbarRingsItsThumb(t *testing.T) {
	app, _ := runtimeSettingsTestApp(t)
	value := float64(0)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.HorizontalScrollbar(&value, 100, 200).Key("scroll").Style(style.Width(style.Fill)).Label("Scroll table horizontally")
		})
	}, 400, 80)
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	bar, ok := tt.Find("Scroll table horizontally")
	if !ok {
		t.Fatal("scrollbar is missing")
	}
	accent := app.palette.Accent
	// The ring's top edge runs above the thumb, inside the bar's own row.
	x := int(bar.X) + 40
	for y := int(bar.Y); y <= int(bar.Y)+4; y++ {
		if pixel := tt.Image().RGBAAt(x, y); pixel.R == accent.R && pixel.G == accent.G && pixel.B == accent.B {
			return
		}
	}
	t.Fatalf("scrollbar draws no focus ring above its thumb at x=%d, want the accent %v", x, accent)
}
