package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/model"
)

func attachmentImage(t *testing.T, width, height int) model.Image {
	t.Helper()
	var data bytes.Buffer
	pixels := image.NewNRGBA(image.Rect(0, 0, width, height))
	pixels.SetNRGBA(width/2, height/2, color.NRGBA{R: 180, A: 150})
	if err := png.Encode(&data, pixels); err != nil {
		t.Fatal(err)
	}
	return model.Image{MIME: "image/png", Data: base64.StdEncoding.EncodeToString(data.Bytes()), Width: width, Height: height}
}

func TestInputImagesShareReadPreparationAndPreserveSource(t *testing.T) {
	original := attachmentImage(t, 4096, 64)
	input := model.Message{Role: "user", UserInput: true, Text: "inspect both", Images: []model.Image{original, original}}
	prepared, err := prepareInputImages(t.Context(), nil, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.Images) != 1 || prepared.Images[0].Width != 2000 || prepared.Images[0].Height != 31 ||
		len(prepared.Images[0].Data) > maxReadImageBase64 || !strings.Contains(prepared.Text, "this message") ||
		!strings.Contains(prepared.Text, "Original: 4096x64; displayed: 2000x31") {
		t.Fatal("attachment was not bounded, identified and deduplicated")
	}
	if len(input.Images) != 2 || input.Images[0] != original || input.Text != "inspect both" {
		t.Fatal("preparation changed the source")
	}
	path := filepath.Join(t.TempDir(), "original.png")
	writePNG(t, path, decodeReadImage(t, original))
	read, err := executeRead(t, filepath.Dir(path), map[string]any{"path": path})
	if err != nil || !read.Images[0].Equal(prepared.Images[0]) {
		t.Fatal("Read and attachment generated different images", err)
	}
	tool, err := prepareToolResult(t.Context(), nil, []model.Message{prepared}, model.Call{Name: "read"},
		model.Message{Role: "tool", CallID: "read-original", Images: read.Images})
	if err != nil || len(tool.Images) != 0 || !strings.Contains(tool.Text, "earlier user message") {
		t.Fatal("Read failed to reuse a user attachment", err)
	}
}

func TestInputImagesUseOnlyLiveContextAcrossRestoreAndCompact(t *testing.T) {
	picture := attachmentImage(t, 3, 2)
	first, err := prepareInputImages(t.Context(), nil, model.Message{Role: "user", Images: []model.Image{picture}})
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"user", "tool"} {
		t.Run(role, func(t *testing.T) {
			prior := first
			prior.Role, prior.CallID = role, "original-read"
			encoded, _ := json.Marshal([]model.Message{prior})
			var restored []model.Message
			if err := json.Unmarshal(encoded, &restored); err != nil {
				t.Fatal(err)
			}
			input := model.Message{Role: "user", Text: "look again", Images: []model.Image{picture}}
			duplicate, err := prepareInputImages(t.Context(), restored, input)
			if err != nil || len(duplicate.Images) != 0 || !strings.Contains(duplicate.Text, "look again") {
				t.Fatal("restored context failed to reuse actual image", err)
			}
			// A summary and reference-only messages cannot substitute for pixels.
			compacted := []model.Message{{Role: "user", Summary: true, Text: "An image was inspected."}, duplicate}
			again, err := prepareInputImages(t.Context(), compacted, input)
			if err != nil || len(again.Images) != 1 {
				t.Fatal("image remained suppressed after compaction", err)
			}
			changed := input
			changed.Images = []model.Image{attachmentImage(t, 4, 2)}
			got, err := prepareInputImages(t.Context(), restored, changed)
			if err != nil || len(got.Images) != 1 {
				t.Fatal("different image was suppressed", err)
			}
		})
	}
}

func TestInputImagesRejectInvalidAndCancelledImages(t *testing.T) {
	for _, test := range []struct {
		name    string
		picture model.Image
	}{
		{"base64", model.Image{Data: "invalid!"}},
		{"image", model.Image{Data: base64.StdEncoding.EncodeToString([]byte("not an image"))}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := prepareInputImages(t.Context(), nil, model.Message{Images: []model.Image{test.picture}}); err == nil {
				t.Fatal("invalid image accepted")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := prepareInputImages(ctx, nil, model.Message{Images: []model.Image{attachmentImage(t, 2, 3)}})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled preparation continued", err)
	}
}

func TestRunCommitsBoundedInputBeforeFirstRequest(t *testing.T) {
	original := attachmentImage(t, 4096, 64)
	old := model.Message{Role: "user", Text: "stable prefix"}
	input := model.Message{Role: "user", UserInput: true, Text: "inspect", Images: []model.Image{original}}
	committed := make(chan model.Message, 1)
	err := Run(t.Context(), Options{
		Request: model.Request{History: []model.Message{old, input}},
		Model: chatService(t, chatStep{reply: "done", contains: []string{old.Text, input.Text}, inspect: func(raw string) {
			select {
			case message := <-committed:
				if len(message.Images) != 1 || message.Images[0].Width != 2000 || !strings.Contains(raw, message.Images[0].Data) {
					t.Error("unbounded input crossed the model boundary")
				}
			default:
				t.Error("request preceded input commit")
			}
		}}),
		CommitPreparedInput: func(m model.Message) error { committed <- m; return nil },
		Record:              func(model.Message) error { return nil }, Emit: func(Event) error { return nil },
	})
	if err != nil || input.Images[0] != original {
		t.Fatal("input preparation round trip failed", err)
	}
}

func TestRunDoesNotSendImagesWhenInputCommitFails(t *testing.T) {
	failure := errors.New("disk full")
	err := Run(t.Context(), Options{
		Request:             model.Request{History: []model.Message{{Role: "user", UserInput: true, Images: []model.Image{attachmentImage(t, 3, 2)}}}},
		Model:               chatService(t),
		CommitPreparedInput: func(model.Message) error { return failure },
		Record:              func(model.Message) error { return nil }, Emit: func(Event) error { return nil },
	})
	if !errors.Is(err, failure) {
		t.Fatal("commit failure was lost", err)
	}
}
