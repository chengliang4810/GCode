package appusage

import (
	"gcode/internal/model"
	"testing"
	"time"
)

func TestUsageWindowsAndModelGrouping(t *testing.T) {
	now := time.Date(2026, 11, 3, 0, 30, 0, 0, time.FixedZone("Shanghai", 8*3600))
	prior := now.Add(-time.Hour).UTC()
	ledger := Ledger{"s": {DurationMS: 1050, Requests: []Record{
		{At: prior, ModelID: "one/org/model", Usage: model.Usage{Input: 100, Output: 30, Cached: 60}, Turn: true, Tools: 2, Cost: model.Cost{Amount: .125}},
		{At: prior, ModelID: "one/b", Usage: model.Usage{Input: 50, Output: 20, Cached: 10}, Tools: 1, Cost: model.Cost{Amount: .25}},
		{At: now, ModelID: "two/org/model", Usage: model.Usage{Input: 20, Output: 20}, Turn: true, Cost: model.Cost{Amount: .5}},
		{At: now, ModelID: "one/org/model", Usage: model.Usage{Input: 10}, Cost: model.Cost{Incomplete: true}},
		{At: now, ModelID: "empty/model", Usage: model.Usage{Known: true}},
	}}}
	r := ledger.Report(now)
	s := r.Summary
	if s.Total != 250 || s.Input != 180 || s.Output != 70 || s.Cached != 70 || s.Cost.Amount != .875 || !s.Cost.Incomplete || s.Peak != 200 || s.LongestSessionMS != 1050 || s.LongestStreak != 2 || s.CurrentStreak != 2 {
		t.Fatalf("summary=%+v", s)
	}
	days := Window(r, now, 7)
	if len(days) != 7 || days[5].Tokens != 200 || days[5].Tools != 3 || days[5].Turns != 1 || days[5].Cost.Amount != .375 || days[6].Tokens != 50 || days[6].Turns != 1 {
		t.Fatalf("days=%+v", days)
	}
	models := Models(days)
	if len(models) != 3 || models[0].ID != "one/org/model" || models[0].Tokens != 140 || models[0].Cost.Amount != .125 || !models[0].Cost.Incomplete || models[2].ID != "two/org/model" {
		t.Fatal(models)
	}
	providers := Providers(days)
	if len(providers) != 2 || providers[0].ID != "one" || providers[0].Tokens != 210 || providers[0].Cost.Amount != .375 || providers[1].Cost.Amount != .5 {
		t.Fatalf("provider totals=%+v", providers)
	}
	if heat := Heatmap(r, now); len(heat) != 364 || heat[0].Date.Weekday() != time.Sunday || heat[len(heat)-1].Date.Weekday() != time.Saturday {
		t.Fatal("invalid heatmap calendar")
	}
}

func TestUsageUnknownTimeModelAndNegativeCounts(t *testing.T) {
	now := time.Date(2026, 11, 3, 0, 30, 0, 0, time.FixedZone("Shanghai", 8*3600))
	ledger := Ledger{"s": {Requests: []Record{
		{At: now.Add(-time.Hour).UTC(), Usage: model.Usage{Input: 20}},
		{Usage: model.Usage{Input: 5}},
		{At: now, Usage: model.Usage{Input: -8, Output: -2, Cached: -1}},
		{At: now.Add(time.Hour), Usage: model.Usage{Input: 1000}},
	}}}
	r := ledger.Report(now)
	if s := r.Summary; s.Total != 25 || s.UnknownModelTokens != 25 || s.CurrentStreak != 0 || s.LongestStreak != 1 || s.Cached != 0 {
		t.Fatal(s)
	}
	days := Window(r, now, 7)
	if days[5].Tokens != 20 || days[6].Tokens != 0 {
		t.Fatal("request attributed to wrong date")
	}
	for _, rows := range [][]Group{Models(days), Providers(days)} {
		if len(rows) != 1 || rows[0].ID != "" || rows[0].Tokens != 20 {
			t.Fatal(rows)
		}
	}
}

func TestWindowUsesCalendarDaysAcrossDST(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, location)
	days := Window(Ledger{}.Report(now), now, 7)
	for i := 1; i < len(days); i++ {
		if Date(days[i-1].Date.AddDate(0, 0, 1)) != Date(days[i].Date) || days[i].Date.Hour() != 0 {
			t.Fatal(days)
		}
	}
}

func TestMissingUsageKeepsPriceIncompleteAcrossModelAndProviderGroups(t *testing.T) {
	now := time.Now()
	ledger := Ledger{"a": {Requests: []Record{
		{At: now.AddDate(0, 0, -1), ModelID: "p/m", Cost: model.Cost{Incomplete: true}},
		{At: now, ModelID: "p/m", Usage: model.Usage{Input: 40, Output: 10, Known: true}, Cost: model.Cost{Amount: .25}},
		{At: now, ModelID: "p/zero", Usage: model.Usage{Known: true}},
	}}}
	days := Window(ledger.Report(now), now, 2)
	for _, groups := range [][]Group{Models(days), Providers(days)} {
		if len(groups) != 1 || groups[0].Tokens != 50 || !groups[0].Cost.Incomplete || groups[0].Cost.Amount != .25 {
			t.Fatal(groups)
		}
	}
}
