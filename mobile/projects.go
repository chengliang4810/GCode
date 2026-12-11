package main

import (
	"context"
	"path"
	"sort"
	"strings"
	"time"
	"unicode"

	"gcode/internal/contracts"
)

const unassignedProjectID = "mobile:unassigned"

type projectRow struct {
	ID           string
	Name         string
	Path         string
	Icon         string
	Sessions     []sessionRow
	Latest       sessionRow
	Updated      time.Time
	Unread       bool
	Preview      string
	MosaicTitles []string
}

func projectSessionRows(project projectRow, query string) []sessionRow {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" || strings.Contains(strings.ToLower(project.Name), query) {
		return project.Sessions
	}
	var rows []sessionRow
	for _, row := range project.Sessions {
		if strings.Contains(strings.ToLower(row.Title), query) {
			rows = append(rows, row)
		}
	}
	return rows
}

func (a *app) stepConversation(step int) bool {
	for _, project := range a.link.projects() {
		rows := project.Sessions
		if project.ID == a.projectID {
			rows = projectSessionRows(project, a.projectQuery.Peek())
		}
		for index, row := range rows {
			if row.ID != a.openSession {
				continue
			}
			next := index + step
			if next == len(rows) && !a.busy && !a.deviceNavigation().newChat.submitting {
				a.createForProject(project.ID)
				a.deviceNavigation().newChat.swipeReturnSession = row.ID
				return true
			}
			if next >= 0 && next < len(rows) {
				a.open(rows[next].ID)
				return true
			}
			return false
		}
	}
	return false
}

func projectRows(state contracts.Snapshot) []projectRow {
	rows := registeredProjectRows(state.Projects)
	index := make(map[string]int, len(state.Projects))
	for i, row := range rows {
		index[row.ID] = i
	}
	for _, session := range sessionRows(state) {
		rowIndex, exists := index[session.ProjectID]
		if !exists {
			rowIndex, exists = index[unassignedProjectID]
			if !exists {
				rowIndex = len(rows)
				index[unassignedProjectID] = rowIndex
				rows = append(rows, projectRow{ID: unassignedProjectID})
			}
		}
		row := &rows[rowIndex]
		row.Sessions = append(row.Sessions, session)
		row.Unread = row.Unread || session.Unread
		if row.Latest.ID == "" || activityBefore(session, row.Latest) {
			row.Latest = session
			row.Updated = session.Updated
		}
	}
	for i := range rows {
		row := &rows[i]
		row.Preview = row.Latest.Preview
		if row.Preview == "" {
			row.Preview = row.Latest.Title
		}
		row.MosaicTitles = projectMosaicTitles(row.Sessions)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if !a.Updated.Equal(b.Updated) {
			return a.Updated.After(b.Updated)
		}
		nameA, nameB := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if nameA != nameB {
			return nameA < nameB
		}
		return a.ID < b.ID
	})
	return rows
}

func activityBefore(a, b sessionRow) bool {
	if !a.Updated.Equal(b.Updated) {
		return a.Updated.After(b.Updated)
	}
	return a.ID < b.ID
}

// The detail list honors pins. The mosaic instead represents the chats most
// recently active, keeping at most nine candidates even for large projects.
func projectMosaicTitles(sessions []sessionRow) []string {
	var buffer [9]sessionRow
	recent := buffer[:0]
	for _, row := range sessions {
		pos := sort.Search(len(recent), func(i int) bool { return activityBefore(row, recent[i]) })
		if pos == len(buffer) {
			continue
		}
		if len(recent) < len(buffer) {
			recent = recent[:len(recent)+1]
		}
		copy(recent[pos+1:], recent[pos:])
		recent[pos] = row
	}
	titles := make([]string, 0, len(recent))
	for _, row := range recent {
		titles = append(titles, row.Title)
	}
	return titles
}

// Project rows reuse the transcript tails already held for this device. A
// background conversation may have no cached body, so the row can use its title
// without loading a transcript or creating one extra request per project.
func latestMessagePreview(messages []contracts.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		message := messages[i]
		if message.Role != "user" && message.Role != "assistant" {
			continue
		}
		for j := len(message.Blocks) - 1; j >= 0; j-- {
			block := message.Blocks[j]
			if block.Kind == "text" {
				if preview := compactPreview(block.Text); preview != "" {
					return preview
				}
			}
		}
	}
	return ""
}

func compactPreview(body string) string {
	const limit = 240
	var preview strings.Builder
	var space bool
	count := 0
	for _, r := range body {
		if unicode.IsSpace(r) {
			space = count > 0
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		if count == limit || space && count == limit-1 {
			preview.WriteRune('…')
			break
		}
		if space {
			preview.WriteByte(' ')
			count++
			space = false
		}
		preview.WriteRune(r)
		count++
	}
	return preview.String()
}

func registeredProjectRows(projects []contracts.Project) []projectRow {
	rows := make([]projectRow, 0, len(projects))
	for _, project := range projects {
		name := project.Name
		if name == "" && project.Path != "" {
			name = path.Base(strings.ReplaceAll(project.Path, "\\", "/"))
		}
		if name == "" {
			name = project.ID
		}
		rows = append(rows, projectRow{ID: project.ID, Name: name, Path: project.Path, Icon: project.Icon})
	}
	return rows
}

func (l *link) projects() []projectRow {
	l.mu.Lock()
	defer l.mu.Unlock()
	return projectRows(l.mirror.state)
}

func (l *link) fileProjects() []projectRow {
	l.mu.Lock()
	defer l.mu.Unlock()
	rows := registeredProjectRows(l.mirror.state.Projects)
	folders := rows[:0]
	for _, row := range rows {
		if row.Path != "" {
			folders = append(folders, row)
		}
	}
	return folders
}

func (a *app) visibleProjects() []projectRow {
	rows := a.link.projects()
	query := strings.ToLower(strings.TrimSpace(a.projectQuery.Peek()))
	if query == "" {
		return rows
	}
	matched := rows[:0]
	for _, row := range rows {
		if row.ID == unassignedProjectID {
			row.Name = a.t("Conversations")
		}
		if projectMatches(row, query) {
			matched = append(matched, row)
		}
	}
	return matched
}

func projectMatches(project projectRow, query string) bool {
	if strings.Contains(strings.ToLower(project.Name), query) {
		return true
	}
	for _, row := range project.Sessions {
		if strings.Contains(strings.ToLower(row.Title), query) {
			return true
		}
	}
	return false
}

func (l *link) projectFiles(ctx context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilesResult, error) {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return contracts.ProjectFilesResult{}, fail("Not connected to a host.")
	}
	result, err := client.ListProjectFiles(ctx, request)
	if err != nil {
		return contracts.ProjectFilesResult{}, wrap(err, "The host could not list the working directory.")
	}
	return result, nil
}

func (l *link) previewProjectFile(ctx context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilePreview, error) {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return contracts.ProjectFilePreview{}, fail("Not connected to a host.")
	}
	result, err := client.PreviewProjectFile(ctx, request)
	if err != nil {
		return contracts.ProjectFilePreview{}, wrap(err, "The host could not preview the file.")
	}
	return result, nil
}
