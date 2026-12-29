package session

import (
	"errors"
	"slices"
	"sort"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/reorder"
)

type SessionRecords interface {
	EnsureLoaded(id string) error
	MarkDirty(...string)
}

type Library struct {
	state   *contracts.Snapshot
	journal SessionRecords
}

func NewLibrary(state *contracts.Snapshot, journal SessionRecords) Library {
	return Library{state: state, journal: journal}
}

func (e Library) Creation(requestID string) (contracts.Session, bool) {
	if requestID != "" {
		for _, s := range e.state.Sessions {
			if s.CreationRequestID == requestID {
				return s, true
			}
		}
	}
	return contracts.Session{}, false
}

func (e Library) Submitted(requestID string) bool {
	if requestID == "" {
		return false
	}
	for _, run := range e.state.Runs {
		if run.RequestID == requestID {
			return true
		}
	}
	for _, queued := range e.state.Queue {
		if queued.RequestID == requestID {
			return true
		}
	}
	return false
}

func (e Library) RetryTarget(command contracts.RetryMessage) (contracts.Session, error) {
	if command.RunID == "" || contracts.RetryableRunID(*e.state, command.SessionID) != command.RunID {
		return contracts.Session{}, contracts.ErrRunChanged
	}
	return e.state.Sessions[e.state.SessionIndex(command.SessionID)], nil
}

func (e Library) GroupIndex(id string) int {
	return slices.IndexFunc(e.state.SessionGroups, func(g contracts.SessionGroup) bool { return g.ID == id })
}

func (e Library) ReorderSession(command contracts.ReorderSession) ([]string, error) {
	input := command.Reorder
	index := e.state.SessionIndex(input.SourceID)
	if index < 0 {
		return nil, errors.New("session not found")
	}
	source := e.state.Sessions[index]
	if !reorderableSession(source) {
		return nil, errors.New("only active top-level conversations can be reordered")
	}
	if input.GroupID != "" && e.GroupIndex(input.GroupID) < 0 {
		return nil, errors.New("session group not found")
	}
	members := e.groupMembers(input.GroupID)
	sourceFound := slices.ContainsFunc(members, func(session contracts.Session) bool { return session.ID == source.ID })
	if input.TargetID != "" && !slices.ContainsFunc(members, func(session contracts.Session) bool { return session.ID == input.TargetID }) {
		return nil, errors.New("reorder target is not in the destination group")
	}
	var err error
	if input.TargetID != "" {
		if !sourceFound {
			members = append(members, source)
		}
		members, err = reorder.Move(members, input.SourceID, input.TargetID, input.After,
			func(session contracts.Session) string { return session.ID })
		if err != nil {
			return nil, err
		}
	} else {
		members = slices.DeleteFunc(members, func(session contracts.Session) bool { return session.ID == source.ID })
		members = append(members, source)
	}
	ids, err := e.loadMembers(members)
	if err != nil {
		return nil, err
	}
	for rank, session := range members {
		member := &e.state.Sessions[e.state.SessionIndex(session.ID)]
		member.GroupID = input.GroupID
		member.GroupOrder = rank
		e.journal.MarkDirty(member.ID)
	}
	return ids, nil
}

func reorderableSession(session contracts.Session) bool {
	return session.ID != "" && !session.Pinned && !session.Archived && session.TopLevel()
}

func (e Library) groupMembers(groupID string) []contracts.Session {
	var members []contracts.Session
	for _, session := range e.state.Sessions {
		if session.GroupID == groupID && reorderableSession(session) {
			members = append(members, session)
		}
	}
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].GroupOrder != members[j].GroupOrder {
			return members[i].GroupOrder < members[j].GroupOrder
		}
		if !members[i].UpdatedAt.Equal(members[j].UpdatedAt) {
			return members[i].UpdatedAt.After(members[j].UpdatedAt)
		}
		return members[i].ID < members[j].ID
	})
	return members
}

func (e Library) ReorderProjectSession(input *contracts.ReorderInput) ([]string, error) {
	index := e.state.SessionIndex(input.SourceID)
	if index < 0 {
		return nil, errors.New("session not found")
	}
	source := e.state.Sessions[index]
	if source.ProjectID == "" || !reorderableSession(source) {
		return nil, errors.New("only active top-level project conversations can be reordered")
	}
	var members []contracts.Session
	for _, session := range e.state.Sessions {
		if session.ProjectID == source.ProjectID && reorderableSession(session) {
			members = append(members, session)
		}
	}
	slices.SortStableFunc(members, contracts.CompareProjectSessions)
	members, err := reorder.Move(members, input.SourceID, input.TargetID, input.After,
		func(session contracts.Session) string { return session.ID })
	if err != nil {
		return nil, err
	}
	ids, err := e.loadMembers(members)
	if err != nil {
		return nil, err
	}
	for rank, id := range ids {
		e.state.Sessions[e.state.SessionIndex(id)].ProjectOrder = rank + 1
		e.journal.MarkDirty(id)
	}
	return ids, nil
}

// Load every affected record before assigning ranks so lazy loading cannot undo a move.
func (e Library) loadMembers(members []contracts.Session) ([]string, error) {
	ids := make([]string, len(members))
	for i, member := range members {
		if err := e.journal.EnsureLoaded(member.ID); err != nil {
			return nil, err
		}
		ids[i] = member.ID
	}
	return ids, nil
}

func (e Library) CreateGroup(command contracts.CreateGroup) error {
	title := strings.TrimSpace(command.Text)
	if title == "" {
		return errors.New("group title is required")
	}
	order := 0
	for _, group := range e.state.SessionGroups {
		order = max(order, group.Order+1)
	}
	e.state.SessionGroups = append(e.state.SessionGroups, contracts.SessionGroup{ID: contracts.NewID("group"), Title: title, Order: order})
	return nil
}

func (e Library) RenameGroup(command contracts.RenameGroup) error {
	index := e.GroupIndex(command.ID)
	if index < 0 {
		return errors.New("session group not found")
	}
	title := strings.TrimSpace(command.Text)
	if title == "" {
		return errors.New("group title is required")
	}
	e.state.SessionGroups[index].Title = title
	return nil
}

func (e Library) DeleteGroup(command contracts.DeleteGroup) ([]string, error) {
	index := e.GroupIndex(command.ID)
	if index < 0 {
		return nil, errors.New("session group not found")
	}
	removed := e.state.SessionGroups[index].ID
	memberIDs := make([]string, 0)
	for _, session := range e.state.Sessions {
		if session.GroupID == removed {
			memberIDs = append(memberIDs, session.ID)
		}
	}
	memberSet := make(map[string]struct{}, len(memberIDs))
	for _, sessionID := range memberIDs {
		memberSet[sessionID] = struct{}{}
		if err := e.journal.EnsureLoaded(sessionID); err != nil {
			return nil, err
		}
	}

	e.state.SessionGroups = slices.Delete(e.state.SessionGroups, index, index+1)
	for i := range e.state.Sessions {
		if _, ok := memberSet[e.state.Sessions[i].ID]; ok {
			e.state.Sessions[i].GroupID = ""
			e.state.Sessions[i].GroupOrder = 0
			e.journal.MarkDirty(e.state.Sessions[i].ID)
		}
	}
	return memberIDs, nil
}

func (e Library) ReorderGroup(command contracts.ReorderGroup) error {
	groups, err := reorder.Move(e.state.SessionGroups, command.Reorder.SourceID, command.Reorder.TargetID, command.Reorder.After,
		func(group contracts.SessionGroup) string { return group.ID })
	if err != nil {
		return err
	}
	for i := range groups {
		groups[i].Order = i
	}
	e.state.SessionGroups = groups
	return nil
}

func (e Library) Edit(session *contracts.Session, change contracts.UpdateSession) error {
	if change.Title != nil {
		session.Title = *change.Title
		session.TitlePlaceholder = false
	}
	if change.Pinned != nil {
		session.Pinned = *change.Pinned
	}
	if change.Unread != nil {
		session.Unread = *change.Unread
	}
	if change.PinOrder != nil {
		session.PinOrder = *change.PinOrder
	}
	if change.GroupID != nil {
		if *change.GroupID != "" && e.GroupIndex(*change.GroupID) < 0 {
			return errors.New("session group not found")
		}
		session.GroupID = *change.GroupID
	}
	if change.GroupOrder != nil {
		session.GroupOrder = *change.GroupOrder
	}
	return nil
}
