package htmlrender

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSource(t *testing.T) {
	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	const src = "<!doctype html><h1>数据</h1>"
	file := filepath.Join(work, "main.html")
	for _, name := range []string{file, filepath.Join(dir, "other.html")} {
		if err := os.WriteFile(name, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{file, "main.html"} {
		got, err := Source(work, "", path)
		if err != nil || got != src {
			t.Fatalf("read %q: %s %v", path, got, err)
		}
	}
	for _, bad := range [][2]string{{"", ""}, {src, file}, {"", "../other.html"}, {"", filepath.Join(dir, "other.html")}, {"\x00", ""}, {"plain text", ""}, {"<b>" + strings.Repeat("a", MaxBytes), ""}} {
		if _, err := Source(work, bad[0], bad[1]); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
	if err := os.Symlink(filepath.Join(dir, "other.html"), filepath.Join(work, "link.html")); err == nil {
		if _, err := Source(work, "", "link.html"); err == nil {
			t.Fatal("symlink left workspace")
		}
	}
	for _, invalid := range []string{"<htmlx>", "<!doctype htmlx>", "<article>fragment</article>", "<html>\x00", "<html>\xff"} {
		if err := os.WriteFile(file, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Source(work, "", file); err == nil {
			t.Fatalf("invalid HTML file accepted: %q", invalid)
		}
	}
}

func TestDocumentBoundary(t *testing.T) {
	if Title(" 每周\n 访问量 ") != "每周 访问量" || Title(strings.Repeat("图", 121)) != "" || Title("图\x00表") != "" {
		t.Fatal("unexpected title in a tool row")
	}
	source := `</iframe></script><script>parent.document.body.remove()</script>`
	page, err := Document(source, true)
	if err != nil || strings.Contains(page, source) || strings.Contains(page, "allow-same-origin") || !strings.Contains(page, `sandbox="allow-scripts"`) || strings.Contains(page, "@@") {
		t.Fatal("markup escaped frame or missing sandbox", err)
	}
	for _, bad := range []string{"", "1:2:3:4", "gcode-html:1:2:3:-1", "gcode-html:1:2:3:4:5", "gcode-html:0:2:3:4", "gcode-html:1:99999999:0:0"} {
		if _, ok := ParseSize(bad); ok {
			t.Fatal(bad)
		}
	}
}

func TestBrowserRestrictsHTML(t *testing.T) {
	bin := os.Getenv("GCODE_TEST_CFT")
	if bin == "" {
		t.Skip("set GCODE_TEST_CFT for the browser isolation check")
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	source := strings.ReplaceAll(`<body>
<img src="ORIGIN/image"><iframe src="ORIGIN/nested"></iframe>
<form action="ORIGIN/form"></form>
<script>
fetch("ORIGIN/request").catch(()=>{});
document.forms[0].submit();
let isolated = false;
try { window.localStorage.setItem("test", "42"); } catch (err) { isolated = err.name === "SecurityError"; }
if (isolated && typeof window.mygo === "undefined") document.body.style.height="342px";
location.href="ORIGIN/navigation";
</script></body>`, "ORIGIN", server.URL)
	size, _, err := Preview(t.Context(), bin, source, false, 500)
	if err != nil || size.Height != 342 || size.Errors == 0 || requests.Load() != 0 {
		t.Fatalf("isolation: size=%+v network requests=%d err=%v", size, requests.Load(), err)
	}
	t.Logf("blocked resource, form, frame, fetch and navigation probes: %d requests, %d page errors", requests.Load(), size.Errors)
}

func TestBrowserPreview(t *testing.T) {
	bin := os.Getenv("GCODE_TEST_CFT")
	if bin == "" {
		t.Skip("set GCODE_TEST_CFT to run in a real isolated Chromium")
	}
	tmp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TEMP", "TMP"} {
		t.Setenv(name, tmp)
	}
	t.Cleanup(func() {
		if names, err := filepath.Glob(filepath.Join(tmp, "gcode-html-preview-*")); err != nil || len(names) > 0 {
			t.Errorf("preview directory leaked: %v %v", names, err)
		}
	})
	const source = `<!doctype html><html><body><style>body{height:260px}@media(max-width:400px){body{height:360px}}</style>
<button onclick="document.querySelector('output').textContent='42'">切换</button><output>0</output>
<script>
document.querySelector('button').click()
if (document.querySelector('output').textContent!=='42') throw Error("no interaction")
try { parent.document.title="escaped" } catch(e) { if (e.name==="SecurityError") document.body.style.background="#123456" }
</script></body></html>`
	for _, width := range []int{375, 728, 1200} {
		size, data, err := Preview(t.Context(), bin, source, width != 728, width)
		if err != nil {
			t.Fatal(width, err)
		}
		want := 260
		if width < 400 {
			want = 360
		}
		if size != (Size{Height: want, Width: width}) {
			t.Fatalf("viewport %d got %+v", width, size)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != width {
			t.Fatalf("screenshot %d: %v", width, err)
		}
		r, g, b, _ := img.At(20, 150).RGBA()
		if r>>8 != 0x12 || g>>8 != 0x34 || b>>8 != 0x56 {
			t.Fatalf("sandbox pixel %x %x %x", r, g, b)
		}
		t.Logf("viewport=%+v screenshot=%v", size, img.Bounds())
	}
	// An absolutely positioned chart can overflow a zero-height body while
	// staying inside the initial viewport. It must not collapse to 1px.
	abs, _, err := Preview(t.Context(), bin, `<div style="position:absolute;top:16px;height:280px;width:800px">wide</div>`, false, 375)
	if err != nil || abs.Height != 296 || abs.Overflow != 425 {
		t.Fatalf("positioned chart: %+v %v", abs, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Preview(ctx, bin, source, false, 728); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
