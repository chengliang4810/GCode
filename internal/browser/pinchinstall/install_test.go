package pinchinstall

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	payload = "complete release payload"
	cdnURL  = "https://release-assets.githubusercontent.com/github-production-release-asset/1158432527/abc-123"
)

func testAsset() asset {
	return asset{"pinchtab-test", int64(len(payload)), fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))}
}

func TestEnsureHonorsExplicitErrorsAndInstallsOnlyWhenMissing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", "")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, path := range []string{"relative", filepath.Join(dir, executableName())} {
		t.Setenv("GCODE_PINCHTAB", path)
		_, want := Locate(dir)
		got, err := Ensure(ctx, dir)
		if got != "" || err == nil || want == nil || err.Error() != want.Error() ||
			!strings.Contains(err.Error(), "GCODE_PINCHTAB") {
			t.Fatalf("explicit path %q: got %q, %v, want %v", path, got, err, want)
		}
	}
	t.Setenv("GCODE_PINCHTAB", "")
	if path, err := Ensure(ctx, dir); path != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled installation: %q, %v", path, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected files: %v, %v", entries, err)
	}
}

// Like githubaccess's transport tests, keep the real request URL and TLS
// validation but dial only the local server, including on redirects.
func localRelease(t *testing.T, handler http.HandlerFunc) *http.Transport {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	address := s.Listener.Addr().String()
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	tr := s.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig.ServerName = host
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	t.Cleanup(tr.CloseIdleConnections)
	return tr
}

func TestInstallRepairsOnlyAfterVerification(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("GCODE_PINCHTAB", "unrelated")
	root, err := openCache(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	name := executableName()
	if err := root.WriteFile(name, []byte("damaged"), 0700); err != nil {
		t.Fatal(err)
	}
	tr := localRelease(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("expected a raw GET request")
		}
		switch "https://" + r.Host + r.URL.Path {
		case releaseURL + "pinchtab-test":
			http.Redirect(w, r, cdnURL+"?signed=1", http.StatusFound)
		case cdnURL:
			io.WriteString(w, payload[:5])
			w.(http.Flusher).Flush()
			if old, err := root.ReadFile(name); err != nil || string(old) != "damaged" {
				t.Errorf("partial content published: %q, %v", old, err)
			}
			io.WriteString(w, payload[5:])
		default:
			t.Error("unexpected download endpoint")
			w.WriteHeader(http.StatusNotFound)
		}
	})
	path, err := testAsset().install(t.Context(), dir, tr)
	if err != nil || path != filepath.Join(dir, cacheDir(), name) {
		t.Fatalf("install: %q, %v", path, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != payload {
		t.Fatalf("unexpected content: %q, %v", data, err)
	}
	if st, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0700) {
		t.Fatalf("unexpected permissions: %v, %v", st, err)
	}
	if os.Getenv("PATH") != dir || os.Getenv("GCODE_PINCHTAB") != "unrelated" {
		t.Fatal("install changed process environment")
	}
	assertCache(t, dir, licenseName, name)
	data, err := root.ReadFile(licenseName)
	const digest = "8e526b04f1f02203eebfd55aead0657a7ae87e0591cf8a44fbee19441aa0f116"
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		t.Fatalf("installed license differs from upstream %s: %v", Version, err)
	}
	if st, err := root.Stat(licenseName); err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0600) {
		t.Fatalf("unexpected license permissions: %v, %v", st, err)
	}
}

func TestCachedInstallRepairsLicenseOffline(t *testing.T) {
	dir := t.TempDir()
	root, err := openCache(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile(executableName(), []byte(payload), 0700); err != nil {
		t.Fatal(err)
	}
	tr := localRelease(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("re-downloaded a valid binary")
		w.WriteHeader(http.StatusConflict)
	})
	for _, previous := range []string{"", strings.Repeat("x", len(license))} {
		if previous != "" {
			if err := root.WriteFile(licenseName, []byte(previous), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := testAsset().install(t.Context(), dir, tr); err != nil {
			t.Fatal(err)
		}
		if data, err := root.ReadFile(licenseName); err != nil || string(data) != license {
			t.Fatalf("license not restored: %v", err)
		}
		assertCache(t, dir, licenseName, executableName())
	}
}

func TestLicenseFailurePreventsPublishingBinary(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, cacheDir(), licenseName), 0700); err != nil {
		t.Fatal(err)
	}
	tr := localRelease(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, payload)
	})
	if got, err := testAsset().install(t.Context(), dir, tr); got != "" || err == nil {
		t.Fatalf("published without license: %q, %v", got, err)
	}
	assertCache(t, dir, licenseName)
}

func TestInstallRefusesInvalidResponse(t *testing.T) {
	for _, tc := range []struct {
		name string
		send http.HandlerFunc
	}{
		{"status", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, payload)
		}},
		{"checksum", func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, strings.Repeat("0", len(payload)))
		}},
		{"wrong length", func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, payload[:5])
		}},
		{"chunked oversized", func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			io.WriteString(w, payload+"more")
		}},
		{"truncated", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			io.WriteString(w, payload[:5])
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tr := localRelease(t, tc.send)
			if got, err := testAsset().install(t.Context(), dir, tr); err == nil || got != "" {
				t.Fatalf("unexpected result: %q, %v", got, err)
			}
			assertCache(t, dir)
		})
	}
}

func TestInstallRejectsRedirectBeforeFollowing(t *testing.T) {
	for _, target := range []string{
		"http" + strings.TrimPrefix(cdnURL, "https"),
		"https://other.invalid/file",
		strings.Replace(cdnURL, ".com/", ".com.evil.invalid/", 1),
		strings.Replace(cdnURL, ".com/", ".com:8443/", 1),
		strings.Replace(cdnURL, "//", "//login@", 1),
		strings.Replace(cdnURL, "1158432527", "000", 1),
		cdnURL + "#fragment", cdnURL + "/../other", cdnURL + "%2fother", "/other",
	} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			tr := localRelease(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Host != "github.com" || r.URL.Path != "/pinchtab/pinchtab/releases/download/"+Version+"/pinchtab-test" {
					t.Error("followed rejected redirect")
				}
				w.Header().Set("Location", target)
				w.WriteHeader(http.StatusTemporaryRedirect)
			})
			if _, err := testAsset().install(t.Context(), dir, tr); err == nil ||
				!strings.Contains(err.Error(), "unexpected pinchtab download redirect") {
				t.Fatalf("unexpected redirect result: %v", err)
			}
			assertCache(t, dir)
		})
	}
}

func TestCancelInstallPreservesExistingFile(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := Install(canceled, dir); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("canceled install wrote to store: %v, %v", entries, err)
	}
	cache, err := openCache(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	name := executableName()
	if err := cache.WriteFile(name, []byte("damaged"), 0700); err != nil {
		t.Fatal(err)
	}
	tr := localRelease(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, payload[:5])
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	})
	if p, err := testAsset().install(ctx, dir, tr); p != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %q, %v", p, err)
	}
	if data, err := cache.ReadFile(name); err != nil || string(data) != "damaged" {
		t.Fatalf("original lost: %q, %v", data, err)
	}
	assertCache(t, dir, name)
}

func assertCache(t *testing.T, directory string, want ...string) {
	t.Helper()
	items, err := os.ReadDir(filepath.Join(directory, cacheDir()))
	if err != nil || len(items) != len(want) {
		t.Fatalf("unexpected cache contents: %v, %v", items, err)
	}
	for i, entry := range items {
		if entry.Name() != want[i] {
			t.Fatalf("cache entry %q, want %q", entry.Name(), want[i])
		}
	}
}
