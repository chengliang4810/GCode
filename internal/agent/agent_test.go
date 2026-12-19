package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"gcode/internal/model"
)

func TestInterruptedStepRecoveryIsBoundedAndCancelable(t *testing.T) {
	for _, cancelOnRetry := range []bool{false, true} {
		name := "retry limit"
		if cancelOnRetry {
			name = "cancel during recovery"
		}
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"unfinished\"}}]}\n\n")
			}))
			defer server.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			recorded, retries := 0, 0
			provider := model.Provider{
				ID: "p", Name: "P", Protocol: model.Chat, BaseURL: server.URL,
				Models: []model.Model{{ID: "m"}},
			}
			gateway, err := newAgentTestClient().Bind(provider, provider.Models[0])
			if err != nil {
				t.Fatal(err)
			}
			err = Run(ctx, Options{
				Model:  gateway,
				Record: func(model.Message) error { recorded++; return nil },
				Emit: func(event Event) error {
					if event.Kind == "message.retry" {
						retries++
						if cancelOnRetry {
							cancel()
						}
					}
					return nil
				},
			})
			if recorded != 0 {
				t.Fatal("incomplete response was recorded")
			}
			if cancelOnRetry {
				if !errors.Is(err, context.Canceled) || requests.Load() != 1 || retries != 1 {
					t.Fatalf("cancellation restarted the model: %v, requests=%d, retries=%d", err, requests.Load(), retries)
				}
			} else if !errors.Is(err, model.ErrStreamInterrupted) || requests.Load() != model.DefaultMaxRetries+1 || retries != model.DefaultMaxRetries {
				t.Fatalf("retry limit was not honored: %v, requests=%d, retries=%d", err, requests.Load(), retries)
			}
		})
	}
}

type testModel struct {
	stream func(model.Request) (model.Result, error)
}

func (m testModel) Stream(_ context.Context, request model.Request, _ func(model.Delta) error) (model.Result, error) {
	return m.stream(request)
}
