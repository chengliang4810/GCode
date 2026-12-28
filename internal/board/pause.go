package board

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

type pauseRange struct{ from, to int }

var rangeSeparator = regexp.MustCompile(`\s*[-–—~～到至]\s*`)

func parsePause(raw string) ([]pauseRange, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	raw = strings.ReplaceAll(rangeSeparator.ReplaceAllString(raw, "-"), "：", ":")
	parts := strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune(",，;；、 \t\r\n", r) })
	if len(parts) == 0 || len(parts) > 24 {
		return nil, errors.New("expected 1 to 24 board pause ranges")
	}
	ranges := make([]pauseRange, 0, len(parts))
	for _, part := range parts {
		start, end, _ := strings.Cut(part, "-")
		from, to := minuteOfDay(start), minuteOfDay(end)
		if from < 0 || to < 0 || from == to {
			return nil, errors.New("invalid board pause range, expected HH:MM-HH:MM")
		}
		ranges = append(ranges, pauseRange{from, to})
	}
	return ranges, nil
}

func minuteOfDay(value string) int {
	if !strings.Contains(value, ":") {
		value += ":00"
	}
	if value == "24:00" {
		return 0
	}
	t, err := time.Parse("15:04", value)
	if err != nil {
		return -1
	}
	return t.Hour()*60 + t.Minute()
}

// PausedAt uses the host's wall clock. Invalid ranges fail closed.
func PausedAt(pause string, now time.Time) bool {
	ranges, err := parsePause(pause)
	if err != nil {
		return true
	}
	minute := now.Hour()*60 + now.Minute()
	for _, r := range ranges {
		if r.from < r.to && minute >= r.from && minute < r.to ||
			r.from > r.to && (minute >= r.from || minute < r.to) {
			return true
		}
	}
	return false
}
