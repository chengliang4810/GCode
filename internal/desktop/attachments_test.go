package desktop

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/storage"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestClipboardFilesReachModelThroughRealCore(t *testing.T) {
	for _, surface := range []string{"canvas", "primary", "side"} {
		for _, mode := range []string{"plain", "skill"} {
			t.Run(surface+"/"+mode, func(t *testing.T) {
				testClipboardFilesReachModel(t, surface, mode == "skill")
			})
		}
	}
}

func testClipboardFilesReachModel(t *testing.T, surface string, withSkill bool) {
	home := initDesktopRepo(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if withSkill {
		dir := filepath.Join(home, ".agents", "skills", "paste-check")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		body := "---\nname: paste-check\ndescription: Check file reference visibility.\n---\nNo actions."
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	requests := make(chan []byte, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		select {
		case requests <- data:
		default:
			t.Error("unexpected extra model request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Files received.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings := snapshot.Settings
	settings.General.Language = "en"
	settings.General.ThreadNamingModel = "first-message"
	config := model.Provider{ID: "files", Name: "Files fixture", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "test"}}}
	for _, command := range []contracts.Operation{
		contracts.UpdateSettings{Settings: &settings},
		contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}},
		contracts.CreateSession{Name: "Attachment conversation"},
	} {
		if err := command.Apply(t.Context(), core); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err = core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	mainID := snapshot.Sessions[0].ID
	if surface == "side" {
		if err := core.ForkSession(t.Context(), contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: mainID}); err != nil {
			t.Fatal(err)
		}
	}
	a, err := New(core)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.modelID = "files/test"
	label := "Message"
	if surface != "canvas" {
		a.selectSession(mainID)
	}
	var side *sideComposerState
	if surface == "side" {
		child := a.state.Sessions[0]
		a.workspace.OpenSession(child.ID)
		side = a.sideComposer(child.ID)
		side.modelID = "files/test"
		label = "Message to " + child.Title
		a.draft = "Keep the central draft"
	}
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Type("Inspect the files")
	directory := t.TempDir()
	var sources []string
	for _, name := range []string{"报告 空格.pdf", "sheet.xlsx", "large.apk"} {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte("BINARY_PAYLOAD\x00\xff"), 0600); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, path)
	}
	if err := os.Truncate(sources[2], contracts.MaxAttachmentBytes+1); err != nil {
		t.Fatal(err)
	}
	data, err := transfer.FileData(sources...)
	if err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(data)
	tt.Command("paste")
	items, draft := a.attachments, a.draft
	if side != nil {
		items, draft = side.Attachments, side.Draft
		if len(a.attachments) != 0 || a.draft != "Keep the central draft" {
			t.Fatal("side paste changed the central composer")
		}
	}
	if len(items) != 3 || draft != "Inspect the files" {
		t.Fatalf("file paste lost attachments or draft: %+v, %q, %s", items, draft, a.errorText)
	}
	for index, item := range items {
		if item.LocalPath != sources[index] || item.AssetRef != "" || !tt.HasText(item.Name) {
			t.Fatalf("composer did not show the local reference: %+v", item)
		}
	}
	tt.Key(0, ui.KeyEnter)
	select {
	case data := <-requests:
		checkClipboardFileRequest(t, data, draft, sources, withSkill)
	case <-time.After(5 * time.Second):
		t.Fatal("paste/send did not reach model")
	}
}

func checkClipboardFileRequest(t *testing.T, data []byte, draft string, sources []string, withSkill bool) {
	t.Helper()
	marker := base64.StdEncoding.EncodeToString([]byte("BINARY_PAYLOAD\x00"))
	if bytes.Contains(data, []byte("BINARY_PAYLOAD")) || bytes.Contains(data, []byte(marker)) {
		t.Fatal("file contents appeared in the model request")
	}
	var request struct {
		Messages []struct{ Role, Content string }
	}
	if err := json.Unmarshal(data, &request); err != nil {
		t.Fatal(err)
	}
	var users, originals, reminders int
	for _, message := range request.Messages {
		if strings.Contains(message.Content, "BINARY_PAYLOAD") || strings.Contains(message.Content, marker) {
			t.Fatal("encoded file contents appeared in a model message")
		}
		if message.Role != "user" {
			continue
		}
		users++
		if strings.Contains(message.Content, "<available_skills>") {
			reminders++
			if !strings.Contains(message.Content, "<name>paste-check</name>") {
				t.Error("skill reminder did not contain the isolated test skill")
			}
		}
		line, _, _ := strings.Cut(message.Content, "\n")
		if line != draft {
			continue
		}
		originals++
		if strings.Count(message.Content, "<attachment ") != len(sources) {
			t.Errorf("expected %d file references in the original input", len(sources))
		}
		for i, path := range sources {
			ref := fmt.Sprintf("<attachment name=%q path=%q />", filepath.Base(path), path)
			if strings.Count(message.Content, ref) != 1 {
				t.Errorf("missing or repeated name/path pair for file %d", i+1)
			}
		}
	}
	if originals != 1 || (withSkill && reminders != 1) || (!withSkill && reminders != 0) {
		t.Fatalf("user messages=%d, originals=%d, reminders=%d, skill enabled=%t", users, originals, reminders, withSkill)
	}
}

func TestAttachmentImportUsesItsComposerSession(t *testing.T) {
	a := testApp(t)
	first, second := a.state.Sessions[0], a.state.Sessions[1]
	a.selectSession(first.ID)
	side := a.sideComposer(second.ID)
	a.centralControls().attachmentWork(contracts.AttachmentImportRequest{Clipboard: &contracts.ClipboardAttachment{Name: "main.txt", Data: []byte("main")}}, false)
	a.sideControls(second.ID, side).attachmentWork(contracts.AttachmentImportRequest{Clipboard: &contracts.ClipboardAttachment{Name: "side.txt", Data: []byte("side")}}, false)
	if len(a.attachments) != 1 || len(side.Attachments) != 1 || a.attachments[0].Name != "main.txt" || side.Attachments[0].Name != "side.txt" || a.attachments[0].StorageRootID != first.StorageRootID || side.Attachments[0].StorageRootID != second.StorageRootID {
		t.Fatalf("attachments lost their owners: main=%+v side=%+v", a.attachments, side.Attachments)
	}
	for _, attachment := range []contracts.Attachment{a.attachments[0], side.Attachments[0]} {
		data, err := a.service.(contracts.ResourceService).ReadResource(t.Context(), attachment.AssetRef)
		if err != nil || string(data)+".txt" != attachment.Name {
			t.Fatalf("imported attachment=%q: %v", data, err)
		}
	}
}

func TestAttachmentCompletionCannotRecreateDeletedSession(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	path := filepath.Join(t.TempDir(), "r11-owned.txt")
	if err := os.WriteFile(path, []byte("R11 attachment"), 0600); err != nil {
		t.Fatal(err)
	}
	a.pickAttachmentFiles = func() ([]string, error) {
		a.dispatch(contracts.DeleteSession{ID: firstID})
		return []string{path}, nil
	}
	a.centralControls().chooseAttachments()
	if a.sessionID != "" || len(a.attachments) != 0 || len(a.attachmentImports) != 0 {
		t.Fatal("late attachment changed the restored canvas or retained busy state")
	}
	if _, exists := a.sessionStates[firstID]; exists {
		t.Fatal("late attachment recreated deleted view")
	}
}

func TestNativeClipboardImageStagesAnAttachment(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1320, 880)
	data, err := assets.Read("app-icon.png")
	if err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep this text")
	tt.Command("paste")
	if a.draft != "Keep this text" || len(a.attachments) != 1 || a.attachments[0].Width == 0 {
		t.Fatalf("image paste lost text or image metadata: %q %#v / %s", a.draft, a.attachments, a.errorText)
	}
	if loadMedia(a.attachments[0].AssetRef).bitmap == nil {
		t.Fatal("managed image was not decoded on its state transition")
	}
	tt.SetClipboard(" and paste text")
	tt.Command("paste")
	if a.draft != "Keep this text and paste text" {
		t.Fatal("plain-text paste was intercepted")
	}
}

// The paste key, not only an Edit-menu command, must stage an image: a
// native window sends Ctrl/Cmd+V as a key to the composer's editor.
func TestComposerPastesClipboardImageFromItsShortcut(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1320, 880)
	data, err := assets.Read("app-icon.png")
	if err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep this text")
	tt.Key(ui.Cmd, ui.KeyV)
	if a.draft != "Keep this text" || len(a.attachments) != 1 {
		t.Fatalf("the paste key did not stage the image: %q %#v / %s", a.draft, a.attachments, a.errorText)
	}
	tt.SetClipboard(" and paste text")
	tt.Key(ui.Cmd, ui.KeyV)
	if a.draft != "Keep this text and paste text" {
		t.Fatalf("the paste key did not insert text: %q", a.draft)
	}
}

func TestFilePickerAdapterUsesSameImportPath(t *testing.T) {
	a := testApp(t)
	path := filepath.Join(t.TempDir(), "design.md")
	if err := os.WriteFile(path, []byte("# Design\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.pickAttachmentFiles = func() ([]string, error) { return []string{path}, nil }
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Attach files"); err != nil {
		t.Fatal(err)
	}
	if a.attachmentOpen || len(a.attachments) != 1 || a.attachments[0].Name != "design.md" {
		t.Fatalf("file adapter failed: %#v / %s", a.attachments, a.errorText)
	}
	if err := tt.Click("Remove design.md"); err != nil {
		t.Fatal(err)
	}
	if len(a.attachments) != 0 {
		t.Fatal("removed attachment remained in draft")
	}
}

func TestNativeFileDropTargetsTheComposer(t *testing.T) {
	a := testApp(t)
	path := filepath.Join(t.TempDir(), "drop.txt")
	if err := os.WriteFile(path, []byte("Dropped content"), 0600); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1320, 880)
	message, ok := tt.Find("Message")
	if !ok {
		t.Fatal("composer not found")
	}
	if !tt.DropFiles(ui.Point{X: message.X + 10, Y: message.Y + 10}, path) {
		t.Fatal("composer rejected native file drop")
	}
	if len(a.attachments) != 1 || a.attachments[0].Name != "drop.txt" {
		t.Fatalf("drop did not reach importer: %#v / %s", a.attachments, a.errorText)
	}
	if tt.DropFiles(ui.Point{X: 8, Y: 8}, path) {
		t.Fatal("titlebar accepted composer file drop")
	}
}

func TestClippedAttachmentNameCanBeReadInFull(t *testing.T) {
	a := testApp(t)
	name := "2026 quarterly delivery - production handoff and verification notes - configuration screenshots from engineering and operations.md"
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("# Review\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 900, 600)
	message, ok := tt.Find("Message")
	if !ok || !tt.DropFiles(ui.Point{X: message.X + 10, Y: message.Y + 10}, path) {
		t.Fatal("composer did not accept the attachment")
	}
	tt.Frame()
	label, ok := tt.Find(name)
	if !ok || label.W <= 0 {
		t.Fatal("missing attachment name")
	}
	nameCopies := func() int {
		count := 0
		for _, text := range tt.Texts() {
			if text == name {
				count++
			}
		}
		return count
	}
	before := nameCopies()
	tt.MoveTo(label.Center())
	tt.Advance(time.Second)
	if nameCopies() != before+1 {
		t.Fatal("clipped attachment name has no complete-name tooltip")
	}
}
