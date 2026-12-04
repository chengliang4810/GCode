package githubaccess

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Download retries a public download when consume cannot read or validate its
// complete response. consume owns its output, but Download closes the body.
func Download(ctx context.Context, address string, consume func(*http.Response) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	if !publicDownload(req) {
		return errors.New("unsupported GitHub download URL")
	}
	return download(req, sharedTransport.mirror, &http.Client{
		Transport: sharedTransport.origin, CheckRedirect: sharedTransport.mirror.CheckRedirect,
	}, consume)
}

func download(req *http.Request, mirror, origin *http.Client, consume func(*http.Response) error) error {
	var failures []error
	for _, address := range append(mirrorURLs(req.URL), req.URL.String()) {
		if err := req.Context().Err(); err != nil {
			return err
		}
		client, wait := mirror, 4*time.Second
		if address == req.URL.String() {
			client, wait = origin, 20*time.Second
		}
		if err := downloadAttempt(req.Context(), client, address, req.URL, wait, consume); err != nil {
			failures = append(failures, err)
		} else {
			return nil
		}
	}
	return errors.Join(failures...)
}

func downloadAttempt(ctx context.Context, client *http.Client, address string, original *url.URL, wait time.Duration, consume func(*http.Response) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	timer := time.AfterFunc(wait, cancel)
	resp, err := client.Do(req)
	timer.Stop()
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d", req.URL.Host, resp.StatusCode)
	}
	if !usable(resp, original) {
		return fmt.Errorf("%s returned an unexpected content type", req.URL.Host)
	}
	resp.Body = idleDownloadBody{ReadCloser: resp.Body, cancel: cancel}
	return consume(resp)
}

type idleDownloadBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b idleDownloadBody) Read(p []byte) (int, error) {
	timer := time.AfterFunc(30*time.Second, b.cancel)
	defer timer.Stop()
	return b.ReadCloser.Read(p)
}
