package modelcatalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gcode/internal/appinfo"
)

const fixture = `{"alpha":{"api":"https://alpha.example/v1","models":{"shared":{"id":"shared","limit":{"context":32000,"output":4000},"modalities":{"input":["text","image"]},"reasoning_options":[{"type":"effort","values":["high","low"]}]}}},"beta":{"api":"https://beta.example/v1","models":{"shared":{"id":"shared","limit":{"context":64000,"output":8000},"modalities":{"input":["text"]}}}}}`

func fixtureCache(t *testing.T, source string) *Cache {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "models-dev.json"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	cache, err := Open(Options{Directory: dir, URL: source})
	if err != nil {
		t.Fatal(err)
	}
	return cache
}

func TestOpenRecoversDamagedCacheAndRefreshState(t *testing.T) {
	var diagnostics bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&diagnostics, nil)))
	defer slog.SetDefault(previousLogger)
	for _, test := range []struct {
		name, catalog, state string
		seed                 bool
	}{
		{"trailing JSON", fixture + ` {}`, `{}`, true},
		{"trailing garbage", fixture + ` invalid`, `{}`, true},
		{"truncated catalog", `{"broken"`, `{"etag":"stale","checkedAt":"2099-01-01T00:00:00Z"}`, true},
		{"zero-byte catalog", "", `{"etag":"stale","checkedAt":"2099-01-01T00:00:00Z"}`, true},
		{"empty catalog", `{}`, `{}`, true},
		{"invalid model", `{"p":{"models":{"m":{"id":""}}}}`, `{}`, true},
		{"damaged state", fixture, `{"checkedAt":`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			diagnostics.Reset()
			dir := t.TempDir()
			path := filepath.Join(dir, "models-dev.json")
			if err := os.WriteFile(path, []byte(test.catalog), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "models-dev-state.json"), []byte(test.state), 0600); err != nil {
				t.Fatal(err)
			}
			cache, err := Open(Options{Directory: dir, URL: "http://127.0.0.1:1"})
			if err != nil {
				t.Fatalf("recover local cache: %v", err)
			}
			if !strings.Contains(diagnostics.String(), "level=WARN") || !strings.Contains(diagnostics.String(), dir) {
				t.Fatalf("cache recovery was not diagnosed: %s", &diagnostics)
			}
			query := Query{ID: "shared"}
			if test.seed {
				query.ID = "deepseek-v4-pro"
			}
			result, err := cache.Lookup(t.Context(), query)
			if err != nil || !result.Found {
				t.Fatalf("recovered lookup = %+v, %v", result, err)
			}
			if !cache.state.CheckedAt.IsZero() || cache.state.ETag != "" || cache.state.LastModified != "" {
				t.Fatalf("recovery reused stale refresh validators: %+v", cache.state)
			}
			payload, err := os.ReadFile(path)
			if err != nil || !json.Valid(payload) || !test.seed && string(payload) != fixture {
				t.Fatalf("recovered catalog changed valid data or retained corruption: %v", err)
			}
			diagnostics.Reset()
			reopened, err := Open(Options{Directory: dir})
			if err != nil || !reopened.state.CheckedAt.IsZero() {
				t.Fatalf("recovery was not persisted: %v", err)
			}
			if diagnostics.Len() != 0 {
				t.Fatalf("healthy restart repeated a recovery warning: %s", &diagnostics)
			}
		})
	}
}

func TestOpenDoesNotReplaceUnreadableCacheFiles(t *testing.T) {
	for _, name := range []string{"models-dev.json", "models-dev-state.json"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if name != "models-dev.json" {
				if err := os.WriteFile(filepath.Join(dir, "models-dev.json"), []byte(fixture), 0600); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(dir, name)
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			if _, err := Open(Options{Directory: dir}); err == nil {
				t.Fatal("unreadable cache path was silently replaced")
			}
			if info, err := os.Stat(path); err != nil || !info.IsDir() {
				t.Fatal("unreadable cache path was changed")
			}
		})
	}
}

func TestLookupUsesLocalFileAndSelectsStableFirstMatch(t *testing.T) {
	var requests atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	defer host.Close()
	cache := fixtureCache(t, host.URL)
	for _, test := range []struct {
		name, id, base string
		found          bool
		context        int
	}{
		{"provider endpoint", "shared", "https://alpha.example/custom/v1", true, 32000},
		{"qualified id", "beta/shared", "", true, 64000},
		{"full id wins over fallback with matching host", "beta/shared", "https://alpha.example/v1", true, 64000},
		{"unknown prefix", "gateway/shared", "", true, 32000},
		{"prefix and suffix use matching host", "gateway/shared:free", "https://beta.example/v1", true, 64000},
		{"nested prefix and multiple suffixes", "gateway/vendor/shared:trial:fast", "", true, 32000},
		{"suffix only", "shared:free", "", true, 32000},
		{"empty fallback", "gateway/:free", "", false, 0},
		{"unknown fallback", "gateway/unknown:free", "", false, 0},
		{"multiple matches choose first", "shared", "", true, 32000},
		{"unknown", "not-a-model", "", false, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := cache.Lookup(context.Background(), Query{ID: test.id, BaseURL: test.base})
			if err != nil || result.Found != test.found || result.ContextWindow != test.context {
				t.Fatalf("lookup=%+v error=%v", result, err)
			}
		})
	}
	for range 20 {
		result, err := cache.Lookup(context.Background(), Query{ID: "shared"})
		if err != nil || result.Provider != "alpha" || result.ContextWindow != 32000 {
			t.Fatalf("first candidate changed across lookups: %+v %v", result, err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("local lookup made an external request")
	}
}

func TestRefreshKeepsGoodFileAndPersistsThreeHourSchedule(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusOK)
	var requests atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if status.Load() == http.StatusNotModified {
			if r.Header.Get("If-None-Match") != `"catalog-1"` {
				t.Error("conditional validator was not reused")
			}
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"catalog-1"`)
		w.WriteHeader(int(status.Load()))
		if status.Load() == http.StatusOK {
			_, _ = w.Write([]byte(fixture))
		}
	}))
	defer host.Close()
	cache := fixtureCache(t, host.URL)
	for _, test := range []struct {
		name   string
		status int
		fail   bool
	}{
		{"valid response", 200, false},
		{"HTTP failure", 503, true},
		{"not modified", 304, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			status.Store(int32(test.status))
			before, _ := os.ReadFile(cache.path)
			err := cache.Refresh(context.Background())
			if (err != nil) != test.fail {
				t.Fatalf("refresh error=%v", err)
			}
			after, readErr := os.ReadFile(cache.path)
			if test.status == http.StatusOK && !bytes.Equal(after, []byte(fixture)) {
				t.Fatal("validated source JSON was reencoded instead of written directly")
			}
			if readErr != nil || !json.Valid(after) || test.fail && string(before) != string(after) {
				t.Fatal("failed refresh damaged the local file")
			}
			reopened, err := Open(Options{Directory: filepath.Dir(cache.path), URL: host.URL})
			if err != nil || time.Until(reopened.state.CheckedAt.Add(RefreshInterval)) < RefreshInterval-time.Minute {
				t.Fatalf("three-hour schedule lost on restart: %v", err)
			}
		})
	}
	if requests.Load() != 3 {
		t.Fatalf("unexpected refresh requests=%d", requests.Load())
	}
}

func TestRefreshRejectsInvalidJSONWithoutReplacingFile(t *testing.T) {
	for _, body := range []string{`{"broken"`, `{}`, `{"p":{"models":{"m":{"id":"m","limit":{"context":-1}}}}}`} {
		t.Run(body, func(t *testing.T) {
			host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
			defer host.Close()
			cache := fixtureCache(t, host.URL)
			before, _ := os.ReadFile(cache.path)
			if err := cache.Refresh(context.Background()); err == nil {
				t.Fatal("invalid catalog accepted")
			}
			after, _ := os.ReadFile(cache.path)
			if string(before) != string(after) {
				t.Fatal("invalid response replaced good data")
			}
		})
	}
}

func TestLookupDoesNotWaitForNetworkAndRefreshCancels(t *testing.T) {
	started := make(chan struct{})
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer host.Close()
	cache := fixtureCache(t, host.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- cache.Refresh(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh did not start")
	}
	lookupDone := make(chan error, 1)
	go func() {
		_, err := cache.Lookup(context.Background(), Query{ID: "alpha/shared"})
		lookupDone <- err
	}()
	select {
	case err := <-lookupDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("local lookup waited for the network")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled refresh succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("refresh did not stop")
	}
}

func TestBundledCatalogWorksOffline(t *testing.T) {
	dir := t.TempDir()
	cache, err := Open(Options{Directory: dir, URL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := cache.Lookup(context.Background(), Query{ID: "deepseek-v4-pro", BaseURL: "https://api.deepseek.com/v1"})
	if err != nil || !result.Found || result.ContextWindow <= 0 {
		t.Fatalf("offline seed lookup=%+v error=%v", result, err)
	}
	if _, err := os.Stat(cache.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("offline lookup should not copy the embedded JSON: %v", err)
	}
	reopened, err := Open(Options{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	if reopened.NeedsRefresh() || !reopened.state.CheckedAt.Equal(cache.state.CheckedAt) {
		t.Fatal("restart must preserve the first refresh deadline")
	}
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { cache.Run(ctx); close(stopped) }()
	stop()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("idle refresh loop did not stop")
	}
}

func TestBundledCatalogSeparatesHostRefreshAndMissingDownload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", "downloaded")
		_, _ = w.Write([]byte(fixture))
	}))
	defer server.Close()
	options := Options{Directory: t.TempDir(), URL: server.URL}
	first, err := Open(options)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Open(Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	check := func(cache *Cache, id string, want bool) {
		t.Helper()
		result, err := cache.Lookup(t.Context(), Query{ID: id})
		if err != nil || result.Found != want {
			t.Fatalf("lookup %q found=%t want=%t err=%v", id, result.Found, want, err)
		}
	}
	check(first, "deepseek-v4-pro", true)
	check(second, "deepseek-v4-pro", true)
	if err := first.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(first, "shared", true)
	check(first, "deepseek-v4-pro", false)
	check(second, "deepseek-v4-pro", true)
	check(second, "shared", false)
	reopened, err := Open(options)
	if err != nil {
		t.Fatal(err)
	}
	check(reopened, "shared", true)
	if err := os.Remove(first.path); err != nil {
		t.Fatal(err)
	}
	reopened, err = Open(options)
	if err != nil {
		t.Fatal(err)
	}
	if !reopened.NeedsRefresh() || reopened.state.ETag != "" {
		t.Fatal("a missing download reused stale HTTP validators")
	}
	check(reopened, "deepseek-v4-pro", true)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRefreshAnnouncesApplicationIdentity(t *testing.T) {
	cache := fixtureCache(t, "https://catalog.example/api.json")
	var announced string
	cache.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		announced = r.Header.Get("User-Agent")
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(fixture))}, nil
	})}
	if err := cache.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if announced != appinfo.UserAgent {
		t.Fatalf("catalog refresh announced %q, want %q", announced, appinfo.UserAgent)
	}
}

func TestRefreshLoopRequestsOnceEveryThreeHours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := fixtureCache(t, "https://catalog.example/api.json")
		cache.state.CheckedAt = time.Now()
		var requests atomic.Int32
		cache.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			requests.Add(1)
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(fixture))}, nil
		})}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go cache.Run(ctx)
		synctest.Wait()
		time.Sleep(RefreshInterval - time.Nanosecond)
		if requests.Load() != 0 {
			t.Fatal("refreshed before the three-hour deadline")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if requests.Load() != 1 {
			t.Fatalf("first deadline: requests=%d", requests.Load())
		}
		for range 10 {
			if _, err := cache.Lookup(ctx, Query{ID: "alpha/shared"}); err != nil {
				t.Fatal(err)
			}
		}
		if requests.Load() != 1 {
			t.Fatal("lookups triggered extra refreshes")
		}
		time.Sleep(RefreshInterval)
		synctest.Wait()
		if requests.Load() != 2 {
			t.Fatalf("second deadline: requests=%d", requests.Load())
		}
		cancel()
		synctest.Wait()
	})
}

func TestLookupPreservesAliasTieBreaksAndRefreshReplacement(t *testing.T) {
	cache := fixtureCache(t, "")
	for _, id := range []string{"shared", "alpha/shared"} {
		got, err := cache.Lookup(t.Context(), Query{ID: id})
		if err != nil || got.Provider != "alpha" {
			t.Fatalf("unstable candidate for %s: %+v %v", id, got, err)
		}
	}
	got, err := cache.Lookup(t.Context(), Query{ID: "shared", BaseURL: "https://beta.example/v1"})
	if err != nil || got.Provider != "beta" {
		t.Fatalf("host rank lost: %+v %v", got, err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"gamma":{"api":"https://gamma.example","models":{"new":{"id":"new","limit":{"context":12,"output":3}}}}}`)
	}))
	defer server.Close()
	cache.source = server.URL
	if err := cache.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	old, _ := cache.Lookup(t.Context(), Query{ID: "shared"})
	fresh, _ := cache.Lookup(t.Context(), Query{ID: "new"})
	if old.Found || !fresh.Found || fresh.Provider != "gamma" {
		t.Fatalf("catalog index retained stale aliases: old=%+v new=%+v", old, fresh)
	}
}
