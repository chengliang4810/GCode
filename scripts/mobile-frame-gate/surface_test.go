package main

import (
	"slices"
	"strings"
	"testing"
)

const testLayer = "SurfaceView[dev.gcode.framegate/dev.mygo.MyGoActivity](BLAST)#5"

func TestFindSurfaceLayerSelectsNamedAppBLAST(t *testing.T) {
	layers := strings.Join([]string{
		"dev.gcode.framegate/dev.mygo.MyGoActivity#3",
		"SurfaceView[dev.gcode.framegate.visual/dev.mygo.MyGoActivity](BLAST)#99",
		"SurfaceView[dev.gcode.framegate/dev.mygo.MyGoActivity]#123",
		"SurfaceView[dev.gcode.framegate/dev.mygo.MyGoActivity](BLAST)#2",
		testLayer,
		"Background for " + testLayer,
	}, "\r\n")
	if got := findSurfaceLayer(layers, "dev.gcode.framegate"); got != testLayer {
		t.Fatalf("layer = %q, want %q", got, testLayer)
	}
	if got := findSurfaceLayer(layers, "dev.gcode.framegate.other"); got != "" {
		t.Fatalf("an unrelated package matched %q", got)
	}
}

func TestSurfaceLatencyTracksOnlyValidActualPresentations(t *testing.T) {
	sample, err := parseSurfaceLatency("8333333\r\n1\t120\t4\r\n0\t0\t0\r\n5\t9223372036854775807\t6\r\n7\t105\t9\r\n3\t120\t4\r\n")
	if err != nil || sample.period != 8333333 || !slices.Equal(sample.presented, []int64{105, 120}) {
		t.Fatalf("sample = %+v, %v", sample, err)
	}
	if _, err := parseSurfaceLatency("Surface no longer exists"); err == nil {
		t.Fatal("missing refresh period accepted")
	}
}

func TestSurfaceRingDeduplicatesAndDoesNotInventAnIntervalAcrossLoss(t *testing.T) {
	r := surfaceRecorder{baselineLayer: testLayer, cutoff: 100}
	r.record(testLayer, surfaceSample{8333333, []int64{50, 75, 100}})
	r.record(testLayer, surfaceSample{8333333, []int64{75, 100, 108, 116}})
	r.record(testLayer, surfaceSample{8333333, []int64{100, 108, 116, 140}})
	r.record(testLayer, surfaceSample{16666667, []int64{200, 208}})
	r.record(testLayer+"5", surfaceSample{16666667, []int64{216, 224}})
	capture, frames := r.finish()
	if !slices.Equal(capture.PresentationNanos, []int64{108, 116, 140, 200, 208}) ||
		!slices.Equal(frames, []int64{8, 24, 8}) || !slices.Equal(capture.MissingBeforeNanos, []int64{200}) {
		t.Fatalf("capture=%+v, frames=%v", capture, frames)
	}
	if capture.Samples != 3 || !slices.Equal(capture.RefreshPeriodsNanos, []int64{8333333, 16666667}) || len(capture.Issues) != 3 {
		t.Fatalf("capture did not report ring loss, rate change and layer change: %+v", capture)
	}
}

func TestColdOrReplacedSurfaceStartsWithItsOwnFirstPresentation(t *testing.T) {
	r := surfaceRecorder{baselineLayer: testLayer, cutoff: 190}
	layer := testLayer + "5"
	r.record(layer, surfaceSample{8333333, nil})
	r.record(layer, surfaceSample{8333333, []int64{100, 108}})
	r.record(layer, surfaceSample{16666667, []int64{100, 104, 108}})
	capture, frames := r.finish()
	if capture.Layer != layer || !slices.Equal(frames, []int64{4, 4}) ||
		!slices.Equal(capture.RefreshPeriodsNanos, []int64{8333333}) || len(capture.Issues) != 0 {
		t.Fatalf("capture = %+v, intervals = %v", capture, frames)
	}
}
