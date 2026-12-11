package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/remote"
)

func TestTranscriptAttachmentPreview(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/resources" || r.URL.Query().Get("ref") != "managed/example" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data.Bytes())
	}))
	defer host.Close()
	client, err := remote.NewClient(host.URL, strings.Repeat("x", 24))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	for _, dark := range []bool{false, true} {
		a := newApp()
		a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
		a.link.client = client
		blocks := []contracts.Block{
			{ID: "good", Kind: "attachment", Attachment: &contracts.Attachment{Name: "photo.png", MIME: "image/png", AssetRef: "managed/example"}},
			{ID: "missing", Kind: "image", Attachment: &contracts.Attachment{Name: "missing.png", MIME: "image/png", AssetRef: "missing"}},
		}
		a.link.mirror.state = contracts.Snapshot{
			Sessions: []contracts.Session{{ID: "s1", Title: "Images"}},
			Messages: map[string][]contracts.Message{"s1": {{ID: "user", Role: "user", Blocks: blocks}}},
		}
		tt := ui.NewTesterWith(a.view, 320, 760, ui.TesterOptions{Dark: dark})
		if err := tt.Click("photo.png"); err != nil {
			t.Fatal(err)
		}
		if p := a.hostFile.Peek(); p == nil || p.loading || p.picture == nil || !bytes.Equal(p.version.Body, data.Bytes()) {
			t.Fatal("preview did not display the resource returned by the host")
		}
		if err := tt.Click("Done"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("missing.png"); err != nil {
			t.Fatal(err)
		}
		if p := a.hostFile.Peek(); p == nil || p.loading || p.picture != nil || p.problem == "" {
			t.Fatal("missing resource did not produce a preview error")
		}
	}
}
