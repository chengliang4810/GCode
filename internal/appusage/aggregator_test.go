package appusage

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"gcode/internal/model"
)

func TestCachedReportMatchesFreshCalendar(t *testing.T) {
	now := time.Date(2026, 11, 2, 0, 30, 0, 0, time.UTC)
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewPCG(179, 309))
	ledger := Ledger{}
	for i := range 150 {
		id := fmt.Sprint(random.IntN(15))
		if i%7 == 0 {
			delete(ledger, id)
		} else {
			entry := Session{DurationMS: int64(i * 50)}
			for j := range 20 {
				entry.Requests = append(entry.Requests, Record{At: now.Add(time.Duration(random.IntN(120)-60) * time.Hour), ModelID: fmt.Sprintf("p%d/m", i%3), Usage: model.Usage{Known: true, Input: i + 1, Output: j}, Cost: model.Cost{Amount: 0.02, Incomplete: j%5 == 0}, Turn: j%2 == 0, Tools: j % 3})
			}
			ledger[id] = entry
		}
		at := now.Add(time.Duration(random.IntN(42)-18) * time.Hour)
		if i%5 == 0 {
			at = at.In(zone)
		}
		got := ledger.Report(at)
		data, err := json.Marshal(ledger)
		if err != nil {
			t.Fatal(err)
		}
		var fresh Ledger
		if err := json.Unmarshal(data, &fresh); err != nil {
			t.Fatal(err)
		}
		if want := fresh.Report(at); !reflect.DeepEqual(got, want) {
			t.Fatalf("cached report changed after reload on iteration %d", i)
		}
		for key, day := range got.Report.Days {
			clear(day.Models)
			delete(got.Report.Days, key)
		}
		if !reflect.DeepEqual(ledger.Report(at), fresh.Report(at)) {
			t.Fatal("report shared a mutable map with the ledger")
		}
	}
}

func TestReportRechecksFutureRecordsAndLocalMidnight(t *testing.T) {
	now := time.Date(2026, 11, 30, 23, 30, 0, 0, time.FixedZone("east", 8*3600))
	ledger := Ledger{"s": {Requests: []Record{
		{At: now, Usage: model.Usage{Input: 10}, Cost: model.Cost{Amount: 0.5}},
		{At: now.Add(time.Hour), Usage: model.Usage{Input: 7}, Cost: model.Cost{Amount: 0.2}},
	}}}
	for _, tc := range []struct {
		delta  time.Duration
		total  int64
		streak int
	}{
		{0, 10, 1}, {30 * time.Minute, 10, 0}, {time.Hour, 17, 2}, {-time.Hour, 0, 0}, {time.Hour, 17, 2},
	} {
		at := now.Add(tc.delta)
		got := ledger.Report(at).Report.Summary
		if got.Total != tc.total || got.CurrentStreak != tc.streak {
			t.Fatalf("at %s, report=%+v", at, got)
		}
	}
}

func TestRestoreUnavailableUsageKeepsOnlyLastCommittedData(t *testing.T) {
	current := Ledger{"offline": {DurationMS: 5}, "online": {DurationMS: 20}, "pending": {DurationMS: 11}}
	committed := Ledger{"offline": {DurationMS: 3}, "online": {DurationMS: 7}}
	restored := current.Restore(committed, []string{"offline", "pending"})
	if len(restored) != 2 || restored["offline"].DurationMS != 3 || restored["online"].DurationMS != 20 {
		t.Fatal(restored)
	}
	delete(restored, "online")
	if current["online"].DurationMS != 20 || current["offline"].DurationMS != 5 || len(current) != 3 {
		t.Fatal("restore mutated current usage")
	}
}
