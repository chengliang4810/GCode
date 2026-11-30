package model

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

func TestImageHashesSurviveCloneRestoreAndRejectChangedContent(t *testing.T) {
	original := (Image{MIME: "image/png", Data: strings.Repeat("x", 1024), Width: 2, Height: 3}).WithCachedHashes()
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), original.DataSHA256()) || strings.Contains(string(data), "hashSource") {
		t.Fatal("derived cache was persisted")
	}
	var restored Image
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	cloned := CloneMessages([]Message{{Images: []Image{restored}}})[0].Images[0]
	if !cloned.Equal(original) || cloned.DataSHA256() != diagnosticHash([]byte(original.Data)) || cloned.DiagnosticSHA256() != diagnosticValueHash(original) {
		t.Fatal("cloning or restore changed image identity")
	}
	changed := cloned
	changed.Data = strings.Repeat("y", 1024)
	if changed.DataSHA256() == original.DataSHA256() || changed.DiagnosticSHA256() == original.DiagnosticSHA256() {
		t.Fatal("changed bytes reused stale digest")
	}
	changed = cloned
	changed.Width++
	if changed.DataSHA256() != original.DataSHA256() || changed.DiagnosticSHA256() == original.DiagnosticSHA256() {
		t.Fatal("metadata change was invisible or changed pixel identity")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 10 {
				if cloned.DataSHA256() != original.DataSHA256() || cloned.DiagnosticSHA256() != original.DiagnosticSHA256() {
					t.Error("concurrent copy changed cached hash")
				}
			}
		})
	}
	wg.Wait()
}
