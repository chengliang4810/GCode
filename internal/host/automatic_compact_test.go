package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestAutoCompactPreservesLatestInputAndRetriesOverflowOnce(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Messages, model.Responses} {
		for _, mode := range []string{"predict", "overflow", "twice", "summary-failed"} {
			t.Run(fmt.Sprintf("%s/%s", protocol, mode), func(t *testing.T) {
				var attempts, summaries atomic.Int32
				var first atomic.Value
				checkHeader := sessionHeaderCheck(t, protocol)
				core, _ := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					checkHeader(r)
					body := subagentRequest(t, r)
					data, _ := json.Marshal(body)
					raw := string(data)
					if initial := first.Load(); initial == nil {
						first.Store(body)
					} else {
						checkCompactionPrefix(t, protocol, initial.(map[string]any), body)
					}
					if strings.Contains(raw, "Summarize this coding conversation") {
						summaries.Add(1)
						if !strings.Contains(raw, "original request") || body["tools"] == nil {
							t.Error("summary lost prior evidence or tool schemas")
						}
						if mode == "summary-failed" {
							http.Error(w, "summary unavailable", http.StatusBadRequest)
							return
						}
						goalResponse(w, protocol, "Summary result", nil, true)
						return
					}
					if !strings.Contains(raw, "latest request") {
						goalResponse(w, protocol, "previous response", nil, true)
						return
					}
					n := attempts.Add(1)
					if (mode == "overflow" && n == 1) || mode == "twice" {
						w.WriteHeader(http.StatusBadRequest)
						fmt.Fprint(w, `{"error":{"code":"context_length_exceeded","message":"context too large"}}`)
						return
					}
					if mode == "summary-failed" {
						if strings.Contains(raw, "Summary result") || !strings.Contains(raw, "original request") {
							t.Error("failed summary changed the request")
						}
					} else if !strings.Contains(raw, "Summary result") || strings.Contains(raw, "original request") {
						t.Error("retry omitted the summary or retained old messages")
					}
					goalResponse(w, protocol, "continued", nil, true)
				}))
				state, err := core.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				p := state.CustomProviders[0].Provider
				p.Models[0].ContextWindow = 65536
				saveModelCheckConfig(t, core, p)
				sendGoal(t, core, "original request")
				state = waitSubagentState(t, core, runsFinished)
				id := state.Sessions[0].ID
				defer pinSessionView(t, core, id)()
				if mode == "predict" || mode == "summary-failed" {
					core.mu.Lock()
					m := model.Message{Role: "assistant", Text: strings.Repeat("long previous result ", 11000)}
					core.journal.Transcripts[id].History = append(core.journal.Transcripts[id].History, m)
					core.journal.Transcripts[id].Context = append(core.journal.Transcripts[id].Context, m)
					core.mu.Unlock()
				}
				if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: id, Text: "latest request"}); err != nil {
					t.Fatal(err)
				}
				state = waitSubagentState(t, core, runsFinished, id)
				expected := int32(1)
				if mode == "overflow" || mode == "twice" {
					expected++
				}
				core.mu.Lock()
				h, c := model.CloneMessages(core.journal.Transcripts[id].History), model.CloneMessages(core.journal.Transcripts[id].Context)
				core.mu.Unlock()
				if attempts.Load() != expected || summaries.Load() != 1 || len(c) == 0 || c[0].Summary != (mode != "summary-failed") || len(h) == 0 || h[0].Summary || !slices.ContainsFunc(h, func(m model.Message) bool { return strings.Contains(m.Text, "original request") }) {
					t.Fatalf("attempts=%d summaries=%d context=%d history=%d run=%+v", attempts.Load(), summaries.Load(), len(c), len(h), state.Runs[len(state.Runs)-1])
				}
				if (state.Runs[len(state.Runs)-1].Status == "failed") != (mode == "twice") {
					t.Fatalf("unexpected result %+v", state.Runs)
				}
			})
		}
	}
}
