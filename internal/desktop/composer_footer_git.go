package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type composerFooterGitState struct {
	Scope                  contracts.RepoRefScope
	Kind                   contracts.CheckoutKind
	Branch, Query          string
	RefOpen                bool
	Requested              bool
	RefLoading             bool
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

func footerCloudDevice(id string) bool { return id == "cloud" || strings.HasPrefix(id, "cloud-") }

func footerCloudAvailable(state contracts.Snapshot, project contracts.Project) bool {
	if footerCloudDevice(project.DeviceID) {
		return true
	}
	return footerCloudRepositoryAvailable(state, project)
}

func footerCloudRepositoryAvailable(state contracts.Snapshot, project contracts.Project) bool {
	if state.Integrations.Cloud.State != "ready" || project.CloudRepository == "" {
		return false
	}
	for _, repo := range state.Integrations.Cloud.Repositories {
		if repo.Authorized && strings.EqualFold(repo.Name, project.CloudRepository) {
			return true
		}
	}
	return false
}

func (a *App) composerCloudDeviceID() string {
	if id := a.state.Integrations.Cloud.DeviceID; id != "" {
		return id
	}
	return "cloud-1"
}

// Cloud is a draft destination, not one of its per-session machines. Match the
// source's cloud_repo_for guard both when presenting and accepting the row.
func (a *App) pickComposerDevice(id string) {
	if footerCloudDevice(id) {
		project, found := a.footerGitProject()
		if !found || !footerCloudRepositoryAvailable(a.state, project) || id != a.composerCloudDeviceID() {
			return
		}
	}
	a.deviceID = id
	a.restoreModelSelection()
	a.deviceMenu = false
}

func (a *App) reconcileComposerCloudDevice() {
	if a.sessionID != "" || !footerCloudDevice(a.deviceID) {
		return
	}
	project, found := a.footerGitProject()
	if found && footerCloudAvailable(a.state, project) {
		return
	}
	a.deviceID = project.DeviceID
	if a.deviceID == "" {
		a.deviceID = "local"
	}
	a.restoreModelSelection()
}

func (a *App) footerGitProject() (contracts.Project, bool) {
	id := a.projectID
	if session := a.currentSession(); session.ID != "" {
		id = session.ProjectID
	}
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
	cloud := (footerCloudDevice(a.deviceID) || footerCloudDevice(project.DeviceID)) && footerCloudAvailable(a.state, project)
	if cloud {
		scope.TargetID, scope.CloudRepository, scope.DefaultBranch = a.deviceID, project.CloudRepository, project.DefaultBranch
		if project.CloudRepository == "" {
			scope.TargetID = project.DeviceID
		}
		if !footerCloudDevice(scope.TargetID) {
			scope.TargetID = "cloud"
		}
	}
	if f.Scope != scope {
		wasCloud := f.Kind == contracts.CheckoutCloud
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
		f.RefLoading = false
		f.RefReadyGeneration = 0
		f.CursorRef, f.PendingRef = "", ""
		f.RefOpen, f.Requested, f.Cursor = false, false, 0
		f.Sequence++
		f.Kind = f.Kinds[scope.Key()]
		if f.Kind == "" || f.Kind == contracts.CheckoutCloud {
			f.Kind = contracts.CheckoutCurrent
		}
		if wasCloud && !cloud {
			f.Kind = contracts.CheckoutCurrent
		}
	}
	if cloud {
		f.Kind = contracts.CheckoutCloud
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
			f.SwitchError, f.RefOpen = resource.SwitchError, true
		} else {
			f.Branch, f.RefOpen = f.Switching, false
		}
		f.Switching = ""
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

func (f *composerFooterGitState) effectiveRef(resource contracts.RepoRefs) string {
	if f.Branch != "" {
		return f.Branch
	}
	if row := f.selectedRef(resource); row != nil {
		return row.Name
	}
	return ""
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
	_, resource, git := a.syncComposerFooterGit()
	f := &a.footerGit
	if !git || a.currentSession().ID != "" {
		return
	}
	if f.RefLoading || resource.State == contracts.LoadLoading || resource.Switching != "" || f.Switching != "" {
		f.Requested = true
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
	f.Requested = true
	f.RefLoading, f.RefLoadBaseline = true, resource.Generation
	f.RefError = ""
	f.Sequence++
	a.dispatch(contracts.Command{Kind: "git.refs.load", Version: f.Sequence, Git: &contracts.GitRequest{Scope: f.Scope, Force: force || resource.State != ""}})
	a.syncComposerFooterGit()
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
	name := f.effectiveRef(resource)
	switch f.Kind {
	case contracts.CheckoutNew:
		// With no explicit base, resolve HEAD in the core at send time.
		return &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: f.Branch}
	case contracts.CheckoutCloud:
		return &contracts.CheckoutPlan{Kind: contracts.CheckoutCloud, Branch: name}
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
	if f.Kind == contracts.CheckoutCloud || f.Kind == contracts.CheckoutNew || row.Current || row.WorktreePath != "" {
		f.Branch, f.RefOpen, f.SwitchError = row.Name, false, ""
		return
	}
	f.Switching, f.SwitchError = row.Name, ""
	f.SwitchBaseline = resource.Generation
	f.Sequence++
	a.dispatch(contracts.Command{Kind: "git.ref.switch", Version: f.Sequence, Git: &contracts.GitRequest{Scope: f.Scope, Ref: row.Name}})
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
	if !git || f.Kind == contracts.CheckoutCloud {
		return
	}
	f.Kind, f.RefOpen = kind, false
	if kind == contracts.CheckoutCurrent {
		if row := f.selectedRef(resource); row != nil {
			if !row.Current && row.WorktreePath == "" {
				// Keep the actual checkout selected until the switch succeeds.
				f.Branch = ""
			}
			a.pickComposerFooterRef(*row)
		}
	}
}

func (a *App) composerFooterGitCommandFinished(command contracts.Command, err error) bool {
	if !contracts.IsComposerGitCommand(command.Kind) {
		return false
	}
	if command.Git == nil {
		return true
	}
	f := &a.footerGit
	if command.Git.Scope != f.Scope || command.Version != f.Sequence {
		return true
	}
	if err != nil {
		if command.Kind == "git.ref.switch" {
			f.Switching, f.SwitchError, f.RefOpen = "", err.Error(), true
		} else {
			// An RPC rejection may precede a resource snapshot. Keep the error
			// until an explicit retry rather than retrying on every render.
			f.RefError = err.Error()
			f.RefLoading = false
		}
		return true
	}
	return true
}

func (a *App) composerFooterGit() {
	c := ui.Current()
	project, _, git := a.syncComposerFooterGit()
	if !git {
		return
	}
	f := &a.footerGit
	if session := a.currentSession(); session.ID != "" {
		label, glyph := "Local checkout", "folder"
		if footerCloudDevice(session.DeviceID) {
			label, glyph = "Cloud", "cloud"
		} else if session.CWD != "" && session.CWD != project.Path {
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
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		services := c.Services()
		// TODO(mygo 1.0): controlComposerFooterCopyBranch no longer takes a context: give the key to the element it makes with .Key
		controlComposerFooterCopyBranch(session.Branch).
			OnClick(func() {
				services.WriteClipboard(session.Branch)
				a.notification(toastSuccess, "Copied")
			})
		return
	}
	a.ensureComposerFooterRefs(false)
	resource := a.state.RepoRefs[f.Scope.Key()]
	refLabel := f.Branch
	if refLabel == "" {
		if row := f.displayRef(resource); row != nil {
			refLabel = row.Name
		}
	}
	if refLabel == "" {
		refLabel = tr("Select ref")
	} else if f.Kind == contracts.CheckoutCloud {
		refLabel = tr("From ") + refLabel
	}
	// TODO(mygo 1.0): controlComposerFooterTrigger no longer takes a context: give the key to the element it makes with .Key
	ref := controlComposerFooterTrigger("git-branch", refLabel, tr("Select ref"), f.RefOpen)
	ref.OnClick(func() {
		f.RefOpen, f.Query, f.Cursor = !f.RefOpen, "", 0
		if f.RefOpen {
			f.CursorRef = ""
			for i, row := range footerFilteredRefs(resource, "") {
				if f.Branch != "" && row.Name == f.Branch || f.Branch == "" && row.Current {
					f.Cursor = min(i, 299)
					break
				}
			}
			if rows := footerFilteredRefs(resource, ""); len(rows) > f.Cursor {
				f.CursorRef = rows[f.Cursor].Name
			}
			a.ensureComposerFooterRefs(true)
		}
	})
	a.footerRefPopover(ref)
	if f.Kind != contracts.CheckoutCloud {
		newWorktree := f.Kind == contracts.CheckoutNew
		// TODO(mygo 1.0): controlComposerFooterCheckbox no longer takes a context: give the key to the element it makes with .Key
		controlComposerFooterCheckbox(&newWorktree, tr("New worktree")).
			Style(s.NoShrink(true)).Disabled(a.composerFooterGitBusy()).OnClick(func() {
			kind := contracts.CheckoutCurrent
			if newWorktree {
				kind = contracts.CheckoutNew
			}
			a.pickComposerFooterCheckout(kind)
		})
	}
}

func footerGitLabel(p design.Tokens, glyph, text, label string, maxWidth float32) {
	// TODO(mygo 1.0): .TextColor(p.Muted.Alpha(.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Height(max(20, design.TextSize(design.TextBase)*1.5)), s.MinWidth(0), s.Shrink(1), s.Padding(0, 8), s.Gap(6), s.Align(s.Center), s.TextColor(p.Muted.Alpha(.6))).Label(tr(label))
	if maxWidth > 0 {
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		row.MaxWidth(maxWidth)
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
	// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	panel.Padding(4).Gap(2).Radius(12).FontSize(design.TextSize(design.TextBase)).FontWeight(500).TextColor(palette.Text).Clip()
	if !a.frosted() {
		design.OverlayShadow(panel)
	}
	a.floatingSurface(panel, 12)
}

func (a *App) footerGitPopoverPosition(panel, anchor ui.Element) float32 {
	budget, openBelow := composerMenuPlacement(panel, anchor, a.sessionID == "", false)
	if openBelow {
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
		panel.AttachTo(anchor, s.AnchorBottomStart, s.AnchorTopStart).Margin(6, 0, 0, 0)
	} else {
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.AttachTo(anchor, s.AnchorTopStart, s.AnchorBottomStart).Margin(0, 0, 6, 0)
	}
	// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .SnapToWindow is not in 1.0: see docs/ui/migration.md
	panel.SnapToWindow(8).MaxHeight(budget)
	return budget
}

func (a *App) footerRefPopover(anchor ui.Element) {
	f := &a.footerGit
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep f.RefOpen in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &f.RefOpen, func(panel ui.Element) {
		a.footerGitPopoverCard(panel)
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Label(tr("Ref picker")).Width(320)
		budget := a.footerGitPopoverPosition(panel, anchor)
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep f.Query in a *ui.Signal and pass it
		search := ui.TextInputBase(&f.Query).Placeholder(tr("Search refs…")).Key("composer-ref-search").Label(tr("Search refs")).Style(s.Height(32), s.Width(s.Fill), s.Padding(0, 8), s.FontSize(design.TextSize(design.TextBase))).AutoFocus().OnChange(func() { f.Cursor, f.CursorRef = 0, "" })
		composing := search.Composing()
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
			if composing {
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
					a.pickComposerFooterRef(rows[f.Cursor])
				}
				f.CursorRef = rows[f.Cursor].Name
			}
			return true
		})
		resource := a.state.RepoRefs[f.Scope.Key()]
		refError := ""
		if resource.State == contracts.LoadError && !f.RefLoading {
			refError = resource.Error
		}
		if f.RefError != "" {
			refError = f.RefError
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if resource.State == contracts.LoadReady || len(resource.Rows) > 0 {
			rows := footerFilteredRefs(resource, f.Query)
			if len(rows) == 0 {
				ui.Text(tr("No refs found.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.Padding(8))
			}
			if len(rows) > 0 {
				// pickers.rs caps the filtered rows and keyboard cursor at 300.
				f.Cursor = max(0, min(f.Cursor, min(len(rows), 300)-1))
				f.CursorRef = rows[f.Cursor].Name
				// Leave room for the 32-DIP search field and the card's inset.
				// The list can shrink further when an error or result count is shown.
				listBudget := max(float32(0), min(budget-42, 224))
				// TODO(mygo 1.0): .MaxHeight(listBudget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(listBudget), s.MinHeight(0), s.Shrink(1), s.Gap(2)).Children(func() {
					for i, row := range rows[:min(len(rows), 300)] {
						row := row
						b := ui.ButtonBase().Key(row.Name).Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(8), s.Radius(7), s.Justify(s.Start)).Label(tr("Ref ") + row.Name).Disabled(f.Switching != "" || f.PendingRef != "")
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if b.Hovered() || f.Branch == row.Name || f.Cursor == i {
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							b.Background(a.palette.Hover)
						}
						if f.Cursor == i {
							// TODO(mygo 1.0): .ScrollIntoView takes ui.ScrollIntoViewOptions{Align: …} in 1.0 (zero: as little as shows it) and returns nothing
							b.ScrollIntoView()
						}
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
								// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(tr(tag)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
							}
						})
					}
				})
				if len(rows) > 300 {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf(tr("Showing 300 of %d refs"), len(rows)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.Padding(4, 8))
				}
			}
		} else if refError == "" {
			ui.Column().Key("composer-ref-loading").Role(ui.RoleGroup).Style(s.Width(s.Fill)).Children(func() {
				for range 4 {
					// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Height(18), s.Width(s.Fill), s.Margin(5, 8), s.Radius(4), s.Background(a.palette.Text.Alpha(.08)))
				}
			})
		}
		if refError != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(refError).Key("composer-ref-error").Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)), s.Padding(8))
			textButton(tr("Retry refs")).OnClick(func() { a.ensureComposerFooterRefs(true) })
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if f.SwitchError != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(f.SwitchError).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Danger)), s.Padding(4, 8))
		}
	})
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
