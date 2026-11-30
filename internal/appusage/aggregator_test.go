package appusage

import (
	"fmt"
	"gcode/internal/contracts"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"
)

func assertAggregatorMatches(t *testing.T, a *Aggregator, records map[string][]contracts.UsageRecord, runs []contracts.Run, now time.Time) {
	t.Helper()
	want := BuildRecords(records, runs, now)
	got := a.Report(now)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("incremental mismatch at %s:\n got=%+v\nwant=%+v\ngot days=%+v\nwant days=%+v", now, got.Summary, want.Summary, got.Days, want.Days)
	}
}
func TestAggregatorDifferentialSessionUpdatesForksAndCalendar(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	anchor := time.Date(2026, 11, 1, 0, 30, 0, 0, zone)
	now := anchor
	records := make(map[string][]contracts.UsageRecord)
	var runs []contracts.Run
	a := NewAggregator(records, runs, now)
	random := rand.New(rand.NewPCG(7, 19))
	for operation := range 250 {
		session := fmt.Sprint(random.IntN(8))
		var list []contracts.UsageRecord
		if operation%13 != 0 {
			for step := range random.IntN(12) {
				role := []string{"user", "assistant", "tool"}[random.IntN(3)]
				stamp := anchor.Add(time.Duration(random.IntN(120)-60) * time.Hour)
				if step%7 == 0 {
					stamp = time.Time{}
				}
				turn := fmt.Sprint(step / 3)
				if step%5 == 0 {
					turn = ""
				}
				list = append(list, contracts.UsageRecord{ID: fmt.Sprintf("%s-%d", session, step), TurnID: turn, Role: role, CreatedAt: stamp, Usage: contracts.Usage{InputTokens: random.IntN(20) - 3, OutputTokens: random.IntN(10) - 2, CachedTokens: random.IntN(5) - 1}, ModelID: []string{"", "a", "b"}[random.IntN(3)], ToolCount: random.IntN(4) - 1, BlockCount: random.IntN(3)})
			}
		}
		if list == nil {
			delete(records, session)
		} else {
			records[session] = list
		}
		a.ReplaceSession(session, list)
		if operation%11 == 0 {
			runs = append(runs, contracts.Run{ID: fmt.Sprint(operation % 4), SessionID: session, Status: []string{"completed", "failed"}[random.IntN(2)], DurationMS: int64(random.IntN(1000))})
			a.SetRuns(runs)
		}
		if operation%17 == 0 {
			now = now.Add(5 * time.Hour)
		}
		if operation%23 == 0 {
			now = now.Add(-9 * time.Hour)
		}
		if operation%31 == 0 {
			now = now.In(time.UTC)
		}
		if operation%37 == 0 {
			now = now.In(zone)
		}
		assertAggregatorMatches(t, a, records, runs, now)
	}
}
func TestAggregatorForkWinnerFallbackAndFutureActivation(t *testing.T) {
	now := time.Date(2026, 11, 30, 23, 30, 0, 0, time.FixedZone("east", 8*3600))
	future := now.Add(time.Hour)
	first := contracts.UsageRecord{ID: "original", TurnID: "shared", Role: "assistant", CreatedAt: now, Usage: contracts.Usage{InputTokens: 10}, ModelID: "a", BlockCount: 1}
	winner := first
	winner.ID = "fork"
	winner.CreatedAt = future
	winner.Usage.InputTokens = 20
	records := map[string][]contracts.UsageRecord{"parent": {first}, "fork": {winner}}
	a := NewAggregator(records, nil, now)
	assertAggregatorMatches(t, a, records, nil, now)
	if a.Report(now).Summary.Total != 0 {
		t.Fatal("future winning step must suppress lower-ranked copy until due")
	}
	if !a.NeedsTimeRefresh(future) {
		t.Fatal("future deadline not scheduled")
	}
	assertAggregatorMatches(t, a, records, nil, future)
	delete(records, "fork")
	a.ReplaceSession("fork", nil)
	assertAggregatorMatches(t, a, records, nil, future)
	modified := a.Report(future)
	for key, day := range modified.Days {
		day.Models["a"] = 999
		modified.Days[key] = day
	}
	assertAggregatorMatches(t, a, records, nil, future)
	assertAggregatorMatches(t, a, records, nil, now.Add(-time.Hour))
}

func TestAggregatorReleasesRemovedCandidatesAndReschedulesOneFuture(t *testing.T) {
	now := time.Now()
	a := NewAggregator(nil, nil, now)
	for i := range 100 {
		record := contracts.UsageRecord{ID: "same", Role: "assistant", TurnID: "turn", CreatedAt: now.Add(time.Duration(i+1) * time.Hour), Usage: contracts.Usage{InputTokens: i + 1}}
		a.ReplaceSession("session", []contracts.UsageRecord{record})
	}
	if len(a.future) != 1 || len(a.pending) != 1 {
		t.Fatalf("superseded future entries retained: heap=%d pending=%d", len(a.future), len(a.pending))
	}
	a.ReplaceSession("session", nil)
	if len(a.sessions)+len(a.candidates)+len(a.winners)+len(a.turns)+len(a.turnFirst)+len(a.days)+len(a.dayRefs)+len(a.future)+len(a.pending) != 0 {
		t.Fatal("removed usage retained derived candidates or calendar state")
	}
}
func TestAggregatorTieBreakIsIndependentOfUpdateOrder(t *testing.T) {
	now := time.Now()
	left := contracts.UsageRecord{ID: "left", TurnID: "shared", Role: "assistant", CreatedAt: now, Usage: contracts.Usage{InputTokens: 10}, BlockCount: 1}
	right := left
	right.ID = "right"
	right.Usage = contracts.Usage{OutputTokens: 10}
	records := map[string][]contracts.UsageRecord{"a": {left}, "b": {right}}
	a := NewAggregator(nil, nil, now)
	a.ReplaceSession("b", records["b"])
	a.ReplaceSession("a", records["a"])
	assertAggregatorMatches(t, a, records, nil, now)
	if a.Report(now).Summary.Input != 10 {
		t.Fatal("equal-ranked fork candidates lost deterministic session order")
	}
}
