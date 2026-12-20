package appusage

import (
	"gcode/internal/contracts"
	"maps"
	"slices"
	"time"
)

type rollup struct {
	at, next time.Time
	report   contracts.ApplicationUsageReport
}

func (r *rollup) current(now time.Time) bool {
	return r != nil && r.at.Location() == now.Location() && !now.Before(r.at) && (r.next.IsZero() || now.Before(r.next))
}

func summarize(records []Record, now time.Time) *rollup {
	r := &rollup{at: now}
	totals := &r.report.Summary
	days := make(map[string]contracts.ApplicationUsageDay)
	r.report.Days = days
	var date, end time.Time
	var key string
	for _, row := range records {
		if row.At.After(now) {
			if r.next.IsZero() || row.At.Before(r.next) {
				r.next = row.At
			}
			continue
		}
		input, output := int64(max(0, row.Usage.Input)), int64(max(0, row.Usage.Output))
		tokens := input + output
		totals.Input += input
		totals.Output += output
		totals.Cached += int64(max(0, row.Usage.Cached))
		totals.Total += tokens
		totals.Cost.Add(row.Cost)
		if row.ModelID == "" {
			totals.UnknownModelTokens += tokens
		}
		if row.At.IsZero() {
			continue
		}
		if row.At.Before(date) || !row.At.Before(end) {
			date = Midnight(row.At.In(now.Location()))
			end = date.AddDate(0, 0, 1)
			key = Date(date)
		}
		day := days[key]
		if day.Models == nil {
			day = contracts.ApplicationUsageDay{Date: date, Models: make(map[string]contracts.ModelUsage)}
		}
		day.Tokens += tokens
		day.Cost.Add(row.Cost)
		if row.Turn {
			day.Turns++
		}
		day.Tools += max(0, row.Tools)
		if tokens > 0 {
			m := day.Models[row.ModelID]
			m.Tokens += tokens
			m.Cost.Add(row.Cost)
			day.Models[row.ModelID] = m
		}
		days[key] = day
	}
	return r
}

func (l Ledger) Report(now time.Time) contracts.ApplicationUsage {
	report := contracts.ApplicationUsageReport{Days: make(map[string]contracts.ApplicationUsageDay)}
	total := &report.Summary
	for _, id := range slices.Sorted(maps.Keys(l)) {
		session := l[id]
		if !session.cached.current(now) {
			session.cached = summarize(session.Requests, now)
			l[id] = session
		}
		own := session.cached.report
		total.Total += own.Summary.Total
		total.Input += own.Summary.Input
		total.Output += own.Summary.Output
		total.Cached += own.Summary.Cached
		total.UnknownModelTokens += own.Summary.UnknownModelTokens
		total.Cost.Add(own.Summary.Cost)
		total.LongestSessionMS = max(total.LongestSessionMS, session.DurationMS)
		for key, source := range own.Days {
			day := report.Days[key]
			if day.Models == nil {
				day = source
				day.Models = maps.Clone(source.Models)
			} else {
				day.Tokens += source.Tokens
				day.Tools += source.Tools
				day.Turns += source.Turns
				day.Cost.Add(source.Cost)
				for modelID, usage := range source.Models {
					m := day.Models[modelID]
					m.Tokens += usage.Tokens
					m.Cost.Add(usage.Cost)
					day.Models[modelID] = m
				}
			}
			report.Days[key] = day
		}
	}
	active := 0
	var previous time.Time
	today := Date(now)
	for _, key := range slices.Sorted(maps.Keys(report.Days)) {
		day := report.Days[key]
		if day.Tokens == 0 {
			continue
		}
		if !previous.AddDate(0, 0, 1).Equal(day.Date) {
			active = 0
		}
		previous = day.Date
		active++
		total.Peak = max(total.Peak, day.Tokens)
		total.LongestStreak = max(total.LongestStreak, active)
		if key == today {
			total.CurrentStreak = active
		}
	}
	return contracts.ApplicationUsage{Report: report, GeneratedAt: now}
}
