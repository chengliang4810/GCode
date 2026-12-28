package memory

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestRecallRanksRareKeywordsThenRecencyAndDeduplicatesScopes(t *testing.T) {
	now := time.Now()
	state := contracts.MemoryState{Enabled: true, Entries: []contracts.MemoryEntry{
		{ID: "old", Content: "Atlas renderer 中文注释", UpdatedAt: now.Add(-365 * 24 * time.Hour)},
		{ID: "new", Content: "Atlas renderer 深色主题", UpdatedAt: now},
		{ID: "best", Content: "Atlas Renderer 性能优化", UpdatedAt: now.Add(-90 * 24 * time.Hour)},
		{ID: "copy", ProjectID: "p", Content: "Atlas renderer 性能优化。", UpdatedAt: now.Add(-120 * 24 * time.Hour)},
		{ID: "hidden", ProjectID: "q", Content: "ATLAS renderer 性能优化", UpdatedAt: now},
		{ID: "other", Content: "文档使用 Markdown", UpdatedAt: now},
	}}
	section := recall(state, "p", "ATLAS renderer 性能")
	var hits []result
	if err := json.Unmarshal([]byte(strings.TrimPrefix(section, dataHeader)), &hits); err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 || hits[0].ID != "copy" || hits[1].ID != "new" || hits[2].ID != "old" {
		t.Fatalf("ranked hits: %+v", hits)
	}
	if global := search(state, "p", "global", "性能"); strings.Contains(global, "copy") || !strings.Contains(global, "best") {
		t.Fatalf("scoped search: %s", global)
	}
	if got := recall(state, "", "优化相关代码"); !strings.Contains(got, "best") || strings.Contains(got, "hidden") {
		t.Fatalf("Chinese keyword search: %s", got)
	}
	for _, query := range []string{"", "用户", "the project", "中", "unrelated", "使用文具"} {
		if got := recall(state, "p", query); got != "" {
			t.Errorf("weak query %q returned %s", query, got)
		}
	}
}

func TestRecallBudgetsCompleteEscapedRecords(t *testing.T) {
	for _, test := range []struct {
		name, suffix string
		want         int
	}{
		{"count", "短偏好", maxHits},
		{"bytes", strings.Repeat("汉", 460), 1},
		{"escaping", strings.Repeat(`"`, 425), 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			for i := range maxHits + 3 {
				content := fmt.Sprintf("Atlas %02d %s", i, test.suffix)
				if err := s.Edit(contracts.EditMemory{Action: contracts.SaveMemory, Content: content}); err != nil {
					t.Fatal(err)
				}
			}
			section := s.Recall(contracts.Session{ID: "read"}, "Atlas")
			if len(section) > maxContextBytes {
				t.Fatalf("over budget: %d", len(section))
			}
			var hits []result
			if err := json.Unmarshal([]byte(strings.TrimPrefix(section, dataHeader)), &hits); err != nil {
				t.Fatal(err)
			}
			if len(hits) != test.want || !strings.HasSuffix(hits[0].Content, test.suffix) {
				t.Fatalf("returned %d incomplete or excess results", len(hits))
			}
		})
	}
}
