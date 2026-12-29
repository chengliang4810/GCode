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
	reopened.restoreSessionView("", false)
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

func TestMessageDraftsCloseWithQueuedSends(t *testing.T) {
	for _, state := range []string{"queued", "newer input", "retry", "accepted before callback", "rejected before callback", "deleted"} {
		t.Run(state, func(t *testing.T) {
			original := testApp(t)
			path := filepath.Join(t.TempDir(), "drafts.json")
			open := func() *App {
				app, err := NewWithOptions(original.service, Options{KeepServiceOpen: true, MessageDrafts: OpenMessageDrafts(path)})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(app.Close)
				return app
			}
			a := open()
			main := a.state.Sessions[0].ID
			a.selectSession(main)
			child := createSideSession(t, a)
			a.workspace.OpenSession(child.ID)
			tt := ui.NewTester(a.View, 1600, 1000)
			holdDesktopJobs(t, a)
			const mainText, sideText = "  Main text  ", "  Side text  "
			for _, input := range []struct{ label, text string }{{"Message", mainText}, {"Message to " + child.Title, sideText}} {
				if err := tt.Focus(input.label); err != nil {
					t.Fatal(err)
				}
				tt.Type(input.text)
				tt.Key(0, ui.KeyEnter)
				tt.Frame()
			}
			commands := queuedOperations[contracts.SendMessage](a)
			if len(commands) != 2 || commands[0].SessionID != main || commands[1].SessionID != child.ID ||
				a.draft != "" || a.sideComposer(child.ID).Draft != "" {
				t.Fatalf("expected two cleared, queued drafts, got %+v", commands)
			}
			wantMain, wantSide := mainText, sideText
			switch state {
			case "queued", "newer input":
				if state == "newer input" {
					for _, label := range []string{"Message", "Message to " + child.Title} {
						if err := tt.Focus(label); err != nil {
							t.Fatal(err)
						}
						tt.Type("Next")
						tt.Frame()
					}
					if a.prompt.raw != "Next" || a.sideComposer(child.ID).prompt.raw != "Next" {
						t.Fatal("unaccepted messages reappeared in active editors")
					}
					wantMain += "\n\nNext"
					wantSide += "\n\nNext"
				}
				if err := a.messageDrafts.flush(); err != nil {
					t.Fatal(err)
				}
				pending := OpenMessageDrafts(path)
				if pending.get(main) != wantMain || pending.get(child.ID) != wantSide {
					t.Errorf("queued drafts on disk = %q / %q", pending.get(main), pending.get(child.ID))
				}
			case "retry":
				for range commands {
					job := <-a.jobs
					a.finishDispatchedCommand(job, errors.New("rejected"))
					a.retryLocalSend(job.Operation.(contracts.SendMessage).RequestID)
				}
				if len(queuedOperations[contracts.SendMessage](a)) != 2 || a.draft != "" || a.sideComposer(child.ID).Draft != "" {
					t.Fatal("retry did not enqueue and clear both drafts")
				}
			case "accepted before callback", "rejected before callback":
				for range commands {
					command := (<-a.jobs).Operation.(contracts.SendMessage)
					if state == "rejected before callback" {
						command.ModelID = "missing-model"
						if err := a.executeOperation(command); err == nil {
							t.Fatal("host accepted invalid model")
						}
					} else if err := a.executeOperation(command); err != nil {
						t.Fatal(err)
					}
				}
				if state == "accepted before callback" {
					wantMain, wantSide = "", ""
				}
			case "deleted":
				desktopExecute(t, a.service, contracts.DeleteSession{ID: main})
				a.apply(desktopSnapshot(t, a.service))
				wantMain, wantSide = "", ""
			}
			a.Close()
			if state != "accepted before callback" && state != "deleted" {
				snap := desktopSnapshot(t, original.service, main, child.ID)
				if len(snap.Messages[main])+len(snap.Messages[child.ID])+len(snap.Queue) != 0 {
					t.Fatal("shutdown sent an unaccepted draft")
				}
			}
			disk := OpenMessageDrafts(path)
			if disk.get(main) != wantMain || disk.get(child.ID) != wantSide {
				t.Errorf("saved drafts = %q / %q, want %q / %q", disk.get(main), disk.get(child.ID), wantMain, wantSide)
			}
			if state == "deleted" {
				return
			}
			reopened := open()
			reopened.selectSession(main)
			reopened.workspace.OpenSession(child.ID)
			ui.NewTester(reopened.View, 1600, 1000).Frame()
			if reopened.prompt.raw != wantMain || reopened.sideComposer(child.ID).prompt.raw != wantSide {
				t.Fatalf("reopened editors = %q / %q", reopened.prompt.raw, reopened.sideComposer(child.ID).prompt.raw)
			}
		})
	}
}

func TestMessageDraftsSettleOnlyAcceptedRequest(t *testing.T) {
	a := testApp(t)
	id := a.state.Sessions[0].ID
	path := filepath.Join(t.TempDir(), "drafts.json")
	a.messageDrafts = OpenMessageDrafts(path)
	a.selectSession(id)
	holdDesktopJobs(t, a)
	for _, text := range []string{"same", "same", "  third\n"} {
		a.replaceDraft(id, nil, composerDraft{text: text})
		if !a.send(text, "") {
			t.Fatal("send refused")
		}
	}
	first := <-a.jobs
	if err := a.executeOperation(first.Operation); err != nil {
		t.Fatal(err)
	}
	a.replaceDraft(id, nil, composerDraft{text: "new"})
	a.selectSession("")
	a.Close()
	const want = "same\n\n  third\n\n\nnew"
	if got := OpenMessageDrafts(path).get(id); got != want || a.messageDrafts.get(id) != want {
		t.Fatalf("disk and retired profile = %q / %q, want %q", got, a.messageDrafts.get(id), want)
	}
}

func TestMessageDraftsQueuedCanvasCloseAndDiscard(t *testing.T) {
	for _, discard := range []bool{false, true} {
		a := testApp(t)
		path := filepath.Join(t.TempDir(), "drafts.json")
		a.messageDrafts = OpenMessageDrafts(path)
		holdDesktopJobs(t, a)
		const text = "  pending canvas  "
		if a.sessionID != "" || !a.send(text, "") {
			t.Fatal("canvas send refused")
		}
		command := nextSendJob(t, a)
		want := text
		if discard {
			a.newConversation()
			want = ""
		}
		a.Close()
		if err := a.executeOperation(command); err == nil {
			t.Fatal("a retired window executed a queued send")
		}
		if got := OpenMessageDrafts(path).get(""); got != want {
			t.Fatalf("discard=%t, recovered %q, want %q", discard, got, want)
		}
	}
}
