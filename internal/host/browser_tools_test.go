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
		"browser_open":   `{"url":"http://localhost:8080/"}`,
		"browser_click":  `{"selector":"#save"}`,
		"browser_type":   `{"selector":"#text","text":"","press_enter":true}`,
		"browser_eval":   `{"code":"document.title"}`,
		"browser_press":  `{"key":"Enter"}`,
		"browser_scroll": `{"dy":0.5}`,
	}
	names := func(tools []agent.Tool) []string {
		var result []string
		for _, tool := range tools {
			result = append(result, tool.Definition().Name)
		}
		return result
	}
	route := browserRoute{browserPage: &browserPage{engine: browser.Embedded}}
	all := host.browserTools(route, true)
	if !slices.Equal(names(all), contracts.BrowserToolNames()) || slices.Contains(names(host.browserTools(route, false)), "browser_screenshot") {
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
		got := names(prompt.SelectTools(slices.Clone(all)))
		want := []string{"browser_open", "browser_read", "browser_read_dom", "browser_scroll", "browser_screenshot", "browser_console", "browser_close"}
		if !slices.Equal(got, want) {
			t.Fatalf("read-only browser tools: %v", got)
		}
	}
	prompt := session.Prompt{Child: &contracts.SubagentProfile{Tools: []string{"browser_read*"}, DisallowedTools: []string{"browser_read_dom"}}}
	if got := names(prompt.SelectTools(all)); !slices.Equal(got, []string{"browser_read"}) {
		t.Fatal(got)
	}
}

func TestBrowserToolBoundaries(t *testing.T) {
	for _, value := range []string{"file:///tmp/test.html", "http://user@localhost/", "javascript:void(0)", "https:///missing"} {
		_, err := runBrowserTool(t.Context(), nil, browser.Target{SessionID: "owner", Automated: true}, "browser_open", []byte(`{"url":"`+value+`"}`))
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
