package appusage

import (
	"gcode/internal/contracts"
	"gcode/internal/model"
	"slices"
	"strings"
	"time"
)

type Model struct {
	ID     string
	Tokens int64
	Cost   model.Cost
}

func Date(t time.Time) string { return t.Format("2006-01-02") }
func Midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func Window(report contracts.ApplicationUsageReport, now time.Time, count int) []contracts.ApplicationUsageDay {
	days := make([]contracts.ApplicationUsageDay, 0, count)
	for i := count - 1; i >= 0; i-- {
		date := Midnight(now).AddDate(0, 0, -i)
		day := report.Days[Date(date)]
		day.Date = date
		days = append(days, day)
	}
	return days
}

func Heatmap(report contracts.ApplicationUsageReport, now time.Time) []contracts.ApplicationUsageDay {
	saturday := Midnight(now).AddDate(0, 0, 6-int(now.Weekday()))
	return Window(report, saturday, 52*7)
}

func Models(days []contracts.ApplicationUsageDay) []Model {
	return grouped(days, func(id string) string { return id })
}

func Providers(days []contracts.ApplicationUsageDay) []Model {
	return grouped(days, func(id string) string {
		provider, _, found := strings.Cut(id, "/")
		if !found {
			return ""
		}
		return provider
	})
}

func grouped(days []contracts.ApplicationUsageDay, key func(string) string) []Model {
	totals := make(map[string]Model)
	for _, day := range days {
		for id, entry := range day.Models {
			if entry.Tokens <= 0 {
				continue
			}
			k := key(id)
			m := totals[k]
			m.ID = k
			m.Tokens += entry.Tokens
			m.Cost.Add(entry.Cost)
			totals[k] = m
		}
	}
	entries := make([]Model, 0, len(totals))
	for _, entry := range totals {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b Model) int {
		if a.Tokens > b.Tokens {
			return -1
		}
		if a.Tokens < b.Tokens {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return entries
}
