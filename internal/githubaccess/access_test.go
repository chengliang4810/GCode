package githubaccess

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

func mirrorServer(t *testing.T, handler http.HandlerFunc) (*http.Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var hosts []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hosts = append(hosts, r.Host)
		mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	address := server.Listener.Addr().String()
	name, _, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = name
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(hosts)
	}
}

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
			client, hosts := mirrorServer(t, func(w http.ResponseWriter, req *http.Request) {
				if req.Host != "api.github.com" && req.Header.Get("Authorization") != "" {
					t.Error("credential forwarded to public download")
				}
				status, content := http.StatusBadGateway, "application/json"
				switch req.Host {
				case tc.successHost:
					status = http.StatusOK
				case "gh-proxy.com":
					status, content = http.StatusOK, "text/html"
				}
				if req.Host != "api.github.com" && req.URL.Path != "/https://api.github.com/repos/example/app/releases" {
					t.Errorf("unexpected mirrored path: %s", req.URL.Path)
				}
				w.Header().Set("Content-Type", content)
				w.WriteHeader(status)
				_, _ = w.Write([]byte("[]"))
			})
			transport := mirrorTransport{origin: client.Transport, mirror: client}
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
			if resp.StatusCode != http.StatusOK || !slices.Equal(hosts(), tc.want) {
				t.Fatalf("status=%d hosts=%v, want 200 and %v", resp.StatusCode, hosts(), tc.want)
			}
		})
	}
}
