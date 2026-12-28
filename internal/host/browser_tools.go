package host

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
	"gcode/internal/model"
)

func (e *Host) browserTools(route browserRoute, vision bool) []agent.Tool {
	var tools []agent.Tool
	for _, name := range contracts.BrowserToolNames() {
		if name == "browser_screenshot" && (!vision || route.engine == browser.Chrome) {
			continue
		}
		if (name == "browser_console" || name == "browser_eval") && route.engine != browser.Embedded {
			continue
		}
		tools = append(tools, sessionTool{definition: browserDefinition(name, route.engine), execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
			if err := route.check(); err != nil {
				return model.ToolOutput{}, err
			}
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(route.ctx, cancel)
			defer stop()
			out, err := runBrowserTool(ctx, route.driver, route.target, name, raw)
			if name != "browser_close" {
				if changed := route.check(); changed != nil {
					return model.ToolOutput{}, changed
				}
			}
			if err != nil {
				return model.ToolOutput{}, browserToolError(err)
			}
			if len(out.Images) == 0 {
				e.mu.Lock()
				secrets := e.diagnosticSecretsLocked()
				e.mu.Unlock()
				out.Text = browserText(ctx, out.Text, diagnostics.NewRedactor(secrets...))
			}
			return out, nil
		}})
	}
	return tools
}

func browserDefinition(name string, engine browser.Engine) model.Tool {
	props := map[string]any{}
	required := []string{}
	field := func(key, description string) {
		props[key] = map[string]any{"type": "string", "description": description, "minLength": 1}
		required = append(required, key)
	}
	var description string
	switch name {
	case "browser_open":
		description = "Open an HTTP(S) page in this conversation's isolated temporary tab."
		field("url", "Absolute HTTP(S) URL without credentials.")
	case "browser_read":
		description = "Read visible text from the current page."
	case "browser_read_dom":
		description = "Inspect interactive elements and their selectors on the current page."
	case "browser_click":
		description = "Click an element on an authorized page owned by the user."
		field("selector", "Selector from the latest browser_read_dom result.")
	case "browser_type":
		description = "Fill a field on an authorized user-owned page. Never enter credentials."
		field("selector", "Selector from the latest browser_read_dom result.")
		props["text"] = map[string]any{"type": "string"}
		required = append(required, "text")
		props["press_enter"] = map[string]any{"type": "boolean", "description": "Press Enter after filling."}
	case "browser_press":
		description = "Press a key in the focused element on an authorized user-owned page."
		field("key", "Page key such as Enter, Tab, Escape or ArrowDown.")
	case "browser_scroll":
		description = "Scroll at the center of the viewport by viewport fractions. Positive values scroll right or down."
		props["dx"] = map[string]any{"type": "number"}
		props["dy"] = map[string]any{"type": "number"}
		required = append(required, "dy")
	case "browser_screenshot":
		description = "Capture only this conversation's temporary web viewport for visual checks."
	case "browser_console":
		description = "Read recent console messages from the temporary page."
	case "browser_eval":
		description = "Evaluate JavaScript only in this conversation's isolated temporary tab on the user's own authorized local development or test page. Never access native bridges or personal data."
		field("code", "JavaScript for a local page check, up to 32 KiB.")
	case "browser_back":
		description = "Go back in the current tab."
	case "browser_forward":
		description = "Go forward in the current tab."
	case "browser_reload":
		description = "Reload the current page."
	case "browser_close":
		description = "Close this conversation's temporary tab."
	}
	if engine == browser.Chrome {
		switch name {
		case "browser_open":
			description = "Navigate the Chrome tab explicitly shared with this conversation. Same origin only."
		case "browser_close":
			description = "Stop sharing this Chrome tab. The tab stays open."
		}
	}
	return model.Tool{Name: name, Description: description, Parameters: map[string]any{
		"type": "object", "properties": props, "required": required, "additionalProperties": false,
	}}
}

func runBrowserTool(ctx context.Context, c browser.Automation, target browser.Target, name string, raw json.RawMessage) (model.ToolOutput, error) {
	var args struct {
		URL, Selector, Text, Key, Code string
		PressEnter                     bool `json:"press_enter"`
		DX, DY                         float64
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return model.ToolOutput{}, err
	}
	var tab browser.Tab
	var text string
	var err error
	var result browser.InputResult
	switch name {
	case "browser_open":
		u, parseErr := url.Parse(args.URL)
		if parseErr != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return model.ToolOutput{}, errBrowserURL
		}
		tab, err = c.Open(ctx, target, args.URL)
	case "browser_read", "browser_read_dom":
		text, err = c.Read(ctx, target, name == "browser_read_dom")
	case "browser_eval":
		text, err = c.Evaluate(ctx, target, args.Code)
	case "browser_console":
		text, err = c.Console(ctx, target)
	case "browser_click":
		result, err = c.Input(ctx, target, browser.Input{Kind: "click", Selector: args.Selector})
	case "browser_type":
		result, err = c.Input(ctx, target, browser.Input{Kind: "type", Selector: args.Selector, Text: args.Text, PressEnter: args.PressEnter})
	case "browser_press":
		result, err = c.Input(ctx, target, browser.Input{Kind: "key", Key: args.Key})
	case "browser_scroll":
		result, err = c.Input(ctx, target, browserScrollInput(args.DX, args.DY))
	case "browser_back":
		tab, err = c.Navigate(ctx, target, browser.Back)
	case "browser_forward":
		tab, err = c.Navigate(ctx, target, browser.Forward)
	case "browser_reload":
		tab, err = c.Navigate(ctx, target, browser.Reload)
	case "browser_close":
		err = c.Close(ctx, target)
	case "browser_screenshot":
		data, captureErr := c.Capture(ctx, target)
		if captureErr != nil {
			return model.ToolOutput{}, captureErr
		}
		return browserScreenshot(data)
	default:
		return model.ToolOutput{}, browser.ErrUnavailable
	}
	if err != nil {
		return model.ToolOutput{}, err
	}
	if result.Tab.ID != "" || result.Tab.URL != "" {
		tab = result.Tab
	}
	if tab.Error != "" {
		return model.ToolOutput{}, errors.New("page navigation failed")
	}
	if tab.URL != "" {
		u, parseErr := url.Parse(tab.URL)
		if parseErr == nil && u.Host != "" {
			text = u.Host + " " + tab.Title
		}
	}
	if tab.Loading {
		text += " (loading)"
	}
	if name == "browser_scroll" {
		if result.Scrolled {
			text = strings.TrimSpace(text + " Scrolled")
		} else {
			text = strings.TrimSpace(text + " Scroll boundary reached")
		}
	}
	if text == "" {
		text = "OK"
	}
	return model.ToolOutput{Text: text}, nil
}

func browserScrollInput(dx, dy float64) browser.Input {
	return browser.Input{Kind: "scroll", X: 0.5, Y: 0.5, DX: dx, DY: dy}
}

var errBrowserURL = errors.New("provide an absolute HTTP(S) URL without credentials")

func browserToolError(err error) error {
	for _, known := range []error{errBrowserURL, browser.ErrCapacity, browser.ErrUnavailable, browser.ErrTab, browser.ErrTakenOver, browser.ErrPinned, browser.ErrPageChanged,
		browser.ErrChromeAuthorization, browser.ErrEngineChanged, browser.ErrUnsupported, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known
		}
	}
	return errors.New("browser action failed or was denied. Check page state and authorization before continuing")
}

var browserPrivateText = regexp.MustCompile(`(?i)\b(?:set-cookie|cookie|authorization|proxy-authorization|password|passwd|secret|(?:access[_-]?)?token|api[_-]?key)["']?\s*[:=][^\r\n]*|https?://[^\s<>"']+`)

func browserText(ctx context.Context, text string, redactor diagnostics.Redactor) string {
	text = browserPrivateText.ReplaceAllStringFunc(text, func(part string) string {
		if u, err := url.Parse(part); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
			u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
			return u.String()
		}
		return diagnostics.Hidden
	})
	text = redactor.Text(strings.TrimSpace(text))
	// Keep browser output below the agent's full-output file threshold.
	msg, _ := agent.PrepareOutput(ctx, nil, model.Message{Text: text})
	return msg.Text
}
