package contracts

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRetentionSettingsAndArchiveTime(t *testing.T) {
	settings := DefaultSettings()
	g := &settings.General
	if g.AutoArchiveAfter != "" || g.AutoDeleteAfter != "" || g.WorktreeCleanupAfter != "" {
		t.Fatalf("unexpected retention defaults: %+v", g)
	}
	for _, field := range []*string{&g.AutoArchiveAfter, &g.AutoDeleteAfter, &g.WorktreeCleanupAfter} {
		for _, bad := range []string{"0d", "-1d", "+1d", "7", "14 days", "003d", "1.5d", "36501d", "99999999999999999999d"} {
			*field = bad
			if settings.Validate() == nil {
				t.Fatalf("invalid interval accepted: %q", bad)
			}
		}
		for _, valid := range []string{"", "1d", "37d", "36500d"} {
			*field = valid
			if err := settings.Validate(); err != nil {
				t.Fatalf("interval %q: %v", valid, err)
			}
		}
	}
	now := time.Now().UTC()
	s := Session{UpdatedAt: now.Add(-30 * 24 * time.Hour)}
	s.SetArchived(true, now)
	s.SetArchived(true, now.Add(time.Hour))
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Session
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if !loaded.Archived || !loaded.ArchivedAt.Equal(now) {
		t.Fatalf("archive date lost: %+v", loaded)
	}
	restored := now.Add(24 * time.Hour)
	loaded.SetArchived(false, restored)
	if loaded.Archived || !loaded.ArchivedAt.IsZero() || !loaded.UpdatedAt.Equal(restored) {
		t.Fatalf("restore did not restart inactivity: %+v", loaded)
	}
}
