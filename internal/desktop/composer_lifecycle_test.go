package desktop

import (
	"errors"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestDraftQuestionBackUsesFocusedAction(t *testing.T) {
	for _, action := range []string{"click", "enter"} {
		t.Run(action, func(t *testing.T) {
			a := pagedQuestionApp(t)
			tt := ui.NewTester(a.View, 900, 700)
			tt.Key(0, ui.Key1)
			tt.Advance(questionAutoAdvance)
			tt.Key(0, ui.Key2)
			if err := tt.Focus("Previous question"); err != nil {
				t.Fatal(err)
			}
			if action == "enter" {
				tt.Key(0, ui.KeyEnter)
			} else if err := tt.Click("Previous question"); err != nil {
				t.Fatal(err)
			}
			q := questionResult(t, a)
			if q.Resolved || len(q.Answers) != 0 || !tt.HasText("1/2") {
				t.Fatalf("back submitted or failed to return: resolved=%t answers=%v", q.Resolved, q.Answers)
			}
			for _, label := range []string{"Next", "Submit"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			answers := submittedAnswers(t, a, 2)
			if !slices.Equal(answers[0].Options, []string{"Approach A"}) || !slices.Equal(answers[1].Options, []string{"Hooks"}) {
				t.Fatalf("lost answers: %v", answers)
			}
		})
	}
}

func TestDraftImportBlocksSendWithoutChangingAction(t *testing.T) {
	for _, pane := range []string{"main", "side"} {
		for _, delivery := range []string{contracts.DeliverySteer, contracts.DeliveryFollowUp} {
			t.Run(pane+"/"+delivery, func(t *testing.T) {
				a := testApp(t)
				a.selectSession(a.state.Sessions[0].ID)
				id, input, stop := a.sessionID, "Message", "Stop response"
				draft := &a.draft
				controls := a.centralControls()
				if pane == "side" {
					child := createSideSession(t, a)
					a.workspace.OpenSession(child.ID)
					id, input, stop = child.ID, "Message to "+child.Title, "Stop response in "+child.Title
					side := a.sideComposer(id)
					draft = &side.Draft
					controls = a.sideControls(id, side)
				}
				a.state.Sessions[a.state.SessionIndex(id)].Status = contracts.Working
				a.state.Runs = append(a.state.Runs, contracts.Run{SessionID: id, ID: "active", Status: contracts.RunStatusRunning})
				a.state.Settings.General.ActiveTurnSendBehavior = delivery
				a.syncComposerSendPreference()
				label := "Steer the running response"
				if delivery == contracts.DeliveryFollowUp {
					label = "Queue for the next turn"
				}
				holdDesktopJobs(t, a)
				tt := ui.NewTester(a.View, 1600, 1000)
				if err := tt.Focus(input); err != nil {
					t.Fatal(err)
				}
				tt.Type("Keep")
				button, ok := tt.Find(label)
				if !ok {
					t.Fatal("missing original action")
				}
				finish := controls.beginAttachmentImport()
				tt.Frame()
				if delivery == contracts.DeliverySteer {
					captureWorkbenchAudit(t, tt, "import-"+pane+"-dark")
				}
				tt.ClickAt(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
				if err := tt.Focus(input); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyEnter)
				action, found := tt.AccessNamed(label)
				if !found || !action.Disabled || *draft != "Keep" || len(queuedOperations[contracts.StopMessage](a)) != 0 || len(queuedOperations[contracts.SendMessage](a)) != 0 {
					t.Fatalf("blocked action found=%t disabled=%t draft=%q jobs=%v", found, action.Disabled, *draft, queuedOperations[contracts.Operation](a))
				}
				items, err := a.service.(contracts.AttachmentImporter).ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
					SessionID: id, Clipboard: &contracts.ClipboardAttachment{Name: "keep.txt", Data: []byte("keep")},
				})
				if err != nil || len(items) != 1 {
					t.Fatalf("import: %v %v", items, err)
				}
				finish(items, err)
				tt.Frame()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				if sent := queuedOperations[contracts.SendMessage](a); len(sent) != 1 || sent[0].SessionID != id || sent[0].Delivery != delivery || sent[0].Text != "Keep" || !slices.Equal(sent[0].Attachments, items) {
					t.Fatalf("after import: %+v", sent)
				}
				finish = controls.beginAttachmentImport()
				tt.Frame()
				if err := tt.Click(stop); err != nil {
					t.Fatal(err)
				}
				if stops := queuedOperations[contracts.StopMessage](a); len(stops) != 1 || stops[0].SessionID != id || stops[0].RunID != "active" {
					t.Fatalf("empty composer could not stop: %v", stops)
				}
				finish(nil, nil)
			})
		}
	}
}

func TestDraftNewBlankCanvasResetsMountedInput(t *testing.T) {
	for _, action := range []string{"click", "enter"} {
		t.Run(action, func(t *testing.T) {
			a := testApp(t)
			holdDesktopJobs(t, a)
			tt := ui.NewTester(a.View, 1320, 880)
			if err := tt.Focus("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Type("OldText")
			if err := tt.Click("New conversation"); err != nil {
				t.Fatal(err)
			}
			button, ok := tt.AccessNamed("Send message")
			if !ok {
				t.Fatal("missing send button")
			}
			if action == "click" {
				tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
			}
			if err := tt.Focus("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEnter)
			if !button.Disabled || a.draft != "" || a.prompt.doc.Text().Len() != 0 || len(queuedOperations[contracts.SendMessage](a)) != 0 {
				t.Fatalf("stale draft after reset: disabled=%t text=%q sends=%v", button.Disabled, a.draft, queuedOperations[contracts.SendMessage](a))
			}
			tt.Type("乙")
			tt.Key(0, ui.KeyEnter)
			if sends := queuedOperations[contracts.SendMessage](a); len(sends) != 1 || sends[0].Text != "乙" {
				t.Fatalf("new draft = %v", sends)
			}
		})
	}
}

func TestDraftMissingSelectionResumesEditingInRestoredSession(t *testing.T) {
	a := testApp(t)
	restored := contracts.CloneSnapshot(a.state)
	id := restored.Sessions[0].ID
	// Before reconciliation the selected ID can precede its session row.
	a.state.Sessions = a.state.Sessions[1:]
	a.sessionID = id
	a.draft = "Before"
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Focus("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" during")
	if a.sessionID != id || a.draft != "Before during" {
		t.Fatalf("missing session lost editor ownership: %q %q", a.sessionID, a.draft)
	}
	restored.Revision++
	a.apply(restored)
	tt.Frame()
	if err := tt.Focus("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" after")
	want := "Before during after"
	if a.draft != want || promptCanonical(a.prompt.doc.Text()) != want {
		t.Fatalf("restored editor: draft=%q doc=%q", a.draft, a.prompt.doc.Text().String())
	}
	holdDesktopJobs(t, a)
	tt.Key(0, ui.KeyEnter)
	sent := queuedOperations[contracts.SendMessage](a)
	if len(sent) != 1 || sent[0].SessionID != id || sent[0].Text != want {
		t.Fatalf("restored session send: %+v", sent)
	}
	flushDesktopJobs(t, a)
	if !slices.ContainsFunc(desktopSnapshot(t, a.service, id).Messages[id], func(m contracts.Message) bool {
		return m.RequestID == sent[0].RequestID && contracts.MessageText(m) == want
	}) {
		t.Fatal("recovered draft did not reach the original conversation")
	}
}

func TestDraftRejectionRestoresMountedInput(t *testing.T) {
	for _, action := range []string{"click", "enter", "new draft", "sync"} {
		t.Run(action, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			a.centralControls().attachmentWork(contracts.AttachmentImportRequest{Clipboard: &contracts.ClipboardAttachment{Name: "keep.txt", Data: []byte("keep")}}, false)
			a.state.Settings.Appearance.Mode = "light"
			a.state.Settings.Appearance.ThemeID = "gcode-light"
			if len(a.attachments) != 1 {
				t.Fatal("missing import")
			}
			item := a.attachments[0]
			if action != "sync" {
				holdDesktopJobs(t, a)
			}
			tt := ui.NewTester(a.View, 900, 700)
			if err := tt.Focus("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Original")
			// The isolated host drops the model while the mounted view still offers it.
			provider := a.state.CustomProviders[0]
			desktopExecute(t, a.service, contracts.DeleteProvider{
				ID: provider.Provider.ID, Version: contracts.ProviderConfigurationVersion(provider.Provider, provider.HasAPIKey),
			})
			if action == "click" {
				if err := tt.Click("Send message"); err != nil {
					t.Fatal(err)
				}
			} else {
				tt.Key(0, ui.KeyEnter)
			}
			want := "Original"
			if action != "sync" {
				if a.draft != "" || a.prompt.doc.Text().Len() != 0 || len(a.attachments) != 0 {
					t.Fatal("draft not cleared while awaiting acceptance")
				}
				if action == "new draft" {
					want = "New"
					tt.Type(want)
				}
				cmd := nextSendJob(t, a)
				err := a.executeOperation(cmd)
				if err == nil {
					t.Fatal("host accepted the missing model")
				}
				a.commandFinished(cmd, err)
				a.apply(desktopSnapshot(t, a.service, a.sessionID))
			}
			tt.Frame()
			if len(a.localSends) != 1 || a.localSends[0].failure == "" {
				t.Fatal("send did not reach a rejected state")
			}
			if action == "click" {
				captureWorkbenchAudit(t, tt, "rejection-light")
			}
			if a.draft != want || promptCanonical(a.prompt.doc.Text()) != want || (action == "new draft" && len(a.attachments) != 0) || (action != "new draft" && !slices.Equal(a.attachments, []contracts.Attachment{item})) {
				t.Fatalf("draft=%q doc=%q attachments=%v", a.draft, a.prompt.doc.Text().String(), a.attachments)
			}
			if err := tt.Focus("Attach files"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Focus("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Z")
			if a.draft != want+"Z" {
				t.Fatalf("continued: %q", a.draft)
			}
		})
	}
}

func TestDraftRetryClearsOnlyRestoredInput(t *testing.T) {
	for _, pane := range []string{"main", "side"} {
		for _, change := range []string{"unchanged", "edited", "whitespace"} {
			t.Run(pane+"/"+change, func(t *testing.T) {
				a := testApp(t)
				a.selectSession(a.state.Sessions[0].ID)
				id, input := a.sessionID, "Message"
				draft, prompt := &a.draft, &a.prompt
				if pane == "side" {
					child := createSideSession(t, a)
					a.workspace.OpenSession(child.ID)
					id, input = child.ID, "Message to "+child.Title
					state := a.sideComposer(id)
					draft, prompt = &state.Draft, &state.prompt
				}
				holdDesktopJobs(t, a)
				tt := ui.NewTester(a.View, 1600, 1000)
				if err := tt.Focus(input); err != nil {
					t.Fatal(err)
				}
				original := "TryAgain"
				if change == "whitespace" {
					original = " TryAgain "
				}
				tt.Type(original)
				tt.Key(0, ui.KeyEnter)
				if pane == "main" {
					a.selectSession(a.state.Sessions[1].ID)
					tt.Frame()
				}
				cmd := finishQueued[contracts.SendMessage](t, a, errors.New("rejected"))
				if pane == "main" {
					a.selectSession(id)
				}
				tt.Frame()
				if *draft != original || prompt.doc.Text().String() != original {
					t.Fatalf("rejection lost original draft: %q / %q", *draft, prompt.doc.Text().String())
				}
				want := ""
				if change == "edited" {
					if err := tt.Focus(input); err != nil {
						t.Fatal(err)
					}
					tt.Type("new")
					want = original + "new"
				}
				for attempt := range 2 {
					if err := tt.Click("Retry"); err != nil {
						t.Fatal(err)
					}
					if *draft != want || prompt.doc.Text().String() != want {
						t.Fatalf("retry changed draft: %q / %q want %q", *draft, prompt.doc.Text().String(), want)
					}
					if attempt == 0 {
						retry := finishQueued[contracts.SendMessage](t, a, errors.New("rejected again"))
						if retry.RequestID != cmd.RequestID {
							t.Fatal("retry changed request identity")
						}
						tt.Frame()
						if change != "edited" && (*draft != original || prompt.doc.Text().String() != original) {
							t.Fatal("second rejection failed to restore original draft")
						}
					}
				}
				flushDesktopJobs(t, a)
				tt.Frame()
				if a.localSendByRequest(cmd.RequestID) != nil {
					t.Fatal("accepted retry still pending")
				}
				if err := tt.Focus(input); err != nil {
					t.Fatal(err)
				}
				tt.Type("Z")
				if *draft != want+"Z" {
					t.Fatalf("continued draft: %q", *draft)
				}
			})
		}
	}
}
