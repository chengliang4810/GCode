package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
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

func TestTranscriptAttachmentsPrecedeUserText(t *testing.T) {
	var data bytes.Buffer
	picture := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(picture, picture.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	if err := png.Encode(&data, picture); err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/resources" || r.URL.Query().Get("ref") != "managed/preview" {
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

	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	a.link.client = client
	item := contracts.Attachment{ID: "attachment-1", Name: "photo.png", MIME: "image/png", AssetRef: "managed/preview"}
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Images"}},
		Messages: map[string][]contracts.Message{"s1": {{ID: "user", Role: "user", Blocks: []contracts.Block{
			{ID: "text", Kind: "text", Text: "typed words"},
			{ID: "attachment", Kind: "attachment", Attachment: &item},
		}}}},
	}
	if data, err := client.ReadResource(t.Context(), "managed/preview"); err != nil || len(data) == 0 {
		t.Fatalf("resource read failed: %v len=%d", err, len(data))
	}
	tt := ui.NewTesterWith(a.view, 320, 760, ui.TesterOptions{})
	row, ok := tt.Find("photo.png")
	if !ok {
		t.Fatal("picture attachment row missing")
	}
	text, ok := tt.Find("typed words")
	if !ok {
		t.Fatal("typed words missing")
	}
	if row.Y >= text.Y {
		t.Fatalf("picture attachment is below the typed words: row=%+v text=%+v", row, text)
	}
	red := false
	for y := int(row.Y); y < int(row.Y+row.H) && !red; y++ {
		for x := int(row.X); x < int(row.X+row.W); x++ {
			pixel := tt.Image().RGBAAt(x, y)
			if pixel.R > 200 && pixel.G < 60 && pixel.B < 60 {
				red = true
				break
			}
		}
	}
	if !red {
		t.Fatal("picture attachment row shows no thumbnail")
	}
}
