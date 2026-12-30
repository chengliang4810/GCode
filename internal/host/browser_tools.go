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

func (e *Host) browserTools(route browserRoute, vision, readOnly bool) []agent.Tool {
	var tools []agent.Tool
	for _, name := range contracts.BrowserToolNames() {
		if name == "browser_screenshot" && (!vision || route.engine == browser.Chrome) {
			continue
		}
		if name == "browser_eval" && (readOnly || route.engine != browser.Embedded) {
			continue
		}
		def := browserDefinition(name, route.engine, readOnly)
		tools = append(tools, sessionTool{definition: def, execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
			args, err := parseBrowserArgs(def, raw)
			if err != nil {
				return model.ToolOutput{}, err
			}
			if err := route.check(); err != nil {
				return model.ToolOutput{}, err
			}
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(route.ctx, cancel)
			defer stop()
			out, err := runBrowserTool(ctx, route.driver, route.target, args)
			if args.operation != "close" {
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

func browserDefinition(name string, engine browser.Engine, readOnly bool) model.Tool {
	props := map[string]any{}
	required := []string{}
	var description string
	switch name {
	case "browser_navigate":
		description = "Navigate this conversation's isolated temporary tab. Only open takes a URL."
		if engine == browser.Chrome {
			description = "Navigate the shared Chrome tab. Open requires a same-origin URL. Close stops sharing; the tab stays open."
		}
		actions := []string{"open", "close"}
		if !readOnly {
			actions = append(actions, "back", "forward", "reload")
		}
		props["action"] = map[string]any{"type": "string", "enum": actions}
		props["url"] = map[string]any{"type": "string", "minLength": 1, "description": "Absolute HTTP(S) URL without credentials."}
		required = []string{"action"}
	case "browser_read":
		description = "Read visible text or inspect interactive elements and selectors with dom."
		modes := []string{"text", "dom"}
		if engine == browser.Embedded {
			modes = append(modes, "console")
			description += " Console returns recent page logs."
		}
		props["mode"] = map[string]any{"type": "string", "enum": modes}
		required = []string{"mode"}
	case "browser_interact":
		description = "Scroll by viewport fractions (dy required, dx optional). Positive values move down or right."
		actions := []string{"scroll"}
		if !readOnly {
			description = "On authorized user-owned pages, click by selector, type with selector and text, or press a key. Never enter credentials. " + description
			actions = append(actions, "click", "type", "press")
			props["selector"] = map[string]any{"type": "string", "minLength": 1, "description": "Selector from the latest browser_read dom result."}
			props["text"] = map[string]any{"type": "string"}
			props["press_enter"] = map[string]any{"type": "boolean", "description": "Press Enter after typing."}
			props["key"] = map[string]any{"type": "string", "minLength": 1}
		}
		props["action"] = map[string]any{"type": "string", "enum": actions}
		props["dx"] = map[string]any{"type": "number"}
		props["dy"] = map[string]any{"type": "number"}
		required = []string{"action"}
	case "browser_screenshot":
		description = "Capture only this conversation's temporary web viewport for visual checks."
	case "browser_eval":
		description = "Evaluate JavaScript only in this conversation's isolated temporary tab on the user's own authorized local development or test page. Never access native bridges or personal data."
		props["code"] = map[string]any{"type": "string", "minLength": 1, "description": "JavaScript for a local page check, up to 32 KiB."}
		required = []string{"code"}
	}
	return model.Tool{Name: name, Description: description, Parameters: map[string]any{
		"type": "object", "properties": props, "required": required, "additionalProperties": false,
	}}
}

type browserArgs struct {
	operation                                    string
	Action, Mode, URL, Selector, Text, Key, Code string
	PressEnter                                   bool `json:"press_enter"`
	DX, DY                                       float64
}

func parseBrowserArgs(def model.Tool, raw json.RawMessage) (browserArgs, error) {
	var args browserArgs
	raw, err := agent.PrepareToolArguments(def, raw)
	if err != nil {
		return args, err
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return args, errors.New("invalid browser arguments")
	}
	switch def.Name {
	case "browser_read":
		args.operation = args.Mode
	case "browser_screenshot", "browser_eval":
		args.operation = def.Name
	case "browser_navigate", "browser_interact":
		args.operation = args.Action
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return args, errors.New("invalid browser arguments")
		}
		delete(fields, "action")
		switch args.Action {
		case "open":
			if len(fields) != 1 || fields["url"] == nil {
				return args, errors.New("open requires url")
			}
		case "click":
			if len(fields) != 1 || fields["selector"] == nil {
				return args, errors.New("click requires only selector")
			}
		case "type":
			delete(fields, "press_enter")
			if len(fields) != 2 || fields["selector"] == nil || fields["text"] == nil {
				return args, errors.New("type requires selector and text, with optional press_enter")
			}
		case "press":
			if len(fields) != 1 || fields["key"] == nil {
				return args, errors.New("press requires only key")
			}
		case "scroll":
			delete(fields, "dx")
			if len(fields) != 1 || fields["dy"] == nil {
				return args, errors.New("scroll requires dy, with optional dx")
			}
		default:
			if len(fields) != 0 {
				return args, errors.New("unexpected parameters for navigation action")
			}
		}
	default:
		return args, browser.ErrUnavailable
	}
	return args, nil
}

func runBrowserTool(ctx context.Context, c browser.Automation, target browser.Target, args browserArgs) (model.ToolOutput, error) {
	var tab browser.Tab
	var text string
	var err error
	var result browser.InputResult
	switch args.operation {
	case "open":
		u, parseErr := url.Parse(args.URL)
		if parseErr != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return model.ToolOutput{}, errBrowserURL
		}
		tab, err = c.Open(ctx, target, args.URL)
	case "text", "dom":
		text, err = c.Read(ctx, target, args.operation == "dom")
	case "browser_eval":
		text, err = c.Evaluate(ctx, target, args.Code)
	case "console":
		text, err = c.Console(ctx, target)
	case "click":
		result, err = c.Input(ctx, target, browser.Input{Kind: "click", Selector: args.Selector})
	case "type":
		result, err = c.Input(ctx, target, browser.Input{Kind: "type", Selector: args.Selector, Text: args.Text, PressEnter: args.PressEnter})
	case "press":
		result, err = c.Input(ctx, target, browser.Input{Kind: "key", Key: args.Key})
	case "scroll":
		result, err = c.Input(ctx, target, browserScrollInput(args.DX, args.DY))
	case "back", "forward", "reload":
		tab, err = c.Navigate(ctx, target, browser.Navigation(args.operation))
	case "close":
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
	if args.operation == "scroll" {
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
