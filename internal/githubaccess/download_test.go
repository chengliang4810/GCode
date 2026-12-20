package githubaccess

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"testing"
)

func TestDownloadRetriesAfterReadAndValidationFailures(t *testing.T) {
	const address = "https://github.com/example/app/releases/download/v1.0.0/app.apk"
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	client, hosts := mirrorServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "gh-proxy.com":
			w.Header().Set("Content-Length", "64")
			_, _ = io.WriteString(w, "partial")
		case "ghfast.top":
			_, _ = io.WriteString(w, "broken package")
		case "github.com":
			_, _ = io.WriteString(w, "verified package")
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	})
	var truncated, invalid, complete bool
	err = download(req, client, client, func(resp *http.Response) error {
		b, err := io.ReadAll(resp.Body)
		if errors.Is(err, io.ErrUnexpectedEOF) {
			truncated = true
		}
		if err != nil {
			return err
		}
		if string(b) != "verified package" {
			invalid = true
			return errors.New("unexpected package")
		}
		complete = true
		return nil
	})
	want := []string{"gh-proxy.com", "ghfast.top", "down.clashparty.org", "download.mihomo.party", "github.com"}
	if err != nil || !slices.Equal(hosts(), want) || !truncated || !invalid || !complete {
		t.Fatalf("hosts=%v truncated=%t invalid=%t complete=%t err=%v", hosts(), truncated, invalid, complete, err)
	}
}
