package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/robfig/cron/v3"

	"gcode/internal/contracts"
)

var automationCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// nextCronAutomation reports when a cron automation runs next, matching the
// cron expression against the wall clock of the automation's own timezone.
//
// Matching the wall clock (rather than elapsed absolute time, as the cron
// library does on its own) is what gives the two DST rules:
//
//   - Fall back repeats a wall clock. The job runs once: the next match is
//     searched from the wall clock that just ran, so the repeated hour is not
//     matched a second time.
//   - Spring forward skips a wall clock. The job still runs that day, at the
//     instant the local clock jumps over the missing wall minute, instead of
//     being dropped for the whole day.
//
// time.Date alone cannot place a missing wall clock: on this toolchain an
// America/New_York wall clock of 2026-03-08 02:30 resolves backwards to 01:30
// EST, i.e. before the jump. resolveWallClock therefore locates the end of the
// jump explicitly.
func nextCronAutomation(a contracts.Automation, now time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(a.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("timezone: %w", err)
	}
	spec, err := automationCronParser.Parse(a.Cron)
	if err != nil {
		return time.Time{}, err
	}
	return nextWallClockOccurrence(spec, loc, now)
}

// nextWallClockOccurrence returns the first scheduled instant in loc that falls
// after now, matching the schedule on the wall clock.
func nextWallClockOccurrence(spec cron.Schedule, loc *time.Location, now time.Time) (time.Time, error) {
	base := wallClock(now.In(loc))
	// Each pass either answers or moves the base past a wall clock that could not
	// be placed; the retries are bounded so a pathological location cannot spin
	// here.
	for attempt := 0; attempt < 8; attempt++ {
		match := spec.Next(base)
		if match.IsZero() {
			return time.Time{}, errors.New("cron has no future occurrence")
		}
		if instant := resolveWallClock(match, loc); instant.After(now) {
			return instant, nil
		}
		base = match
	}
	return time.Time{}, errors.New("cron has no future occurrence")
}

// resolveWallClock maps a wall clock to the instant that reads it in loc.
//
// An ambiguous wall clock (fall back) resolves to its first reading, so the run
// happens before the clock is repeated. A missing wall clock (spring forward)
// resolves to the first instant after the jump, which keeps the run on the
// intended day.
func resolveWallClock(wall time.Time, loc *time.Location) time.Time {
	direct := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, loc)
	if !sameWallClock(direct, wall) {
		return jumpEnd(wall, direct, loc)
	}
	// time.Date picks whichever reading the zone data offers, which is not the
	// same side in every zone. Take the first reading explicitly: a fall back
	// makes the offset smaller, and the jump is exactly the distance between the
	// two readings of the same wall clock.
	_, offset := direct.Zone()
	if _, earlier := direct.Add(-12 * time.Hour).Zone(); offset < earlier {
		if first := direct.Add(-time.Duration(earlier-offset) * time.Second); sameWallClock(first, wall) {
			return first
		}
	}
	return direct
}

// jumpEnd returns the first instant whose local reading is at or past a wall
// clock the local clock skipped.
func jumpEnd(wall, direct time.Time, loc *time.Location) time.Time {
	low, high := direct.Add(-24*time.Hour), direct.Add(24*time.Hour)
	if !wallClock(low.In(loc)).Before(wall) || wallClock(high.In(loc)).Before(wall) {
		// The jump could not be bracketed; keep the location's own resolution.
		return direct
	}
	for high.Sub(low) > time.Second {
		// Whole seconds only: the answer must land on a scheduled second.
		middle := low.Add(high.Sub(low) / 2 / time.Second * time.Second)
		if wallClock(middle.In(loc)).Before(wall) {
			low = middle
		} else {
			high = middle
		}
	}
	return high
}

// wallClock reads t's local wall clock on an offset-free timeline: the same
// components labelled UTC. Matching runs there, so a schedule is a pure
// function of the wall clock and no jump can distort the arithmetic.
func wallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

func sameWallClock(a, b time.Time) bool { return wallClock(a).Equal(wallClock(b)) }
