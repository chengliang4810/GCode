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

type backgroundSettingsState struct {
	Key, Error, LoadError, DialogPath string
	Loading                           bool
	Bitmap                            *ui.Bitmap
	Thumbnail                         *ui.Bitmap
	Draft                             design.BackgroundAdjustment
	Dialog                            *ui.Signal[bool]
	updates                           *ui.Signal[uint64]
	adjustment                        contracts.BackgroundAdjustment
}

func (s *backgroundSettingsState) adjusting() bool {
	return s.Dialog != nil && s.Dialog.Get()
}

func (s *backgroundSettingsState) changes() *ui.Signal[uint64] {
	if s.updates == nil {
		s.updates = ui.NewSignal(uint64(0))
	}
	return s.updates
}

func (s *backgroundSettingsState) refresh() {
	s.changes().Update(func(revision uint64) uint64 { return revision + 1 })
}

func (s *backgroundSettingsState) setError(message string) {
	if s.Error != message {
		s.Error = message
		s.refresh()
	}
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

func (a *App) backgroundCommand(state *backgroundSettingsState, command contracts.ChangeBackground, after func()) {
	command = command.Clone()
	scope, generation := a.captureSessionScope()
	state.setError("")
	a.backgroundTask(func() func() {
		err := a.service.ChangeBackground(a.ctx, command)
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		return func() {
			if err != nil {
				state.setError(err.Error())
				return
			}
			if snapshotErr != nil {
				state.setError(snapshotErr.Error())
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
	state.setError("")
	window := a.win
	title := a.t("Choose New Thread Composer Background")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title})
		window.Update(func() {
			if a.closed {
				return
			}
			if err != nil {
				state.setError(err.Error())
				return
			}
			if len(paths) > 0 {
				a.backgroundCommand(state, contracts.ChangeBackground{Action: contracts.InstallBackground, Path: paths[0]}, nil)
			}
		})
	}()
}

func (a *App) prepareBackground(state *backgroundSettingsState) {
	settings := a.state.Settings.Appearance
	dark := strings.EqualFold(settings.Mode, "dark") || strings.EqualFold(settings.Mode, "system") && a.systemDark
	key := fmt.Sprintf("%s|%s|%t", settings.BackgroundAssetRef, settings.BackgroundEffect, dark)
	adjustmentChanged := state.adjustment != settings.BackgroundAdjustment
	state.adjustment = settings.BackgroundAdjustment
	if key == state.Key {
		if adjustmentChanged {
			state.refresh()
		}
		return
	}
	state.Key = key
	state.Bitmap = nil
	state.Thumbnail = nil
	state.Loading = false
	state.LoadError = ""
	if settings.BackgroundAssetRef == "" {
		state.refresh()
		return
	}
	reader, ok := a.service.(contracts.ResourceService)
	if !ok {
		state.LoadError = "Image unavailable. Choose a replacement or remove it."
		state.refresh()
		return
	}
	state.Loading = true
	state.refresh()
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
			defer state.refresh()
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
	if state.Dialog == nil {
		state.Dialog = ui.NewSignal(false)
	}
	p := &a.state.Settings.Appearance
	owner.Children(func() {
		type backgroundRow struct {
			path, name, effect, loadError string
			loading, adjustable           bool
			thumbnail                     *ui.Bitmap
		}
		ui.DynamicOn(func() backgroundRow {
			state.changes().Get()
			return backgroundRow{p.Background, p.BackgroundName, p.BackgroundEffect, state.LoadError, state.Loading, state.Bitmap != nil, state.Thumbnail}
		}, func(row backgroundRow) {
			meta := "No image selected"
			if row.path != "" {
				meta = row.name
				if row.loadError != "" && !row.loading {
					meta = "Image unavailable. Choose a replacement or remove it."
				}
			}
			a.settingsRow("New thread background", meta, func() {
				if row.path != "" {
					if row.adjustable {
						// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
						textButton(tr("Adjust")).Label(tr("Adjust background")).OnClick(func() {
							state.DialogPath = p.Background
							state.Draft = adjustmentFromContract(p.BackgroundAdjustment)
							state.Dialog.Set(true)
						})
					}
					textButton(tr("Replace image")).OnClick(func() { a.chooseBackground(state) })
					textButton(tr("Remove")).Label(tr("Remove background")).OnClick(func() {
						a.backgroundCommand(state, contracts.ChangeBackground{Action: contracts.RemoveBackground}, nil)
					})
				} else {
					textButton(tr("Choose image")).OnClick(func() { a.chooseBackground(state) })
				}
			}, func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if row.thumbnail != nil {
					// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Image(row.thumbnail).Fit(ui.Cover).Style(s.Width(36), s.Height(36), s.Radius(10), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(a.palette.Border))
				}
			})
			if row.path != "" {
				line()
				a.settingsRow("Background effect", backgroundEffectDescription(row.effect), func() {
					a.settingsChoice("Background effect", &p.BackgroundEffect, []settingOption{{"none", "None"}, {"dither", "Dither"}, {"ascii", "ASCII"}, {"halftone", "Halftone"}, {"scanlines", "Scanlines"}}, nil)
				})
			}
		})
		message := func() string { state.changes().Get(); return state.Error }
		ui.Show(func() bool { return message() != "" }, func() {
			ui.Text(message).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)), s.Margin(0, 16, 12, 16))
		})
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
	viewport := ui.Current().Size()
	ui.DialogBase(state.Dialog, func(back, panel ui.Element) {
		back.Style(s.Background(s.Hex("#000000").Alpha(.55)))
		panel.Key("background-adjustment").Label(tr("Adjust background")).
			Style(s.Width(func() float32 { return min(max(viewport.Get().Width-40, 1), 600) }), s.Padding(20), s.Radius(12))
		a.floatingSurface(panel, 12)
		ready := func() bool {
			state.changes().Get()
			return state.Bitmap != nil && !state.Loading && state.DialogPath == a.state.Settings.Appearance.Background
		}
		closeDialog := func() { state.Dialog.Set(false) }
		apply := func() {
			if !ready() {
				return
			}
			draft := contracts.BackgroundAdjustment{FocalX: state.Draft.FocalX, FocalY: state.Draft.FocalY, Zoom: state.Draft.Zoom}
			a.backgroundCommand(state, contracts.ChangeBackground{Action: contracts.AdjustBackground, Path: state.DialogPath, Adjustment: &draft}, closeDialog)
		}
		panel.OnShortcut(ui.Cmd, ui.KeyEnter, apply)
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text(tr("Adjust background")).Style(s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
				ui.Text(tr("Drag to reposition. Scroll or pinch to zoom.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			})
			iconButton("close", tr("Close background adjustment")).OnClick(closeDialog)
		})
		size := func() ui.Size {
			v := viewport.Get()
			w, h := design.BackgroundPreviewSize(v.Width, v.Height, float32(a.state.Settings.SidebarWidth), !a.sidebar)
			return ui.Size{Width: w, Height: h}
		}
		position := ui.NewSignal(float64(state.Draft.Zoom))
		var preview ui.Element
		var dragging bool
		var initial design.BackgroundAdjustment
		var start ui.Point
		update := func(draft design.BackgroundAdjustment) {
			state.Draft = draft
			position.Set(float64(draft.Zoom))
			preview.Repaint()
		}
		zoom := func(value, x, y float32) {
			if !ready() {
				return
			}
			w, h := state.Bitmap.Size()
			box := size()
			dragging = false
			update(design.ZoomBackground(float32(w), float32(h), ui.Rect{W: box.Width, H: box.Height}, state.Draft, value, x, y))
		}
		zoomCenter := func(value float32) {
			box := size()
			zoom(value, box.Width/2, box.Height/2)
		}
		pan := func(draft design.BackgroundAdjustment, dx, dy float32) {
			w, h := state.Bitmap.Size()
			box := size()
			update(design.PanBackground(float32(w), float32(h), ui.Rect{W: box.Width, H: box.Height}, draft, dx, dy))
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(260), s.Margin(16, 0, 0, 0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			preview = ui.Box().Key("background-preview").Style(
				s.Width(func() float32 { return size().Width + 2 }), s.Height(func() float32 { return size().Height + 2 }),
				s.Radius(12), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Background), s.Overflow(s.Clip),
			).Focusable().AutoFocus().Label(tr("Background crop preview"))
			preview.Draw(func(painter *ui.Painter, r ui.Rect) {
				inner := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
				if ready() {
					drawAdjustedBackground(painter, state.Bitmap, inner, state.Draft, 11)
				}
				if dragging {
					for _, fraction := range []float32{1.0 / 3, 2.0 / 3} {
						painter.Fill(ui.Rect{X: inner.X + inner.W*fraction, Y: inner.Y, W: 1, H: inner.H}, s.Hex("#ffffff").Alpha(.22), 0)
						painter.Fill(ui.Rect{X: inner.X, Y: inner.Y + inner.H*fraction, W: inner.W, H: 1}, s.Hex("#ffffff").Alpha(.22), 0)
					}
				}
			})
			preview.OnPointer(func(event ui.PointerEvent) {
				if event.Button != 0 {
					return
				}
				switch event.Kind {
				case ui.PointerPress:
					if ready() {
						initial, start, dragging = state.Draft, event.Window, true
						preview.Focus()
						preview.Repaint()
					}
				case ui.PointerMove:
					if dragging && ready() {
						pan(initial, event.Window.X-start.X, event.Window.Y-start.Y)
					}
				case ui.PointerRelease, ui.PointerCancel:
					dragging = false
					preview.Repaint()
				}
			}).OnScroll(func(event ui.ScrollEvent) bool {
				if !ready() {
					return false
				}
				delta := min(max(-event.DY*.0025, -2), 2)
				zoom(state.Draft.Zoom*float32(math.Exp(float64(delta))), event.X-1, event.Y-1)
				return true
			}).OnPinch(func(event ui.Pinch) {
				zoom(state.Draft.Zoom*event.Scale, event.X-1, event.Y-1)
			}).OnKey(func(event ui.KeyEvent) bool {
				if !ready() {
					return false
				}
				step := float32(8)
				if event.Mods&ui.Shift != 0 {
					step = 24
				}
				switch event.Key {
				case ui.KeyLeft:
					pan(state.Draft, step, 0)
				case ui.KeyRight:
					pan(state.Draft, -step, 0)
				case ui.KeyUp:
					pan(state.Draft, 0, step)
				case ui.KeyDown:
					pan(state.Draft, 0, -step)
				case ui.KeyEqual:
					zoomCenter(state.Draft.Zoom + .1)
				case ui.KeyMinus:
					zoomCenter(state.Draft.Zoom - .1)
				default:
					return false
				}
				return true
			})
			ui.Watch(state.changes().Get, func(_, _ uint64) { preview.Repaint() })
			preview.Children(func() {
				ui.Show(func() bool { return !ready() }, func() {
					message := func() string {
						if state.DialogPath != a.state.Settings.Appearance.Background {
							return tr("Background changed. Close and adjust the new image.")
						} else if state.LoadError != "" {
							return tr("Image unavailable. Choose a replacement or remove it.")
						}
						return tr("Preparing preview…")
					}
					ui.Text(message).Style(s.Position(s.Absolute), s.Left(12), s.Right(12),
						s.Top(func() float32 { return size().Height/2 - 8 }), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Margin(14, 0, 0, 0), s.Align(s.Center), s.Gap(12)).Children(func() {
			textButton(tr("Reset")).Label(tr("Reset background adjustment")).OnClick(func() {
				dragging = false
				update(design.DefaultBackgroundAdjustment())
			})
			ui.Spacer()
			textButton("−").Label(tr("Background zoom out")).Disabled(func() bool { return !ready() }).OnClick(func() { zoomCenter(state.Draft.Zoom - .1) })
			designsystem.StepSliderSignal(position, 1, 4, .1).Key("background-zoom").Style(s.Width(168)).
				Label(tr("Background zoom")).Disabled(func() bool { return !ready() }).OnChange(func() { zoomCenter(float32(position.Peek())) })
			ui.Text(func() string { return fmt.Sprintf(tr("%.0f%%"), position.Get()*100) }).
				Style(s.Width(52), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			textButton("+").Label(tr("Background zoom in")).Disabled(func() bool { return !ready() }).OnClick(func() { zoomCenter(state.Draft.Zoom + .1) })
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(a.palette.Border), s.Margin(18, 0, 12, 0))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Label(tr("Cancel background adjustment")).OnClick(closeDialog)
			primaryButton(tr("Apply")).Label(tr("Apply background adjustment")).Disabled(func() bool { return !ready() }).OnClick(apply)
		})
	})
}
