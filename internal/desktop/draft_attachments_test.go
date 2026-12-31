package desktop

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/storage"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestDraftDeletionPrunesOnlyMissingSessionOnDisk(t *testing.T) {
	a := testApp(t)
	path := filepath.Join(t.TempDir(), "drafts.json")
	a.messageDrafts = OpenMessageDrafts(path)
	id, other := a.state.Sessions[0].ID, a.state.Sessions[1].ID
	title := a.state.Sessions[0].Title
	a.draft = "Canvas"
	a.selectSession(id)
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Focus("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Private")
	a.selectSession(other)
	tt.Frame()
	assertDisk := func(want string) {
		t.Helper()
		if err := a.messageDrafts.flush(); err != nil {
			t.Fatal(err)
		}
		if got := OpenMessageDrafts(path).get(id); got != want {
			t.Fatalf("removed session on disk = %q want %q", got, want)
		}
	}
	assertDisk("Private")
	stale := contracts.CloneSnapshot(a.state)
	stale.Revision--
	stale.Sessions = nil
	a.apply(stale)
	assertDisk("Private")
	desktopExecute(t, a.service, contracts.ArchiveSession{ID: id, Enabled: true})
	a.apply(desktopSnapshot(t, a.service, other))
	assertDisk("Private")
	a.dispatch(contracts.ArchiveSession{ID: id, Enabled: false})
	for _, confirm := range []bool{false, true} {
		tt.Frame()
		if err := rightClickAccessible(tt, ui.RoleButton, title); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("Delete"); err != nil {
			t.Fatal(err)
		}
		if confirm {
			if err := tt.Click("Delete"); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := tt.Click("Cancel"); err != nil {
				t.Fatal(err)
			}
			assertDisk("Private")
		}
	}
	if a.hasSession(id) || a.sessionID != other {
		t.Fatal("delete changed the wrong session")
	}
	assertDisk("")
	if err := tt.Focus("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep")
	a.Close()
	reopened := OpenMessageDrafts(path)
	if _, present := reopened.text[id]; present || reopened.get(other) != "Keep" || reopened.get("") != "Canvas" {
		t.Fatalf("drafts after restart: %v", reopened.text)
	}
}

func assertDraftAsset(t *testing.T, core *host.Host, item contracts.Attachment, want bool) {
	t.Helper()
	indexed := slices.ContainsFunc(desktopSnapshot(t, core).Attachments, func(x contracts.Attachment) bool { return x.ID == item.ID })
	_, err := core.ReadResource(t.Context(), item.AssetRef)
	if indexed != want || (err == nil) != want {
		t.Errorf("attachment %s indexed=%t read error=%v want present=%t", item.ID, indexed, err, want)
	}
}

func TestDraftDiscardReleasesManagedImagesAcrossRestart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(completeChat))
	defer server.Close()
	png, err := assets.Read("app-icon.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"direct", "switch", "side", "edit remove", "edit cancel", "delete active", "delete parked", "delete side", "delete editor", "delete before import", "delete after import"} {
		t.Run(path, func(t *testing.T) {
			dir := t.TempDir()
			open := func() *host.Host {
				store, err := storage.Open(storage.Options{Directory: dir})
				if err != nil {
					t.Fatal(err)
				}
				core, err := host.Open(host.Options{Storage: store})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = core.Close() })
				return core
			}
			core := open()
			settings := desktopSnapshot(t, core).Settings
			settings.General.Language, settings.General.ThreadNamingModel = "en", "first-message"
			settings.Appearance.ReduceMotion = true
			desktopExecute(t, core, contracts.UpdateSettings{Settings: &settings})
			provider := model.Provider{ID: "draft", Name: "Draft", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "assistant"}}}
			desktopExecute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
			desktopExecute(t, core, contracts.CreateSession{Name: "Keep"})
			desktopExecute(t, core, contracts.CreateSession{Name: "Draft"})
			a, err := New(core)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			id, other := a.state.Sessions[0].ID, a.state.Sessions[1].ID
			a.selectSession(id)
			input, remove := "Message", "Remove Image.png"
			switch path {
			case "side", "delete side":
				child := createSideSession(t, a)
				a.workspace.OpenSession(child.ID)
				input, remove = "Message to "+child.Title, "Remove side attachment: Image.png"
			case "delete before import", "delete after import":
				child := createSideSession(t, a)
				a.workspace.OpenSession(child.ID)
				tt := ui.NewTester(a.View, 1600, 1000)
				if err := tt.Focus("Message to " + child.Title); err != nil {
					t.Fatal(err)
				}
				state := a.sideComposer(child.ID)
				finish := a.sideControls(child.ID, state).beginAttachmentImport()
				if path == "delete before import" {
					a.dispatch(contracts.DeleteSession{ID: id})
				}
				items, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
					SessionID: child.ID, Clipboard: &contracts.ClipboardAttachment{Name: "Image.png", MIME: "image/png", Data: png},
				})
				if path == "delete after import" {
					if err != nil || len(items) != 1 {
						t.Fatalf("import: %v %v", items, err)
					}
					assertDraftAsset(t, core, items[0], true)
					a.dispatch(contracts.DeleteSession{ID: id})
				} else if err == nil || len(items) != 0 {
					t.Fatalf("deleted session accepted import: %v %v", items, err)
				}
				finish(items, err)
				tt.Frame()
				if state.Importing != 0 || len(state.Attachments) != 0 || a.sideComposers[child.ID] != nil || len(desktopSnapshot(t, core).Attachments) != 0 {
					t.Error("late completion retained assets or restored deleted composer")
				}
				a.Close()
				reopened := open()
				if len(desktopSnapshot(t, reopened).Attachments) != 0 {
					t.Error("import survived restart")
				}
				if len(items) > 0 {
					assertDraftAsset(t, reopened, items[0], false)
				}
				return
			case "edit remove", "edit cancel", "delete editor":
				sendDesktopMessage(t, a, id, "Original")
			}
			tt := ui.NewTester(a.View, 1600, 1000)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			if path == "edit remove" || path == "edit cancel" || path == "delete editor" {
				click("Edit message")
			}
			if err := tt.Focus(input); err != nil {
				t.Fatal(err)
			}
			tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, png))))
			tt.Command("paste")
			tt.Frame()
			items := desktopSnapshot(t, core).Attachments
			if len(items) != 1 || items[0].MIME != "image/png" {
				t.Fatalf("imported: %v", items)
			}
			item := items[0]
			assertDraftAsset(t, core, item, true)
			if editor := a.messageEditors[id]; editor != nil && len(editor.staged.Attachments) != 1 {
				t.Fatal("paste did not reach history editor")
			}
			switch path {
			case "switch":
				a.selectSession(other)
				tt.Frame()
				a.selectSession(id)
				tt.Frame()
				click(remove)
				a.selectSession(other)
			case "edit cancel":
				click("Cancel")
			case "delete parked":
				a.selectSession(other)
				tt.Frame()
				a.dispatch(contracts.DeleteSession{ID: id})
			case "delete side", "delete active", "delete editor":
				a.dispatch(contracts.DeleteSession{ID: id})
			default:
				click(remove)
			}
			tt.Frame()
			assertDraftAsset(t, core, item, false)
			a.Close()
			assertDraftAsset(t, open(), item, false)
		})
	}
}

func TestDraftAttachmentOwnersProtectOtherDraftsAndSource(t *testing.T) {
	a := testApp(t)
	core := a.service.(*host.Host)
	id, other := a.state.Sessions[0].ID, a.state.Sessions[1].ID
	a.selectSession(id)
	a.centralControls().attachmentWork(contracts.AttachmentImportRequest{Clipboard: &contracts.ClipboardAttachment{Name: "shared.txt", Data: []byte("shared")}}, false)
	item := a.attachments[0]
	a.selectSession(other)
	a.attachments = []contracts.Attachment{item}
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Remove shared.txt"); err != nil {
		t.Fatal(err)
	}
	assertDraftAsset(t, core, item, true)
	a.selectSession(id)
	tt.Frame()
	holdDesktopJobs(t, a)
	if !a.send("Look", "") {
		t.Fatal("send refused")
	}
	a.releaseAttachments([]contracts.Attachment{item})
	if len(queuedOperations[contracts.ReleaseAttachment](a)) != 0 {
		t.Fatal("released in-flight attachment")
	}
	flushDesktopJobs(t, a)
	a.jobs = nil
	a.releaseAttachments([]contracts.Attachment{item})
	assertDraftAsset(t, core, item, true)
	file := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	a.centralControls().dropAttachments([]string{file})
	tt.Frame()
	if err := tt.Click("Remove source.txt"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatalf("source %q: %v", data, err)
	}
}

func TestDraftAttachmentReleaseUnderQueuePressure(t *testing.T) {
	png, err := assets.Read("app-icon.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"140 images", "already full", "close while full"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			open := func() *host.Host {
				store, err := storage.Open(storage.Options{Directory: dir})
				if err != nil {
					t.Fatal(err)
				}
				core, err := host.Open(host.Options{Storage: store})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = core.Close() })
				return core
			}
			core := open()
			desktopExecute(t, core, contracts.CreateSession{Name: "Keep"})
			desktopExecute(t, core, contracts.CreateSession{Name: "Discard"})
			a, err := New(core)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			main, other := a.state.Sessions[0].ID, a.state.Sessions[1].ID
			a.selectSession(main)
			child := createSideSession(t, a)
			side := a.sideComposer(child.ID)
			count := 140
			if scenario != "140 images" {
				count = 4
			}
			var images []contracts.Attachment
			for i := range count {
				id, target := main, &a.attachments
				if i%2 != 0 {
					id, target = child.ID, &side.Attachments
				}
				items, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
					SessionID: id, Clipboard: &contracts.ClipboardAttachment{Name: "Image.png", MIME: "image/png", Data: png},
				})
				if err != nil || len(items) != 1 {
					t.Fatalf("import %d: %v %v", i, items, err)
				}
				*target = append(*target, items[0])
				images = append(images, items[0])
			}
			a.selectSession(other)
			a.attachments = []contracts.Attachment{images[0]}
			holdDesktopJobs(t, a)
			if scenario != "140 images" {
				a.jobs = make(chan appJob, 1)
				a.dispatch(contracts.AcknowledgeSession{SessionID: other})
			}
			desktopExecute(t, core, contracts.DeleteSession{ID: main})
			a.apply(desktopSnapshot(t, core, other))
			if a.hasSession(main) || a.hasSession(child.ID) {
				t.Fatal("deleted conversation or side chat still visible")
			}
			if scenario != "close while full" {
				for len(a.jobs) != 0 {
					flushDesktopJobs(t, a)
				}
				if left := desktopSnapshot(t, core).Attachments; len(left) != 1 || left[0].ID != images[0].ID {
					t.Errorf("after draining: %d attachments, want only the shared image", len(left))
				}
			}
			a.Close()
			reopened := open()
			assertDraftAsset(t, reopened, images[0], true)
			if left := desktopSnapshot(t, reopened).Attachments; len(left) != 1 {
				t.Fatalf("after restart: %d attachments, want 1", len(left))
			}
			for _, image := range images[1:] {
				if _, err := reopened.ReadResource(t.Context(), image.AssetRef); err == nil {
					t.Fatalf("removed image remains readable: %s", image.ID)
				}
			}
		})
	}
}

func TestDraftDiscardPreservesQueuedImage(t *testing.T) {
	a := projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	core := a.service.(*host.Host)
	id := a.state.Sessions[0].ID
	a.selectSession(id)
	desktopExecute(t, core, contracts.SendMessage{SessionID: id, Text: "Keep running"})
	png, err := assets.Read("app-icon.png")
	if err != nil {
		t.Fatal(err)
	}
	a.centralControls().attachmentWork(contracts.AttachmentImportRequest{
		Clipboard: &contracts.ClipboardAttachment{Name: "Image.png", MIME: "image/png", Data: png},
	}, false)
	if len(a.attachments) != 1 {
		t.Fatal("image not staged")
	}
	item := a.attachments[0]
	desktopExecute(t, core, contracts.SendMessage{
		SessionID: id, RunID: contracts.ActiveRunID(desktopSnapshot(t, core, id), id),
		Text: "Queued", Delivery: contracts.DeliveryFollowUp, Attachments: a.attachments,
	})
	if queue := desktopSnapshot(t, core, id).Queue; len(queue) != 1 || len(queue[0].Attachments) != 1 || queue[0].Attachments[0].ID != item.ID {
		t.Fatalf("missing image in queue: %+v", queue)
	}
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Remove Image.png"); err != nil {
		t.Fatal(err)
	}
	if len(a.attachments) != 0 {
		t.Fatal("failed to detach draft image")
	}
	assertDraftAsset(t, core, item, true)
}

func TestDraftFailedSendRetainsImportUntilLastOwnerLeaves(t *testing.T) {
	for _, exit := range []string{"dismiss", "delete", "new canvas", "late refusal"} {
		t.Run(exit, func(t *testing.T) {
			a := testApp(t)
			core := a.service.(*host.Host)
			if exit == "delete" || exit == "dismiss" {
				a.selectSession(a.state.Sessions[0].ID)
			}
			a.centralControls().attachmentWork(contracts.AttachmentImportRequest{
				Clipboard: &contracts.ClipboardAttachment{Name: "pending.txt", Data: []byte("pending")},
			}, false)
			if len(a.attachments) != 1 {
				t.Fatal("missing import")
			}
			item := a.attachments[0]
			tt := ui.NewTester(a.View, 1320, 880)
			holdDesktopJobs(t, a)
			if err := tt.Click("Send message"); err != nil {
				t.Fatal(err)
			}
			cmd := nextSendJob(t, a)
			if exit == "late refusal" {
				a.newConversation()
				assertDraftAsset(t, core, item, true)
			}
			a.commandFinished(cmd, errors.New("rejected"))
			tt.Frame()
			if exit != "late refusal" {
				if err := tt.Click("Remove pending.txt"); err != nil {
					t.Fatal(err)
				}
				assertDraftAsset(t, core, item, true)
			}
			switch exit {
			case "dismiss":
				if err := tt.Click("Dismiss"); err != nil {
					t.Fatal(err)
				}
			case "delete":
				a.dispatch(contracts.DeleteSession{ID: cmd.SessionID})
			case "new canvas":
				a.newConversation()
			}
			tt.Frame()
			assertDraftAsset(t, core, item, false)
			if tt.HasText("Send failed") || len(a.attachments) > 0 {
				t.Fatal("discarded send retained in composer")
			}
		})
	}
}
