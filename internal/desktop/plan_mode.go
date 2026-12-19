package desktop

import (
	"errors"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type planReview struct {
	owner                          *composerController
	service                        contracts.PlanService
	open, busy, editing, exporting *ui.Signal[bool]
	document                       *ui.Signal[contracts.PlanDocument]
	draft, path, failure           *ui.Signal[string]
}

func (a *composerController) planModeTrigger() {
	service, ok := a.service.(contracts.PlanService)
	if !ok {
		return
	}
	r := &planReview{
		owner: a, service: service, open: ui.NewSignal(false), busy: ui.NewSignal(false), editing: ui.NewSignal(false), exporting: ui.NewSignal(false),
		document: ui.NewSignal(contracts.PlanDocument{}), draft: ui.NewSignal(""), path: ui.NewSignal("plan.md"), failure: ui.NewSignal(""),
	}
	type mode struct{ enabled, available, locked bool }
	modeState := ui.NewMemo(func() mode {
		a.transcriptUpdates().Get()
		if a.sessionID == "" {
			return mode{enabled: a.composerControls.planDraft, locked: a.App.pendingNew}
		}
		s := a.currentSession()
		return mode{enabled: s.PlanMode, available: s.PlanID != "", locked: !s.CanChangePlanMode()}
	})
	prefix := "composer-"
	if a.side != nil {
		prefix = "side-" + a.sessionID + "-"
	}
	ui.DynamicOn(modeState.Get, func(state mode) {
		key, glyph, variant := "Enter plan mode", "checklist", designsystem.ButtonPlain
		if state.enabled {
			key, glyph, variant = "Exit plan mode", "pen-new-square", designsystem.ButtonSecondary
		}
		controlIconButtonVariant(a.controlLabel(key), variant).Key(prefix + "plan-mode").Checked(state.enabled).
			Disabled(func() bool { return state.locked || r.busy.Get() }).
			Children(func() { icon(glyph, design.Controls().IconSize) }).OnClick(func() {
			if a.sessionID == "" {
				a.composerControls.planDraft = !state.enabled
				a.publishTranscriptUpdates()
				return
			}
			r.run(true, func() error { return service.SetPlanMode(a.ctx, a.sessionID, !state.enabled) }, nil)
		})
		if state.available {
			variant := designsystem.ButtonPlain
			if state.enabled {
				variant = designsystem.ButtonPrimary
			}
			controlIconButtonVariant(a.controlLabel("Review plan"), variant).Key(prefix + "plan-review").Disabled(r.busy.Get).
				Children(func() { icon("document", design.Controls().IconSize) }).OnClick(r.read)
		}
	})
	r.dialog(prefix)
}

func (r *planReview) run(refresh bool, work func() error, commit func()) {
	a := r.owner
	if r.busy.Peek() || a.closed {
		return
	}
	r.busy.Set(true)
	r.failure.Set("")
	scope, generation := a.captureSessionScope()
	a.backgroundTask(func() func() {
		err := work()
		var snapshot contracts.Snapshot
		var refreshErr error
		if refresh && err == nil {
			snapshot, refreshErr = a.service.Snapshot(a.ctx, scope...)
		}
		return func() {
			r.busy.Set(false)
			if !a.sessionGenerationCurrent(generation, scope) {
				return
			}
			if err != nil {
				message := err.Error()
				if errors.Is(err, contracts.ErrPlanChanged) {
					message = a.t("The plan changed. Reopen it to review the latest version.")
				}
				if r.open.Peek() {
					r.failure.Set(message)
				} else {
					a.notification(toastError, message)
				}
				return
			}
			if refresh && refreshErr == nil {
				a.apply(snapshot)
			}
			if commit != nil {
				commit()
			}
			if refreshErr != nil {
				a.notification(toastError, refreshErr.Error())
			}
		}
	})
}

func (r *planReview) read() {
	a := r.owner
	var doc contracts.PlanDocument
	r.run(false, func() error {
		var err error
		doc, err = r.service.ReadPlan(a.ctx, a.sessionID)
		return err
	}, func() {
		r.document.Set(doc)
		r.draft.Set(doc.Markdown)
		r.editing.Set(false)
		r.exporting.Set(false)
		r.path.Set("plan.md")
		r.open.Set(true)
	})
}

func (r *planReview) save() {
	a := r.owner
	edit := contracts.PlanEdit{SessionID: a.sessionID, PlanID: r.document.Peek().ID, Markdown: r.draft.Peek()}
	var saved contracts.PlanDocument
	r.run(true, func() error {
		var err error
		saved, err = r.service.SavePlan(a.ctx, edit)
		return err
	}, func() {
		r.document.Set(saved)
		r.draft.Set(saved.Markdown)
		r.editing.Set(false)
	})
}

func (r *planReview) export() {
	a := r.owner
	export := contracts.PlanExport{SessionID: a.sessionID, PlanID: r.document.Peek().ID, RelativePath: r.path.Peek()}
	var path string
	r.run(false, func() error {
		var err error
		path, err = r.service.ExportPlan(a.ctx, export)
		return err
	}, func() {
		r.exporting.Set(false)
		a.notification(toastSuccess, a.t("Plan saved")+" — "+path)
	})
}

func (r *planReview) confirm() {
	a := r.owner
	doc := r.document.Peek()
	if doc.Markdown != r.draft.Peek() {
		return
	}
	r.run(true, func() error { return r.service.ConfirmPlan(a.ctx, a.sessionID, doc.ID) }, func() { r.open.Set(false) })
}

func (r *planReview) dialog(prefix string) {
	a := r.owner
	dirty := func() bool { return r.draft.Get() != r.document.Get().Markdown }
	canEdit := func() bool {
		a.transcriptUpdates().Get()
		session := a.currentSession()
		return session.PlanMode && session.CanChangePlanMode()
	}
	a.drawSettingsDialogContent(prefix+"plan-dialog", func() string { return a.t("Review plan") }, r.open, 780, r.busy.Get, r.failure.Get, func() {
		ui.Show(func() bool { return !r.exporting.Get() }, func() {
			ui.DynamicOn(r.editing.Get, func(editing bool) {
				if editing {
					designsystem.TextAreaSignal(r.draft).Key("plan-editor").Label(a.t("Edit plan")).Style(style.Width(style.Fill), style.Height(310)).Disabled(r.busy.Get).AutoFocus()
					return
				}
				ui.Column().Key("plan-preview").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
					markdown.View(r.draft.Peek(), a.transcriptOptions(a.sessionID, false))
				})
			})
			path := func() string { return r.document.Get().Path }
			ui.Text(path).Key("plan-path").Tooltip(path).Style(style.Width(style.Fill), style.SingleLine(true), style.TextColor(style.Palette.TextMuted)).Selectable()
		})
		ui.Show(r.exporting.Get, func() {
			ui.Text(a.t("Markdown path in project"))
			designsystem.TextInputSignal(r.path).Element.Key("plan-export-path").Label(a.t("Markdown path in project")).Style(style.Width(style.Fill)).Disabled(r.busy.Get).AutoFocus()
		})
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.DynamicOn(r.exporting.Get, func(exporting bool) {
				if exporting {
					textButton(a.t("Cancel")).Key("plan-cancel-export").Disabled(r.busy.Get).OnClick(func() { r.exporting.Set(false); r.failure.Set("") })
					ui.Spacer().Style(style.Grow(1))
					primaryButton(a.t("Save as file")).Key("plan-export-save").Disabled(func() bool { return r.busy.Get() || strings.TrimSpace(r.path.Get()) == "" }).OnClick(r.export)
					return
				}
				ui.Show(canEdit, func() {
					ui.DynamicOn(r.editing.Get, func(editing bool) {
						label := "Edit"
						if editing {
							label = "Preview"
						}
						textButton(a.t(label)).Key("plan-edit").Disabled(r.busy.Get).OnClick(func() { r.editing.Set(!editing) })
					})
				})
				if a.currentSession().ProjectID != "" {
					textButton(a.t("Save to project")).Key("plan-export").Disabled(func() bool { return r.busy.Get() || dirty() }).OnClick(func() { r.exporting.Set(true); r.failure.Set("") })
				}
				ui.Spacer().Style(style.Grow(1))
				ui.Show(canEdit, func() {
					ui.DynamicOn(dirty, func(changed bool) {
						if changed {
							primaryButton(a.t("Save plan")).Key("plan-save").Disabled(func() bool { return r.busy.Get() || strings.TrimSpace(r.draft.Get()) == "" }).OnClick(r.save)
							return
						}
						buttonWithIcon(a.t("Confirm and run"), "action-play", designsystem.ButtonPrimary).Key("plan-confirm").Disabled(r.busy.Get).OnClick(r.confirm)
					})
				})
			})
		})
	})
}
