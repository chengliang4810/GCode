package appusage

import (
	"cmp"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"slices"
	"strings"
	"time"
)

type Group struct {
	ID     string
	Tokens int64
	Cost   model.Cost
}

func Date(t time.Time) string { return t.Format("2006-01-02") }
func Midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func Window(report contracts.ApplicationUsage, now time.Time, count int) []contracts.ApplicationUsageDay {
	days := make([]contracts.ApplicationUsageDay, 0, count)
	for i := count - 1; i >= 0; i-- {
		date := Midnight(now).AddDate(0, 0, -i)
		day := report.Days[Date(date)]
		day.Date = date
		days = append(days, day)
	}
	return days
}

func Heatmap(report contracts.ApplicationUsage, now time.Time) []contracts.ApplicationUsageDay {
	saturday := Midnight(now).AddDate(0, 0, 6-int(now.Weekday()))
	return Window(report, saturday, 52*7)
}

func Models(days []contracts.ApplicationUsageDay) []Group {
	return grouped(days, func(id string) string { return id })
}

func Providers(days []contracts.ApplicationUsageDay) []Group {
	return grouped(days, func(id string) string {
		provider, _, found := strings.Cut(id, "/")
		if !found {
			return ""
		}
		return provider
	})
}

func grouped(days []contracts.ApplicationUsageDay, key func(string) string) []Group {
	totals := make(map[string]Group)
	for _, day := range days {
		for id, entry := range day.Models {
			k := key(id)
			m := totals[k]
			m.ID = k
			m.Tokens += entry.Tokens
			m.Cost.Add(entry.Cost)
			totals[k] = m
		}
	}
	entries := make([]Group, 0, len(totals))
	for _, entry := range totals {
		if entry.Tokens > 0 {
			entries = append(entries, entry)
		}
	}
	slices.SortFunc(entries, func(a, b Group) int {
		if n := cmp.Compare(b.Tokens, a.Tokens); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return entries
}

func Daily(days []contracts.ApplicationUsageDay) []Group {
	rows := make([]Group, 0, len(days))
	for _, day := range slices.Backward(days) {
		if day.Tokens > 0 || day.Cost.Incomplete {
			rows = append(rows, Group{ID: Date(day.Date), Tokens: day.Tokens, Cost: day.Cost})
		}
	}
	return rows
}
