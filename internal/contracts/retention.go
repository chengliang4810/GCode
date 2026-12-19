package contracts

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

func (s *Session) SetArchived(archived bool, now time.Time) {
	if !archived {
		if s.Archived {
			s.UpdatedAt = now
		}
		s.ArchivedAt = time.Time{}
	} else if !s.Archived || s.ArchivedAt.IsZero() {
		s.ArchivedAt = now
	}
	s.Archived = archived
}

func RetentionDays(value string) int {
	n, ok := strings.CutSuffix(value, "d")
	days, err := strconv.Atoi(n)
	if !ok || err != nil || days < 1 || days > 36500 || strconv.Itoa(days) != n {
		return 0
	}
	return days
}

func (g GeneralSettings) ValidateRetention() error {
	for _, value := range []string{g.AutoArchiveAfter, g.AutoDeleteAfter, g.WorktreeCleanupAfter} {
		if value != "" && RetentionDays(value) == 0 {
			return errors.New("retention must be between 1 and 36500 days")
		}
	}
	return nil
}

func (g GeneralSettings) RetentionChanged(next GeneralSettings) bool {
	return g.AutoArchiveAfter != next.AutoArchiveAfter || g.AutoDeleteAfter != next.AutoDeleteAfter ||
		g.WorktreeCleanupAfter != next.WorktreeCleanupAfter
}

func RetentionDue(now, since time.Time, after string) bool {
	days := RetentionDays(after)
	return days > 0 && !since.IsZero() && !since.Add(time.Duration(days)*24*time.Hour).After(now)
}
