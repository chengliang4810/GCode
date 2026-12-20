package desktop

import (
	"errors"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func TestMessageDraftsRestoreAndClearAfterSend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "drafts.json")
	original := testApp(t)
	firstID := original.state.Sessions[0].ID
	open := func(local bool) *App {
		options := Options{KeepServiceOpen: true}
		if local {
			options.MessageDrafts = OpenMessageDrafts(path)
		}
		app, err := NewWithOptions(original.service, options)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(app.Close)
		return app
	}
	a := open(true)
	a.draft = "  本机新对话\n第二行  "
	a.selectSession(firstID)
	a.draft = "已有会话正文"
	a.attachments = []contracts.Attachment{{ID: "test"}}
	ui.NewTester(a.View, 900, 880)
	a.Close()

	remote := open(false)
	remote.selectSession(firstID)
	if remote.draft != "" {
		t.Fatal("remote view restored local text")
	}
	remote.draft = "remote text"
	remote.Close()

	reopened := open(true)
	defer reopened.Close()
	reopened.restoreSessionView("")
	if reopened.draft != "  本机新对话\n第二行  " {
		t.Fatalf("canvas draft = %q", reopened.draft)
	}
	reopened.selectSession(firstID)
	if reopened.draft != "已有会话正文" || len(reopened.attachments) != 0 {
		t.Fatalf("restored draft = %q, with %d attachments", reopened.draft, len(reopened.attachments))
	}
	holdDesktopJobs(t, reopened)
	if !reopened.send(reopened.draft, "") {
		t.Fatal("send refused")
	}
	command := nextSendJob(t, reopened)
	if err := reopened.executeOperation(command); err != nil {
		t.Fatal(err)
	}
	if got := OpenMessageDrafts(path).get(firstID); got != "" {
		t.Fatalf("accepted send left draft %q on disk before shutdown", got)
	}
}

func TestMessageDraftsRestoreFailedSend(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	path := filepath.Join(t.TempDir(), "drafts.json")
	a.messageDrafts = OpenMessageDrafts(path)
	a.selectSession(firstID)
	holdDesktopJobs(t, a)
	a.draft = "待重试正文"
	if !a.send(a.draft, "") {
		t.Fatal("send refused")
	}
	command := nextSendJob(t, a)
	a.selectSession("")
	a.commandFinished(command, errors.New("send failed"))
	a.Close()
	if got := OpenMessageDrafts(path).get(firstID); got != "待重试正文" {
		t.Fatalf("failed send restored %q", got)
	}
}
