package githubaccess

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestDownloadRetriesAfterReadAndValidationFailures(t *testing.T) {
	const address = "https://github.com/example/app/releases/download/v1.0.0/app.apk"
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	var hosts []string
	var closed int
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		host := req.URL.Host
		hosts = append(hosts, host)
		var reader io.Reader = strings.NewReader("broken package")
		status := http.StatusOK
		switch host {
		case "gh-proxy.com":
			reader = truncatedDownload{}
		case "ghfast.top":
		case "github.com":
			reader = strings.NewReader("verified package")
		default:
			status = http.StatusForbidden
		}
		return &http.Response{StatusCode: status, Body: trackedBody{reader, func() { closed++ }}}, nil
	})}
	err = download(req, client, client, func(resp *http.Response) error {
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			return err
		}
		if string(b) != "verified package" {
			return errors.New("unexpected package")
		}
		return nil
	})
	want := []string{"gh-proxy.com", "ghfast.top", "down.clashparty.org", "download.mihomo.party", "github.com"}
	if err != nil || !reflect.DeepEqual(hosts, want) || closed != len(want) {
		t.Fatalf("attempts = %v, closed = %d, error = %v", hosts, closed, err)
	}
}

type trackedBody struct {
	io.Reader
	close func()
}

func (b trackedBody) Close() error { b.close(); return nil }

type truncatedDownload struct{}

func (truncatedDownload) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
