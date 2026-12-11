package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) attachAnnotation(annotation contracts.Annotation) {
	annotation = annotation.Bounded()
	a.annotations = append(a.annotations, annotation)
	a.refreshAnnotationChips()
	a.route = "chat"
	a.focusComposer = true
}
func (a *App) annotationUpdates() *ui.Signal[uint64] {
	if a.annotationRevision == nil {
		a.annotationRevision = ui.NewSignal(uint64(0))
	}
	return a.annotationRevision
}

func (a *App) refreshAnnotationChips() {
	if a.annotationRevision != nil {
		a.annotationRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (a *App) annotationChips() {
	ui.For(func() []contracts.Annotation {
		a.annotationUpdates().Get()
		return a.annotations
	}, func(item contracts.Annotation) uint32 { return item.Index }, func(item contracts.Annotation) {
		chip := ui.Row().Style(s.Padding(4, 7), s.Gap(5), s.Radius(7), s.BorderWidth(1), s.BorderColor(a.palette.Border)).
			Tooltip(item.Title + ", " + item.Element)
		leave := func() {
			if a.hoveredAnnotation == item.Index {
				a.workspace.FocusAnnotation(0)
				a.hoveredAnnotation = 0
			}
		}
		chip.OnHover(func(in bool) {
			if in {
				a.hoveredAnnotation = item.Index
				a.workspace.FocusAnnotation(item.Index)
			} else {
				leave()
			}
		})
		ui.OnCleanup(leave)
		chip.Children(func() {
			icon("cursor-square", 13)
			ui.Text(a.annotationLabel(item.Index)).Style(s.FontSize(design.TextSize(design.TextSmall)))
			chipDismissButton(tr("Remove ") + a.annotationLabel(item.Index)).OnClick(func() {
				for i, current := range a.annotations {
					if current.Index == item.Index {
						a.removeAnnotation(i)
						return
					}
				}
			})
		})
	})
}

func (a *App) removeAnnotation(index int) {
	if index < 0 || index >= len(a.annotations) {
		return
	}
	a.annotations = append(a.annotations[:index], a.annotations[index+1:]...)
	indices := make([]uint32, 0, len(a.annotations))
	for _, annotation := range a.annotations {
		indices = append(indices, annotation.Index)
	}
	a.workspace.KeepAnnotations(indices)
	a.refreshAnnotationChips()
}
