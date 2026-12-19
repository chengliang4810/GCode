package automation

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"gcode/internal/contracts"
	"github.com/robfig/cron/v3"
)

var automationCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func Next(a contracts.Automation, now time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(a.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("timezone: %w", err)
	}
	expr := strings.TrimSpace(a.Cron)
	if strings.HasPrefix(expr, "TZ=") || strings.HasPrefix(expr, "CRON_TZ=") {
		return time.Time{}, errors.New("set the timezone in the automation's timezone field")
	}
	spec, err := automationCronParser.Parse(expr)
	if err != nil {
		return time.Time{}, err
	}
	return nextWallClockOccurrence(spec, loc, now)
}

// Match local clock minutes once across a fall-back, and use the first
// valid minute after a spring-forward gap.
func nextWallClockOccurrence(spec cron.Schedule, loc *time.Location, now time.Time) (time.Time, error) {
	local := now.In(loc)
	base := wallClock(local)
	if start, _ := local.ZoneBounds(); !start.IsZero() {
		if last := wallClock(start.Add(-time.Second)); last.After(base) {
			base = last
		}
	}
	match := spec.Next(base)
	if match.IsZero() {
		return time.Time{}, errors.New("cron has no future occurrence")
	}
	return resolveWallClock(match, loc), nil
}

func resolveWallClock(wall time.Time, loc *time.Location) time.Time {
	direct := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, loc)
	if !sameWallClock(direct, wall) {
		return jumpEnd(wall, direct, loc)
	}
	if start, _ := direct.ZoneBounds(); !start.IsZero() {
		_, offset := direct.Zone()
		_, earlier := start.Add(-time.Second).Zone()
		if earlier > offset {
			if first := direct.Add(-time.Duration(earlier-offset) * time.Second); sameWallClock(first, wall) {
				return first
			}
		}
	}
	return direct
}

func jumpEnd(wall, direct time.Time, loc *time.Location) time.Time {
	low, high := direct.Add(-24*time.Hour), direct.Add(24*time.Hour)
	if !wallClock(low.In(loc)).Before(wall) || wallClock(high.In(loc)).Before(wall) {
		return direct
	}
	for high.Sub(low) > time.Second {
		middle := low.Add(high.Sub(low) / 2 / time.Second * time.Second)
		if wallClock(middle.In(loc)).Before(wall) {
			low = middle
		} else {
			high = middle
		}
	}
	return high
}

func wallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

func sameWallClock(a, b time.Time) bool { return wallClock(a).Equal(wallClock(b)) }
