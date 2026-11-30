package appusage

import (
	"container/heap"
	"gcode/internal/contracts"
	"maps"
	"slices"
	"sort"
	"time"
)

type stepKey struct {
	execution, message, role string
	step                     int
}

// Aggregator maintains the winning execution-step records and their calendar
// contributions. Its owner serializes calls; returned reports are independent.
// Source replacement and rollback are the owner's responsibility.
type Aggregator struct {
	sessions   map[string]map[stepKey]*contracts.UsageRecord
	candidates map[stepKey][]usageCandidate
	winners    map[stepKey]*contracts.UsageRecord
	turns      map[string]map[stepKey]*contracts.UsageRecord
	turnFirst  map[string]contracts.UsageRecord
	days       map[string]Day
	dayRefs    map[string]int
	summary    Summary
	now        time.Time
	future     futureHeap
	pending    map[stepKey]*futureRecord
}

func NewAggregator(records map[string][]contracts.UsageRecord, runs []contracts.Run, now time.Time) *Aggregator {
	a := &Aggregator{sessions: make(map[string]map[stepKey]*contracts.UsageRecord), candidates: make(map[stepKey][]usageCandidate), winners: make(map[stepKey]*contracts.UsageRecord), now: now}
	a.resetProjection()
	for _, session := range slices.Sorted(maps.Keys(records)) {
		a.ReplaceSession(session, records[session])
	}
	a.SetRuns(runs)
	return a
}

// ReplaceSession changes only the supplied session and execution steps shared
// with its forks. Nil records remove its contribution without losing any fork.
func (a *Aggregator) ReplaceSession(session string, records []contracts.UsageRecord) {

	oldSession := a.sessions[session]
	var selected map[stepKey]*contracts.UsageRecord
	if records != nil {
		selected = make(map[stepKey]*contracts.UsageRecord, len(records))
		steps := make(map[string]int)
		for _, record := range records {
			key := stepKey{message: record.ID}
			if record.TurnID != "" {
				key = stepKey{execution: record.TurnID, role: record.Role, step: steps[record.TurnID]}
				steps[record.TurnID]++
			}
			if current, ok := selected[key]; ok && !betterUsageRecord(record, *current) {
				continue
			}
			if previous := oldSession[key]; previous != nil && *previous == record {
				selected[key] = previous
			} else {
				copy := record
				selected[key] = &copy
			}
		}
	}
	affected := make(map[stepKey]struct{})
	for key, previous := range oldSession {
		if selected[key] == previous {
			continue
		}
		a.candidates[key] = slices.DeleteFunc(a.candidates[key], func(candidate usageCandidate) bool { return candidate.session == session })
		if len(a.candidates[key]) == 0 {
			delete(a.candidates, key)
		}
		affected[key] = struct{}{}
	}
	for key, record := range selected {
		if oldSession[key] == record {
			continue
		}
		a.candidates[key] = append(a.candidates[key], usageCandidate{session: session, record: record})
		affected[key] = struct{}{}
	}
	if records == nil {
		delete(a.sessions, session)
	} else {
		a.sessions[session] = selected
	}
	for key := range affected {
		a.chooseWinner(key)
	}
}

func betterUsageRecord(left, right contracts.UsageRecord) bool {
	l, r := recordTokens(left), recordTokens(right)
	return l > r || l == r && left.BlockCount > right.BlockCount
}

func (a *Aggregator) chooseWinner(key stepKey) {
	var winner *contracts.UsageRecord
	source := ""
	found := false
	for _, candidate := range a.candidates[key] {
		session, record := candidate.session, candidate.record
		if !found || betterUsageRecord(*record, *winner) || !betterUsageRecord(*winner, *record) && session < source {
			winner, source, found = record, session, true
		}
	}
	previous, existed := a.winners[key]
	if existed && found && *previous == *winner {
		a.winners[key] = winner
		if turn := a.turns[winner.TurnID]; turn != nil {
			if _, counted := turn[key]; counted {
				turn[key] = winner
			}
		}
		return
	}
	if existed && !previous.CreatedAt.After(a.now) {
		a.contribute(key, previous, -1)
	}
	if pending := a.pending[key]; pending != nil {
		heap.Remove(&a.future, pending.index)
		delete(a.pending, key)
	}
	if !found {
		delete(a.winners, key)
		return
	}
	a.winners[key] = winner
	a.activate(key, winner)
}

func (a *Aggregator) activate(key stepKey, record *contracts.UsageRecord) {
	if record.CreatedAt.After(a.now) {
		item := &futureRecord{key: key, at: record.CreatedAt}
		heap.Push(&a.future, item)
		a.pending[key] = item
		return
	}
	a.contribute(key, record, 1)
}

func (a *Aggregator) contribute(key stepKey, record *contracts.UsageRecord, sign int64) {
	input, output := int64(max(0, record.Usage.InputTokens)), int64(max(0, record.Usage.OutputTokens))
	tokens := input + output
	a.summary.Input += sign * input
	a.summary.Output += sign * output
	a.summary.Total += sign * tokens
	a.summary.Cached += sign * int64(max(0, record.Usage.CachedTokens))
	if record.ModelID == "" {
		a.summary.UnknownModelTokens += sign * tokens
	}
	if record.CreatedAt.IsZero() {
		return
	}
	date := Midnight(record.CreatedAt.In(a.now.Location()))
	dayKey := Date(date)
	day := a.days[dayKey]
	if day.Models == nil {
		day = Day{Date: date, Models: make(map[string]int64)}
	}
	day.Tokens += sign * tokens
	day.Tools += int(sign) * max(0, record.ToolCount)
	if tokens > 0 {
		day.Models[record.ModelID] += sign * tokens
		if day.Models[record.ModelID] == 0 {
			delete(day.Models, record.ModelID)
		}
	}
	a.days[dayKey] = day
	if sign > 0 {
		a.dayRefs[dayKey]++
		a.updateTurn(key, record, true)
	} else {
		a.updateTurn(key, record, false)
		a.dayRefs[dayKey]--
		if a.dayRefs[dayKey] == 0 {
			delete(a.days, dayKey)
			delete(a.dayRefs, dayKey)
		}
	}
}

func (a *Aggregator) updateTurn(key stepKey, record *contracts.UsageRecord, add bool) {
	if record.Role != "assistant" || record.TurnID == "" {
		return
	}
	id := record.TurnID

	previous, hadFirst := a.turnFirst[id]
	if add {
		if a.turns[id] == nil {
			a.turns[id] = make(map[stepKey]*contracts.UsageRecord)
		}
		a.turns[id][key] = record
		if hadFirst && !earlierUsageRecord(*record, previous) {
			return
		}
	} else {
		delete(a.turns[id], key)
		if hadFirst && earlierUsageRecord(previous, *record) {
			return
		}
	}
	var first contracts.UsageRecord
	found := false
	if add {
		first, found = *record, true
	} else {
		for _, candidate := range a.turns[id] {
			if !found || earlierUsageRecord(*candidate, first) {
				first, found = *candidate, true
			}
		}
	}
	if hadFirst {
		date := Date(previous.CreatedAt.In(a.now.Location()))
		day := a.days[date]
		day.Turns--
		a.days[date] = day
		delete(a.turnFirst, id)
	}
	if !found {
		delete(a.turns, id)
		return
	}
	a.turnFirst[id] = first
	date := Date(first.CreatedAt.In(a.now.Location()))
	day := a.days[date]
	day.Turns++
	a.days[date] = day
}

func earlierUsageRecord(left, right contracts.UsageRecord) bool {
	return left.CreatedAt.Before(right.CreatedAt) || left.CreatedAt.Equal(right.CreatedAt) && left.ID < right.ID
}

// SetRuns preserves the ordered completed-run de-duplication rule. Owners call
// it only when the run ledger changes, not for streaming message/tool updates.
func (a *Aggregator) SetRuns(runs []contracts.Run) {
	seen := make(map[string]bool)
	durations := make(map[string]int64)
	a.summary.LongestSessionMS = 0
	for _, run := range runs {
		if !seen[run.ID] && run.Status == "completed" {
			seen[run.ID] = true
			durations[run.SessionID] += max(0, run.DurationMS)
			a.summary.LongestSessionMS = max(a.summary.LongestSessionMS, durations[run.SessionID])
		}
	}
}

func (a *Aggregator) resetProjection() {
	longest := a.summary.LongestSessionMS
	a.summary = Summary{LongestSessionMS: longest}
	a.turns = make(map[string]map[stepKey]*contracts.UsageRecord)
	a.turnFirst = make(map[string]contracts.UsageRecord)
	a.days = make(map[string]Day)
	a.dayRefs = make(map[string]int)
	a.future = nil
	a.pending = make(map[stepKey]*futureRecord)
}

func (a *Aggregator) NeedsTimeRefresh(now time.Time) bool {
	return now.Location() != a.now.Location() || now.Before(a.now) || Date(now) != Date(a.now) || len(a.future) > 0 && !a.future[0].at.After(now)
}

func (a *Aggregator) advance(now time.Time) {
	rebuild := now.Location() != a.now.Location() || now.Before(a.now)
	a.now = now
	if rebuild {
		a.resetProjection()
		for key, record := range a.winners {
			a.activate(key, record)
		}
		return
	}
	for len(a.future) > 0 && !a.future[0].at.After(now) {
		item := heap.Pop(&a.future).(*futureRecord)
		delete(a.pending, item.key)
		record := a.winners[item.key]
		a.contribute(item.key, record, 1)
	}
}

// Report copies only the daily projection. Peak/streak calculations scale with
// calendar days rather than the lifetime execution ledger.
func (a *Aggregator) Report(now time.Time) Report {
	a.advance(now)
	report := Report{Summary: a.summary, Days: make(map[string]Day, len(a.days))}
	active := make([]Day, 0, len(a.days))
	for key, day := range a.days {
		day.Models = maps.Clone(day.Models)
		report.Days[key] = day
		report.Summary.Peak = max(report.Summary.Peak, day.Tokens)
		if day.Tokens > 0 {
			active = append(active, day)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Date.Before(active[j].Date) })
	streak := 0
	for i, day := range active {
		if i == 0 || Date(active[i-1].Date.AddDate(0, 0, 1)) != Date(day.Date) {
			streak = 0
		}
		streak++
		report.Summary.LongestStreak = max(report.Summary.LongestStreak, streak)
		if Date(day.Date) == Date(now) {
			report.Summary.CurrentStreak = streak
		}
	}
	return report
}

type usageCandidate struct {
	session string
	record  *contracts.UsageRecord
}

type futureRecord struct {
	key   stepKey
	at    time.Time
	index int
}
type futureHeap []*futureRecord

func (h futureHeap) Len() int           { return len(h) }
func (h futureHeap) Less(i, j int) bool { return h[i].at.Before(h[j].at) }
func (h futureHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i]; h[i].index = i; h[j].index = j }
func (h *futureHeap) Push(value any) {
	item := value.(*futureRecord)
	item.index = len(*h)
	*h = append(*h, item)
}
func (h *futureHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	return last
}
