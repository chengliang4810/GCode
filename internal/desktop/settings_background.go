package desktop

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type backgroundSettingsState struct {
	Key, Error, LoadError, DialogPath string
	Loading, Open, Dragging           bool
	Bitmap                            *ui.Bitmap
	Thumbnail                         *ui.Bitmap
	Draft, Initial                    design.BackgroundAdjustment
	StartX, StartY, Width, Height     float32
	ZoomValue                         float64
	Preview                           ui.Handle
	ReturnFocus                       ui.Handle
}

func adjustmentFromContract(a contracts.BackgroundAdjustment) design.BackgroundAdjustment {
	return design.NormalizeBackgroundAdjustment(design.BackgroundAdjustment{FocalX: a.FocalX, FocalY: a.FocalY, Zoom: a.Zoom})
}

// refreshBackground is a controller action. Call it after platform/settings
// changes; the view only reads the prepared image and never starts work.
func (a *App) refreshBackground() { a.prepareBackground(&a.background) }

// backgroundTask publishes every result on the window thread. Tests without a
// native window use the same operation synchronously and never open dialogs.
func (a *App) backgroundTask(work func() func()) {
	if a.win == nil {
		work()()
		return
	}
	window := a.win
	go func() {
		commit := work()
		window.Update(func() {
			if !a.closed {
				commit()
			}
		})
	}()
}

func (a *App) backgroundCommand(state *backgroundSettingsState, command contracts.Command, after func()) {
	command = command.Clone()
	scope, generation := a.captureSessionScope()
	state.Error = ""
	a.backgroundTask(func() func() {
		err := a.service.Execute(a.ctx, command)
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		return func() {
			if err != nil {
				state.Error = err.Error()
				return
			}
			if snapshotErr != nil {
				state.Error = snapshotErr.Error()
				return
			}
			if a.sessionGenerationCurrent(generation, scope) {
				a.apply(snapshot)
			}
			if after != nil {
				after()
			}
		}
	})
}

func (a *App) chooseBackground(state *backgroundSettingsState) {
	if a.win == nil {
		return
	}
	state.Error = ""
	window := a.win
	title := a.t("Choose New Thread Composer Background")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title})
		window.Update(func() {
			if a.closed {
				return
			}
			if err != nil {
				state.Error = err.Error()
				return
			}
			if len(paths) > 0 {
				a.backgroundCommand(state, contracts.Command{Kind: "background.install", Path: paths[0]}, nil)
			}
		})
	}()
}

func (a *App) prepareBackground(state *backgroundSettingsState) {
	settings := a.state.Settings.Appearance
	dark := strings.EqualFold(settings.Mode, "dark") || strings.EqualFold(settings.Mode, "system") && a.systemDark
	key := fmt.Sprintf("%s|%s|%t", settings.BackgroundAssetRef, settings.BackgroundEffect, dark)
	if key == state.Key {
		return
	}
	state.Key = key
	state.Bitmap = nil
	state.Thumbnail = nil
	state.Loading = false
	state.LoadError = ""
	if settings.BackgroundAssetRef == "" {
		return
	}
	reader, ok := a.service.(contracts.ResourceService)
	if !ok {
		state.LoadError = "Image unavailable. Choose a replacement or remove it."
		return
	}
	state.Loading = true
	light := !dark
	a.backgroundTask(func() func() {
		data, err := reader.ReadResource(a.ctx, settings.BackgroundAssetRef)
		var bitmap *ui.Bitmap
		var thumbnail *ui.Bitmap
		if err == nil {
			var source image.Image
			source, _, err = image.Decode(bytes.NewReader(data))
			if err == nil {
				// The painted background and the settings-row preview both
				// build bitmaps once; the row shows at 36 px, so its bitmap
				// stays small instead of retaining the full proxy.
				proxy := design.BackgroundThumbnail(source, 2048)
				pixels := design.BackgroundEffectPixels(proxy, settings.BackgroundEffect, light)
				bitmap = ui.NewBitmap(pixels)
				thumbnail = ui.NewBitmap(design.BackgroundThumbnail(proxy, 128))
			}
		}
		return func() {
			if state.Key != key {
				return
			}
			state.Loading = false
			if err != nil {
				state.LoadError = "Image unavailable. Choose a replacement or remove it."
				return
			}
			state.LoadError = ""
			if bitmap != nil {
				// Compile only when a background is loaded, before painting it.
				_ = conversationBackgroundShader()
			}
			state.Bitmap = bitmap
			state.Thumbnail = thumbnail
		}
	})
}

func (a *App) backgroundSettings() {
	owner := ui.Column().Key("background-settings").Style(s.Width(s.Fill))
	state := &a.background
	p := &a.state.Settings.Appearance
	owner.Children(func() {
		meta := "No image selected"
		if p.Background != "" {
			meta = p.BackgroundName
			if state.LoadError != "" && !state.Loading {
				meta = "Image unavailable. Choose a replacement or remove it."
			}
		}
		a.settingsRow("New thread background", meta, func() {
			if p.Background != "" {
				if state.Bitmap != nil {
					// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
					textButton(tr("Adjust")).Bind(&state.ReturnFocus).Label(tr("Adjust background")).OnClick(func() {
						state.DialogPath = p.Background
						state.Draft = adjustmentFromContract(p.BackgroundAdjustment)
						state.ZoomValue = float64(state.Draft.Zoom)
						state.Open = true
						state.Dragging = false
					})
				}
				textButton(tr("Replace image")).OnClick(func() { a.chooseBackground(state) })
				textButton(tr("Remove")).Label(tr("Remove background")).OnClick(func() { a.backgroundCommand(state, contracts.Command{Kind: "background.remove"}, nil) })
			} else {
				textButton(tr("Choose image")).OnClick(func() { a.chooseBackground(state) })
			}
		}, func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.Thumbnail != nil {
				// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Image(state.Thumbnail).Fit(ui.Cover).Style(s.Width(36), s.Height(36), s.Radius(10), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(a.palette.Border))
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state.Error != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(state.Error).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)), s.Margin(0, 16, 12, 16))
		}
		if p.Background != "" {
			line()
			a.settingsRow("Background effect", backgroundEffectDescription(p.BackgroundEffect), func() {
				a.settingsChoice("Background effect", &p.BackgroundEffect, []settingOption{{"none", "None"}, {"dither", "Dither"}, {"ascii", "ASCII"}, {"halftone", "Halftone"}, {"scanlines", "Scanlines"}}, nil)
			})
		}
	})
	a.backgroundAdjustmentDialog(state)
}

func backgroundEffectDescription(effect string) string {
	switch effect {
	case "dither":
		return "Rebuilds the artwork with a dithered color palette."
	case "ascii":
		return "Recreates the artwork with colored characters on black."
	case "halftone":
		return "Recreates the artwork with colored print dots on black."
	case "scanlines":
		return "Adds a pronounced horizontal display-line texture."
	default:
		return "Shows the original artwork."
	}
}

func drawAdjustedBackground(p *ui.Painter, bitmap *ui.Bitmap, bounds ui.Rect, adjustment design.BackgroundAdjustment, radius float32) {
	if bitmap == nil {
		return
	}
	w, h := bitmap.Size()
	fitted, ok := design.BackgroundFit(float32(w), float32(h), bounds, adjustment)
	if !ok {
		return
	}
	source := ui.Rect{X: (bounds.X - fitted.X) / fitted.W * float32(w), Y: (bounds.Y - fitted.Y) / fitted.H * float32(h), W: bounds.W / fitted.W * float32(w), H: bounds.H / fitted.H * float32(h)}
	p.Clip(bounds, radius, func() { p.ImageRegion(bitmap, source, bounds, ui.ImageOptions{}) })
}

func (a *App) backgroundAdjustmentDialog(state *backgroundSettingsState) {
	c := ui.Current()
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep state.Open in a *ui.Signal and pass it
	ui.DialogBase(&state.Open, func(back, panel ui.Element) {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		vw, vh := c.Size()
		p := a.state.Settings.Appearance
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		back.Background(s.Hex("#000000").Alpha(.55))
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(min(max(vw-40, 1), 600)).Padding(20).Radius(12)
		a.floatingSurface(panel, 12)
		ready := state.Bitmap != nil && !state.Loading && state.DialogPath == p.Background
		closeDialog := func() { state.Open = false; state.Dragging = false; state.ReturnFocus.Focus() }
		apply := func() {
			if !ready {
				return
			}
			draft := contracts.BackgroundAdjustment{FocalX: state.Draft.FocalX, FocalY: state.Draft.FocalY, Zoom: state.Draft.Zoom}
			a.backgroundCommand(state, contracts.Command{Kind: "background.adjust", Path: state.DialogPath, Adjustment: &draft}, closeDialog)
		}
		zoom := func(value, x, y float32) {
			if !ready {
				return
			}
			w, h := state.Bitmap.Size()
			state.Draft = design.ZoomBackground(float32(w), float32(h), ui.Rect{W: state.Width, H: state.Height}, state.Draft, value, x, y)
			state.ZoomValue = float64(state.Draft.Zoom)
			state.Dragging = false
		}
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(ui.Cmd, ui.KeyEnter, apply)
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text(tr("Adjust background")).Style(s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Drag to reposition. Scroll or pinch to zoom.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			})
			iconButton("close", tr("Close background adjustment")).OnClick(closeDialog)
		})
		pw, ph := design.BackgroundPreviewSize(vw, vh, float32(a.state.Settings.SidebarWidth), !a.sidebar)
		state.Width, state.Height = pw, ph
		ui.Row().Style(s.Width(s.Fill), s.Height(260), s.Margin(16, 0, 0, 0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			// TODO(mygo 1.0): .Size(pw + 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			preview := ui.Box().Key("background-preview").Style(s.Width(pw+2), s.Height(ph+2), s.Radius(12), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Background), s.Overflow(s.Clip)).Bind(&state.Preview).Focusable().AutoFocus().Label(tr("Background crop preview"))
			preview.Draw(func(painter *ui.Painter, r ui.Rect) {
				inner := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
				if ready {
					drawAdjustedBackground(painter, state.Bitmap, inner, state.Draft, 11)
				}
				if state.Dragging {
					for _, fraction := range []float32{1.0 / 3, 2.0 / 3} {
						painter.Fill(ui.Rect{X: inner.X + inner.W*fraction, Y: inner.Y, W: 1, H: inner.H}, s.Hex("#ffffff").Alpha(.22), 0)
						painter.Fill(ui.Rect{X: inner.X, Y: inner.Y + inner.H*fraction, W: inner.W, H: 1}, s.Hex("#ffffff").Alpha(.22), 0)
					}
				}
			})
			// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
			preview.HandleInput(func(event ui.InputEvent) bool {
				if !ready {
					return false
				}
				w, h := state.Bitmap.Size()
				bounds := ui.Rect{W: pw, H: ph}
				// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
				switch event.Kind {
				case ui.InputPointerDown:
					if event.Button != 0 {
						return false
					}
					state.Initial = state.Draft
					state.StartX, state.StartY = event.X, event.Y
					state.Dragging = true
					state.Preview.Focus()
					return true
				case ui.InputPointerMove:
					if state.Dragging {
						state.Draft = design.PanBackground(float32(w), float32(h), bounds, state.Initial, event.X-state.StartX, event.Y-state.StartY)
						return true
					}
				case ui.InputPointerUp:
					state.Dragging = false
					return true
				case ui.InputScroll:
					delta := min(max(-event.DY*.0025, -2), 2)
					zoom(state.Draft.Zoom*float32(math.Exp(float64(delta))), event.X, event.Y)
					return true
				case ui.InputZoom:
					zoom(state.Draft.Zoom*event.Scale, event.X, event.Y)
					return true
				case ui.InputKeyDown:
					step := float32(8)
					if event.Mods&ui.Shift != 0 {
						step = 24
					}
					dx, dy := float32(0), float32(0)
					switch event.Key {
					case ui.KeyLeft:
						dx = step
					case ui.KeyRight:
						dx = -step
					case ui.KeyUp:
						dy = step
					case ui.KeyDown:
						dy = -step
					case ui.KeyEqual:
						zoom(state.Draft.Zoom+.1, pw/2, ph/2)
						return true
					case ui.KeyMinus:
						zoom(state.Draft.Zoom-.1, pw/2, ph/2)
						return true
					default:
						return false
					}
					state.Draft = design.PanBackground(float32(w), float32(h), bounds, state.Draft, dx, dy)
					return true
				}
				return false
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !ready {
				preview.Children(func() {
					message := "Preparing preview…"
					if state.DialogPath != p.Background {
						message = "Background changed. Close and adjust the new image."
					} else if state.LoadError != "" {
						message = "Image unavailable. Choose a replacement or remove it."
					}
					// TODO(mygo 1.0): .Top(ph/2 - 8) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr(message)).Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Top(ph/2-8), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
				})
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Margin(14, 0, 0, 0), s.Align(s.Center), s.Gap(12)).Children(func() {
			textButton(tr("Reset")).Label(tr("Reset background adjustment")).OnClick(func() {
				state.Draft = design.DefaultBackgroundAdjustment()
				state.ZoomValue = 1
				state.Dragging = false
			})
			ui.Spacer()
			textButton("−").Label(tr("Background zoom out")).Disabled(!ready).OnClick(func() { zoom(state.Draft.Zoom-.1, pw/2, ph/2) })
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.StepSlider(c.Key("background-zoom"), &state.ZoomValue, 1, 4, .1).Width(168).Label(tr("Background zoom")).Disabled(!ready).OnChange(func() { zoom(float32(state.ZoomValue), pw/2, ph/2) })
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf(tr("%.0f%%"), state.Draft.Zoom*100).Style(s.Width(52), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			textButton("+").Label(tr("Background zoom in")).Disabled(!ready).OnClick(func() { zoom(state.Draft.Zoom+.1, pw/2, ph/2) })
		})
		// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(a.palette.Border), s.Margin(18, 0, 12, 0))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Label(tr("Cancel background adjustment")).OnClick(closeDialog)
			primaryButton(tr("Apply")).Label(tr("Apply background adjustment")).Disabled(!ready).OnClick(apply)
		})
	}).Key("background-adjustment")

}
