package main

import (
	"cmp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
)

type conversationSearchState struct {
	owner *link
	open  *ui.Signal[bool]
	query *ui.Signal[string]
}

type conversationSearchResult struct {
	id, title, project, branch string
	archived                   bool
	updated                    time.Time
	score                      int
}

func (a *app) conversationSearch() *conversationSearchState {
	state := &a.search
	if state.owner != a.link {
		*state = conversationSearchState{owner: a.link, open: ui.NewSignal(false), query: ui.NewSignal("")}
	}
	return state
}

func (a *app) conversationSearchButton(k tokens) {
	state := a.conversationSearch()
	// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
	barIcon(k, "magnifer", a.t("Search conversations"), false, func() {
		state.query.Set("")
		state.open.Set(true)
	})
}

func (a *app) conversationSearchSheet(k tokens) {
	state := a.conversationSearch()
	if a.tab() != tabConversations || !a.link.canSearchConversations() {
		state.open.Set(false)
		return
	}

	label := a.t("Search conversations")
	closeSearch := func() { state.open.Set(false) }
	phoneBottomSheet(k, state.open, label, func() {
		ui.Shortcut(0, ui.KeyBack, closeSearch)
		// TODO(mygo 1.0): .PaddingX(k.BarEdgeInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Padding(0, k.BarEdgeInset, 0, k.BarEdgeInset)).Children(func() {
			// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
			ui.TextInput(state.query).Search().Label(label).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "close", a.t("Close search"), false, closeSearch)
		})

		ui.DynamicOn(state.query.Get, func(input string) {
			query := strings.TrimSpace(input)
			currentID := ""
			if a.screen == screenTranscript && !a.drafting {
				currentID = a.openSession
			}
			rows := a.link.searchConversations(query, currentID, a.deviceLabel(), a.t("Unassigned"))
			status := a.t("%d matches", len(rows))
			switch {
			case len(rows) == 0 && query == "":
				status = a.t("No conversations")
			case len(rows) == 0:
				status = a.t("No results")
			case query == "":
				status = a.t("Recent Threads")
			}
			// TODO(mygo 1.0): cardNote no longer takes a context: give the key to the element it makes with .Key
			cardNote(k, status, k.Muted).Role(ui.RoleStatus).Label(status)
			ui.ScrollView().Key("conversation-search-results").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				for _, result := range rows {
					archived := ""
					if result.archived {
						archived = a.t(i18n.ArchivedConversation)
					}
					// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
					cardRow(k, cardRowOptions{
						Glyph: icon("chat-round-line"), Label: result.title,
						Subtitle: joinReading(result.project, result.branch, archived),
						Chevron:  true,
						OnClick: func() {
							if _, found := a.link.session(result.id); state.open.Get() && state.owner == a.link && found {
								closeSearch()
								a.open(result.id)
							}
						},
					}).Focusable()
				}
			})
		})
	})
}

func (l *link) canSearchConversations() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.phase == phaseLive || len(l.mirror.state.Sessions) > 0
}

// Search reads the session headers already sent by the selected host. The
// transcript is still loaded by the normal conversation navigation.
func (l *link) searchConversations(query, currentID, host, unassigned string) []conversationSearchResult {
	l.mu.Lock()
	state := l.mirror.state
	sessions := slices.Clone(state.Sessions)
	projects := slices.Clone(state.Projects)
	devices := slices.Clone(state.Devices)
	l.mu.Unlock()

	projectNames := make(map[string]string, len(projects))
	for _, project := range registeredProjectRows(projects) {
		projectNames[project.ID] = project.Name
	}
	deviceNames := make(map[string]string, len(devices))
	for _, device := range devices {
		deviceNames[device.ID] = device.Name
	}
	terms := strings.Fields(strings.ToLower(query))
	rows := make([]conversationSearchResult, 0)
	for _, session := range sessions {
		if !session.TopLevel() || session.ID == "" {
			continue
		}
		if len(terms) == 0 && (session.Archived || session.ID == currentID) {
			continue
		}
		project := projectNames[session.ProjectID]
		if project == "" {
			project = unassigned
		}
		row := conversationSearchResult{
			id: session.ID, title: sessionTitle(session), project: project, branch: session.Branch,
			archived: session.Archived, updated: session.UpdatedAt,
		}
		if len(terms) > 0 {
			device := deviceNames[session.DeviceID]
			if device == "" {
				device = host
			}
			row.score = row.matchScore(terms, device)
			if row.score == 0 {
				continue
			}
			if row.archived {
				row.score /= 2
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b conversationSearchResult) int {
		if score := cmp.Compare(b.score, a.score); score != 0 {
			return score
		}
		if activity := b.updated.Compare(a.updated); activity != 0 {
			return activity
		}
		return strings.Compare(a.id, b.id)
	})
	if len(terms) == 0 {
		const recentLimit = 20
		return rows[:min(recentLimit, len(rows))]
	}
	return rows
}

func (r conversationSearchResult) matchScore(terms []string, device string) int {
	fields := [...]struct {
		text   string
		weight int
	}{
		{strings.ToLower(r.title), 100},
		{strings.ToLower(r.project), 40},
		{strings.ToLower(r.branch), 30},
		{strings.ToLower(device), 20},
	}
	score := 0
	for _, term := range terms {
		best := 0
		for _, field := range fields {
			if strings.HasPrefix(field.text, term) {
				best = max(best, field.weight+field.weight/2)
			} else if strings.Contains(field.text, term) {
				best = max(best, field.weight)
			}
		}
		if best == 0 {
			return 0
		}
		score += best
	}
	return score
}
