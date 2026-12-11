package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

func (a *app) projectActions(k tokens, project projectRow) {
	disabled := a.busy || !a.link.connected()
	// TODO(mygo 1.0): barIconMenu no longer takes a context: give the key to the element it makes with .Key
	barIconMenu(k, "more-horizontal", a.t("Project actions"), disabled, func(menu *ui.Menu) {
		menu.Item(a.t("New conversation")).ID("new-conversation").OnClick(func() {
			a.createForProject(project.ID)
		})
		a.markProjectReadMenuItem(menu, project, disabled)
	})
}

func (a *app) markProjectReadMenuItem(menu *ui.Menu, project projectRow, disabled bool) {
	menu.Item(a.t("Mark all as read")).ID("mark-all-read").Disabled(disabled || !project.Unread).OnClick(func() {
		a.markProjectRead(project.ID)
	})
}

func (a *app) markProjectRead(projectID string) {
	l := a.link
	a.notice = ""
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := l.markProjectRead(ctx, projectID); err != nil {
			a.update(func() {
				if a.link == l && a.projectID == projectID && a.tab() == tabConversations {
					a.notice = a.describe(err)
				}
			})
		}
	}()
}

func (l *link) markProjectRead(ctx context.Context, projectID string) error {
	for _, project := range l.projects() {
		if project.ID != projectID {
			continue
		}
		var firstErr error
		for _, row := range project.Sessions {
			if err := ctx.Err(); err != nil {
				return err
			}
			if row.Unread {
				if err := l.markSessionRead(ctx, row.ID); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
		return firstErr
	}
	return nil
}

func (l *link) markSessionRead(ctx context.Context, sessionID string) error {
	session, ok := l.session(sessionID)
	if !ok || !session.Unread {
		return nil
	}
	unread := false
	return l.executeConversationAction(ctx, contracts.Command{
		Kind: "session.update", Session: &contracts.SessionUpdate{ID: sessionID, Unread: &unread},
	})
}
