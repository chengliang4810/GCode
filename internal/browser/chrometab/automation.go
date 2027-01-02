package chrometab

import (
	"context"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gcode/internal/browser"
)

var _ browser.Automation = (*Bridge)(nil)

var hostnamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func (b *Bridge) authorizedLocked(target browser.Target) *binding {
	if !target.Automated || target.TabID != "" || target.Grant == 0 {
		return nil
	}
	s := b.sessions[target.SessionID]
	if s == nil || s.grant != target.Grant {
		return nil
	}
	return s
}

func (b *Bridge) Read(ctx context.Context, target browser.Target, dom bool) (string, error) {
	action := "read"
	if dom {
		action = "dom"
	}
	r, err := b.run(ctx, target, message{Action: action})
	return r.Text, err
}

func (b *Bridge) Input(ctx context.Context, target browser.Target, in browser.Input) (browser.InputResult, error) {
	in.Revision = 0
	if _, err := browser.InputScript(in); err != nil {
		return browser.InputResult{}, browser.ErrUnsupported
	}
	r, err := b.run(ctx, target, message{Action: "input", Input: &in})
	if err != nil {
		return browser.InputResult{}, err
	}
	return browser.InputResult{Tab: r.tab(), Scrolled: r.Scrolled}, nil
}

func (b *Bridge) Navigate(ctx context.Context, target browser.Target, action browser.Navigation) (browser.Tab, error) {
	switch action {
	case browser.Back, browser.Forward, browser.Reload:
		r, err := b.run(ctx, target, message{Action: string(action)})
		return r.tab(), err
	default:
		return browser.Tab{}, browser.ErrUnsupported
	}
}

func (b *Bridge) Open(ctx context.Context, target browser.Target, address string) (browser.Tab, error) {
	r, err := b.run(ctx, target, message{Action: "open", URL: address})
	return r.tab(), err
}

func (r result) tab() browser.Tab {
	if r.origin == "" {
		return browser.Tab{}
	}
	return browser.Tab{Automated: true, Active: true, URL: r.origin, Title: r.Title, Loading: r.Loading}
}

// Close releases only the captured grant. The user's tab stays open.
func (b *Bridge) Close(_ context.Context, target browser.Target) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.authorizedLocked(target)
	if s == nil {
		return browser.ErrChromeAuthorization
	}
	s.closeLocked()
	return nil
}

func (*Bridge) Capture(context.Context, browser.Target) ([]byte, error) {
	return nil, browser.ErrUnsupported
}

func (*Bridge) Evaluate(context.Context, browser.Target, string) (string, error) {
	return "", browser.ErrUnsupported
}

func (*Bridge) Console(context.Context, browser.Target) (string, error) {
	return "", browser.ErrUnsupported
}

// The extension sends URL.origin, with an ASCII host and no default port.
func pageOrigin(address string) string {
	if len(address) > 8192 || !utf8.ValidString(address) || strings.Contains(address, "\\") ||
		strings.IndexFunc(address, unicode.IsSpace) >= 0 || strings.IndexFunc(address, unicode.IsControl) >= 0 {
		return ""
	}
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "%") {
		return ""
	}
	host := u.Hostname()
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(host)
		if err != nil || !ip.Is6() {
			return ""
		}
		host = "[" + ip.String() + "]"
	} else if !hostnamePattern.MatchString(host) {
		return ""
	} else {
		host = strings.ToLower(host)
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return ""
		}
		defaultPort := u.Scheme == "http" && n == 80 || u.Scheme == "https" && n == 443
		if !defaultPort {
			host += ":" + strconv.FormatUint(n, 10)
		}
	}
	return u.Scheme + "://" + host
}
