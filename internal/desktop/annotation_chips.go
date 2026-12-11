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
	a.route = "chat"
	a.focusComposer = true
}
func (a *App) annotationChips() {
	hovered := uint32(0)
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i, annotation := range a.annotations {
		index, item := i, annotation
		// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		chip := ui.Row().Style(s.Padding(4, 7), s.Gap(5), s.Radius(7), s.BorderWidth(1), s.BorderColor(a.palette.Border)).Tooltip(item.Title + ", " + item.Element)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if chip.Hovered() {
			hovered = item.Index
		}
		chip.Children(func() {
			icon("cursor-square", 13)
			ui.Text(a.annotationLabel(item.Index)).Style(s.FontSize(design.TextSize(design.TextSmall)))
			chipDismissButton(tr("Remove ") + a.annotationLabel(item.Index)).OnClick(func() { a.removeAnnotation(index) })
		})
	}
	// The framework polls for the pointer, so the chip under it is read each
	// frame: the workspace follows the annotation it names, and drops the
	// focus when no chip is under the pointer.
	if hovered != a.hoveredAnnotation {
		if hovered != 0 {
			a.workspace.FocusAnnotation(hovered)
		} else {
			a.workspace.FocusAnnotation(0)
		}
		a.hoveredAnnotation = hovered
	}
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
}
