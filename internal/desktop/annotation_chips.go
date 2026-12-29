package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/workbench"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func (a *App) attachAnnotation(annotation contracts.Annotation) {
	if annotation.Index == 0 {
		// Unnumbered browser quotations are editable and can exceed the marker text limit.
		a.syncComposerPrompt(a.draft)
		text := annotation.Text + "\n\n"
		if a.draft != "" && !strings.HasSuffix(a.draft, "\n\n") {
			text = "\n\n" + text
		}
		a.prompt.doc.Edit(func(edit *richtext.Edit) {
			end := edit.Text().Len()
			edit.ReplaceString(end, end, text, richtext.Attributes{})
			edit.Select(edit.Text().Len(), edit.Text().Len())
		})
		a.draft = promptCanonical(a.prompt.doc.Text())
		a.prompt.raw = a.draft
		a.saveMessageDraft(a.sessionID, a.draft)
	} else {
		a.annotations = append(a.annotations, annotation.Bounded())
	}
	a.refreshStagedComposer()
	a.route = "chat"
	a.focusComposer = true
	a.publishRoute()
}

func (a *App) stagedComposerUpdates() *ui.Signal[uint64] {
	if a.stagedRevision == nil {
		a.stagedRevision = ui.NewSignal(uint64(0))
	}
	return a.stagedRevision
}

func (a *App) refreshStagedComposer() {
	if a.stagedRevision != nil {
		a.stagedRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (a *App) annotationChips() {
	ui.For(func() []contracts.Annotation {
		a.stagedComposerUpdates().Get()
		return a.annotations
	}, func(item contracts.Annotation) uint32 { return item.Index }, func(item contracts.Annotation) {
		chip := ui.Row().Style(designsystem.RowExit(), s.Padding(4, 7), s.Gap(5), s.Radius(7), s.BorderWidth(1), s.BorderColor(a.palette.Border)).
			Tooltip(item.Title + ", " + item.Element).
			DragFrom(func() any { return workbench.ElementQuote(item) }).DragLook(designsystem.DragLift()).OnDragging(a.setFileDragActive)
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
	a.refreshStagedComposer()
}
