package githubaccess

import (
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMirrorOrderAndFallback(t *testing.T) {
	const address = "https://api.github.com/repos/example/app/releases?per_page=10"
	for _, tc := range []struct {
		name          string
		successHost   string
		authorization bool
		want          []string
	}{
		{"second mirror", "ghfast.top", false, []string{"gh-proxy.com", "ghfast.top"}},
		{"original URL", "api.github.com", false, []string{"gh-proxy.com", "ghfast.top", "down.clashparty.org", "download.mihomo.party", "api.github.com"}},
		{"authenticated", "api.github.com", true, []string{"api.github.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hosts []string
			handler := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				hosts = append(hosts, req.URL.Host)
				status, content := http.StatusBadGateway, "application/json"
				switch req.URL.Host {
				case tc.successHost:
					status = http.StatusOK
				case "gh-proxy.com":
					status, content = http.StatusOK, "text/html"
				}
				if req.URL.Host != "api.github.com" && req.URL.Path != "/https://api.github.com/repos/example/app/releases" {
					t.Errorf("unexpected mirrored path: %s", req.URL.Path)
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("[]")), Header: http.Header{"Content-Type": {content}}}, nil
			})
			transport := mirrorTransport{origin: handler, mirror: &http.Client{Transport: handler}}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.authorization {
				req.Header.Set("Authorization", "Bearer test")
			}
			resp, err := transport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !reflect.DeepEqual(hosts, tc.want) {
				t.Fatalf("status=%d hosts=%v, want 200 and %v", resp.StatusCode, hosts, tc.want)
			}
		})
	}
}
