package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// rings splits the filled outline back into its closed polygons.
func rings(ops []pathOp) [][]point {
	var all [][]point
	var ring []point
	for _, op := range ops {
		switch op.op {
		case 'M':
			ring = []point{op.to}
		case 'L':
			ring = append(ring, op.to)
		case 'Z':
			all = append(all, ring)
		}
	}
	return all
}

func alphaAt(img image.Image, x, y int) uint32 {
	_, _, _, alpha := img.At(x, y).RGBA()
	return alpha
}

// The rasterizer accumulates winding, so two polygons drawn in opposite
// directions cancel each other where they overlap. Stroked artwork is a union
// of many overlapping polygons and only forms one solid shape while every
// polygon runs the same way around.
func TestStrokeKeepsOneWinding(t *testing.T) {
	ops, err := stroke(mark, markWidth)
	if err != nil {
		t.Fatal(err)
	}
	all := rings(ops)
	if len(all) == 0 {
		t.Fatal("the stroked mark has no polygons")
	}
	var negative, positive int
	for _, ring := range all {
		if area(ring) < 0 {
			negative++
		} else {
			positive++
		}
	}
	if negative != 0 && positive != 0 {
		t.Fatalf("%d polygons run counter-clockwise and %d clockwise", negative, positive)
	}
}

// A rounded stroke covers its path, its round caps and every bend. A bend that
// only met with flat segment ends would leave a wedge on its outside, which is
// dark in this render.
func TestStrokeCoversCapsJoinsAndBends(t *testing.T) {
	ops, err := stroke("M20 20 L80 20 L80 80 Q60 90 40 80", 8.5)
	if err != nil {
		t.Fatal(err)
	}
	const size = 100
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	if err := paint(img, ops, color.NRGBA{R: 255, G: 255, B: 255, A: 255}); err != nil {
		t.Fatal(err)
	}
	for _, center := range []point{{20, 20}, {80, 20}, {80, 80}, {50, 20}, {40, 80}} {
		if got := alphaAt(img, int(center.x), int(center.y)); got != 0xffff {
			t.Fatalf("stroke center %v is not solid: alpha %#x", center, got)
		}
	}
	for _, empty := range []point{{70, 70}, {50, 55}} {
		if got := alphaAt(img, int(empty.x), int(empty.y)); got != 0 {
			t.Fatalf("pixel %v inside the bend was painted: alpha %#x", empty, got)
		}
	}
}

// The generator is the only source of the shipped artwork, so the exported set
// must stay complete: every native size, the ICNS container and the SVG source.
func TestGenerateWritesEverySize(t *testing.T) {
	dir := t.TempDir()
	if err := generate(dir); err != nil {
		t.Fatal(err)
	}
	for _, size := range sizes {
		name := fmt.Sprintf("app-icon-%d.png", size)
		if size == 1024 {
			name = "app-icon.png"
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds() != image.Rect(0, 0, size, size) {
			t.Fatalf("%s is %v", name, img.Bounds())
		}
		// The rounded tile leaves the outer corners clear. At 16px a pixel still
		// catches a trace of the corner curve, so the check rejects real coverage
		// rather than any alpha at all.
		if got := alphaAt(img, 0, 0); got > 0x0fff {
			t.Fatalf("%s has an opaque corner: alpha %#x", name, got)
		}
		if got := alphaAt(img, size/2, size/2); got != 0xffff {
			t.Fatalf("%s center is translucent", name)
		}
	}
	for _, name := range []string{"app-icon-macos.png", "app-icon-macos.icns", "app-icon-small.svg"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}
