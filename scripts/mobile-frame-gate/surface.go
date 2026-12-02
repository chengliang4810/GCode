package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

const surfaceSampleInterval = 400 * time.Millisecond

// SurfaceCapture records the raw presentation clock and the limits of a
// SurfaceFlinger capture, independently of the device's grading refresh rate.
type SurfaceCapture struct {
	Layer               string   `json:"layer,omitempty"`
	Samples             int      `json:"samples"`
	FailedReads         int      `json:"failedReads,omitempty"`
	RefreshPeriodsNanos []int64  `json:"refreshPeriodsNanos,omitempty"`
	PresentationNanos   []int64  `json:"presentationNanos,omitempty"`
	MissingBeforeNanos  []int64  `json:"missingBeforeNanos,omitempty"`
	Issues              []string `json:"issues,omitempty"`
}

type surfaceSample struct {
	period    int64
	presented []int64
}

func findSurfaceLayer(output, pkg string) string {
	prefix := "SurfaceView[" + pkg + "/dev.mygo.MyGoActivity](BLAST)"
	var layer string
	var newest uint64
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		suffix, matches := strings.CutPrefix(line, prefix)
		if !matches {
			continue
		}
		id := uint64(0)
		if suffix != "" {
			number, ok := strings.CutPrefix(suffix, "#")
			if !ok {
				continue
			}
			parsed, err := strconv.ParseUint(number, 10, 64)
			if err != nil {
				continue
			}
			id = parsed
		}
		if layer == "" || id > newest {
			layer, newest = line, id
		}
	}
	return layer
}

func parseSurfaceLatency(output string) (surfaceSample, error) {
	output = strings.TrimSpace(output)
	head, tail, _ := strings.Cut(output, "\n")
	period, err := strconv.ParseInt(strings.TrimSpace(head), 10, 64)
	if err != nil || period <= 0 {
		return surfaceSample{}, fmt.Errorf("SurfaceFlinger did not return a refresh period")
	}
	result := surfaceSample{period: period}
	for line := range strings.SplitSeq(tail, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		// The middle column is actual presentation. Zero is an unused
		// slot, and the maximum signed integer is a pending present fence.
		actual, err := strconv.ParseInt(fields[1], 10, 64)
		if err == nil && actual > 0 && actual != math.MaxInt64 {
			result.presented = append(result.presented, actual)
		}
	}
	slices.Sort(result.presented)
	result.presented = slices.Compact(result.presented)
	return result, nil
}

type surfaceRecorder struct {
	SurfaceCapture
	baselineLayer string
	cutoff        int64
	lastPresent   int64
	presented     map[int64]struct{}
}

func (r *surfaceRecorder) issue(message string) {
	if !slices.Contains(r.Issues, message) {
		r.Issues = append(r.Issues, message)
	}
}

func (r *surfaceRecorder) record(layer string, sample surfaceSample) {
	if r.Layer == "" {
		if len(sample.presented) == 0 ||
			layer == r.baselineLayer && sample.presented[len(sample.presented)-1] <= r.cutoff {
			return
		}
		r.Layer = layer
		r.presented = make(map[int64]struct{})
		if layer == r.baselineLayer {
			r.lastPresent = r.cutoff
		}
	} else if layer != r.Layer {
		r.issue("the app's SurfaceFlinger layer changed during the run")
		return
	}
	r.Samples++
	if len(sample.presented) == 0 {
		return
	}
	newest := sample.presented[len(sample.presented)-1]
	if newest > r.lastPresent {
		if !slices.Contains(r.RefreshPeriodsNanos, sample.period) {
			r.RefreshPeriodsNanos = append(r.RefreshPeriodsNanos, sample.period)
			if len(r.RefreshPeriodsNanos) > 1 {
				r.issue("the SurfaceFlinger refresh period changed during the run")
			}
		}
		if r.lastPresent > 0 {
			if at, overlaps := slices.BinarySearch(sample.presented, r.lastPresent); !overlaps {
				r.issue("consecutive SurfaceFlinger samples did not overlap; presentation timestamps may have been overwritten")
				r.MissingBeforeNanos = append(r.MissingBeforeNanos, sample.presented[at])
			}
		}
		r.lastPresent = newest
	}
	for _, when := range sample.presented {
		// An older pending fence may resolve while the newest timestamp
		// stays the same. Keep that presentation as well.
		if layer != r.baselineLayer || when > r.cutoff {
			r.presented[when] = struct{}{}
		}
	}
}

func (r *surfaceRecorder) finish() (SurfaceCapture, []int64) {
	for timestamp := range r.presented {
		r.PresentationNanos = append(r.PresentationNanos, timestamp)
	}
	slices.Sort(r.PresentationNanos)
	if len(r.PresentationNanos) < 2 {
		r.issue("the GCode BLAST layer produced no presentation intervals")
		return r.SurfaceCapture, nil
	}
	frames := make([]int64, 0, len(r.PresentationNanos)-1)
	for i := 1; i < len(r.PresentationNanos); i++ {
		if _, missing := slices.BinarySearch(r.MissingBeforeNanos, r.PresentationNanos[i]); missing {
			continue
		}
		frames = append(frames, r.PresentationNanos[i]-r.PresentationNanos[i-1])
	}
	return r.SurfaceCapture, frames
}

func readSurfaceLayer(ctx context.Context, serial, pkg string) (string, error) {
	output, err := runContext(ctx, adb(serial, "shell", "dumpsys SurfaceFlinger --list")...)
	if err != nil {
		return "", err
	}
	return findSurfaceLayer(output, pkg), nil
}

func readSurfaceLatency(ctx context.Context, serial, layer string) (surfaceSample, error) {
	output, err := runContext(ctx, adb(serial, "shell", "dumpsys SurfaceFlinger --latency "+quoteAndroidShell(layer))...)
	if err != nil {
		return surfaceSample{}, err
	}
	return parseSurfaceLatency(output)
}

func quoteAndroidShell(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func surfaceBaseline(serial, pkg string) (surfaceRecorder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	layer, err := readSurfaceLayer(ctx, serial, pkg)
	if err != nil || layer == "" {
		return surfaceRecorder{}, err
	}
	sample, err := readSurfaceLatency(ctx, serial, layer)
	if err != nil {
		return surfaceRecorder{}, err
	}
	r := surfaceRecorder{baselineLayer: layer}
	if len(sample.presented) > 0 {
		r.cutoff = sample.presented[len(sample.presented)-1]
	}
	return r, nil
}

func collectSurface(serial, pkg string, duration time.Duration, r surfaceRecorder) (SurfaceCapture, []int64) {
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	ticker := time.NewTicker(surfaceSampleInterval)
	defer ticker.Stop()
	var layer string
	var nextLayerCheck time.Time
	for ctx.Err() == nil {
		sampleCtx, cancelSample := context.WithTimeout(ctx, time.Second)
		if layer == "" || time.Now().After(nextLayerCheck) {
			found, err := readSurfaceLayer(sampleCtx, serial, pkg)
			if err != nil {
				r.FailedReads++
			} else {
				layer = found
			}
			nextLayerCheck = time.Now().Add(2 * time.Second)
		}
		if layer != "" {
			sample, err := readSurfaceLatency(sampleCtx, serial, layer)
			if err != nil {
				r.FailedReads++
				layer = ""
			} else {
				r.record(layer, sample)
			}
		}
		cancelSample()
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return r.finish()
}
