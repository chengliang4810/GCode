package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"gcode/internal/browser"
)

var ErrBrowserOutcomeUnknown = errors.New("浏览器操作结果未知，请先核对当前页面，避免重复提交")
var errBrowserResponse = errors.New("浏览器响应无效")

// Never surface transport URLs, response bodies or headers to the caller.
func browserRequestError(err error, dispatched bool) error {
	var failure *responseError
	if errors.As(err, &failure) {
		if dispatched && (failure.status >= 500 && failure.status != http.StatusNotImplemented || failure.status == http.StatusRequestTimeout) {
			return ErrBrowserOutcomeUnknown
		}
		detail := "浏览器请求失败"
		switch failure.status {
		case http.StatusForbidden:
			detail = "此设备未获浏览器访问权限"
		case http.StatusNotImplemented:
			detail = "宿主没有桌面浏览器"
		case http.StatusNotFound:
			detail = "会话或标签页不存在"
		case http.StatusTooManyRequests:
			detail = "浏览器操作过于频繁"
		case http.StatusConflict:
			switch failure.detail {
			case browserPinned, browserTakenOver, browserPageChanged:
				detail = failure.detail
			default:
				if dispatched {
					return ErrBrowserOutcomeUnknown
				}
			}
		}
		return &responseError{status: failure.status, detail: detail, cause: failure.cause}
	}
	if dispatched {
		return ErrBrowserOutcomeUnknown
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, cause) {
			return cause
		}
	}
	return errors.New("浏览器连接失败")
}

func (c *Client) BrowserTabs(ctx context.Context, sessionID string) ([]byte, error) {
	return c.browser(ctx, browserRequest{Action: "tabs", SessionID: sessionID})
}

func (c *Client) BrowserFrame(ctx context.Context, sessionID, tabID, previous string) (browser.Frame, error) {
	data, header, err := c.sendBrowser(ctx, browserRequest{Action: "frame", SessionID: sessionID, TabID: tabID, Previous: previous})
	if err != nil {
		return browser.Frame{}, err
	}
	return decodeBrowserFrame(previous, header.Values(browserFrameHeader), data)
}

func (c *Client) BrowserOpen(ctx context.Context, sessionID, tabID, address string) ([]byte, error) {
	return c.browser(ctx, browserRequest{Action: "open", SessionID: sessionID, TabID: tabID, Address: address})
}

func (c *Client) BrowserNavigate(ctx context.Context, sessionID, tabID, action string) ([]byte, error) {
	if !browserNavigation(action) {
		return nil, errBrowserRequest
	}
	return c.browser(ctx, browserRequest{Action: action, SessionID: sessionID, TabID: tabID})
}

func (c *Client) BrowserInput(ctx context.Context, sessionID, tabID, inputJSON string) ([]byte, error) {
	if len(inputJSON) > browserRequestLimit {
		return nil, errBrowserRequest
	}
	return c.browser(ctx, browserRequest{Action: "input", SessionID: sessionID, TabID: tabID, Input: json.RawMessage(inputJSON)})
}

func (c *Client) browser(ctx context.Context, a browserRequest) ([]byte, error) {
	data, _, err := c.sendBrowser(ctx, a)
	if err != nil {
		return nil, err
	}
	if a.writes() {
		if _, err := a.decodeTab(data); err != nil {
			return nil, err
		}
	} else if !json.Valid(data) || data[0] != '[' {
		return nil, errBrowserResponse
	}
	return data, nil
}

func (c *Client) sendBrowser(ctx context.Context, a browserRequest) ([]byte, http.Header, error) {
	if _, err := a.validate(); err != nil {
		return nil, nil, err
	}
	timeout := 6 * time.Second
	write := a.writes()
	if write {
		timeout = 12 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	attempt, stop, _ := c.routeAttempt(ctx)
	defer stop()
	if write {
		ticket, err := requestJSON[string](attempt, c, http.MethodPost, browserPath, browserRequest{Action: "ticket", SessionID: a.SessionID, TabID: a.TabID}, 256)
		if err != nil {
			return nil, nil, browserRequestError(err, false)
		}
		if ticket == "" || len(ticket) > 128 {
			return nil, nil, errBrowserRequest
		}
		a.Ticket = ticket
	}
	req, err := c.newRequest(attempt, http.MethodPost, browserPath, a)
	if err != nil {
		return nil, nil, browserRequestError(err, false)
	}
	if req.ContentLength > browserRequestLimit {
		return nil, nil, errBrowserRequest
	}
	req.GetBody = nil
	if err := attempt.Err(); err != nil {
		return nil, nil, err
	}
	resp, err := c.send(req)
	if err != nil {
		return nil, nil, browserRequestError(err, write)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, browserResponseLimit+1))
	if err != nil {
		return nil, nil, browserRequestError(err, write)
	}
	if len(data) > browserResponseLimit {
		if write {
			return nil, nil, ErrBrowserOutcomeUnknown
		}
		return nil, nil, errors.New("浏览器响应过大")
	}
	return data, resp.Header, nil
}
