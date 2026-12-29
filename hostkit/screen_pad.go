package hostkit

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"gcode/internal/remote"
)

// ScreenPad is local to a foreground viewer. Touch coordinates and layout use
// logical points. Only normalized desktop coordinates cross the network.
type ScreenPad struct {
	Left, Top, Width, Height float64
	CursorX, CursorY         float64
	Dragging                 bool
	Tap                      string

	roomW, roomH, baseW, baseH float64
	pointer                    bool
	reset                      int
	x, y                       float64
	mode                       touchMode
	start, last                contact
	scroll                     float64

	mu      sync.Mutex
	pending []remote.ScreenAction
	sending bool
}

type contact struct {
	x, y, span float64
	at         int64
}
type touchMode int

const (
	idle touchMode = iota
	single
	moving
	two
	scrolling
	pinching
	ignore
)

func (p *ScreenPad) Layout(w, h, baseW, baseH float64, pointer bool, reset int) {
	p.cancel()
	zoom, centerX, centerY := 1.0, 0.5, 0.5
	if p.Width > 0 && p.Height > 0 && reset == p.reset {
		zoom = p.Width / p.baseW
		centerX = (p.roomW/2 - p.Left) / p.Width
		centerY = (p.roomH/2 - p.Top) / p.Height
	} else {
		p.x, p.y = 0.5, 0.5
	}
	p.roomW, p.roomH, p.baseW, p.baseH = w, h, baseW, baseH
	p.Width, p.Height = baseW*zoom, baseH*zoom
	p.pointer, p.reset = pointer, reset
	p.position(w/2-p.Width*centerX, h/2-p.Height*centerY)
	if pointer {
		p.reveal()
	}
}

func (p *ScreenPad) position(left, top float64) {
	p.Left, p.Top = clampOrigin(left, p.roomW, p.Width), clampOrigin(top, p.roomH, p.Height)
	p.CursorX, p.CursorY = p.Left+p.x*p.Width, p.Top+p.y*p.Height
}

func clampOrigin(v, room, size float64) float64 {
	if size <= room {
		return (room - size) / 2
	}
	return max(room-size, min(0, v))
}

func (p *ScreenPad) target(c contact) bool {
	if p.pointer {
		return true
	}
	x, y := (c.x-p.Left)/p.Width, (c.y-p.Top)/p.Height
	if x < 0 || x > 1 || y < 0 || y > 1 {
		return false
	}
	p.x, p.y = x, y
	p.position(p.Left, p.Top)
	return true
}

func (p *ScreenPad) cancel() {
	if p.Dragging {
		p.enqueue("up", "")
	}
	p.Dragging = false
	p.mode = idle
	p.Tap = ""
}

// Touch receives the centroid and distance between two fingers, or one point.
// A negative count cancels. A second finger can never finish as a single tap.
func (p *ScreenPad) Touch(count int, x, y, span float64, ms int64) {
	p.Tap = ""
	if p.Width <= 0 || p.Height <= 0 || count < 0 {
		p.cancel()
		return
	}
	if count == 0 {
		mode, start := p.mode, p.start
		p.cancel()
		if (mode == single || mode == two) && p.target(start) {
			p.Tap = "click"
			if mode == two || ms-start.at >= 420 {
				p.Tap = "right"
			}
			p.enqueue(p.Tap, "")
		}
		return
	}
	if count > 2 || (count == 2 && p.mode == moving) {
		p.cancel()
		p.mode = ignore
	}
	if p.mode == ignore {
		return
	}
	c := contact{x, y, span, ms}
	if p.mode == idle || (p.mode == single && count == 2) {
		p.start, p.last = c, c
		p.mode = single
		if count == 2 {
			p.mode = two
			p.scroll = 0
		}
		return
	}
	if count == 1 && p.mode >= two {
		return
	}
	if p.mode == single {
		if math.Hypot(x-p.start.x, y-p.start.y) < 5 {
			return
		}
		p.mode = moving
		if ms-p.start.at >= 420 && p.target(p.start) {
			p.Dragging = true
			p.enqueue("down", "")
		}
	}
	if p.mode == two {
		distance := math.Abs(span - p.start.span)
		travel := math.Hypot(x-p.start.x, y-p.start.y)
		switch {
		case distance >= 8 && distance > travel:
			p.mode = pinching
		case travel >= 8:
			if math.Abs(y-p.start.y) < math.Abs(x-p.start.x) || !p.target(p.start) {
				p.mode = ignore
				return
			}
			p.mode = scrolling
		default:
			return
		}
	}
	dx, dy := x-p.last.x, y-p.last.y
	switch p.mode {
	case moving:
		if p.pointer || p.Dragging {
			p.x = max(0, min(1, p.x+dx/p.Width))
			p.y = max(0, min(1, p.y+dy/p.Height))
			p.reveal()
			p.enqueue("move", "")
		} else {
			p.position(p.Left+dx, p.Top+dy)
		}
	case scrolling:
		p.scroll += dy
		if n := int(p.scroll / 24); n != 0 {
			p.scroll -= float64(n) * 24
			p.enqueue("wheel", strconv.Itoa(max(-8, min(8, n))))
		}
	case pinching:
		scale := max(1, min(5, p.Width/p.baseW*span/max(1, p.last.span)))
		ratio := scale * p.baseW / p.Width
		p.Width, p.Height = p.baseW*scale, p.baseH*scale
		if p.pointer && p.start.y > p.roomH {
			p.position(p.CursorX-p.x*p.Width, p.CursorY-p.y*p.Height)
		} else {
			p.position(x-(p.last.x-p.Left)*ratio, y-(p.last.y-p.Top)*ratio)
		}
		if p.pointer {
			p.x = max(0, min(1, (max(0, min(p.roomW, p.CursorX))-p.Left)/p.Width))
			p.y = max(0, min(1, (max(0, min(p.roomH, p.CursorY))-p.Top)/p.Height))
			p.reveal()
		}
	}
	p.last = c
}

func (p *ScreenPad) reveal() {
	x, y := p.Left+p.x*p.Width, p.Top+p.y*p.Height
	p.position(p.Left+max(20, min(p.roomW-20, x))-x, p.Top+max(20, min(p.roomH-20, y))-y)
}

func (p *ScreenPad) Key(action, value string) {
	if action != "text" {
		p.enqueue(action, "")
		return
	}
	// An IME commit can include multiple lines or a large paste.
	value = strings.ReplaceAll(value, "\r\n", "\n")
	start := 0
	for i, r := range value {
		if i-start+utf8.RuneLen(r) > 1024 {
			p.enqueue("text", value[start:i])
			start = i
		}
		if r != '\n' && r != '\r' && r != '\t' {
			continue
		}
		if i > start {
			p.enqueue("text", value[start:i])
		}
		if r == '\t' {
			p.enqueue("tab", "")
		} else {
			p.enqueue("enter", "")
		}
		start = i + 1
	}
	if start < len(value) {
		p.enqueue("text", value[start:])
	}
}

func (p *ScreenPad) enqueue(action, value string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	a := remote.ScreenAction{Action: action, X: p.x, Y: p.y, Text: value}
	if n := len(p.pending); n > 0 && p.pending[n-1].Action == action {
		switch action {
		case "text":
			if len(p.pending[n-1].Text)+len(value) <= 1024 {
				p.pending[n-1].Text += value
				return
			}
		case "move":
			p.pending[n-1] = a
			return
		case "wheel":
			before, _ := strconv.Atoi(p.pending[n-1].Text)
			delta, _ := strconv.Atoi(value)
			if before*delta > 0 && absSteps(before+delta) <= 8 {
				p.pending[n-1].Text = strconv.Itoa(before + delta)
				return
			}
		}
	}
	p.pending = append(p.pending, a)
}

func absSteps(n int) int { return max(n, -n) }

// BeginFlush elects one background sender. Never reorder button transitions
// or replay uncertain input when a request fails.
func (p *ScreenPad) BeginFlush() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sending || len(p.pending) == 0 {
		return false
	}
	p.sending = true
	return true
}

func (c *Client) FlushScreen(session string, pad *ScreenPad) error {
	pad.mu.Lock()
	defer pad.mu.Unlock()
	defer func() { pad.sending = false; pad.pending = nil }()
	for len(pad.pending) > 0 {
		a := pad.pending[0]
		pad.pending = pad.pending[1:]
		pad.mu.Unlock()
		err := c.Input(session, a.Action, a.X, a.Y, a.Text)
		pad.mu.Lock()
		if err != nil {
			return err
		}
	}
	return nil
}
