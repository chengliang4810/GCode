# Phone pages, software-rendered

Twelve images of the three destinations, written by `TestRenderPages` from
`ui.Tester` at 3× (three device pixels per DIP). `pages.json` says which screen,
state and appearance each one is.

```sh
cd mobile
GCODE_PAGES_DIR=../docs/investigations/mobile-baocode-2026-12-01/evidence/pages \
  go test . -run TestRenderPages -count=1
```

**What these prove:** the layout boxes, the colors at the sampled points and the
pixel tests in `mobile/pages_test.go` — that a card is 16 in from the edge, a row
52 tall, a primary action 264×48 with a corner of 8, a tile 48 and a hairline 76
in. The layout and the colors are deterministic; the two conversation rows' times
come from `time.Now()`, so two runs a minute apart differ in those labels.

**What these do not prove:** a device. The tester has its own text metrics, no
display's color management, no touch and no status bar. The reference has only a
light screen, so the dark images are the same ladder one step down with nothing
to compare against. A side-by-side on the OPPO is still owed
(`../pages.md` §5).
