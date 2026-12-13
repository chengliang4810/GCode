package desktop

import (
	"crypto/rand"
	"sort"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) startSidebarRename(id string) {
	defer a.refreshSidebarRows()
	if a.sidebarUI.renameID == id {
		return
	}
	for _, session := range a.state.Sessions {
		if session.ID == id {
			a.revealSidebarSession(session)
			a.sidebarUI.renameRequestID = ""
			a.sidebarUI.renameError = ""
			a.sidebarUI.renameID = id
			a.sidebarUI.renameTitle = session.Title
			a.sidebarUI.focusRename = true
			a.sidebarUI.focusList = false
			return
		}
	}
}

func (a *App) startSidebarGroupRename(id string) {
	defer a.refreshSidebarRows()
	for _, group := range a.state.SessionGroups {
		if group.ID == id {
			a.sidebarUI.renameRequestID = ""
			a.sidebarUI.renameError = ""
			a.sidebarUI.renameID = "group:" + id
			a.sidebarUI.renameTitle = group.Title
			a.sidebarUI.focusRename = true
			a.sidebarUI.focusList = false
			return
		}
	}
}

func (a *App) revealSidebarSession(session contracts.Session) {
	a.search = ""
	a.sidebarUI.revealID = session.ID
	a.sidebarUI.revealGroup = "conversations"
	if session.Pinned {
		a.expanded["group:pinned"] = false
		a.sidebarUI.revealGroup = "group:pinned"
		return
	}
	switch a.state.Settings.SidebarGrouping {
	case "timeline":
		a.sidebarUI.revealGroup = "timeline"
	case "device":
		a.expanded["device:"+session.DeviceID] = false
		a.sidebarUI.revealGroup = "device:" + session.DeviceID
	case "grouped":
		a.sidebarUI.conversationsClosed = false
		if session.GroupID != "" {
			a.expanded["session-group:"+session.GroupID] = false
			a.sidebarUI.revealGroup = "session-group:" + session.GroupID
		}
	default:
		a.sidebarUI.projectsClosed = false
		a.sidebarUI.conversationsClosed = false
		a.expanded["project:"+session.ProjectID] = false
		for _, project := range a.state.Projects {
			if project.ID == session.ProjectID {
				a.sidebarUI.revealGroup = "project:" + project.ID
				break
			}
		}
	}
}

func (a *App) commitSidebarRename() {
	defer a.refreshSidebarRows()
	state := &a.sidebarUI
	id, title := state.renameID, strings.TrimSpace(state.renameTitle)
	if id == "" || state.renameRequestID != "" {
		return
	}
	if groupID, ok := strings.CutPrefix(id, "group:"); ok {
		if title == "" {
			return
		}
		requestID := "sidebar-group-rename-" + rand.Text()
		state.renameRequestID, state.renameError = requestID, ""
		a.dispatchWithResult(contracts.Command{Kind: "group.rename", ID: groupID, Text: title}, func(err error) bool {
			return a.sidebarGroupRenameCommandFinished(requestID, groupID, title, err)
		})
		return
	}
	if title == "" {
		return
	}
	for _, session := range a.state.Sessions {
		if session.ID == id && session.Title == title {
			state.renameID, state.renameRequestID, state.renameError = "", "", ""
			return
		}
	}
	requestID := "sidebar-rename-" + rand.Text()
	state.renameRequestID, state.renameError = requestID, ""
	a.dispatchWithResult(contracts.Command{Kind: "session.update", ID: requestID,
		Session: &contracts.SessionUpdate{ID: id, Title: &title}}, func(err error) bool {
		return a.sidebarRenameCommandFinished(requestID, id, title, err)
	})
}

func (a *App) sidebarRenameCommandFinished(requestID, sessionID, title string, err error) bool {
	defer a.refreshSidebarRows()
	state := &a.sidebarUI
	if requestID == "" || state.renameRequestID != requestID {
		// This completion belongs to an editor that was cancelled or replaced.
		// It must never reopen or overwrite the newer rename draft.
		return true
	}
	state.renameRequestID = ""
	if state.renameID != sessionID {
		return true
	}
	if err != nil {
		state.renameError = err.Error()
		state.focusRename = true
		return true
	}
	if strings.TrimSpace(state.renameTitle) != title {
		return true
	}
	state.renameID, state.renameError, state.focusRename = "", "", false
	return true
}

func (a *App) sidebarGroupRenameCommandFinished(requestID, groupID, title string, err error) bool {
	defer a.refreshSidebarRows()
	state := &a.sidebarUI
	if requestID == "" || state.renameRequestID != requestID {
		return true
	}
	state.renameRequestID = ""
	if state.renameID != "group:"+groupID || strings.TrimSpace(state.renameTitle) != title {
		return true
	}
	if err != nil {
		state.renameError = err.Error()
		state.focusRename = true
		return true
	}
	state.renameID, state.renameError, state.focusRename = "", "", false
	return true
}

func (a *App) cancelSidebarRename(sessionID string) {
	defer a.refreshSidebarRows()
	state := &a.sidebarUI
	if state.renameID != sessionID {
		return
	}
	state.renameID, state.renameRequestID, state.renameError, state.focusRename = "", "", "", false
}

func (a *App) cancelSidebarProjectRename() {
	state := &a.sidebarUI
	state.dialogs().renameProject.Set(false)
	state.renameProjectRequestID = ""
	state.renameProjectError = ""
	state.renameProjectFocus = false
}

func (a *App) archiveSidebarSession(id string) {
	a.removeSidebarSession(contracts.Command{Kind: "session.archive", ID: id, Enabled: true})
}

func (a *App) removeSidebarSession(command contracts.Command) {
	a.dispatchWithResult(command, func(err error) bool {
		if err == nil && a.route == "chat" && a.sessionID == command.ID {
			a.nextSidebarSession(command.ID)
		}
		return false
	})
}

// assignSidebarSessionGroup moves one conversation into a session group, or
// back to the ungrouped root with an empty ID.
func (a *App) assignSidebarSessionGroup(sessionID, groupID string) {
	a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: sessionID, GroupID: &groupID}})
}

func (a *App) nextSidebarSession(skip string) {
	for _, session := range a.visibleSessions() {
		if session.ID != skip {
			a.navigate("chat/" + session.ID)
			return
		}
	}
	a.newConversation()
}

// sessionDeleteDialog confirms deletion of a conversation from the sidebar or
// the settings archived page; both feed sidebarUI.deleteID.
func (a *App) sessionDeleteDialog() {
	open := a.sidebarUI.dialogs().deleteSession
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(style.Background(style.RGBA(0, 0, 0, .35)))
		panel.Key("session-delete-dialog").Style(style.Width(400), style.MaxWidth(style.Percent(100)), style.Padding(24), style.Radius(12)).Label(tr("Delete session?"))
		a.floatingSurface(panel, 12)
		ui.Column().Style(style.Gap(16)).Children(func() {
			ui.Text(tr("Delete session?")).Style(style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600))
			for _, session := range a.state.Sessions {
				if session.ID == a.sidebarUI.deleteID && session.Title != "" {
					ui.Text(session.Title).Style(style.Width(style.Fill))
					break
				}
			}
			ui.Text(tr("Once deleted, this conversation cannot be recovered. To hide it from the list instead, use Archive.")).Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				textButton(tr("Cancel")).Key("session-delete-cancel").OnClick(func() { open.Set(false) })
				dangerButton(tr("Delete")).Key("session-delete-confirm").OnClick(func() {
					id := a.sidebarUI.deleteID
					open.Set(false)
					a.removeSidebarSession(contracts.Command{Kind: "session.delete", ID: id})
				})
			})
		})
	})
}

func (a *App) projectRenameDialog() {
	state := &a.sidebarUI
	open := state.dialogs().renameProject
	revision := state.updates()
	ui.Watch(open.Get, func(shown, wasShown bool) {
		if wasShown && !shown {
			a.cancelSidebarProjectRename()
		}
	})
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(style.Background(style.RGBA(0, 0, 0, .35)))
		panel.Key("project-rename-dialog").Style(style.Width(400), style.MaxWidth(style.Percent(100)),
			style.Padding(24), style.Radius(12)).Label(tr("Rename project"))
		a.floatingSurface(panel, 12)
		name := ui.NewSignal(state.renameProjectName)
		save := func() {
			title := strings.TrimSpace(name.Peek())
			if title == "" || state.renameProjectRequestID != "" {
				return
			}
			id := state.renameProjectID
			requestID := "sidebar-project-rename-" + rand.Text()
			state.renameProjectRequestID, state.renameProjectError, state.renameProjectFocus = requestID, "", false
			a.refreshSidebarRows()
			a.dispatchWithResult(contracts.Command{Kind: "project.rename", ID: id, Name: title}, func(err error) bool {
				return a.sidebarProjectRenameCommandFinished(requestID, id, title, err)
			})
		}
		ui.Column().Style(style.Gap(16)).Children(func() {
			ui.Text(tr("Rename project")).Style(style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600))
			input := designsystem.TextInputSignal(name).OnSubmit(save).
				OnChange(func() { state.renameProjectName = name.Peek() })
			input.Key("project-rename-name").Style(style.Width(style.Fill)).Label(tr("Project name")).AutoFocus()
			ui.Watch(revision.Get, func(_, _ uint64) {
				if state.renameProjectFocus {
					input.Focus()
					input.SetTextSelection(0, len([]rune(name.Peek())))
					state.renameProjectFocus = false
				}
			})
			ui.DynamicOn(func() string { revision.Get(); return state.renameProjectError }, func(message string) {
				if message != "" {
					a.settingsInlineError("project-rename-error", message, 96)
				}
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				textButton(tr("Cancel")).OnClick(a.cancelSidebarProjectRename)
				textButton(tr("Save")).Key("project-rename-save").Disabled(func() bool {
					revision.Get()
					return state.renameProjectRequestID != "" || strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})
}

func (a *App) sidebarProjectRenameCommandFinished(requestID, projectID, name string, err error) bool {
	defer a.refreshSidebarRows()
	state := &a.sidebarUI
	if requestID == "" || state.renameProjectRequestID != requestID {
		return true
	}
	state.renameProjectRequestID = ""
	if state.renameProjectID != projectID || strings.TrimSpace(state.renameProjectName) != name {
		return true
	}
	if err != nil {
		state.renameProjectError = err.Error()
		state.renameProjectFocus = true
		return true
	}
	state.renameProjectError, state.renameProjectFocus = "", false
	state.dialogs().renameProject.Set(false)
	return true
}

func (a *App) projectRemoveDialog() {
	open := a.sidebarUI.dialogs().removeProject
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(style.Background(style.RGBA(0, 0, 0, .35)))
		panel.Key("project-remove-dialog").Style(style.Width(400), style.MaxWidth(style.Percent(100)), style.Padding(24), style.Radius(12)).Label(tr("Remove project"))
		a.floatingSurface(panel, 12)
		ui.Column().Style(style.Gap(16)).Children(func() {
			ui.Text(tr("Remove project")).Style(style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600))
			ui.Text(a.sidebarUI.removeProject.Name).Style(style.Width(style.Fill))
			ui.Text(tr("This only removes the project from the list. Files and chats are kept.")).Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				textButton(tr("Cancel")).OnClick(func() { open.Set(false) })
				dangerButton(tr("Remove")).Key("project-remove-confirm").OnClick(func() {
					open.Set(false)
					a.dispatch(contracts.Command{Kind: "project.delete", ID: a.sidebarUI.removeProject.ID})
				})
			})
		})
	})
}

// reorderSidebarRows handles a native list drop. Pinned rows keep the pin
// order path; project rows reorder inside their project, while group-view
// conversations may also join the group under the pointer.
func (a *App) reorderSidebarRows(rows []sidebarRow, from []int, to int) {
	if len(from) != 1 || from[0] < 0 || from[0] >= len(rows) {
		return
	}
	row := rows[from[0]]
	if row.SessionGroup {
		a.reorderSessionGroups(rows, row.GroupID, to)
		return
	}
	moved := row.Session
	if moved.ID == "" || moved.Archived {
		return
	}
	if !moved.Pinned && a.state.Settings.SidebarGrouping == "grouped" {
		if groupID, targetID, after, ok := a.sidebarGroupDrop(rows, to); ok {
			a.dispatch(contracts.Command{Kind: "session.reorder", Reorder: &contracts.ReorderInput{
				GroupID: groupID, SourceID: moved.ID, TargetID: targetID, After: after,
			}})
			return
		}
	}
	if !moved.Pinned && strings.HasPrefix(row.Group, "project:") {
		if target, after, ok := sidebarProjectDrop(rows, row.Group, to); ok {
			if target != moved.ID {
				a.dispatch(contracts.Command{Kind: "session.project.reorder", Reorder: &contracts.ReorderInput{
					SourceID: moved.ID, TargetID: target, After: after,
				}})
			}
			return
		}
		// A project drop may enter the explicit pinned section, but cannot
		// reorder or reassign a conversation in a different project.
		if to < 0 || to >= len(rows) || rows[to].Group != "group:pinned" {
			return
		}
	}
	a.reorderPinnedSession(rows, moved, to)
}

func sidebarProjectDrop(rows []sidebarRow, group string, to int) (string, bool, bool) {
	if to < 0 || to > len(rows) {
		return "", false, false
	}
	if to < len(rows) && rows[to].Group == group {
		if rows[to].Session.ID != "" {
			return rows[to].Session.ID, false, true
		}
		if rows[to].Project {
			for i := to + 1; i < len(rows) && rows[i].Group == group; i++ {
				if rows[i].Session.ID != "" {
					return rows[i].Session.ID, false, true
				}
			}
		}
	}
	if to > 0 && rows[to-1].Group == group && rows[to-1].Session.ID != "" {
		return rows[to-1].Session.ID, true, true
	}
	return "", false, false
}

// reorderSessionGroups moves one group header to where it was dropped. Only
// other group headers anchor the move; member rows use their own reorder.
func (a *App) reorderSessionGroups(rows []sidebarRow, sourceID string, to int) {
	if to < 0 || to > len(rows) {
		return
	}
	targetID, after := "", false
	if to < len(rows) && rows[to].SessionGroup {
		targetID = rows[to].GroupID
	} else {
		for i := to - 1; i >= 0; i-- {
			if rows[i].SessionGroup {
				targetID, after = rows[i].GroupID, true
				break
			}
		}
		if targetID == "" {
			for i := to; i < len(rows); i++ {
				if rows[i].SessionGroup {
					targetID = rows[i].GroupID
					break
				}
			}
		}
	}
	if targetID == "" || targetID == sourceID {
		return
	}
	a.dispatch(contracts.Command{Kind: "group.reorder", Reorder: &contracts.ReorderInput{
		SourceID: sourceID, TargetID: targetID, After: after,
	}})
}

// sidebarGroupDrop resolves a list drop into the destination session group
// and the row the conversation goes before. An empty target appends to the
// group; an empty group ID is the ungrouped root. Only the group view offers
// these destinations.
func (a *App) sidebarGroupDrop(rows []sidebarRow, to int) (groupID, targetID string, after, ok bool) {
	if to < 0 || to > len(rows) {
		return "", "", false, false
	}
	// The destination is the group of the row at the drop point, else that of
	// the nearest row on either side of it.
	group, found := "", false
	for _, index := range []int{to, to - 1, to + 1} {
		if index < 0 || index >= len(rows) {
			continue
		}
		if id, ok := sidebarRowGroupID(rows[index]); ok {
			group, found = id, true
			break
		}
	}
	if !found {
		return "", "", false, false
	}
	inGroup := func(row sidebarRow) bool {
		id, ok := sidebarRowGroupID(row)
		return ok && id == group && row.Session.ID != ""
	}
	// A conversation dropped on a group's own header joins the top of that
	// group; otherwise it takes the place of the row under the pointer.
	if to < len(rows) && rows[to].SessionGroup {
		for i := to + 1; i < len(rows); i++ {
			if inGroup(rows[i]) {
				return group, rows[i].Session.ID, false, true
			}
		}
		return group, "", false, true
	}
	for i := min(to, len(rows)); i < len(rows); i++ {
		if inGroup(rows[i]) {
			return group, rows[i].Session.ID, false, true
		}
	}
	for i := min(to, len(rows)) - 1; i >= 0; i-- {
		if inGroup(rows[i]) {
			return group, rows[i].Session.ID, true, true
		}
	}
	return group, "", false, true
}

// sidebarRowGroupID reports the session group a row belongs to, including the
// section heading that introduces that group's conversations. Pinned,
// timeline and device rows own their own ordering and are not destinations.
func sidebarRowGroupID(row sidebarRow) (string, bool) {
	switch {
	case row.SessionGroup:
		return row.GroupID, true
	case row.Key == "section:grouped":
		return "", true
	case strings.HasPrefix(row.Group, "session-group:"):
		return strings.TrimPrefix(row.Group, "session-group:"), true
	case row.Group == "grouped":
		return "", true
	}
	return "", false
}

// reorderPinnedSession keeps the pin-order path for pinned conversations.
func (a *App) reorderPinnedSession(rows []sidebarRow, moved contracts.Session, to int) {
	var pins []contracts.Session
	for _, session := range a.state.Sessions {
		if session.Pinned && session.ID != moved.ID {
			pins = append(pins, session)
		}
	}
	sort.SliceStable(pins, func(i, j int) bool { return pins[i].PinOrder < pins[j].PinOrder })
	anchor := ""
	after := false
	if to >= 0 && to < len(rows) && rows[to].Session.Pinned {
		anchor = rows[to].Session.ID
	} else {
		first, last := -1, -1
		for i, row := range rows {
			if row.Session.Pinned && !row.Session.Archived {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		if first < 0 {
			return
		}
		if to <= first {
			anchor = rows[first].Session.ID
		} else if moved.Pinned || to <= last+1 {
			anchor = rows[last].Session.ID
			after = true
		} else {
			return
		}
	}
	if anchor == moved.ID {
		return
	}
	rank := 0
	for i, pin := range pins {
		if pin.ID == anchor {
			rank = i
			if after {
				rank++
			}
			break
		}
	}
	if moved.Pinned && rank == moved.PinOrder {
		return
	}
	pinned := true
	a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: moved.ID, Pinned: &pinned, PinOrder: &rank}})
}
