// Package mobilegate is the phone client's frame gate: the budget one frame has,
// the statistics a run is graded by, and the parser for the platform's own frame
// timings. The app and scripts/mobile-frame-gate read the same constants, so the
// number the app reports and the number the script grades cannot drift.
//
// None of this measures a frame rate by itself: the display's numbers come from a
// device (adb dumpsys gfxinfo), and a desktop, an emulator or a golden image is
// not evidence for them (docs/requirements-host-mobile.md §7).
package mobilegate

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// RefreshHz is the refresh rate the gate is defined at: the lowest rate the
	// reference phone reports, so a budget that holds there holds on its faster
	// modes too.
	RefreshHz = 60
	// FrameBudget is one frame at that rate.
	FrameBudget = time.Second / RefreshHz
	// WorkBudget is the share of a frame the Go side may spend folding and
	// projecting before the renderer has to hurry: a quarter, leaving the rest for
	// layout, drawing and the platform's own work.
	WorkBudget = FrameBudget / 4
	// JankTolerance is the share of frames allowed to miss FrameBudget. One in a
	// hundred is the tail p99 grades.
	JankTolerance = 0.01
)

// Stats records how long one screen's own frame work takes.
type Stats struct {
	label   string
	samples []time.Duration
}

// NewStats starts an empty run. A run with no samples fails its verdict: no
// evidence is not a pass.
func NewStats(label string) *Stats { return &Stats{label: label} }

// Label names what the run measured, so two screens are never averaged together.
func (s *Stats) Label() string {
	if s == nil {
		return ""
	}
	return s.label
}

// Observe records one frame's work.
func (s *Stats) Observe(d time.Duration) {
	if s == nil {
		return
	}
	s.samples = append(s.samples, d)
}

// Reset drops the samples of a previous run.
func (s *Stats) Reset() {
	if s == nil {
		return
	}
	s.samples = nil
}

// Count is how many frames were measured.
func (s *Stats) Count() int {
	if s == nil {
		return 0
	}
	return len(s.samples)
}

// Percentile reports the p-th percentile sample (p in 0..1), or zero when
// nothing was measured.
func (s *Stats) Percentile(p float64) time.Duration {
	if s == nil {
		return 0
	}
	return Percentile(s.samples, p)
}

// Verdict grades the samples against WorkBudget and returns the p99 it graded.
func (s *Stats) Verdict() (ok bool, worst time.Duration) {
	if s.Count() == 0 {
		return false, 0
	}
	worst = s.Percentile(0.99)
	return worst <= WorkBudget, worst
}

// Percentile reports the p-th percentile of the samples (p in 0..1).
func Percentile(samples []time.Duration, p float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	ordered := make([]time.Duration, len(samples))
	copy(ordered, samples)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	switch {
	case p <= 0:
		return ordered[0]
	case p >= 1:
		return ordered[len(ordered)-1]
	}
	return ordered[int(p*float64(len(ordered)-1))]
}

// DisplayReport grades the display's frame times for one scene.
type DisplayReport struct {
	Frames int
	P50    time.Duration
	P90    time.Duration
	P99    time.Duration
	Max    time.Duration
	// Jank counts the frames that took longer than one refresh period.
	Jank       int
	JankRate   float64
	Budget     time.Duration
	WithinGate bool
}

// GradeFrameTimes grades one scene's display frame times. The gate holds when the
// tail stays inside one refresh period and no more than JankTolerance of the
// frames miss it: a mean inside budget with a stuttering tail is a failed gate.
func GradeFrameTimes(frames []time.Duration) DisplayReport {
	report := DisplayReport{Frames: len(frames), Budget: FrameBudget}
	if len(frames) == 0 {
		return report
	}
	report.P50 = Percentile(frames, 0.50)
	report.P90 = Percentile(frames, 0.90)
	report.P99 = Percentile(frames, 0.99)
	for _, frame := range frames {
		if frame > report.Max {
			report.Max = frame
		}
		if frame > FrameBudget {
			report.Jank++
		}
	}
	report.JankRate = float64(report.Jank) / float64(len(frames))
	report.WithinGate = report.P99 <= FrameBudget && report.JankRate <= JankTolerance
	return report
}

// The columns ParseFrameStats reads from `adb shell dumpsys gfxinfo <package>
// framestats`, in the order the platform prints them.
const (
	columnFlags      = 0
	columnIntended   = 1
	columnCompleted  = 13
	framestatsHeader = "Flags,IntendedVsync"
)

// ErrNoFrameData is returned when the dump carries no profile table, which is
// what a package that never drew a frame answers.
var ErrNoFrameData = errors.New("the dump carries no frame timings (is the app on screen?)")

// ParseFrameStats reads the frame times out of the CSV table of
// `adb shell dumpsys gfxinfo <package> framestats`. One row is one frame; its
// duration is from the vsync the frame was intended for to the moment it was
// completed, which is the number the platform's jank accounting uses.
func ParseFrameStats(output string) ([]time.Duration, error) {
	var (
		frames []time.Duration
		inData bool
		header bool
	)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "---PROFILEDATA---":
			inData = !inData
			header = false
			continue
		case !inData || line == "":
			continue
		case strings.HasPrefix(line, framestatsHeader):
			header = true
			continue
		case !header:
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) <= columnCompleted {
			continue
		}
		intended, err := strconv.ParseInt(fields[columnIntended], 10, 64)
		if err != nil || intended <= 0 {
			continue
		}
		completed, err := strconv.ParseInt(fields[columnCompleted], 10, 64)
		if err != nil || completed <= intended {
			continue
		}
		// Flags 0/1 are a frame drawn normally; a skipped or cancelled frame is not
		// a frame the user waited for.
		if flags, err := strconv.Atoi(fields[columnFlags]); err == nil && flags > 1 {
			continue
		}
		frames = append(frames, time.Duration(completed-intended))
	}
	if len(frames) == 0 {
		return nil, ErrNoFrameData
	}
	return frames, nil
}

// String renders a report the way the gate's evidence records it.
func (r DisplayReport) String() string {
	verdict := "fail"
	if r.WithinGate {
		verdict = "pass"
	}
	return fmt.Sprintf("%s: %d frames, p50 %s, p99 %s, max %s, %d over %s (%.2f%%)",
		verdict, r.Frames, round(r.P50), round(r.P99), round(r.Max), r.Jank, round(r.Budget), r.JankRate*100)
}

func round(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }
