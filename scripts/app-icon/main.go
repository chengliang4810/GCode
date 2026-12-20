// Command app-icon renders GCode's application artwork from vector paths.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/image/vector"
)

var sizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256, 1024}

// The artwork lives on one 100-unit grid, so the exported SVG and every
// raster size read the same coordinates. The tile is the rounded dark square
// that keeps the white mark legible on both bright and dark desktops. The mark
// is the accepted GCode G: a rounded hexagonal C opening to the right around an
// inner G, drawn as two open strokes with round caps and round joins.
const (
	grid      = 100
	markWidth = 8.5
	tile      = `M18.75 0 L81.25 0 C91.6053 0 100 8.3934 100 18.75 L100 81.25
C100 91.6053 91.6053 100 81.25 100 L18.75 100 C8.3934 100 0 91.6053 0 81.25
L0 18.75 C0 8.3934 8.3934 0 18.75 0 Z`
	mark = `M86 29 L59 13 Q50 8 41 13 L21 24 Q12 29 12 40 V60
Q12 71 21 76 L41 87 Q50 92 59 87 L79 76 Q88 71 88 60 V50 H51
M62 35 L55 31 Q50 28 45 31 L36 36 Q31 39 31 45 V55 Q31 61 36 64
L45 69 Q50 72 55 69 L62 65`
)

func main() {
	out := flag.String("out", "internal/assets/branding", "Output directory")
	flag.Parse()
	if err := generate(*out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(out string) error {
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	tileOps, err := parsePath(tile)
	if err != nil {
		return err
	}
	markOps, err := stroke(mark, markWidth)
	if err != nil {
		return err
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
		`<path fill="#111111" d="` + tile + `"/>` +
		`<path fill="none" stroke="#ffffff" stroke-width="` + formatFloat(markWidth) +
		`" stroke-linejoin="round" stroke-linecap="round" d="` + mark + `"/></svg>` + "\n"
	if err := os.WriteFile(filepath.Join(out, "app-icon-small.svg"), []byte(svg), 0644); err != nil {
		return err
	}
	// The tray and menu bar draw the mark alone in the system's tint color, so
	// the template icon is the same stroke without the dark tile behind it.
	traySVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
		`<path fill="none" stroke="currentColor" stroke-width="` + formatFloat(markWidth) +
		`" stroke-linejoin="round" stroke-linecap="round" d="` + mark + `"/></svg>` + "\n"
	if err := os.WriteFile(filepath.Join(out, "menu-bar.svg"), []byte(traySVG), 0644); err != nil {
		return err
	}
	for _, size := range sizes {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		if err := paint(img, tileOps, color.NRGBA{R: 17, G: 17, B: 17, A: 255}); err != nil {
			return err
		}
		if err := paint(img, markOps, color.NRGBA{R: 255, G: 255, B: 255, A: 255}); err != nil {
			return err
		}
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			return err
		}
		name := fmt.Sprintf("app-icon-%d.png", size)
		if size == 1024 {
			name = "app-icon.png"
		}
		if err := os.WriteFile(filepath.Join(out, name), data.Bytes(), 0644); err != nil {
			return err
		}
		fmt.Printf("%s: %dx%d\n", filepath.Join(out, name), size, size)
	}
	return generateMacIcon(out, tileOps, markOps)
}

// generateMacIcon keeps the tile inside a centered 832/1024 footprint.
// Render each ICNS representation from the paths, rather than downscaling a PNG.
func generateMacIcon(out string, tileOps, markOps []pathOp) error {
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	var entries bytes.Buffer
	for _, entry := range []struct {
		size int
		kind string
	}{
		{16, "icp4"}, {32, "icp5"}, {64, "icp6"}, {128, "ic07"},
		{256, "ic08"}, {512, "ic09"}, {1024, "ic10"},
	} {
		size := entry.size
		inset := int(float64(size)*96/1024 + 0.5)
		tileImage := image.NewNRGBA(image.Rect(0, 0, size-2*inset, size-2*inset))
		if err := paint(tileImage, tileOps, color.NRGBA{R: 17, G: 17, B: 17, A: 255}); err != nil {
			return err
		}
		// Give the monogram its own inner margin without shrinking the Dock tile.
		markSize := int(float64(tileImage.Bounds().Dx())*0.82 + 0.5)
		markImage := image.NewNRGBA(image.Rect(0, 0, markSize, markSize))
		if err := paint(markImage, markOps, white); err != nil {
			return err
		}
		markInset := (tileImage.Bounds().Dx() - markSize) / 2
		draw.Draw(tileImage, image.Rect(markInset, markInset, markInset+markSize, markInset+markSize), markImage, image.Point{}, draw.Over)
		canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
		draw.Draw(canvas, image.Rect(inset, inset, size-inset, size-inset), tileImage, image.Point{}, draw.Src)
		var data bytes.Buffer
		if err := png.Encode(&data, canvas); err != nil {
			return err
		}
		entries.WriteString(entry.kind)
		if err := binary.Write(&entries, binary.BigEndian, uint32(data.Len()+8)); err != nil {
			return err
		}
		entries.Write(data.Bytes())
		if size == 1024 {
			if err := os.WriteFile(filepath.Join(out, "app-icon-macos.png"), data.Bytes(), 0644); err != nil {
				return err
			}
		}
	}
	var icns bytes.Buffer
	icns.WriteString("icns")
	if err := binary.Write(&icns, binary.BigEndian, uint32(entries.Len()+8)); err != nil {
		return err
	}
	icns.Write(entries.Bytes())
	return os.WriteFile(filepath.Join(out, "app-icon-macos.icns"), icns.Bytes(), 0644)
}

// point is one absolute coordinate on the artwork grid.
type point struct {
	x, y float32
}

// pathOp is one absolute path command. from is the pen position before the
// command, which the stroker needs to flatten curves into segments.
type pathOp struct {
	op          byte // 'M', 'L', 'Q', 'C', 'Z', 'V' or 'H'
	from        point
	ctrl, ctrl2 point
	to          point
}

func parsePath(d string) ([]pathOp, error) {
	fields := strings.Fields(d)
	var ops []pathOp
	var current point
	for index := 0; index < len(fields); {
		token := fields[index]
		command := token[0]
		if len(token) > 1 {
			fields[index] = token[1:]
		} else {
			index++
		}
		if command == 'Z' {
			ops = append(ops, pathOp{op: 'Z', from: current})
			continue
		}
		var count int
		switch command {
		case 'M', 'L':
			count = 2
		case 'Q':
			count = 4
		case 'C':
			count = 6
		case 'V', 'H':
			count = 1
		default:
			return nil, fmt.Errorf("expected path command at %q", token)
		}
		if index+count > len(fields) {
			return nil, fmt.Errorf("incomplete %c path command", command)
		}
		values := make([]float32, count)
		for offset := range count {
			value, err := strconv.ParseFloat(fields[index+offset], 32)
			if err != nil {
				return nil, err
			}
			values[offset] = float32(value)
		}
		op := pathOp{op: command, from: current}
		switch command {
		case 'M', 'L':
			op.to = point{values[0], values[1]}
		case 'V':
			op.to = point{current.x, values[0]}
		case 'H':
			op.to = point{values[0], current.y}
		case 'Q':
			op.ctrl = point{values[0], values[1]}
			op.to = point{values[2], values[3]}
		case 'C':
			op.ctrl = point{values[0], values[1]}
			op.ctrl2 = point{values[2], values[3]}
			op.to = point{values[4], values[5]}
		}
		ops = append(ops, op)
		current = op.to
		index += count
	}
	return ops, nil
}

// flatten turns the commands of every subpath into flat points. Curves are
// subdivided, so a straight run between two points is the whole segment.
func flatten(ops []pathOp) ([][]point, error) {
	var paths [][]point
	var current []point
	for _, op := range ops {
		switch op.op {
		case 'M':
			if current != nil {
				paths = append(paths, current)
			}
			current = []point{op.to}
		case 'L', 'V', 'H':
			if current == nil {
				return nil, fmt.Errorf("%c before moveto", op.op)
			}
			current = append(current, op.to)
		case 'Q', 'C':
			if current == nil {
				return nil, fmt.Errorf("%c before moveto", op.op)
			}
			steps := curveSteps(op)
			for step := 1; step <= steps; step++ {
				t := float32(step) / float32(steps)
				current = append(current, curvePoint(op, t))
			}
		case 'Z':
			if current == nil {
				return nil, fmt.Errorf("closepath before moveto")
			}
			if first := current[0]; first != current[len(current)-1] {
				current = append(current, first)
			}
			paths = append(paths, current)
			current = nil
		}
	}
	if current != nil {
		paths = append(paths, current)
	}
	return paths, nil
}

// curveSteps divides a curve so that no flat segment runs longer than about
// two grid units, which keeps the flattened outline inside a thousandth of a
// unit of the drawn curve.
func curveSteps(op pathOp) int {
	length := distance(op.from, op.ctrl) + distance(op.to, op.ctrl)
	steps := int(length/2 + 0.5)
	return min(max(steps, 4), 32)
}

func curvePoint(op pathOp, t float32) point {
	u := 1 - t
	if op.op == 'Q' {
		return point{
			u*u*op.from.x + 2*u*t*op.ctrl.x + t*t*op.to.x,
			u*u*op.from.y + 2*u*t*op.ctrl.y + t*t*op.to.y,
		}
	}
	return point{
		u*u*u*op.from.x + 3*u*u*t*op.ctrl.x + 3*u*t*t*op.ctrl2.x + t*t*t*op.to.x,
		u*u*u*op.from.y + 3*u*u*t*op.ctrl.y + 3*u*t*t*op.ctrl2.y + t*t*t*op.to.y,
	}
}

func distance(a, b point) float32 {
	return float32(math.Hypot(float64(b.x-a.x), float64(b.y-a.y)))
}

// stroke returns the filled outline of a stroked path.
func stroke(d string, width float32) ([]pathOp, error) {
	ops, err := parsePath(d)
	if err != nil {
		return nil, err
	}
	paths, err := flatten(ops)
	if err != nil {
		return nil, err
	}
	return strokePaths(paths, width), nil
}

// strokePaths expands flat subpaths into the polygons that cover the stroke.
// Round caps and round joins make the stroke exactly the union of one rectangle
// per segment and one disc at every point, so a bend always closes with a round
// corner instead of leaving a wedge on its outside. Every polygon keeps the
// same winding: overlapping shapes then add to the fill instead of cancelling
// it and punching holes.
func strokePaths(paths [][]point, width float32) []pathOp {
	radius := width / 2
	var outline []pathOp
	for _, points := range paths {
		for index := 1; index < len(points); index++ {
			from, to := points[index-1], points[index]
			dx, dy := to.x-from.x, to.y-from.y
			length := distance(from, to)
			if length == 0 {
				continue
			}
			nx, ny := -dy/length*radius, dx/length*radius
			outline = appendPolygon(outline, []point{
				{from.x + nx, from.y + ny},
				{to.x + nx, to.y + ny},
				{to.x - nx, to.y - ny},
				{from.x - nx, from.y - ny},
			})
		}
		for _, center := range points {
			outline = appendPolygon(outline, disc(center, radius))
		}
	}
	return outline
}

// disc approximates a round cap or join. Twenty-four sides stay within a
// fortieth of a grid unit of a true circle, far below a pixel at any export
// size.
func disc(center point, radius float32) []point {
	const sides = 24
	points := make([]point, sides)
	for index := range points {
		angle := 2 * math.Pi * float64(index) / sides
		points[index] = point{
			center.x + radius*float32(math.Cos(angle)),
			center.y + radius*float32(math.Sin(angle)),
		}
	}
	return points
}

func appendPolygon(ops []pathOp, points []point) []pathOp {
	if len(points) < 3 {
		return ops
	}
	if area(points) < 0 {
		for i, j := 0, len(points)-1; i < j; i, j = i+1, j-1 {
			points[i], points[j] = points[j], points[i]
		}
	}
	ops = append(ops, pathOp{op: 'M', to: points[0]})
	for _, p := range points[1:] {
		ops = append(ops, pathOp{op: 'L', to: p})
	}
	return append(ops, pathOp{op: 'Z'})
}

func area(points []point) float32 {
	var sum float32
	for index, p := range points {
		next := points[(index+1)%len(points)]
		sum += p.x*next.y - next.x*p.y
	}
	return sum / 2
}

func paint(dst *image.NRGBA, ops []pathOp, fill color.NRGBA) error {
	scale := float32(dst.Bounds().Dx()) / grid
	raster := vector.NewRasterizer(dst.Bounds().Dx(), dst.Bounds().Dy())
	for _, op := range ops {
		switch op.op {
		case 'M':
			raster.MoveTo(op.to.x*scale, op.to.y*scale)
		case 'L', 'V', 'H':
			raster.LineTo(op.to.x*scale, op.to.y*scale)
		case 'Q':
			raster.QuadTo(op.ctrl.x*scale, op.ctrl.y*scale, op.to.x*scale, op.to.y*scale)
		case 'C':
			raster.CubeTo(
				op.ctrl.x*scale, op.ctrl.y*scale,
				op.ctrl2.x*scale, op.ctrl2.y*scale,
				op.to.x*scale, op.to.y*scale,
			)
		case 'Z':
			raster.ClosePath()
		}
	}
	raster.Draw(dst, dst.Bounds(), image.NewUniform(fill), image.Point{})
	return nil
}

func formatFloat(value float32) string {
	text := strconv.FormatFloat(float64(value), 'f', 3, 32)
	text = strings.TrimRight(text, "0")
	return strings.TrimSuffix(text, ".")
}
