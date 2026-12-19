package desktop

import (
	"crypto/rand"
	"errors"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"gcode/internal/session/tree"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type sessionTreeDialogState struct {
	visible, busy     *ui.Signal[bool]
	selected, failure *ui.Signal[string]
	contents          *ui.Signal[*sessionTreeContents]
	generation        uint64
}

type sessionTreeContents struct {
	session contracts.Session
	rows    []tree.Row
	leaf    string
	fork    tree.Fork
}

func (a *App) treeDialogState() *sessionTreeDialogState {
	d := &a.sessionTree
	if d.visible == nil {
		d.visible = ui.NewSignal(false)
		d.busy = ui.NewSignal(false)
		d.selected = ui.NewSignal("")
		d.failure = ui.NewSignal("")
		d.contents = ui.NewSignal[*sessionTreeContents](nil)
	}
	return d
}

func (a *App) sessionTreeMenuItem(menu *ui.Menu, session contracts.Session) {
	if !session.TopLevel() {
		return
	}
	menu.Item(tr("Conversation tree")).Icon(sidebarSessionMenuIcons["clock-circle"]).OnClick(func() { a.openSessionTree(session) })
}

func (a *App) openSessionTree(session contracts.Session) {
	service, ok := a.service.(tree.Service)
	if !ok {
		a.setError(a.t("Conversation tree unavailable"))
		return
	}
	d := a.treeDialogState()
	d.generation++
	generation, ctx := d.generation, a.ctx
	d.busy.Set(true)
	d.failure.Set("")
	d.contents.Set(nil)
	d.selected.Set("")
	d.visible.Set(true)
	a.backgroundTask(func() func() {
		view, err := service.SessionTree(ctx, session.ID)
		content := &sessionTreeContents{session: session, rows: view.Rows(), leaf: view.LeafID}
		return func() {
			if generation != d.generation || !d.visible.Peek() {
				return
			}
			d.busy.Set(false)
			if err != nil {
				d.failure.Set(err.Error())
			}
			d.selected.Set(view.LeafID)
			d.contents.Set(content)
		}
	})
}

func (a *App) sessionTreeDialog() {
	d := a.treeDialogState()
	ui.Watch(d.visible.Get, func(open, _ bool) {
		if !open {
			d.generation++
			d.contents.Set(nil)
			d.selected.Set("")
			d.busy.Set(false)
		}
	})
	a.drawSettingsDialogContent("session-tree-dialog", func() string { return tr("Conversation tree") }, d.visible, 680, d.busy.Get, d.failure.Get, func() {
		ui.DynamicOn(d.contents.Get, func(content *sessionTreeContents) {
			if content == nil {
				ui.Spinner().Label(tr("Loading"))
				return
			}
			if len(content.rows) == 0 {
				if d.failure.Peek() != "" {
					textButton(tr("Retry")).Key("session-tree-retry").OnClick(func() { a.openSessionTree(content.session) })
					return
				}
				ui.Text(tr("No messages yet")).Role(ui.RoleStatus)
				return
			}
			a.sessionTreeRows(d, content)
		})
	}, func() {
		ui.DynamicOn(d.contents.Get, func(content *sessionTreeContents) {
			if content == nil || len(content.rows) == 0 {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(design.Controls().ButtonGap), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				if !content.session.Archived {
					if a.sessionID == content.session.ID {
						iconButton("chat-round-line", tr("Side chat")).Key("session-tree-side").Disabled(d.busy.Get).OnClick(func() { a.chooseTreeNode(content, true, true) })
					}
					iconButton("git-branch", tr("Branch from here")).Key("session-tree-fork").Disabled(d.busy.Get).OnClick(func() { a.chooseTreeNode(content, true, false) })
				}
				primaryButton(tr("Switch to this message")).Key("session-tree-switch").Disabled(func() bool { return d.busy.Get() || d.selected.Get() == content.leaf || d.selected.Get() == "" }).OnClick(func() { a.chooseTreeNode(content, false, false) })
			})
		})
	})
}

func (a *App) sessionTreeRows(d *sessionTreeDialogState, content *sessionTreeContents) {
	viewport := ui.Current().Size()
	label := func(row tree.Row) string {
		role := tr("Agent")
		if row.Role == "user" {
			role = tr("You")
		}
		if row.ID == content.leaf {
			role = tr("Current message") + " · " + role
		}
		if row.Text != "" {
			return role + " · " + row.Text
		}
		return role
	}
	list := ui.List(content.rows, func(row tree.Row) string { return row.ID }, func(row tree.Row, native ui.ListRow) {
		indent := float32(min(5, row.Depth)) * design.Controls().ButtonGap
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 0, indent)).Children(func() {
			button := designsystem.ResultRow(designsystem.ProjectPickerResultRow, 0, native.Selected, paletteSelection(a.palette.Dark), a.palette.Hover).
				Key("session-tree-node:" + row.ID).Label(label(row)).Disabled(d.busy.Get).OnClick(func() { d.selected.Set(row.ID) })
			button.Children(func() {
				if row.Branch {
					icon("git-branch", design.Controls().IconSize)
				}
				who := tr("Agent")
				if row.Role == "user" {
					who = tr("You")
				}
				color := a.palette.Muted
				if row.OnPath {
					color = a.palette.Accent
				}
				normal := func() bool { return !native.Selected() }
				ui.Text(who).Style(s.SingleLine(true), s.When(normal, s.TextColor(a.palette.Readable(color))), s.NoShrink(true))
				ui.Text(row.Text).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				if row.ID == content.leaf {
					icon("check", design.Controls().IconSize)
				}
				if !row.CreatedAt.IsZero() {
					ui.Show(func() bool { return viewport.Get().Width > 540 }, func() {
						ui.Text(row.CreatedAt.Local().Format("01-02 15:04")).Style(s.When(normal, s.TextColor(a.palette.Readable(a.palette.Muted))), s.SingleLine(true))
					})
				}
			})
		})
	}).Select(d.selected).RowLabel(label)
	list.Label(tr("Conversation tree")).Key("session-tree-rows").Style(s.Width(s.Fill), s.Height(func() float32 {
		spec := design.ResultRow()
		height := max(spec.Height, design.TextSize(design.TextBase)*1.5+2*spec.PaddingY)
		return min(viewport.Get().Height*0.55, height*float32(len(content.rows)))
	}))
	if i := slices.IndexFunc(content.rows, func(row tree.Row) bool { return row.ID == content.leaf }); i >= 0 {
		list.ScrollTo(i, s.Center)
	}
}

func (a *App) chooseTreeNode(content *sessionTreeContents, fork, side bool) {
	d := a.treeDialogState()
	if d.busy.Peek() || d.contents.Peek() != content || !d.visible.Peek() {
		return
	}
	core, ctx := a.service, a.ctx
	service, ok := core.(tree.Service)
	if !ok {
		d.failure.Set(a.t("Conversation tree unavailable"))
		return
	}
	sessionID, nodeID := content.session.ID, d.selected.Peek()
	if nodeID == "" {
		return
	}
	if fork && (content.fork.NodeID != nodeID || content.fork.SideChat != side) {
		title := i18n.In(a.state.Settings.General.Language, "Branch of %s", content.session.Title)
		if side {
			title = a.t("Side chat")
		}
		content.fork = tree.Fork{SessionID: sessionID, NodeID: nodeID, Title: title, SideChat: side, RequestID: "branch:" + rand.Text()}
	}
	request, generation := content.fork, d.generation
	scope, version := a.captureSessionScope()
	d.busy.Set(true)
	d.failure.Set("")
	a.backgroundTask(func() func() {
		target := sessionID
		var err error
		if fork {
			target, err = service.ForkSessionNode(ctx, request)
		} else {
			err = service.SwitchSessionNode(ctx, sessionID, nodeID)
		}
		var snapshot contracts.Snapshot
		if err == nil {
			snapshot, err = core.Snapshot(ctx, scope...)
		}
		return func() {
			if generation != d.generation || !d.visible.Peek() {
				return
			}
			d.busy.Set(false)
			if !a.sessionGenerationCurrent(version, scope) {
				d.visible.Set(false)
				return
			}
			if err != nil {
				message := err.Error()
				if errors.Is(err, tree.ErrBusy) {
					message = a.t("Finish the current task before switching messages.")
				}
				d.failure.Set(message)
				return
			}
			if snapshot.Revision >= a.state.Revision {
				a.apply(snapshot)
			}
			d.visible.Set(false)
			for _, session := range a.state.Sessions {
				if session.ID == target {
					a.openRelatedSession(session)
					return
				}
			}
			a.setError(a.t("The new conversation is no longer available."))
		}
	})
}
