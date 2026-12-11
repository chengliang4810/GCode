// Package githubaccess tries public GitHub mirrors before the original URL.
package githubaccess

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"
)

var mirrors = [...]string{
	"https://gh-proxy.com",
	"https://ghfast.top",
	"https://down.clashparty.org",
	"https://download.mihomo.party",
}

// GitMirrors returns candidate URLs for anonymous GitHub HTTPS fetches.
func GitMirrors(address string) []string {
	u, err := url.Parse(address)
	if err != nil || !publicURL(u) || u.Host != "github.com" || u.RawQuery != "" ||
		strings.Count(u.Path, "/") != 2 || strings.HasSuffix(u.Path, "/") {
		return nil
	}
	return mirrorURLs(u)
}

func publicURL(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && u.Fragment == ""
}

func mirrorURLs(u *url.URL) []string {
	urls := make([]string, 0, len(mirrors))
	for _, mirror := range mirrors {
		urls = append(urls, mirror+"/"+u.String())
	}
	return urls
}

// Transport accelerates anonymous GitHub downloads and uses the normal proxy
// settings when connecting to the mirrors or to the original host.
func Transport() http.RoundTripper {
	return sharedTransport
}

// Client creates an update client that requires HTTPS across redirects.
func Client() *http.Client {
	return &http.Client{Transport: Transport(), CheckRedirect: checkRedirect}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || !publicURL(req.URL) {
		return http.ErrUseLastResponse
	}
	return nil
}

var releaseTransport = func() *http.Transport {
	transport := netproxy.Transport().Clone()
	transport.Proxy = func(req *http.Request) (*url.URL, error) {
		if proxy := netproxy.System(req.URL); proxy != nil {
			return proxy, nil
		}
		return netproxy.Proxy(req)
	}
	return transport
}()

var sharedTransport = mirrorTransport{
	origin: releaseTransport,
	mirror: &http.Client{
		Transport: releaseTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if err := checkRedirect(req, via); err != nil {
				return err
			}
			switch req.URL.Host {
			case "github.com", "api.github.com", "codeload.github.com", "raw.githubusercontent.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
			for _, mirror := range mirrors {
				if "https://"+req.URL.Host == mirror {
					return nil
				}
			}
			return http.ErrUseLastResponse
		},
	},
}

type mirrorTransport struct {
	origin http.RoundTripper
	mirror *http.Client
}

func (t mirrorTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !publicDownload(req) {
		return t.origin.RoundTrip(req)
	}
	for _, address := range mirrorURLs(req.URL) {
		if req.Context().Err() != nil {
			break
		}
		ctx, cancel := context.WithCancel(req.Context())
		// Limit connection and response-header time without timing out a large
		// download whose body is still making progress.
		timer := time.AfterFunc(4*time.Second, cancel)
		attempt, err := http.NewRequestWithContext(ctx, req.Method, address, nil)
		if err != nil {
			timer.Stop()
			cancel()
			continue
		}
		attempt.Header = req.Header.Clone()
		resp, err := t.mirror.Do(attempt)
		timer.Stop()
		if err == nil && usable(resp, req.URL) {
			resp.Body = cancelBody{ReadCloser: resp.Body, cancel: cancel}
			return resp, nil
		}
		if err == nil {
			_ = resp.Body.Close()
		}
		cancel()
	}
	return t.origin.RoundTrip(req)
}

func publicDownload(req *http.Request) bool {
	if req.Method != http.MethodGet || req.Body != nil || (req.Host != "" && req.Host != req.URL.Host) || !publicURL(req.URL) {
		return false
	}
	for name := range req.Header {
		switch http.CanonicalHeaderKey(name) {
		case "Accept", "User-Agent":
		default:
			return false
		}
	}
	if req.URL.RawQuery != "" {
		if req.URL.Host != "api.github.com" {
			return false
		}
		query, err := url.ParseQuery(req.URL.RawQuery)
		if err != nil {
			return false
		}
		for key, values := range query {
			if (key != "page" && key != "per_page") || len(values) != 1 {
				return false
			}
			for _, digit := range values[0] {
				if digit < '0' || digit > '9' {
					return false
				}
			}
		}
	}
	switch req.URL.Host {
	case "github.com":
		return strings.Contains(req.URL.Path, "/releases/download/") ||
			strings.Contains(req.URL.Path, "/releases/latest/download/") ||
			strings.Contains(req.URL.Path, "/archive/")
	case "api.github.com":
		return strings.HasPrefix(req.URL.Path, "/repos/") && strings.Contains(req.URL.Path, "/releases")
	case "raw.githubusercontent.com", "codeload.github.com":
		return true
	default:
		return false
	}
}

func usable(resp *http.Response, origin *url.URL) bool {
	if resp.StatusCode != http.StatusOK {
		return false
	}
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if origin.Host == "api.github.com" {
		return media == "application/json"
	}
	return media != "text/html" && media != "application/xhtml+xml"
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b cancelBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}
