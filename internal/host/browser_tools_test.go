package host

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
	"gcode/internal/model"
	"gcode/internal/providerlogo"
	"gcode/internal/session"
)

func TestBrowserToolSchemasAndRoles(t *testing.T) {
	host := new(Host)
	inputs := map[string]string{
		"browser_navigate":   `{"action":"open","url":"http://localhost:8080/"}`,
		"browser_read":       `{"mode":"text"}`,
		"browser_interact":   `{"action":"type","selector":"#text","text":"","press_enter":true}`,
		"browser_eval":       `{"code":"document.title"}`,
		"browser_screenshot": `{}`,
	}
	names := func(tools []agent.Tool) []string {
		var result []string
		for _, tool := range tools {
			result = append(result, tool.Definition().Name)
		}
		return result
	}
	route := browserRoute{browserPage: &browserPage{engine: browser.Embedded}}
	all := host.browserTools(route, true, false)
	if !slices.Equal(names(all), contracts.BrowserToolNames()) || slices.Contains(names(host.browserTools(route, false, false)), "browser_screenshot") {
		t.Fatal("incorrect tool inventory or vision gate")
	}
	for _, tool := range all {
		def := tool.Definition()
		if tool.Concurrent() || def.Description == "" {
			t.Fatalf("unexpected definition %s", def.Name)
		}
		raw, err := agent.PrepareToolArguments(def, []byte(inputs[def.Name]))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tool.Execute(t.Context(), "", raw); !errors.Is(err, browser.ErrUnavailable) {
			t.Fatalf("%s did not stop on detach: %v", def.Name, err)
		}
		for _, key := range []string{"session_id", "tab_id", "automated", "bridge"} {
			extra := strings.TrimSuffix(string(raw), "}")
			if extra != "{" {
				extra += ","
			}
			if _, err := agent.PrepareToolArguments(def, []byte(extra+`"`+key+`":"foreign"}`)); err == nil {
				t.Fatalf("%s accepted %s", def.Name, key)
			}
		}
	}
	for _, prompt := range []session.Prompt{
		{ReadOnlyRole: true}, {Child: &contracts.SubagentProfile{ID: "Explore", Tools: []string{"browser_*"}}},
	} {
		got := names(prompt.SelectTools(host.browserTools(route, true, prompt.ReadOnly())))
		want := []string{"browser_navigate", "browser_read", "browser_interact", "browser_screenshot"}
		if !slices.Equal(got, want) {
			t.Fatalf("read-only browser tools: %v", got)
		}
	}
	prompt := session.Prompt{Child: &contracts.SubagentProfile{Tools: []string{"browser_read", "browser_interact"}, DisallowedTools: []string{"browser_interact"}}}
	if got := names(prompt.SelectTools(all)); !slices.Equal(got, []string{"browser_read"}) {
		t.Fatal(got)
	}
}

func TestBrowserGroupedArguments(t *testing.T) {
	for _, tc := range []struct {
		name, raw, operation string
		readOnly             bool
	}{
		{"browser_navigate", `{"action":"open","url":"https://localhost/"}`, "open", true},
		{"browser_navigate", `{"action":"back"}`, "back", false},
		{"browser_navigate", `{"action":"forward"}`, "forward", false},
		{"browser_navigate", `{"action":"reload"}`, "reload", false},
		{"browser_navigate", `{"action":"close"}`, "close", true},
		{"browser_read", `{"mode":"text"}`, "text", true},
		{"browser_read", `{"mode":"dom"}`, "dom", true},
		{"browser_read", `{"mode":"console"}`, "console", true},
		{"browser_interact", `{"action":"click","selector":"#save"}`, "click", false},
		{"browser_interact", `{"action":"type","selector":"#name","text":"","press_enter":false}`, "type", false},
		{"browser_interact", `{"action":"press","key":"Enter"}`, "press", false},
		{"browser_interact", `{"action":"scroll","dx":1,"dy":0}`, "scroll", true},
		{"browser_navigate", `{"action":"open"}`, "", false},
		{"browser_navigate", `{"action":"close","url":"https://localhost/"}`, "", false},
		{"browser_navigate", `{"action":"click"}`, "", false},
		{"browser_read", `{}`, "", false},
		{"browser_read", `{"mode":"click"}`, "", false},
		{"browser_read", `{"mode":"text","code":"1"}`, "", false},
		{"browser_interact", `{"action":"click","selector":"#save","press_enter":false}`, "", false},
		{"browser_interact", `{"action":"type","selector":"#name"}`, "", false},
		{"browser_interact", `{"action":"press","key":"Enter","text":""}`, "", false},
		{"browser_interact", `{"action":"scroll","dx":1}`, "", false},
		{"browser_interact", `{"action":"scroll","dy":1,"selector":"#save"}`, "", false},
		{"browser_interact", `{"action":"scroll","dy":null}`, "", false},
	} {
		for _, readOnly := range []bool{false, true} {
			def := browserDefinition(tc.name, browser.Embedded, readOnly)
			args, err := parseBrowserArgs(def, []byte(tc.raw))
			want := tc.operation != "" && (!readOnly || tc.readOnly)
			if (err == nil) != want || want && args.operation != tc.operation {
				t.Errorf("%s %s readOnly=%t: operation=%s error=%v", tc.name, tc.raw, readOnly, args.operation, err)
			}
		}
	}
}

func TestBrowserToolBoundaries(t *testing.T) {
	for _, value := range []string{"file:///tmp/test.html", "http://user@localhost/", "javascript:void(0)", "https:///missing"} {
		_, err := runBrowserTool(t.Context(), nil, browser.Target{SessionID: "owner", Automated: true}, browserArgs{operation: "open", URL: value})
		if !errors.Is(err, errBrowserURL) {
			t.Errorf("invalid URL accepted: %v", err)
		}
	}
	if browserToolError(errors.Join(browser.ErrTakenOver, errors.New("private detail"))) != browser.ErrTakenOver {
		t.Fatal("lost takeover status")
	}
	for _, raw := range []string{strings.Repeat("a\n", 5000), strings.Repeat("字", 40000)} {
		text := browserText(t.Context(), "password=private-value\nCookie: a=private-value\nhttps://localhost/?q=private-value\nprivate-value-2\n"+raw, diagnostics.NewRedactor("private-value-2"))
		if strings.Contains(text, "private-value") {
			t.Fatal("unredacted page data")
		}
		_, err := agent.PrepareOutput(context.Background(), func(context.Context, string) (string, error) {
			t.Fatal("full browser output reached file store")
			return "", nil
		}, model.Message{Text: text})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestBrowserScrollTargetsViewportCenter(t *testing.T) {
	in := browserScrollInput(-0.25, 1.5)
	if in != (browser.Input{Kind: "scroll", X: 0.5, Y: 0.5, DX: -0.25, DY: 1.5}) {
		t.Fatal(in)
	}
	if _, err := browser.InputScript(in); err != nil {
		t.Fatal(err)
	}
}

func TestBrowserScreenshotPreview(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2400, 1200))); err != nil {
		t.Fatal(err)
	}
	out, err := browserScreenshot(data.Bytes())
	if err != nil || len(out.Images) != 1 || strings.Contains(out.Text, "base64") {
		t.Fatalf("invalid image output: %v", err)
	}
	img := out.Images[0]
	cfg, err := jpeg.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(img.Data)))
	if err != nil || img.MIME != "image/jpeg" || cfg.Width != 2000 || cfg.Height != 1000 {
		t.Fatalf("model image: %v %v", cfg, err)
	}
	thumb := out.Data.(contracts.Attachment)
	raw, _, err := providerlogo.ImageData(thumb.AssetRef)
	if err != nil {
		t.Fatal(err)
	}
	size, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || size.Width != 200 || size.Height != 100 {
		t.Fatalf("preview: %v %v", size, err)
	}
	if _, err := browserScreenshot(nil); err == nil {
		t.Fatal("accepted empty screenshot")
	}
}
