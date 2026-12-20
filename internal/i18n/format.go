package i18n

import (
	"fmt"
	"strings"
	"time"
)

// CompactTokens formats a token count with decimal K, M, and B units.
func CompactTokens(tokens int64) string {
	for _, unit := range []struct {
		divisor int64
		suffix  string
	}{{1_000_000_000, "B"}, {1_000_000, "M"}, {1_000, "K"}} {
		if tokens >= unit.divisor {
			return fmt.Sprintf("%.1f%s", float64(tokens)/float64(unit.divisor), unit.suffix)
		}
	}
	return fmt.Sprint(tokens)
}

// Date preserves the local instant and uses a Chinese date layout where the
// English UI contains month/day names. Currency and business values stay intact.
func Date(language string, at time.Time, layout string) string {
	if Normalize(language) == Chinese {
		switch layout {
		case "Mon":
			return [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[at.Weekday()]
		case "2 15:04":
			layout = "2日 15:04"
		case "Jan 2, 2006":
			layout = "2006年1月2日"
		case "Jan 2":
			layout = "1月2日"
		case "Jan 2, 2006 15:04":
			layout = "2006年1月2日 15:04"
		case "Jan 2, 15:04", "Jan 2, 3:04 PM":
			layout = "1月2日 15:04"
		case "Mon 3:04 PM", "3:04 PM":
			layout = "15:04"
		}
	}
	return at.Format(layout)
}

// Duration formats UI elapsed time in whole seconds, omitting zero units.
func Duration(language string, milliseconds int64) string {
	seconds := max(milliseconds/1000, 0)
	if seconds == 0 {
		return In(language, "%ds", seconds)
	}
	var parts []string
	for _, unit := range [...]struct {
		value int64
		label string
	}{{seconds / 86400, "d"}, {seconds / 3600 % 24, "h"}, {seconds / 60 % 60, "m"}, {seconds % 60, "s"}} {
		if unit.value == 0 {
			continue
		}
		width := 1
		if len(parts) > 0 {
			width = 2
		}
		parts = append(parts, fmt.Sprintf("%0*d%s", width, unit.value, In(language, unit.label)))
	}
	return strings.Join(parts, " ")
}

// MessageTime omits calendar fields shared with the current local date.
func MessageTime(language string, sent, now time.Time) string {
	sent = sent.In(now.Location())
	year, month, day := sent.Date()
	currentYear, currentMonth, currentDay := now.Date()
	layout := "15:04"
	switch {
	case year != currentYear:
		layout = "Jan 2, 2006 15:04"
	case month != currentMonth:
		layout = "Jan 2, 15:04"
	case day != currentDay:
		layout = "2 15:04"
	}
	return Date(language, sent, layout)
}

func EstimatedCost(amount float64, incomplete bool) string {
	if incomplete && amount <= 0 {
		return "—"
	}
	if amount > 0 && amount < 0.000001 {
		if incomplete {
			return ">0"
		}
		return "<0.000001"
	}
	value := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.6f", amount), "0"), ".")
	if incomplete {
		return "≥" + value
	}
	return value
}
