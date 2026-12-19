package store

import (
	"gcode/internal/contracts"
	"gcode/internal/model"
	"slices"
	"strings"
	"testing"
)

func BenchmarkAttachmentReferences(b *testing.B) {
	files := make([]contracts.Attachment, 100)
	for i := range files {
		files[i] = contracts.Attachment{ID: contracts.NewID("attachment") + ".png"}
	}
	ids := attachmentIDs(files)
	payload := strings.Repeat("x", 2048)
	queue := make([]contracts.QueuedMessage, 50)
	for i := range queue {
		queue[i] = contracts.QueuedMessage{Text: payload, Attachments: files[i : i+1]}
	}
	disk := Record{History: make([]model.Message, 1000)}
	for i := range disk.History {
		disk.History[i] = model.Message{Role: "user", Text: payload}
	}
	disk.History[40].Images = []model.Image{{MIME: "image/png", Data: strings.Repeat("A", 4<<20)}}
	disk.History[90].Text += "\n\n<attachment path=\"uploads/" + ids[91] + "\"/>"
	disk.Context = slices.Clone(disk.History)
	b.Run("Queued", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if got := attachmentIDsInRecord(Record{Queue: queue}, ids); len(got) != 50 {
				b.Fatal(len(got))
			}
		}
	})
	b.Run("Live", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if got := attachmentIDsInRecord(disk, ids); len(got) != 1 || got[0] != ids[91] {
				b.Fatal(got)
			}
		}
	})
}
