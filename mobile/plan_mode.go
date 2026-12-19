package main

import (
	"context"
	"errors"
	"strings"

	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type mobilePlanReview struct {
	open, busy, editing, exporting *ui.Signal[bool]
	document                       *ui.Signal[contracts.PlanDocument]
	draft, path, failure           *ui.Signal[string]
	owner                          *link
}

func (a *app) mobilePlan() *mobilePlanReview {
	r := a.planReview
	if r == nil || r.owner != nil && (r.owner != a.link || a.drafting || a.screen != screenTranscript || r.document.Peek().SessionID != a.openSession) {
		a.planReview = &mobilePlanReview{
			open: ui.NewSignal(false), busy: ui.NewSignal(false), editing: ui.NewSignal(false), exporting: ui.NewSignal(false),
			document: ui.NewSignal(contracts.PlanDocument{}), draft: ui.NewSignal(""), path: ui.NewSignal("plan.md"), failure: ui.NewSignal(""),
		}
	}
	return a.planReview
}

func (a *app) planModeTrigger(k tokens) {
	r := a.mobilePlan()
	session, found := a.link.session(a.openSession)
	if !a.drafting && (!found || session.ManagedExecution() || session.Archived) {
		return
	}
	enabled := session.PlanMode
	locked := !session.CanChangePlanMode() || !a.link.connected()
	if a.drafting {
		d := &a.deviceNavigation().newChat
		enabled, locked = d.planMode, d.submitting
	}
	button := func(key, label, glyph string, blocked, active bool, press func()) {
		ink := k.Muted
		if active {
			ink = k.AccentInk
		}
		composerFooterAction(k, a.t(label)).Key(key).Style(s.NoShrink(true)).Checked(active).Disabled(func() bool { return blocked || r.busy.Get() }).
			Children(func() {
				ui.Icon(icon(glyph)).Style(s.Width(k.ComposerIcon), s.Height(k.ComposerIcon), s.TextColor(ink)).AccessHidden(true)
			}).OnClick(press)
	}
	key, glyph := "Enter plan mode", "checklist"
	if enabled {
		key, glyph = "Exit plan mode", "pen-new-square"
	}
	button("composer-plan-mode", key, glyph, locked, enabled, func() {
		if a.drafting {
			d := &a.deviceNavigation().newChat
			d.planMode = !enabled
			d.position.composerChanged()
			return
		}
		a.planAction(func(ctx context.Context, service contracts.PlanService) error {
			return service.SetPlanMode(ctx, session.ID, !enabled)
		}, nil)
	})
	if !a.drafting && session.PlanID != "" {
		button("composer-plan-review", "Review plan", "document", !a.link.connected(), session.PlanMode, func() {
			var doc contracts.PlanDocument
			a.planAction(func(ctx context.Context, service contracts.PlanService) error {
				var err error
				doc, err = service.ReadPlan(ctx, session.ID)
				return err
			}, func() {
				r.owner = a.link
				r.document.Set(doc)
				r.draft.Set(doc.Markdown)
				r.path.Set("plan.md")
				r.editing.Set(false)
				r.exporting.Set(false)
				r.open.Set(true)
			})
		})
	}
}

func (a *app) planAction(work func(context.Context, contracts.PlanService) error, commit func()) {
	r := a.mobilePlan()
	if r.busy.Peek() {
		return
	}
	l, id := a.link, a.openSession
	l.mu.Lock()
	client, ctx := l.client, l.conn
	l.mu.Unlock()
	if client == nil || ctx == nil || ctx.Err() != nil {
		a.notice = a.t("Not connected to a host.")
		a.repaint()
		return
	}
	r.busy.Set(true)
	r.failure.Set("")
	a.notice = ""
	a.deviceWork(func() {
		err := work(ctx, client)
		a.update(func() {
			r.busy.Set(false)
			if a.planReview != r || a.link != l || a.openSession != id || a.screen != screenTranscript || a.drafting || ctx.Err() != nil {
				return
			}
			if err != nil {
				message := a.describe(err)
				if errors.Is(err, contracts.ErrPlanChanged) {
					message = a.t("The plan changed. Reopen it to review the latest version.")
				}
				if r.open.Peek() {
					r.failure.Set(message)
				} else {
					a.notice = message
				}
				return
			}
			if commit != nil {
				commit()
			}
		})
	})
}

func (a *app) saveMobilePlan() {
	r := a.mobilePlan()
	doc := r.document.Peek()
	edit := contracts.PlanEdit{SessionID: doc.SessionID, PlanID: doc.ID, Markdown: r.draft.Peek()}
	var saved contracts.PlanDocument
	a.planAction(func(ctx context.Context, service contracts.PlanService) error {
		var err error
		saved, err = service.SavePlan(ctx, edit)
		return err
	}, func() {
		r.document.Set(saved)
		r.draft.Set(saved.Markdown)
		r.editing.Set(false)
	})
}

func (a *app) exportMobilePlan() {
	r := a.mobilePlan()
	doc := r.document.Peek()
	export := contracts.PlanExport{SessionID: doc.SessionID, PlanID: doc.ID, RelativePath: r.path.Peek()}
	var path string
	a.planAction(func(ctx context.Context, service contracts.PlanService) error {
		var err error
		path, err = service.ExportPlan(ctx, export)
		return err
	}, func() {
		r.exporting.Set(false)
		a.notice = a.t("Plan saved") + " — " + path
		r.open.Set(false)
	})
}

func (a *app) confirmMobilePlan() {
	r := a.mobilePlan()
	doc := r.document.Peek()
	if doc.Markdown != r.draft.Peek() {
		return
	}
	a.planAction(func(ctx context.Context, service contracts.PlanService) error {
		return service.ConfirmPlan(ctx, doc.SessionID, doc.ID)
	}, func() { r.open.Set(false) })
}

func (a *app) mobilePlanSheet(k tokens) {
	r := a.mobilePlan()
	title := a.t("Review plan")
	dirty := func() bool { return r.document.Get().Markdown != r.draft.Get() }
	editable := func() bool {
		a.hostRevision.Get()
		session, ok := a.link.session(a.openSession)
		return ok && session.PlanMode && session.CanChangePlanMode()
	}
	phoneBottomSheet(k, r.open, title, func() {
		phoneBar(k, barOptions{
			Title: title,
			Leading: func() {
				barIconBase(k, "close", a.t("Close"), false).Key("plan-close").Disabled(r.busy.Get).OnClick(func() { r.open.Set(false) })
			},
			Trailing: func() {
				ui.Show(func() bool { return editable() && !r.exporting.Get() }, func() {
					ui.DynamicOn(r.editing.Get, func(editing bool) {
						key, glyph := "Edit plan", "pen"
						if editing {
							key, glyph = "Preview", "document"
						}
						barIconBase(k, glyph, a.t(key), false).Key("plan-edit").Disabled(r.busy.Get).OnClick(func() { r.editing.Set(!editing) })
					})
				})
			},
		})
		ui.ScrollView().Key("plan-body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(k.PagePadding), s.Gap(k.GapSmall)).Children(func() {
				ui.DynamicOn(r.exporting.Get, func(exporting bool) {
					if exporting {
						card(k, func() {
							cardFieldSignal(k, a.t("Markdown path in project"), "", r.path, "plan.md", false, nil).Key("plan-export-path").Disabled(r.busy.Get)
						})
						return
					}
					ui.DynamicOn(r.editing.Get, func(editing bool) {
						if editing {
							ui.TextArea(r.draft).Key("plan-editor").Label(a.t("Edit plan")).Style(s.Width(s.Fill), s.Height(k.RowHeight*5)).Disabled(r.busy.Get)
							return
						}
						assistantMessage(k, r.draft.Peek(), false, a.openLoopbackPreview, a.openTranscriptHostFile, a.transcriptImageLoader()).Key("plan-preview")
					})
					ui.Text(func() string { return r.document.Get().Path }).Key("plan-path").Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(k.Muted), s.FontSize(k.Caption)).Selectable()
				})
			})
		})
		ui.DynamicOn(r.failure.Get, func(message string) {
			if message != "" {
				cardNote(k, message, k.Danger)
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(k.PagePadding), s.Align(s.Center), s.Gap(k.GapSmall), s.NoShrink(true)).Children(func() {
			ui.DynamicOn(r.exporting.Get, func(exporting bool) {
				if exporting {
					actionButton(k, actionOptions{Label: a.t("Cancel"), OnClick: func() { r.exporting.Set(false); r.failure.Set("") }}).Key("plan-export-cancel").Disabled(r.busy.Get)
					ui.Spacer().Style(s.Grow(1))
					actionButton(k, actionOptions{Label: a.t("Save as file"), Primary: true, OnClick: a.exportMobilePlan}).Key("plan-export-save").Disabled(func() bool { return r.busy.Get() || strings.TrimSpace(r.path.Get()) == "" })
					return
				}
				if session, ok := a.link.session(a.openSession); ok && session.ProjectID != "" {
					barIconBase(k, "document-add", a.t("Save to project"), false).Key("plan-export").Disabled(func() bool { return r.busy.Get() || dirty() }).OnClick(func() { r.exporting.Set(true); r.failure.Set("") })
				}
				ui.Spacer().Style(s.Grow(1))
				ui.Show(editable, func() {
					ui.DynamicOn(dirty, func(changed bool) {
						if changed {
							actionButton(k, actionOptions{Label: a.t("Save plan"), Primary: true, OnClick: a.saveMobilePlan}).Key("plan-save").Disabled(func() bool { return r.busy.Get() || strings.TrimSpace(r.draft.Get()) == "" })
							return
						}
						actionButton(k, actionOptions{Label: a.t("Confirm and run"), Primary: true, OnClick: a.confirmMobilePlan}).Key("plan-confirm").Disabled(r.busy.Get)
					})
				})
			})
		})
	})
	ui.Watch(r.open.Get, func(open, _ bool) {
		if !open {
			r.owner = nil
			r.document.Set(contracts.PlanDocument{})
			r.draft.Set("")
		}
	})
}
