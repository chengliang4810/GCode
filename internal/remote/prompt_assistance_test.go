package remote

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
)

type promptAssistanceFixture struct {
	contracts.Service
	stopped chan struct{}
}

func (f promptAssistanceFixture) AssistPrompt(ctx context.Context, in contracts.PromptAssistanceRequest, progress func(string) error) (contracts.PromptAssistanceResult, error) {
	if in.Draft == "failure" {
		return contracts.PromptAssistanceResult{}, errors.New("upstream unavailable")
	}
	if in.Draft == "cancel" {
		defer close(f.stopped)
	}
	if progress != nil {
		for _, text := range []string{"draft one", "", "另", "另一稿"} {
			if err := progress(text); err != nil {
				return contracts.PromptAssistanceResult{}, err
			}
		}
	}
	if in.Draft == "cancel" {
		<-ctx.Done()
		return contracts.PromptAssistanceResult{}, ctx.Err()
	}
	return contracts.PromptAssistanceResult{Text: "另一稿"}, nil
}

func TestRemotePromptAssistanceStreamsResetsAndRequiresControl(t *testing.T) {
	for _, scope := range []Scope{ScopeControl, ScopeRead} {
		t.Run(string(scope), func(t *testing.T) {
			devices, token := testPairedDevices(t, scope)
			f := promptAssistanceFixture{stopped: make(chan struct{})}
			handler, err := (Server{Core: f, Devices: devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			host := httptest.NewServer(handler)
			defer host.Close()
			c, err := NewClient(host.URL, token)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			in := contracts.PromptAssistanceRequest{Kind: contracts.OptimizeDraft, Draft: "source"}
			var frames []string
			out, err := c.AssistPrompt(t.Context(), in, func(s string) error { frames = append(frames, s); return nil })
			if scope == ScopeRead {
				if err == nil || len(frames) > 0 {
					t.Fatal("read-only credentials reached the generator")
				}
				return
			}
			if err != nil || out.Text != "另一稿" || !slices.Equal(frames, []string{"draft one", "", "另", "另一稿"}) {
				t.Fatalf("result=%+v, stream=%v, err=%v", out, frames, err)
			}
			in.Draft = "failure"
			if _, err = c.AssistPrompt(t.Context(), in, nil); err == nil || err.Error() != "upstream unavailable" {
				t.Fatalf("expected model failure, got %v", err)
			}
			in.Draft = "cancel"
			stop := errors.New("user canceled")
			out, err = c.AssistPrompt(t.Context(), in, func(s string) error { return stop })
			if !errors.Is(err, stop) || out.Text != "" {
				t.Fatalf("canceled stream: %+v, %v", out, err)
			}
			select {
			case <-f.stopped:
			case <-time.After(3 * time.Second):
				t.Fatal("closing the client stream didn't cancel the host request")
			}
		})
	}
}
