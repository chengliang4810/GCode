package i18n

import (
	"testing"
	"time"
)

func TestMessageTime(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	now := time.Date(2026, 12, 2, 1, 30, 0, 0, location)
	for _, tc := range []struct {
		sent, chinese, english string
	}{
		{"2026-12-01T17:26:00Z", "01:26", "01:26"},
		{"2026-12-01T07:26:00Z", "1日 15:26", "1 15:26"},
		{"2026-11-05T07:26:00Z", "11月5日 15:26", "Nov 5, 15:26"},
		{"2025-12-02T07:26:00Z", "2025年12月2日 15:26", "Dec 2, 2025 15:26"},
	} {
		t.Run(tc.sent, func(t *testing.T) {
			sent, err := time.Parse(time.RFC3339, tc.sent)
			if err != nil {
				t.Fatal(err)
			}
			if got := MessageTime(Chinese, sent, now); got != tc.chinese {
				t.Errorf("Chinese: got %q, want %q", got, tc.chinese)
			}
			if got := MessageTime(English, sent, now); got != tc.english {
				t.Errorf("English: got %q, want %q", got, tc.english)
			}
		})
	}
}
