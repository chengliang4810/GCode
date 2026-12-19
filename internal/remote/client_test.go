package remote

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type pairingTokenTransport struct {
	pairStarted chan struct{}
	releasePair chan struct{}
	startedOnce sync.Once
	mu          sync.Mutex
	authority   string
}

func (t *pairingTokenTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Path == "/v1/pair" {
		t.startedOnce.Do(func() { close(t.pairStarted) })
		<-t.releasePair
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"device":{"id":"dev_pair"},"token":"pair-token-012345678901234567890"}`)),
			Request:    request,
		}, nil
	}
	t.mu.Lock()
	t.authority = request.Header.Get("Authorization")
	t.mu.Unlock()
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
		Request:    request,
	}, nil
}

func TestPairAndTokenReadsAreConcurrentSafe(t *testing.T) {
	client, err := NewPairingClient("http://127.0.0.1:27655")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	transport := &pairingTokenTransport{
		pairStarted: make(chan struct{}),
		releasePair: make(chan struct{}),
	}
	client.http.Transport = transport
	pairResult := make(chan error, 1)
	go func() {
		_, err := client.Pair(context.Background(), "PAIRCODE", "phone")
		pairResult <- err
	}()
	<-transport.pairStarted

	const readers = 8
	startReaders := make(chan struct{})
	readersReady := make(chan struct{}, readers)
	stopReaders := make(chan struct{})
	var waiting sync.WaitGroup
	for range readers {
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			readersReady <- struct{}{}
			<-startReaders
			for {
				select {
				case <-stopReaders:
					return
				default:
					_ = client.DeviceToken()
				}
			}
		}()
	}
	for range readers {
		<-readersReady
	}
	close(startReaders)
	close(transport.releasePair)
	if err := <-pairResult; err != nil {
		t.Fatal(err)
	}
	close(stopReaders)
	waiting.Wait()

	const wantToken = "pair-token-012345678901234567890"
	if got := client.DeviceToken(); got != wantToken {
		t.Fatalf("paired token = %q, want %q", got, wantToken)
	}
	if err := client.CheckHealth(context.Background()); err != nil {
		t.Fatal(err)
	}
	transport.mu.Lock()
	authority := transport.authority
	transport.mu.Unlock()
	if authority != "Bearer "+wantToken {
		t.Fatalf("request authorization = %q, want paired token", authority)
	}
}

func TestClientRejectsPlaintextRemoteHosts(t *testing.T) {
	t.Parallel()
	token := strings.Repeat("x", 24)
	if _, err := NewClient("http://host.example:27655", token); err == nil {
		t.Fatal("plaintext remote host accepted")
	}
	if _, err := NewClient("http://127.0.0.1:27655", token); err != nil {
		t.Fatalf("loopback plaintext host rejected: %v", err)
	}
	if _, err := NewClient("https://host.example:27655", strings.Repeat("x", 8)); err == nil {
		t.Fatal("short token accepted")
	}
}

func TestReconnectBackoffIsBoundedAndResets(t *testing.T) {
	t.Parallel()
	var backoff reconnectBackoff
	if got := backoff.next(); got != 250*time.Millisecond {
		t.Fatalf("first retry = %v", got)
	}
	ceiling := time.Second / 2
	for range 100 {
		delay := backoff.next()
		if delay < ceiling/2 || delay > ceiling {
			t.Fatalf("retry %v outside [%v, %v]", delay, ceiling/2, ceiling)
		}
		ceiling = min(ceiling*2, 30*time.Second)
	}
	backoff.reset()
	if got := backoff.next(); got != 250*time.Millisecond {
		t.Fatalf("first retry after recovery = %v", got)
	}
}

func TestReconnectWaitStopsOnCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan bool, 1)
		go func() { done <- waitReconnect(ctx, make(chan struct{}), 30*time.Second) }()
		synctest.Wait()
		started := time.Now()
		cancel()
		if <-done {
			t.Fatal("canceled reconnect wait reported timer completion")
		}
		if time.Since(started) != 0 {
			t.Fatal("cancellation waited for the retry timer")
		}
	})
}

func TestSubscriptionStaysOfflineUntilRetryDeliversAnEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, err := NewClient("https://fixture.invalid", strings.Repeat("x", 24))
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		const snapshot = "id: host:7\ndata: {\"kind\":\"snapshot\",\"snapshot\":{\"revision\":1}}\n\n"
		var attempts int
		client.http.Transport = subscriptionTransport(func(request *http.Request) (*http.Response, error) {
			attempts++
			if attempts > 1 && request.Header.Get("Last-Event-ID") != "host:7" {
				t.Errorf("retry %d did not keep the last complete event", attempts)
			}
			var body io.ReadCloser
			switch attempts {
			case 1:
				body = io.NopCloser(strings.NewReader(snapshot))
			case 2, 3:
				// HTTP opens successfully, then the response drops midway through the next frame.
				body = io.NopCloser(strings.NewReader("id: host:8\ndata: {\"kind\":\"snapshot\",\"snapshot\":"))
			default:
				body = &subscriptionBody{ctx: request.Context(), reader: strings.NewReader(snapshot)}
			}
			return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
		})
		events, err := client.Subscribe(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"snapshot", "connection.disconnected", "connection.connected", "snapshot"} {
			select {
			case event := <-events:
				if string(event.Kind) != kind {
					t.Fatalf("event kind = %q, want %q", event.Kind, kind)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("timed out waiting for %q", kind)
			}
		}
		synctest.Wait()
		if attempts != 4 {
			t.Fatalf("recovery attempts = %d, want 4", attempts)
		}
	})
}

func TestSubscriptionBackoffRecoversAndClientCloseCancels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, err := NewClient("https://fixture.invalid", strings.Repeat("x", 24))
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		var attempts []time.Time
		client.http.Transport = subscriptionTransport(func(request *http.Request) (*http.Response, error) {
			attempts = append(attempts, time.Now())
			if len(attempts) == 2 || len(attempts) == 3 {
				return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("unavailable"))}, nil
			}
			fixture := `data: {"kind":"snapshot","snapshot":{"revision":1}}` + "\n\n"
			var body io.ReadCloser = io.NopCloser(strings.NewReader(fixture))
			if len(attempts) > 1 {
				body = &subscriptionBody{ctx: request.Context(), reader: strings.NewReader(fixture)}
			}
			return &http.Response{StatusCode: 200, Body: body}, nil
		})
		events, err := client.Subscribe(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"snapshot", "connection.disconnected", "connection.connected", "snapshot"} {
			if event := <-events; string(event.Kind) != kind {
				t.Fatalf("event kind = %q, want %q", event.Kind, kind)
			}
		}
		if len(attempts) != 4 {
			t.Fatalf("recovery attempts = %d", len(attempts))
		}
		for index, bounds := range [][2]time.Duration{
			{250 * time.Millisecond, 250 * time.Millisecond}, {250 * time.Millisecond, 500 * time.Millisecond}, {500 * time.Millisecond, time.Second},
		} {
			elapsed := attempts[index+1].Sub(attempts[index])
			if elapsed < bounds[0] || elapsed > bounds[1] {
				t.Fatalf("retry interval %d = %v, want %v", index, elapsed, bounds)
			}
		}
		// No caller cancellation: Client.Close owns cancellation of its stream.
		_ = client.Close()
		for range events {
		}
		time.Sleep(time.Minute)
		if len(attempts) != 4 {
			t.Fatal("closed client continued reconnecting")
		}
	})
}

type subscriptionTransport func(*http.Request) (*http.Response, error)

func (transport subscriptionTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

type subscriptionBody struct {
	ctx    context.Context
	reader *strings.Reader
}

func (body *subscriptionBody) Read(data []byte) (int, error) {
	if body.reader.Len() > 0 {
		return body.reader.Read(data)
	}
	<-body.ctx.Done()
	return 0, body.ctx.Err()
}

func (*subscriptionBody) Close() error { return nil }
