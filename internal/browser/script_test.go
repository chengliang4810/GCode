package browser

import (
	"bytes"
	"encoding/json"
	"math"
	"os/exec"
	"strings"
	"testing"
)

func TestInputScriptBounds(t *testing.T) {
	for _, in := range []Input{
		{}, {Kind: "eval"}, {Kind: "key"}, {Kind: "key", Key: "unexpected"},
		{Kind: "click", X: math.NaN()}, {Kind: "click", Y: -0.1}, {Kind: "click", X: 1.1},
		{Kind: "scroll"}, {Kind: "scroll", DY: math.Inf(1)}, {Kind: "scroll", DY: math.NaN()},
		{Kind: "scroll", DX: -101}, {Kind: "scroll", DY: 1, Y: 2},
		{Kind: "type", Text: "\xff"}, {Kind: "type", Text: "\x00"}, {Kind: "type", Text: strings.Repeat("x", 65537)},
		{Kind: "click", Selector: "  "}, {Kind: "click", Selector: strings.Repeat("a", 4097)},
	} {
		if script, err := InputScript(in); err == nil || script != "" {
			t.Errorf("accepted invalid %q input", in.Kind)
		}
	}
	for _, in := range []Input{
		{Kind: "click", X: 1}, {Kind: "click", Y: 1}, {Kind: "scroll", DX: -0.2, DY: 1.5},
		{Kind: "type", Selector: "#clear"}, {Kind: "key", Key: "Space"},
	} {
		if _, err := InputScript(in); err != nil {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

const scriptLiteral = "\"}); window.bad = true; // </script>${window.bad=true}\u2028中😀"

func TestInputScriptJSON(t *testing.T) {
	in := Input{Kind: "type", Selector: scriptLiteral, Text: scriptLiteral, PressEnter: true}
	script, err := InputScript(in)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, found := strings.Cut(script, "\n})(")
	var got Input
	if !found || strings.Contains(script, "</script>") ||
		json.Unmarshal([]byte(strings.TrimSuffix(raw, ")")), &got) != nil || got != in {
		t.Fatal("input did not round-trip as one JSON literal")
	}
}

// npm exec --package=jsdom@26.1.0 -- go test ./internal/browser -run TestScriptLocalPage -count=1
func TestScriptLocalPage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("local DOM checks require Node.js")
	}
	scripts := map[string]string{"read": ReadScript(false), "dom": ReadScript(true), "literal": scriptLiteral}
	for name, in := range map[string]Input{
		"fill":          {Kind: "type", Selector: "#editor", Text: scriptLiteral},
		"rich":          {Kind: "type", Selector: "#rich", Text: "a<b>c"},
		"submit":        {Kind: "type", Selector: "#editor", Text: "发送", PressEnter: true},
		"insert":        {Kind: "type", Text: "中文"},
		"choice":        {Kind: "type", Selector: "#choice", Text: "第二项"},
		"clear":         {Kind: "type", Selector: "#editor"},
		"click":         {Kind: "click", Selector: "#send"},
		"password":      {Kind: "type", Selector: "#pass", Text: "x"},
		"file":          {Kind: "click", Selector: "#file"},
		"label":         {Kind: "click", Selector: "#upload span"},
		"disabled":      {Kind: "click", Selector: "#disabled"},
		"disabledChild": {Kind: "click", Selector: "#disabled span"},
		"hidden":        {Kind: "click", Selector: "#hidden"},
		"invalid":       {Kind: "click", Selector: scriptLiteral},
		"missing":       {Kind: "click", Selector: "#absent"},
		"ambiguous":     {Kind: "click", Selector: "button"},
		"readonly":      {Kind: "type", Selector: "#readonly", Text: "x"},
		"nth":           {Kind: "click", Selector: "#group > :nth-child(2)"},
	} {
		scripts[name], err = InputScript(in)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"Enter", "ArrowLeft", "ArrowDown", "Backspace", "Tab", "Escape", "Delete", "Home", "End"} {
		scripts[key], err = InputScript(Input{Kind: "key", Key: key})
		if err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(scripts)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), node, "script_test.js")
	cmd.Stdin = bytes.NewReader(data)
	output, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 77 {
		t.Skip("jsdom unavailable; run through npm exec as documented above the test")
	}
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}
