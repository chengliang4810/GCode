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
	open := func(local bool) *App {
		a := testApp(t, "default")
		a.deviceID = "local"
		if local {
			a.messageDrafts = OpenMessageDrafts(path)
		}
		return a
	}
	a := open(true)
	a.draft = "  本机新对话\n第二行  "
	a.selectSession("chat-0")
	a.draft = "已有会话正文"
	a.attachments = []contracts.Attachment{{ID: "test"}}
	ui.NewTester(a.View, 900, 880)
	a.Close()

	remote := open(false)
	remote.selectSession("chat-0")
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
	reopened.selectSession("chat-0")
	if reopened.draft != "已有会话正文" || len(reopened.attachments) != 0 {
		t.Fatalf("restored draft = %q, with %d attachments", reopened.draft, len(reopened.attachments))
	}
	holdSendJobs(t, reopened)
	if !reopened.send(reopened.draft) {
		t.Fatal("send refused")
	}
	command := nextSendJob(t, reopened)
	if err := reopened.executeCommand(command); err != nil {
		t.Fatal(err)
	}
	if got := OpenMessageDrafts(path).get("chat-0"); got != "" {
		t.Fatalf("accepted send left draft %q on disk before shutdown", got)
	}
}

func TestMessageDraftsRestoreFailedSend(t *testing.T) {
	a := testApp(t, "default")
	path := filepath.Join(t.TempDir(), "drafts.json")
	a.messageDrafts = OpenMessageDrafts(path)
	a.selectSession("chat-0")
	holdSendJobs(t, a)
	a.draft = "待重试正文"
	if !a.send(a.draft) {
		t.Fatal("send refused")
	}
	command := nextSendJob(t, a)
	a.selectSession("")
	a.commandFinished(command, errors.New("send failed"))
	a.Close()
	if got := OpenMessageDrafts(path).get("chat-0"); got != "待重试正文" {
		t.Fatalf("failed send restored %q", got)
	}
}
