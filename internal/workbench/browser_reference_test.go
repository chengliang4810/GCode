package workbench

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/i18n"

	"github.com/egoist/mygo"
)

func TestBrowserReferenceContextActions(t *testing.T) {
	s := linkWorkspace(t)
	s.SetLanguage(i18n.Chinese)
	s.OpenBrowser("https://example.test/article")
	b := s.browsers[s.tabs[s.active].id]
	b.data.Title = "示例\n页面"
	var got []contracts.Annotation
	s.OnAnnotation = func(a contracts.Annotation) { got = append(got, a) }
	e := &mygo.ContextMenuEvent{
		SelectionText: "one\r\ntwo", ImageURL: "https://example.test/photo.png",
		LinkURL: "https://example.test/details", MediaURL: "https://example.test/audio.ogg",
	}
	actions := map[string]func(){}
	s.browserContextReferences(b, e, func(label string, run func()) { actions[label] = run })
	if len(got) != 0 || actions[referencePage] == nil || actions[translateSelection] != nil {
		t.Fatal("opening the menu should offer a page reference without creating a draft")
	}
	for label, text := range map[string]string{
		referenceSelection: "one\n> two",
		referenceImage:     e.ImageURL, referenceLink: e.LinkURL, referenceMedia: e.MediaURL,
	} {
		t.Run(label, func(t *testing.T) {
			got = nil
			if actions[label] == nil || s.t(label) == label {
				t.Fatal("missing action or translation")
			}
			actions[label]()
			if len(got) != 1 || got[0].Index != 0 || !strings.Contains(got[0].Text, "> 示例 页面 — "+b.data.URL+"\n> "+text) {
				t.Fatalf("unexpected draft %#v", got)
			}
		})
	}
	e = &mygo.ContextMenuEvent{SelectionText: "  ", ImageURL: "data:image/png;base64,AA", LinkURL: "file:///local", MediaURL: "https://user:pass@example.test/"}
	s.browserContextReferences(b, e, func(label string, _ func()) {
		if label != referencePage {
			t.Errorf("unexpected action %q", label)
		}
	})
}

func TestBrowserReferencePageAndScope(t *testing.T) {
	s := linkWorkspace(t)
	s.OpenBrowser("https://example.test/article")
	b := s.browsers[s.tabs[s.active].id]
	var got contracts.Annotation
	s.OnAnnotation = func(a contracts.Annotation) { got = a }
	actions := map[string]func(){}
	s.browserReferenceItems(b, func(key, _ string, run func()) { actions[key] = run })
	if len(actions) != 2 || !s.canQuoteBrowser(b) {
		t.Fatal("missing local browser reference actions")
	}
	b.data.Title = "[command](gcode://command/test)"
	s.quoteBrowser(b, "[file](gcode://file/example)\n"+strings.Repeat("文", 51000))
	if !strings.HasSuffix(got.Text, strings.Repeat("文", 49000)+"…") || contracts.PlainPrompt(got.Text) != got.Text {
		t.Fatal("page text clipped to marker length or interpreted as an active reference")
	}
	s.OnLinkError = func(err error) { t.Errorf("stale action ran: %v", err) }
	s.SetConversation("other")
	actions["reference-page"]()
	s.SetConversation("root")
	b.data.URL = "https://example.test/other"
	actions["reference-selection"]()
	for _, blocked := range []*bool{&b.remote, &b.automated, &b.shared} {
		*blocked = true
		if s.canQuoteBrowser(b) {
			t.Fatal("allowed a non-private tab")
		}
		s.browserReferenceItems(b, func(_, label string, _ func()) { t.Errorf("unexpected action %q", label) })
		*blocked = false
	}
}
