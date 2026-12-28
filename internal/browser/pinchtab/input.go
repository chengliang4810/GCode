package pinchtab

import (
	"context"
	"errors"
	"math"
	"net/url"
	"regexp"
	"strings"

	"gcode/internal/browser"
)

var _ browser.Automation = (*Engine)(nil)

var (
	errProtected = errors.New("protected browser field or action")
	sensitive    = regexp.MustCompile(`(?i)pass(?:word|wd|code|key)|pwd|user[ _-]?name|login|webauthn|one[ _-]?time|otp(?:code|input)?\b|(?:^|[^a-z])(?:pin|otp|mfa)(?:$|[^a-z]|code|input)|2fa|captcha|(?:verif(?:y|ication)|security|auth)[ _-]?code|secret|token|(?:api|private|access)[ _-]?key|credit[ _-]?card|card[ _-]?(?:number|no)|c(?:vv|vc)|\bcc-[a-z]|密码|口令|账号|用户名|验证码|校验码|动态码|密钥|令牌|卡号|安全码|身份证`)
)

func (s snapshot) lookup(ref string) (node, bool) {
	for _, n := range s.Nodes {
		if n.Ref == ref && ref != "" && n.NodeID > 0 {
			return n, true
		}
	}
	return node{}, false
}

func (p *page) attr(ctx context.Context, ref, name string) (*string, error) {
	var res struct {
		Ref, Name string
		Value     *string
	}
	if err := p.json(ctx, p.path("/attr?selector="+url.QueryEscape(ref)+"&name="+name), nil, &res); err != nil {
		return nil, err
	}
	if res.Ref != ref || res.Name != name {
		return nil, browser.ErrPageChanged
	}
	return res.Value, nil
}

func (p *page) checkElement(ctx context.Context, n node, fill bool) error {
	if n.Disabled || n.Ref == "" || n.NodeID <= 0 {
		return errProtected
	}
	if fill && n.Tag != "input" && n.Tag != "textarea" {
		return errProtected
	}
	switch n.Tag {
	case "input", "textarea":
		if sensitive.MatchString(strings.Join([]string{n.Name, n.Label, n.Placeholder}, " ")) {
			return errProtected
		}
		for _, name := range []string{"id", "name", "autocomplete", "aria-label", "placeholder", "title", "type"} {
			val, err := p.attr(ctx, n.Ref, name)
			if err != nil {
				return err
			}
			if val == nil {
				continue
			}
			if sensitive.MatchString(*val) {
				return errProtected
			}
			if name == "type" {
				switch strings.ToLower(strings.TrimSpace(*val)) {
				case "", "text", "search", "url":
				case "radio", "checkbox", "button", "reset", "submit":
					if fill {
						return errProtected
					}
				default:
					return errProtected
				}
			}
		}
	case "a":
		download, err := p.attr(ctx, n.Ref, "download")
		if err != nil {
			return err
		}
		if download != nil {
			return errProtected
		}
		href, err := p.attr(ctx, n.Ref, "href")
		if err != nil {
			return err
		}
		if href != nil {
			base, err := url.Parse(p.tab.URL)
			if err != nil {
				return errProtected
			}
			dest, err := base.Parse(strings.TrimSpace(*href))
			if err != nil || !validURL(dest.String()) {
				return errProtected
			}
		}
	}
	return nil
}

func (p *page) action(ctx context.Context, body map[string]any) error {
	var out struct {
		Success bool
		Result  struct{ Warning string }
	}
	if err := p.json(ctx, p.path("/action"), body, &out); err != nil {
		return err
	}
	if !out.Success || out.Result.Warning != "" {
		return errors.New("PinchTab could not confirm action")
	}
	return nil
}

func (p *page) press(ctx context.Context, key string, expectedID int64) error {
	snap, err := p.inspect(ctx)
	if err != nil {
		return err
	}
	var focused node
	for _, n := range snap.Nodes {
		if n.Focused {
			if focused.Ref != "" {
				return browser.ErrPageChanged
			}
			focused = n
		}
	}
	if expectedID != 0 && expectedID != focused.NodeID {
		return browser.ErrPageChanged
	}
	if focused.Ref != "" {
		if err := p.checkElement(ctx, focused, false); err != nil {
			return err
		}
	} else if key == " " || key == "Backspace" || key == "Delete" {
		return errProtected
	}
	return p.action(ctx, map[string]any{"kind": "press", "key": key})
}

func (p *page) elementAction(ctx context.Context, in browser.Input) error {
	old, ok := p.snapshot.lookup(in.Selector)
	if !ok {
		return browser.ErrPageChanged
	}
	snap, err := p.inspect(ctx)
	if err != nil {
		return err
	}
	n, ok := snap.lookup(in.Selector)
	if !ok || snap.VocabularyToken == "" || snap.VocabularyToken != p.snapshot.VocabularyToken || n.NodeID != old.NodeID || n.Tag != old.Tag || n.Role != old.Role || n.Name != old.Name {
		return browser.ErrPageChanged
	}
	if err := p.checkElement(ctx, n, in.Kind == "type"); err != nil {
		return err
	}
	args := map[string]any{"ref": n.Ref, "vocab": snap.VocabularyToken}
	if in.Kind == "click" {
		args["kind"] = "click"
		return p.action(ctx, args)
	}
	args["kind"], args["text"] = "fill", in.Text
	if err := p.action(ctx, args); err != nil {
		return err
	}
	if in.PressEnter {
		return p.press(ctx, "Enter", n.NodeID)
	}
	return nil
}

type viewport struct {
	W, H, ScrollX, ScrollY float64
}

func (p *page) viewport(ctx context.Context, wait string) (viewport, error) {
	var reply struct {
		URL, TabID string
		Image      struct{ Viewport viewport }
	}
	// /capture returns CSS dimensions and scroll offsets. Never let its
	// default file output write a copy of the page to disk.
	if err := p.json(ctx, p.path("/capture?output=inline&filter=interactive&scale=0.1&quality=1&withBounds=false&requirePair=true&wait="+wait), nil, &reply); err != nil {
		return viewport{}, err
	}
	v := reply.Image.Viewport
	if reply.URL != p.tab.URL || reply.TabID != p.remoteID || v.W <= 0 || v.H <= 0 {
		return viewport{}, browser.ErrPageChanged
	}
	return v, nil
}

func (p *page) scroll(ctx context.Context, in browser.Input) (bool, error) {
	before, err := p.viewport(ctx, "none")
	if err != nil {
		return false, err
	}
	dx := int(math.Round(in.DX * before.W))
	dy := int(math.Round(in.DY * before.H))
	if dx == 0 && dy == 0 {
		return false, nil
	}
	if err := p.action(ctx, map[string]any{
		"kind": "scroll", "scrollX": dx, "scrollY": dy,
		"x": min(in.X*before.W, before.W-1), "y": min(in.Y*before.H, before.H-1),
	}); err != nil {
		return false, err
	}
	after, err := p.viewport(ctx, "stable")
	if err != nil {
		return false, err
	}
	return before.ScrollX != after.ScrollX || before.ScrollY != after.ScrollY, nil
}

func (e *Engine) Input(ctx context.Context, t browser.Target, in browser.Input) (browser.InputResult, error) {
	var result browser.InputResult
	if !valid(t) {
		return result, browser.ErrTab
	}
	// Use only the shared validation. No script is sent to PinchTab.
	if _, err := browser.InputScript(in); err != nil {
		return result, err
	}
	if in.Key == "Space" {
		in.Key = " "
	}
	err := e.do(ctx, t, false, func(ctx context.Context, p *page) error {
		if err := p.update(ctx); err != nil {
			return err
		}
		if in.Revision != 0 && in.Revision != p.tab.Revision {
			return browser.ErrPageChanged
		}
		var err error
		switch in.Kind {
		case "click", "type":
			err = p.elementAction(ctx, in)
		case "key":
			err = p.press(ctx, in.Key, 0)
		case "scroll":
			result.Scrolled, err = p.scroll(ctx, in)
		default:
			return browser.ErrUnsupported
		}
		if err != nil {
			return err
		}
		if err := p.update(ctx); err != nil {
			return err
		}
		result.Tab = p.tab
		return nil
	})
	return result, err
}
