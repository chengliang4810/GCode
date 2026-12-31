package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"math"
)

const (
	minConversationWidth = 560
	maxConversationWidth = 1200
)

func (a *App) conversationWidthPreview() *ui.Signal[float32] {
	if a.widthPreview == nil {
		a.widthPreview = ui.NewSignal(float32(0))
	}
	return a.widthPreview
}

func (a *App) conversationWidthGrips(prefix string, size func() ui.Size, reserve func() float32) {
	preview := a.conversationWidthPreview()
	room := func() float32 { return size().Width - reserve() }
	// Keep both handles inside the content margins, away from the pane scrollbar and split seam.
	const margins = 64
	limit := func() float32 {
		return max(minConversationWidth, min(maxConversationWidth, float32(math.Floor(float64(room()-margins)))))
	}
	width := func() float32 { return min(a.composerTranscriptWidth(), limit()) }
	commit := func(v float32) {
		preview.Set(0)
		if v == 0 || float64(v) == a.state.Settings.Appearance.TranscriptWidth {
			return
		}
		a.state.Settings.Appearance.TranscriptWidth = float64(v)
		a.saveSettings()
	}
	for _, side := range []float32{-1, 1} {
		key := "width-left"
		if side > 0 {
			key = "width-right"
		}
		grip := designsystem.WidthGrip(prefix+key, tr("Conversation width"), a.palette)
		grip.Style(s.Position(s.Absolute),
			s.Left(func() float32 { return (room() + side*(width()+16) - design.WorkspaceHandleHit) / 2 }),
			s.Top(func() float32 { return (size().Height - design.WorkspaceHandleLength) / 2 }),
		).Hidden(func() bool {
			return room()-a.composerTranscriptWidth() < margins || room() <= minConversationWidth+margins || size().Height < design.WorkspaceHandleLength*2 || a.seamPayloadActive()
		})
		grip.Range(minConversationWidth, maxConversationWidth, func() float64 { return float64(width()) })
		clamp := func(w float32) float32 {
			return min(limit(), max(minConversationWidth, float32(math.Round(float64(w)))))
		}
		var held bool
		var x, start float32
		cancel := func() {
			if held {
				held = false
				preview.Set(0)
			}
		}
		ui.OnCleanup(cancel)
		grip.OnPointer(func(e ui.PointerEvent) {
			switch e.Kind {
			case ui.PointerPress:
				if e.Button != 0 {
					return
				}
				if e.Clicks == 2 {
					commit(contracts.DefaultTranscriptWidth)
					return
				}
				held, x, start = true, e.Window.X, width()
			case ui.PointerMove:
				if held {
					preview.Set(clamp(start + 2*side*(e.Window.X-x)))
				}
			case ui.PointerRelease:
				if held {
					held = false
					commit(preview.Peek())
				}
			case ui.PointerCancel:
				cancel()
			}
		}).OnKey(func(e ui.KeyEvent) bool {
			if e.Mods != 0 {
				return false
			}
			switch e.Key {
			case ui.KeyEscape:
				if !held {
					return false
				}
				cancel()
			case ui.KeyLeft:
				commit(clamp(width() - 16*side))
			case ui.KeyRight:
				commit(clamp(width() + 16*side))
			case ui.KeyHome:
				commit(contracts.DefaultTranscriptWidth)
			default:
				return false
			}
			return true
		})
	}
}
