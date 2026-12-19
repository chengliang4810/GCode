package main

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type draftTargetPicker struct {
	open     *ui.Signal[bool]
	branches bool
	revision *ui.Signal[uint64]
}

func (p *draftTargetPicker) visibility() *ui.Signal[bool] {
	if p.open == nil {
		p.open = ui.NewSignal(false)
		p.revision = ui.NewSignal(uint64(0))
	}
	return p.open
}

func (p *draftTargetPicker) refresh() {
	if p.revision != nil {
		p.revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// A different project resets the branch. Each project's worktree preference
// stays with that project, and the rest of the draft stays as typed.
func (a *app) setDraftProject(d *newConversationDraft, id string) {
	if id == unassignedProjectID {
		id = ""
	}
	if d.projectID == id {
		return
	}
	d.projectID, d.branch = id, ""
	if d.modelID != "" {
		metadata := a.link.draftComposerMetadata(d, "")
		if metadata.missingModel {
			d.modelID, d.reasoningLevel = "", ""
		} else if metadata.selectedModel.ID != "" && d.reasoningLevel != "" && matchComposerEffort(metadata.selectedModel.ReasoningLevels, d.reasoningLevel) == "" {
			d.reasoningLevel = ""
		}
	}
	d.targetPicker.refresh()
}

func (d *newConversationDraft) setNewWorktree(project contracts.Project, enabled bool) {
	defer d.targetPicker.refresh()
	if enabled {
		if d.newWorktree == nil {
			d.newWorktree = make(map[string]bool)
		}
		d.newWorktree[project.ID] = true
		return
	}
	delete(d.newWorktree, project.ID)
	if d.branch != "" && d.branch != project.Branch && worktreeForBranch(project, d.branch).Path == "" {
		// Sending with the project checkout cannot switch it to a different
		// branch. Fall back to the current checkout when leaving this mode.
		d.branch = ""
	}
}

func (l *link) draftProject(id string) (contracts.Project, projectRow) {
	if id == "" {
		return contracts.Project{}, projectRow{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, project := range l.mirror.state.Projects {
		if project.ID != id {
			continue
		}
		row := registeredProjectRows([]contracts.Project{project})[0]
		project.Branches = slices.Clone(project.Branches)
		project.Worktrees = slices.Clone(project.Worktrees)
		return project, row
	}
	return contracts.Project{}, projectRow{}
}

func (l *link) draftProjects() []projectRow {
	l.mu.Lock()
	defer l.mu.Unlock()
	return registeredProjectRows(l.mirror.state.Projects)
}

func worktreeForBranch(project contracts.Project, branch string) contracts.Worktree {
	for _, tree := range project.Worktrees {
		if tree.Branch == branch && tree.Path != "" {
			return tree
		}
	}
	return contracts.Worktree{}
}

func draftProjectSupportsCheckout(project contracts.Project) bool {
	return project.GitDetected && project.Path != "" && (project.DeviceID == "" || project.DeviceID == "local")
}

func (d *newConversationDraft) checkoutPlan(project contracts.Project) (*contracts.CheckoutPlan, bool) {
	branch, worktree := d.branch, d.newWorktree[d.projectID]
	if !draftProjectSupportsCheckout(project) {
		return nil, branch == "" && !worktree
	}
	if branch != "" && !slices.Contains(project.Branches, branch) {
		return nil, false
	}
	if worktree {
		return &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: branch}, true
	}
	if branch == "" || branch == project.Branch {
		return &contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent, Branch: branch}, true
	}
	if tree := worktreeForBranch(project, branch); tree.Path != "" {
		return &contracts.CheckoutPlan{
			Kind: contracts.CheckoutReuse, Branch: branch, Path: tree.Path, WorktreeID: tree.ID,
		}, true
	}
	return nil, false
}

func (a *app) draftTargetEntry(k tokens, draft *newConversationDraft) {
	picker := &draft.targetPicker
	picker.visibility()
	ui.DynamicOn(picker.revision.Get, func(uint64) { a.draftTargetCard(k, draft) })
}

func (a *app) draftTargetCard(k tokens, draft *newConversationDraft) {
	project, row := a.link.draftProject(draft.projectID)
	label := row.Name
	if label == "" {
		label = a.t("No project")
		if draft.projectID != "" {
			label = draft.projectID
		}
	}
	openPicker := func(branches bool) {
		draft.targetPicker.branches = branches
		draft.targetPicker.visibility().Set(true)
	}
	disabled := draft.submitting || !a.link.connected()
	// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
	card(k, func() {
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Glyph: icon("folder"), Label: a.t("Project"), Value: label, Chevron: true,
			Disabled: disabled, OnClick: func() { openPicker(false) },
		})
		if !draftProjectSupportsCheckout(project) {
			return
		}
		branch := draft.branch
		if branch == "" {
			branch = project.Branch
		}
		if branch == "" {
			branch = a.t("Current checkout")
		}
		var subtitle string
		if draft.newWorktree[project.ID] {
			subtitle = a.t("New worktree")
		}
		cardDivider(k)
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Label: a.t("Branch"), Value: branch, Subtitle: subtitle, Chevron: true,
			Disabled: disabled, OnClick: func() { openPicker(true) },
		})
	})
}

// A visible dialog handles Escape first on Android, before the app handles Back.
func (a *app) draftTargetSheetOpen() bool {
	return a.drafting && a.screen == screenTranscript && sheetOpen(a.deviceNavigation().newChat.targetPicker.open)
}

func (a *app) draftTargetSheet(k tokens, draft *newConversationDraft) {
	open := draft.targetPicker.visibility()
	ui.Watch(func() bool {
		if !open.Get() {
			return false
		}
		if draft.submitting || a.chatPanelOpen.Get() || a.phone.panelOpen.Get() || !a.link.connected() {
			return true
		}
		if draft.targetPicker.branches {
			project, _ := a.link.draftProject(draft.projectID)
			return !draftProjectSupportsCheckout(project)
		}
		return false
	}, func(invalid, _ bool) {
		if invalid {
			open.Set(false)
		}
	})
	ui.Show(open, func() { a.draftTargetSheetContent(k, draft) })
}

func (a *app) draftTargetSheetContent(k tokens, draft *newConversationDraft) {
	picker := &draft.targetPicker
	title, search := a.t("Select project"), a.t("Search projects")
	var project contracts.Project
	if picker.branches {
		project, _ = a.link.draftProject(draft.projectID)
		title, search = a.t("Branch"), a.t("Search refs")
	}
	queryText := ui.NewSignal("")
	phoneBottomSheet(k, picker.open, title, func() {
		phoneBar(k, barOptions{Title: title, Trailing: func() {
			// TODO(mygo 1.0): barEntry no longer takes a context: give the key to the element it makes with .Key
			barEntry(k, barEntryOptions{
				Label: a.t("Done"), OnClick: func() { picker.open.Set(false) },
			})
		}})
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			if picker.branches {
				// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
				cardSwitch(k, "folder", a.t("New worktree"),
					draft.newWorktree[project.ID], func(enabled bool) { draft.setNewWorktree(project, enabled) })
			}
			// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
			cardFieldSignal(k, search, "", queryText, "", false, nil)
		})
		ui.ScrollView().Key(picker.branches).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				picker.revision.Get()
				query := strings.ToLower(strings.TrimSpace(queryText.Get()))
				if picker.branches {
					a.draftBranchRows(k, draft, project, query)
					return
				}
				a.draftProjectRows(k, draft, query)
			})
		})
	})
}

func (a *app) draftProjectRows(k tokens, draft *newConversationDraft, query string) {
	if draft.projectID != "" {
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Label: a.t("No project"), Radio: true, OnClick: func() { a.pickDraftProject(draft, "") },
		})
	}
	found := false
	for _, row := range a.link.draftProjects() {
		if !strings.Contains(strings.ToLower(row.Name), query) {
			continue
		}
		found = true
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Glyph: icon("folder"), Label: row.Name, Subtitle: row.Path, Radio: true, Chosen: row.ID == draft.projectID,
			OnClick: func() { a.pickDraftProject(draft, row.ID) },
		})
	}
	if !found {
		label := "No projects added"
		if query != "" {
			label = "No matching projects or conversations"
		}
		cardNote(k, a.t(label), k.Muted)
	}
}

func (a *app) pickDraftProject(draft *newConversationDraft, id string) {
	a.setDraftProject(draft, id)
	if draft.targetPicker.open != nil {
		draft.targetPicker.open.Set(false)
	}
	a.notice = ""
}

func (a *app) draftBranchRows(k tokens, draft *newConversationDraft, project contracts.Project, query string) {
	pick := func(branch string) {
		draft.branch = branch
		draft.targetPicker.refresh()
		if draft.targetPicker.open != nil {
			draft.targetPicker.open.Set(false)
		}
		a.notice = ""
	}
	// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
	cardRow(k, cardRowOptions{
		Label: a.t("Current checkout"), Value: project.Branch, Radio: true, Chosen: draft.branch == "",
		OnClick: func() { pick("") },
	})
	found := false
	newWorktree := draft.newWorktree[project.ID]
	for _, branch := range project.Branches {
		if !strings.Contains(strings.ToLower(branch), query) {
			continue
		}
		found = true
		needsWorktree := !newWorktree && branch != project.Branch && worktreeForBranch(project, branch).Path == ""
		var subtitle string
		if needsWorktree {
			subtitle = a.t("New worktree")
		}
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Label: branch, Subtitle: subtitle, Radio: true, Chosen: branch == draft.branch,
			Disabled: needsWorktree, OnClick: func() { pick(branch) },
		})
	}
	if !found && query != "" {
		cardNote(k, a.t("No refs found."), k.Muted)
	}
}
