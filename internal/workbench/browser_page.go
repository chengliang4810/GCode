package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/netip"
	"net/url"
	"strings"
	"time"

	web "gcode/internal/browser"
)

func (p livePage) run(ctx context.Context, code string) (string, error) {
	if p.grant.Err() != nil {
		return "", web.ErrTakenOver
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(p.grant, cancel)
	defer stop()
	value, err := p.scripts.EvalContext(ctx, code)
	if p.grant.Err() != nil {
		return "", web.ErrTakenOver
	}
	if err != nil {
		return "", err
	}
	if s, ok := value.(string); ok {
		return s, nil
	}
	buf, err := json.Marshal(value)
	return string(buf), err
}

func (c *browserController) Read(ctx context.Context, t web.Target, dom bool) (string, error) {
	page, err := c.readyPage(ctx, t, nil)
	if err != nil {
		return "", err
	}
	return page.run(ctx, web.ReadScript(dom))
}

func (c *browserController) Input(ctx context.Context, t web.Target, in web.Input) (web.InputResult, error) {
	code, err := web.InputScript(in)
	if err != nil {
		return web.InputResult{}, err
	}
	page, err := c.readyPage(ctx, t, &in)
	if err != nil {
		return web.InputResult{}, err
	}
	urlJSON, _ := json.Marshal(page.tab.URL)
	code = fmt.Sprintf(`(() => {
		if (location.href !== new URL(%s).href) throw new Error("page changed");
		return %s
	})()`, urlJSON, code)
	outcome, err := page.run(ctx, code)
	if err != nil {
		// Never replay an action on navigation or a lost response.
		return web.InputResult{}, err
	}
	t.TabID = page.tab.ID
	tab, err := onBrowserUI(ctx, c, t.SessionID, func(s *State) (web.Tab, error) {
		b, err := s.targetBrowser(t)
		if err != nil {
			return web.Tab{}, err
		}
		if b.view != page.view || page.grant.Err() != nil {
			return web.Tab{}, web.ErrTab
		}
		s.refreshPageURL(b)
		return s.browserInfo(b), nil
	})
	return web.InputResult{Tab: tab, Scrolled: in.Kind == "scroll" && outcome == "Scrolled"}, err
}

func developmentOrigin(address string) (string, error) {
	u, err := url.Parse(address)
	if err == nil && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") {
		host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		ip, _ := netip.ParseAddr(host)
		if host == "localhost" || ip.Unmap().IsLoopback() {
			return u.Scheme + "://" + u.Host, nil
		}
	}
	return "", errors.New("browser_eval requires an isolated local development page")
}

func (c *browserController) Evaluate(ctx context.Context, t web.Target, code string) (string, error) {
	if !t.Automated || strings.TrimSpace(code) == "" || len(code) > 32768 {
		return "", errors.New("expected a local development script of at most 32 KiB")
	}
	page, err := c.readyPage(ctx, t, nil)
	if err != nil {
		return "", err
	}
	origin, err := developmentOrigin(page.tab.URL)
	if err != nil {
		return "", err
	}
	// The page may have redirected between inspecting its URL and dispatching
	// JavaScript. Check the origin again in the document that actually runs it.
	want, _ := json.Marshal(origin)
	source, _ := json.Marshal(code)
	script := fmt.Sprintf(`(async () => {
		if (location.origin !== %s) throw new Error("The page changed before evaluation");
		const source = %s;
		const AsyncFunction = Object.getPrototypeOf(async function(){}).constructor;
		let fn;
		try { fn = new AsyncFunction("return (" + source + "\n)"); }
		catch { fn = new AsyncFunction(source); }
		const value = await fn();
		return (typeof value === "string" ? value : JSON.stringify(value) ?? "").slice(0,60000);
	})()`, want, source)
	return page.run(ctx, script)
}

type browserFrame struct {
	started  time.Time
	document uint64
	ready    chan struct{}
	data     []byte
	err      error
}

func (c *browserController) Capture(ctx context.Context, t web.Target) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	p, err := c.readyPage(ctx, t, nil)
	if err != nil {
		return nil, err
	}
	t.TabID = p.tab.ID
	f, err := onBrowserUI(ctx, c, t.SessionID, func(s *State) (*browserFrame, error) {
		b, err := s.targetBrowser(t)
		if err != nil {
			return nil, err
		}
		if b.view != p.view || p.grant.Err() != nil {
			return nil, web.ErrTab
		}
		if b.document != p.tab.Revision {
			return nil, web.ErrPageChanged
		}
		if b.frame != nil && b.frame.document == b.document && time.Since(b.frame.started) < 5*time.Second {
			select {
			case <-b.frame.ready:
			default:
				return b.frame, nil
			}
		}
		f := &browserFrame{started: time.Now(), document: b.document, ready: make(chan struct{})}
		b.frame = f
		go func() {
			defer func() {
				close(f.ready)
				if !s.closed.Load() {
					s.win.Update(func() {
						if b.frame == f {
							b.frame = nil
						}
					})
				}
			}()
			data, err := p.view.CapturePage()
			if err == nil {
				cfg, parseErr := png.DecodeConfig(bytes.NewReader(data))
				if parseErr != nil || cfg.Width < 2 || cfg.Height < 2 || cfg.Width > 8192 || cfg.Height > 12000 || cfg.Width*cfg.Height > 16_000_000 {
					err = errors.New("browser has no usable frame yet")
				}
			}
			if err == nil {
				f.data = data
			}
			f.err = err
		}()
		return f, nil
	})
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.scripts.ctx.Done():
		return nil, web.ErrTab
	case <-p.grant.Done():
		return nil, web.ErrTakenOver
	case <-f.ready:
		if p.grant.Err() != nil || p.scripts.ctx.Err() != nil {
			return nil, web.ErrTab
		}
		return f.data, f.err
	}
}
