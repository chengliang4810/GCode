package main

import (
	"context"
	"errors"
	"net"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

// trajectoryPanel owns an in-memory summary for the visible conversation only.
type trajectoryPanel struct {
	open      bool
	owner     *link
	client    *remote.Client
	sessionID string
	request   *trajectoryRead
	data      contracts.ModelTrajectorySummary
	problem   string
}

type trajectoryRead struct {
	cancel context.CancelFunc
}

// trajectoryConnection uses the host setting from the live subscription.
func (l *link) trajectoryConnection(sessionID string) (*remote.Client, context.Context) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := &l.mirror.state
	if l.phase != phaseLive || !state.Settings.General.CallTrajectoryEnabled {
		return nil, nil
	}
	for _, session := range state.Sessions {
		if session.ID == sessionID {
			return l.client, l.conn
		}
	}
	return nil, nil
}

func (a *app) callTrajectoryAvailable(sessionID string) bool {
	if !a.isTrajectoryConversation(sessionID) {
		return false
	}
	client, conn := a.link.trajectoryConnection(sessionID)
	return client != nil && conn != nil
}

func (a *app) isTrajectoryConversation(sessionID string) bool {
	return a.screen == screenTranscript && !a.drafting && sessionID != "" && a.openSession == sessionID
}

func (a *app) openCallTrajectory(p *trajectoryPanel, sessionID string) {
	if !a.isTrajectoryConversation(sessionID) {
		return
	}
	client, conn := a.link.trajectoryConnection(sessionID)
	if client == nil || conn == nil {
		return
	}
	p.close()
	*p = trajectoryPanel{open: true, owner: a.link, client: client, sessionID: sessionID}
	a.refreshCallTrajectory(p)
}

func (p *trajectoryPanel) close() {
	if p.request != nil {
		p.request.cancel()
	}
	*p = trajectoryPanel{}
}

func (a *app) currentTrajectoryConnection(p *trajectoryPanel) context.Context {
	if !p.open || p.owner != a.link || !a.isTrajectoryConversation(p.sessionID) {
		return nil
	}
	client, conn := p.owner.trajectoryConnection(p.sessionID)
	if client == nil || client != p.client {
		return nil
	}
	return conn
}

func (a *app) refreshCallTrajectory(p *trajectoryPanel) {
	if p.request != nil {
		return
	}
	conn := a.currentTrajectoryConnection(p)
	if conn == nil {
		p.close()
		return
	}
	ctx, cancel := context.WithCancel(conn)
	request := &trajectoryRead{cancel: cancel}
	p.request, p.problem = request, ""
	client, id := p.client, p.sessionID
	a.repaint()
	read := func() {
		defer cancel()
		result, err := client.ReadModelTrajectorySummary(ctx, id)
		a.update(func() { a.finishCallTrajectory(p, request, result, err) })
	}
	if a.win == nil {
		read()
		return
	}
	go read()
}

func (a *app) finishCallTrajectory(p *trajectoryPanel, request *trajectoryRead, result contracts.ModelTrajectorySummary, err error) {
	if p.request != request {
		return
	}
	if a.currentTrajectoryConnection(p) == nil {
		p.close()
		return
	}
	p.request = nil
	if err != nil {
		// Diagnostic reads may fail with raw host or transport text. The panel
		// always uses a catalog message without appending the underlying error.
		p.problem = "Refresh failed"
		var networkError net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkError) && networkError.Timeout() {
			p.problem = "The host took too long to answer."
		}
		return
	}
	p.data = result
}
