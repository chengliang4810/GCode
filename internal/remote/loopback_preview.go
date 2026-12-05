package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	loopbackPreviewPath  = "/v1/loopback-preview"
	loopbackPreviewRoute = "POST " + loopbackPreviewPath
	loopbackPreviewLimit = 256 << 10
)

type LoopbackPreview struct {
	Text string `json:"text"`
}

type loopbackPreviewRequest struct {
	URL string `json:"url"`
}

// IsLoopbackPreviewLink recognizes the link family for UI routing. The host
// separately validates the target and applies its own port allowlist.
func IsLoopbackPreviewLink(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && loopbackPreviewHost(u.Hostname()) && (u.Scheme == "http" || u.Scheme == "https")
}

func loopbackPreviewHost(host string) bool {
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}

func previewPort(value string) (uint16, error) {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 || strconv.FormatUint(port, 10) != value {
		return 0, fmt.Errorf("invalid loopback preview port %q", value)
	}
	return uint16(port), nil
}

func previewPorts(value string) (map[uint16]bool, error) {
	ports := make(map[uint16]bool)
	if value == "" {
		return ports, nil
	}
	for _, entry := range strings.Split(value, ",") {
		port, err := previewPort(strings.TrimSpace(entry))
		if err != nil {
			return nil, err
		}
		ports[port] = true
	}
	return ports, nil
}

func loopbackPreviewTarget(raw string) (*url.URL, uint16, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || !loopbackPreviewHost(u.Hostname()) ||
		(u.Scheme != "http" && u.Scheme != "https") ||
		strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\\\x00\r\n") {
		return nil, 0, fmt.Errorf("invalid loopback preview URL")
	}
	host := u.Hostname()
	if host == "::1" {
		host = "[::1]"
	}
	port := u.Port()
	if port != "" {
		host += ":" + port
	}
	if !strings.EqualFold(u.Host, host) {
		return nil, 0, fmt.Errorf("invalid loopback preview authority")
	}
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	parsedPort, err := previewPort(port)
	if err != nil {
		return nil, 0, err
	}
	u.Fragment, u.RawFragment = "", ""
	return u, parsedPort, nil
}

func loopbackPreviewHandler(ports map[uint16]bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var input loopbackPreviewRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid loopback preview request", http.StatusBadRequest)
			return
		}
		target, port, err := loopbackPreviewTarget(input.URL)
		if err != nil {
			http.Error(w, "invalid loopback preview URL", http.StatusBadRequest)
			return
		}
		if !ports[port] {
			http.Error(w, "loopback preview port is not authorized", http.StatusForbidden)
			return
		}
		text, err := fetchLoopbackPreview(r.Context(), target, port)
		if err != nil {
			http.Error(w, "loopback preview unavailable", http.StatusBadGateway)
			return
		}
		writeJSON(w, LoopbackPreview{Text: text})
	}
}

func fetchLoopbackPreview(ctx context.Context, target *url.URL, port uint16) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/html, text/plain")
	dialer := net.Dialer{Timeout: 2 * time.Second}
	transport := http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			service := strconv.Itoa(int(port))
			host := target.Hostname()
			if !strings.EqualFold(host, "localhost") {
				return dialer.DialContext(ctx, network, net.JoinHostPort(host, service))
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", service))
			if err == nil {
				return conn, nil
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort("::1", service))
		},
	}
	// RoundTrip does not follow redirects. The transport has no proxy and its
	// dialer never resolves a hostname or accepts a peer from the HTTP layer.
	response, err := transport.RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected preview response status")
	}
	kind, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || (kind != "text/html" && kind != "text/plain") {
		return "", fmt.Errorf("unsupported preview media type")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, loopbackPreviewLimit+1))
	if err != nil || len(body) > loopbackPreviewLimit || !utf8.Valid(body) {
		return "", fmt.Errorf("invalid preview body")
	}
	if kind == "text/plain" {
		return string(body), nil
	}
	return previewHTMLText(string(body)), nil
}

func previewHTMLText(body string) string {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return ""
	}
	var text strings.Builder
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if node.Type == html.TextNode {
			text.WriteString(node.Data)
			return
		}
		if node.Type == html.ElementNode {
			switch node.Data {
			case "head", "script", "style", "template", "iframe", "object", "svg":
				return
			case "p", "div", "li", "br", "section", "article", "h1", "h2", "h3", "h4", "h5", "h6":
				text.WriteByte('\n')
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	return strings.TrimSpace(text.String())
}

func (c *Client) PreviewLoopback(ctx context.Context, raw string) (LoopbackPreview, error) {
	var result LoopbackPreview
	response, err := c.request(ctx, http.MethodPost, loopbackPreviewPath, loopbackPreviewRequest{URL: raw})
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	err = json.NewDecoder(io.LimitReader(response.Body, 8*loopbackPreviewLimit)).Decode(&result)
	return result, err
}
