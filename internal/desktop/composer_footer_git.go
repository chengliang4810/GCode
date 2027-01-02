package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type composerFooterGitState struct {
	Scope                  contracts.RepoRefScope
	Kind                   contracts.CheckoutKind
	Branch, Query          string
	RefOpen                bool
	refVisible             *ui.Signal[bool]
	refRevision            *ui.Signal[uint64]
	Requested              bool
	RefLoading             bool
	RefreshQueued          bool
	RefLoadBaseline        uint64
	RefReadyGeneration     uint64
	CursorRef, PendingRef  string
	Sequence               uint64
	Switching, SwitchError string
	RefError               string
	SwitchBaseline         uint64
	Cursor                 int
	HeldRef                *contracts.RepoRef
	Kinds                  map[string]contracts.CheckoutKind
}

func (f *composerFooterGitState) setRefOpen(open bool) {
	f.RefOpen = open
	if f.refVisible != nil {
		f.refVisible.Set(open)
	}
}

func (f *composerFooterGitState) refreshRefView() {
	if f.refRevision != nil {
		f.refRevision.Set(f.refRevision.Peek() + 1)
	}
}

func (a *App) pickComposerDevice(id string) {
	a.deviceID = id
	a.restoreModelSelection()
	a.deviceMenuSignal().Set(false)
	a.footerGit.refreshRefView()
	a.publishTranscriptUpdates()
}

func (a *App) footerGitProject() (contracts.Project, bool) {
	id := a.projectID
	if session := a.currentSession(); session.ID != "" {
		id = session.ProjectID
	}
	return a.footerProjectByID(id)
}

func (a *App) footerProjectByID(id string) (contracts.Project, bool) {
	for _, project := range a.state.Projects {
		if project.ID == id {
			return project, true
		}
	}
	return contracts.Project{}, false
}

func (a *App) syncComposerFooterGit() (contracts.Project, contracts.RepoRefs, bool) {
	project, found := a.footerGitProject()
	f := &a.footerGit
	target := project.DeviceID
	if target == "" {
		target = "local"
	}
	scope := contracts.RepoRefScope{ProjectID: project.ID, TargetID: target, RepoPath: project.Path}
	if f.Scope != scope {
		if previous := f.selectedRef(a.state.RepoRefs[f.Scope.Key()]); previous != nil {
			copy := *previous
			f.HeldRef = &copy
		}
		if f.Kinds == nil {
			f.Kinds = make(map[string]contracts.CheckoutKind)
		}
		if f.Scope.Valid() {
			f.Kinds[f.Scope.Key()] = f.Kind
		}
		f.Scope, f.Branch, f.Query, f.Switching, f.SwitchError = scope, "", "", "", ""
		f.RefError = ""
		f.RefLoading, f.RefreshQueued = false, false
		f.RefReadyGeneration = 0
		f.CursorRef, f.PendingRef = "", ""
		f.setRefOpen(false)
		f.Requested, f.Cursor = false, 0
		f.Sequence++
		f.Kind = f.Kinds[scope.Key()]
		if f.Kind == "" {
			f.Kind = contracts.CheckoutCurrent
		}
	}
	resource := a.state.RepoRefs[scope.Key()]
	if f.RefLoading && resource.Generation > f.RefLoadBaseline {
		f.RefLoading = false
	}
	if resource.State == contracts.LoadReady && resource.Generation != f.RefReadyGeneration {
		f.RefReadyGeneration = resource.Generation
		if f.RefOpen {
			f.Cursor = 0
			for i, row := range footerFilteredRefs(resource, f.Query) {
				if f.Branch != "" && row.Name == f.Branch || f.Branch == "" && row.Current {
					f.Cursor = min(i, 299)
					break
				}
			}
			for i, row := range footerFilteredRefs(resource, f.Query) {
				if row.Name == f.CursorRef {
					f.Cursor = min(i, 299)
					break
				}
			}
		}
	}
	if f.Switching != "" && resource.Generation > f.SwitchBaseline && resource.Switching == "" && resource.State != "" {
		if resource.SwitchError != "" {
			f.SwitchError = resource.SwitchError
			f.setRefOpen(true)
		} else {
			f.Branch = f.Switching
			f.setRefOpen(false)
		}
		f.Switching = ""
	}
	if f.RefreshQueued && !f.RefLoading && resource.State != contracts.LoadLoading && resource.Switching == "" && f.Switching == "" {
		f.RefreshQueued = false
		if found && project.GitDetected && a.sessionID == "" && (f.RefOpen || f.PendingRef != "") {
			a.requestFooterRefs(resource)
		}
	}
	if f.PendingRef != "" && !f.RefLoading && resource.State != contracts.LoadLoading {
		name := f.PendingRef
		f.PendingRef = ""
		if found && project.GitDetected && a.sessionID == "" {
			matched := false
			for _, row := range resource.Rows {
				if row.Name == name {
					matched = true
					a.pickComposerFooterRef(row)
					break
				}
			}
			if !matched {
				f.SwitchError = a.t("Selected ref is no longer available. Choose another ref.")
			}
		}
	}
	return project, resource, found && project.GitDetected
}

func (f *composerFooterGitState) selectedRef(resource contracts.RepoRefs) *contracts.RepoRef {
	for _, row := range resource.Rows {
		if f.Branch != "" && row.Name == f.Branch || f.Branch == "" && row.Current {
			copy := row
			return &copy
		}
	}
	return nil
}

func (f *composerFooterGitState) displayRef(resource contracts.RepoRefs) *contracts.RepoRef {
	if row := f.selectedRef(resource); row != nil {
		return row
	}
	if resource.State == "" || resource.State == contracts.LoadLoading {
		return f.HeldRef
	}
	return nil
}

func (a *App) ensureComposerFooterRefs(force bool) {
	defer a.footerGit.refreshRefView()
	_, resource, git := a.syncComposerFooterGit()
	f := &a.footerGit
	if !git || a.currentSession().ID != "" {
		return
	}
	if f.RefLoading || resource.State == contracts.LoadLoading || resource.Switching != "" || f.Switching != "" {
		f.Requested = true
		f.RefreshQueued = f.RefreshQueued || force
		return
	}
	if !force && f.Requested {
		return
	}
	if force {
		if selected := f.selectedRef(resource); selected != nil {
			copy := *selected
			f.HeldRef = &copy
		}
	}
	a.requestFooterRefs(resource)
	a.syncComposerFooterGit()
}

func (a *App) requestFooterRefs(resource contracts.RepoRefs) {
	f := &a.footerGit
	f.Requested = true
	f.RefLoading, f.RefLoadBaseline = true, resource.Generation
	f.RefError = ""
	a.dispatchRefChange(contracts.ChangeGitRef{Action: contracts.GitListRefs, Scope: f.Scope})
}

func (a *App) composerFooterCheckoutPlan() *contracts.CheckoutPlan {
	// A selected ID already identifies a conversation, even before its row arrives.
	if a.sessionID != "" {
		return nil
	}
	_, resource, git := a.syncComposerFooterGit()
	if !git {
		return nil
	}
	f := &a.footerGit
	switch f.Kind {
	case contracts.CheckoutNew:
		// With no explicit base, resolve HEAD in the core at send time.
		return &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: f.Branch}
	default:
		// Cached rows retain the destination while refreshing. The core still
		// validates its path and branch against the actual repository.
		if row := f.selectedRef(resource); row != nil {
			if row.Current {
				// The default follows the actual checkout, not its cached label.
				// An explicit ref selection still pins and validates its branch.
				return &contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent, Branch: f.Branch}
			}
			if row.WorktreePath != "" {
				return &contracts.CheckoutPlan{Kind: contracts.CheckoutReuse, Path: row.WorktreePath, Branch: row.Name}
			}
		}
		return &contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent, Branch: f.Branch}
	}
}

func (a *App) pickComposerFooterRef(row contracts.RepoRef) {
	defer a.footerGit.refreshRefView()
	if a.currentSession().ID != "" {
		return
	}
	_, resource, git := a.syncComposerFooterGit()
	f := &a.footerGit
	if !git || f.Switching != "" || f.PendingRef != "" {
		return
	}
	if f.RefLoading || resource.State == contracts.LoadLoading {
		// Keep the user's choice while the owned refresh finishes, rather than
		// racing a git switch against the core's active repository operation.
		f.PendingRef, f.SwitchError = row.Name, ""
		return
	}
	if f.Kind == contracts.CheckoutNew || row.Current || row.WorktreePath != "" {
		f.Branch, f.SwitchError = row.Name, ""
		f.setRefOpen(false)
		return
	}
	f.Switching, f.SwitchError = row.Name, ""
	f.SwitchBaseline = resource.Generation
	a.dispatchRefChange(contracts.ChangeGitRef{Action: contracts.GitSwitchRef, Scope: f.Scope, Ref: row.Name})
}

func (a *App) composerFooterGitBusy() bool {
	return a.sessionID == "" && (a.footerGit.PendingRef != "" || a.footerGit.Switching != "")
}

func (a *App) pickComposerFooterCheckout(kind contracts.CheckoutKind) {
	if a.sessionID != "" || a.composerFooterGitBusy() {
		return
	}
	_, resource, git := a.syncComposerFooterGit()
	f := &a.footerGit
	if !git {
		return
	}
	defer f.refreshRefView()
	f.Kind = kind
	f.setRefOpen(false)
	if kind == contracts.CheckoutCurrent && f.Branch != "" {
		if row := f.selectedRef(resource); row != nil {
			if !row.Current && row.WorktreePath == "" {
				// Keep the actual checkout selected until the switch succeeds.
				f.Branch = ""
			}
			a.pickComposerFooterRef(*row)
		}
	}
}

func (a *App) dispatchRefChange(command contracts.ChangeGitRef) {
	f := &a.footerGit
	f.Sequence++
	sequence := f.Sequence
	a.dispatchWithResult(command, func(err error) bool {
		if err == nil || command.Scope != f.Scope || sequence != f.Sequence {
			return true
		}
		if command.Action == contracts.GitSwitchRef {
			f.Switching, f.SwitchError = "", err.Error()
			f.setRefOpen(true)
		} else {
			f.RefError = err.Error()
			f.RefLoading, f.RefreshQueued = false, false
		}
		f.refreshRefView()
		return true
	})
}

func (a *App) composerFooterGit() {
	f := &a.footerGit
	if f.refVisible == nil {
		f.refVisible = ui.NewSignal(f.RefOpen)
		f.refRevision = ui.NewSignal(uint64(0))
	}
	type footerTarget struct {
		project, path, device, projectDevice, session, sessionDevice, checkout, branch string
		git, worktreeMissing                                                           bool
		epoch                                                                          uint64
	}
	target := ui.NewSignal(footerTarget{})
	ui.Watch(func() footerTarget {
		a.transcriptUpdates().Get()
		f.refRevision.Get()
		project, found := a.footerGitProject()
		session := a.currentSession()
		return footerTarget{
			project: project.ID, path: project.Path, device: a.deviceID, projectDevice: project.DeviceID,
			session: session.ID, sessionDevice: session.DeviceID,
			checkout: session.CWD, branch: session.Branch, git: found && project.GitDetected,
			worktreeMissing: session.WorktreeMissing, epoch: a.draftEpoch,
		}
	}, func(next, _ footerTarget) {
		if next.git && next.session == "" {
			a.ensureComposerFooterRefs(false)
		} else {
			a.syncComposerFooterGit()
		}
		target.Set(next)
	})
	ui.DynamicOn(target.Get, func(current footerTarget) {
		if !current.git {
			return
		}
		if current.session != "" {
			a.sessionCheckoutFooter(a.currentSession(), current.path)
			return
		}
		a.composerFooterGitView()
	})
}

func (a *App) sessionCheckoutFooter(session contracts.Session, projectPath string) {
	label, glyph := "Local checkout", "folder"
	if session.CWD != "" && session.CWD != projectPath {
		label, glyph = "Worktree", "worktree"
	}
	if session.WorktreeMissing {
		label = "Worktree removed"
	}
	footerGitLabel(a.palette, glyph, tr(label), "Session checkout", 160)
	if session.Branch == "" {
		footerGitLabel(a.palette, "git-branch", tr("No ref"), "Session ref", 0)
		return
	}
	controlComposerFooterCopyBranch(session.Branch).OnClick(func() {
		a.copyAndNotify(session.Branch, "Copied")
	})
}

func (a *App) composerFooterGitView() {
	f := &a.footerGit
	ui.Watch(f.refVisible.Get, func(open, _ bool) { f.RefOpen = open })
	refLabel := func() string {
		f.refRevision.Get()
		label := f.Branch
		if label == "" {
			if row := f.displayRef(a.state.RepoRefs[f.Scope.Key()]); row != nil {
				label = row.Name
			}
		}
		if label == "" {
			return tr("Select ref")
		}
		return label
	}
	ref := controlComposerFooterTrigger("git-branch", refLabel, tr("Select ref"), f.refVisible.Get).Key("Select ref")
	ref.OnClick(func() {
		if f.RefOpen {
			f.setRefOpen(false)
			return
		}
		f.Query, f.Cursor, f.CursorRef = "", 0, ""
		rows := footerFilteredRefs(a.state.RepoRefs[f.Scope.Key()], "")
		for i, row := range rows {
			if f.Branch != "" && row.Name == f.Branch || f.Branch == "" && row.Current {
				f.Cursor = min(i, 299)
				break
			}
		}
		if len(rows) > f.Cursor {
			f.CursorRef = rows[f.Cursor].Name
		}
		f.setRefOpen(true)
		a.ensureComposerFooterRefs(true)
	})
	a.footerRefPopover(ref)

	newWorktree := ui.NewSignal(f.Kind == contracts.CheckoutNew)
	ui.Watch(func() bool { f.refRevision.Get(); return f.Kind == contracts.CheckoutNew }, func(checked, _ bool) {
		newWorktree.Set(checked)
	})
	controlComposerFooterCheckbox(newWorktree, tr("New worktree")).Key("composer-new-worktree").
		Style(s.NoShrink(true)).Disabled(func() bool { f.refRevision.Get(); return a.composerFooterGitBusy() }).OnChange(func() {
		kind := contracts.CheckoutCurrent
		if newWorktree.Peek() {
			kind = contracts.CheckoutNew
		}
		a.pickComposerFooterCheckout(kind)
		newWorktree.Set(f.Kind == contracts.CheckoutNew)
	})
}

func footerGitLabel(p design.Tokens, glyph, text, label string, maxWidth float32) {
	row := ui.Row().Style(s.Height(max(20, design.TextSize(design.TextBase)*1.5)), s.MinWidth(0), s.Shrink(1), s.Padding(0, 8), s.Gap(6), s.Align(s.Center), s.TextColor(p.Muted.Alpha(.6))).Label(tr(label))
	if maxWidth > 0 {
		row.Style(s.MaxWidth(maxWidth))
	}
	row.Children(func() {
		icon(glyph, 12)
		ui.Text(text).Style(s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
	})
}

// popover.rs::popover_card uses the same opaque input surface and shadow_lg
// as the model picker, with a 4px inset and 2px menu gap.
func (a *App) footerGitPopoverCard(panel ui.Element) {
	palette := a.centralControls().modelPopupPalette()
	panel.Style(s.Padding(4), s.Gap(2), s.Radius(12), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500), s.TextColor(palette.Text), s.Overflow(s.Clip))
	if !a.frosted() {
		design.OverlayShadow(panel)
	}
	a.floatingSurface(panel, 12)
}

func (a *App) footerRefPopover(anchor ui.Element) {
	f := &a.footerGit
	ui.PopoverBase(anchor, f.refVisible, func(panel ui.Element) {
		designsystem.PopupMotion(panel, anchor)
		a.footerGitPopoverCard(panel)
		panel.Label(tr("Ref picker")).Style(s.Width(320), s.MaxHeight(640))
		query := ui.NewSignal(f.Query)
		cursor := ui.NewSignal(f.Cursor)
		ui.Watch(f.refRevision.Get, func(_, _ uint64) { cursor.Set(f.Cursor) })
		search := ui.TextInputBase(query)
		search.Placeholder(tr("Search refs…")).Key("composer-ref-search").Label(tr("Search refs")).
			Style(s.Height(32), s.Width(s.Fill), s.Padding(0, 8), s.FontSize(design.TextSize(design.TextBase))).
			AutoFocus().OnChange(func() {
			f.Query, f.Cursor, f.CursorRef = query.Peek(), 0, ""
			cursor.Set(0)
		})
		search.OnTextKey(func(key ui.TextKey) bool {
			pressed := key.Key
			if key.Mods == ui.Ctrl && (pressed == ui.KeyN || pressed == ui.KeyP) {
				pressed = ui.KeyDown
				if key.Key == ui.KeyP {
					pressed = ui.KeyUp
				}
			} else if key.Mods != 0 && (pressed != ui.KeyEnter || key.Mods != ui.Cmd && key.Mods != ui.Ctrl) {
				return false
			}
			if pressed != ui.KeyEnter && pressed != ui.KeyUp && pressed != ui.KeyDown {
				return false
			}
			if search.Composing() {
				return pressed == ui.KeyEnter
			}
			f.Query = key.Text()
			rows := footerFilteredRefs(a.state.RepoRefs[f.Scope.Key()], f.Query)
			count := min(len(rows), 300)
			if count > 0 && f.Switching == "" && f.PendingRef == "" {
				f.Cursor = max(0, min(f.Cursor, count-1))
				switch pressed {
				case ui.KeyDown:
					f.Cursor = (f.Cursor + 1) % count
				case ui.KeyUp:
					f.Cursor = (f.Cursor + count - 1) % count
				case ui.KeyEnter:
					// Dispatch may apply a newer snapshot synchronously and move
					// the cursor. Keep this key press tied to the row it chose.
					choice := rows[f.Cursor]
					f.CursorRef = choice.Name
					a.pickComposerFooterRef(choice)
					return true
				}
				f.CursorRef = rows[f.Cursor].Name
				cursor.Set(f.Cursor)
			}
			return true
		})
		ui.Dynamic(func() {
			f.refRevision.Get()
			resource := a.state.RepoRefs[f.Scope.Key()]
			refError := ""
			if resource.State == contracts.LoadError && !f.RefLoading {
				refError = resource.Error
			}
			if f.RefError != "" {
				refError = f.RefError
			}
			if resource.State == contracts.LoadReady || len(resource.Rows) > 0 {
				rows := footerFilteredRefs(resource, query.Get())
				if len(rows) == 0 {
					ui.Text(tr("No refs found.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.Padding(8))
				}
				if len(rows) > 0 {
					designsystem.ScrollViewport(ui.NewScrollState()).Style(s.Width(s.Fill), s.MaxHeight(224), s.MinHeight(0), s.Shrink(1), s.Gap(2)).Children(func() {
						for i, row := range rows[:min(len(rows), 300)] {
							row := row
							b := ui.ButtonBase().Key(row.Name).Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(8), s.Radius(7), s.Justify(s.Start)).Label(tr("Ref ") + row.Name).Disabled(f.Switching != "" || f.PendingRef != "")
							active := func() bool { return cursor.Get() == i }
							b.Style(s.Hover(s.Background(a.palette.Hover)),
								s.When(func() bool { return f.Branch == row.Name || active() }, s.Background(a.palette.Hover)))
							ui.Effect(func() {
								if active() {
									b.ScrollIntoView(ui.ScrollIntoViewOptions{})
								}
							})
							b.OnClick(func() { a.pickComposerFooterRef(row) }).Children(func() {
								ui.Text(row.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)))
								tag := ""
								if row.Current {
									tag = "current"
								} else if row.WorktreePath != "" {
									tag = "worktree"
								}
								if f.Switching == row.Name || f.PendingRef == row.Name {
									tag = "switching…"
								}
								if tag != "" {
									ui.Text(tr(tag)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
								}
							})
						}
					})
					if len(rows) > 300 {
						ui.Textf(tr("Showing 300 of %d refs"), len(rows)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.Padding(4, 8))
					}
				}
			} else if refError == "" {
				ui.Column().Key("composer-ref-loading").Role(ui.RoleGroup).Style(s.Width(s.Fill)).Children(func() {
					for range 4 {
						ui.Box().Style(s.Height(18), s.Width(s.Fill), s.Margin(5, 8), s.Radius(4), s.Background(a.palette.Text.Alpha(.08)))
					}
				})
			}
			if refError != "" {
				ui.Text(refError).Key("composer-ref-error").Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)), s.Padding(8))
				textButton(tr("Retry refs")).OnClick(func() { a.ensureComposerFooterRefs(true) })
			}
			if f.SwitchError != "" {
				ui.Text(f.SwitchError).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Danger)), s.Padding(4, 8))
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Offset: 6, EdgeMargin: 8})
}

func footerFilteredRefs(resource contracts.RepoRefs, query string) []contracts.RepoRef {
	query = strings.ToLower(strings.TrimSpace(query))
	var prefix, remainder []contracts.RepoRef
	for _, row := range resource.Rows {
		name := strings.ToLower(row.Name)
		if query != "" && strings.HasPrefix(name, query) {
			prefix = append(prefix, row)
		} else if strings.Contains(name, query) {
			remainder = append(remainder, row)
		}
	}
	return append(prefix, remainder...)
}
