package hostkit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/remote"
	"gcode/internal/session/store"
	"gcode/internal/storage"
)

// Pace compressed SSE payloads, excluding HTTP headers and TLS overhead.
type pacedEvents struct {
	http.ResponseWriter
	start time.Time
	sent  atomic.Int64
	paced int64
}

func (w *pacedEvents) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *pacedEvents) pace(n int64) {
	if w.start.IsZero() {
		w.start = time.Now()
	}
	time.Sleep(time.Until(w.start.Add(time.Duration(n) * time.Second / (64 << 10))))
	w.paced = n
}
func (w *pacedEvents) Write(p []byte) (int, error) {
	if n := w.sent.Load() + int64(len(p)); n-w.paced >= 8192 {
		w.pace(n)
	}
	n, err := w.ResponseWriter.Write(p)
	w.sent.Add(int64(n))
	return n, err
}
func (w *pacedEvents) Flush() {
	w.pace(w.sent.Load())
	w.ResponseWriter.(http.Flusher).Flush()
}

// Run with -benchtime=3x. Only time disconnect through the restored mobile view.
func BenchmarkUnchangedReconnect(b *testing.B) {
	for _, count := range []int{20, 2048} {
		b.Run(fmt.Sprintf("messages=%d", count), func(b *testing.B) {
			check := func(err error) {
				b.Helper()
				if err != nil {
					b.Fatal(err)
				}
			}
			disk, err := storage.Open(storage.Options{Home: b.TempDir()})
			check(err)
			state := contracts.Snapshot{Messages: map[string][]contracts.Message{}}
			repo := store.New(disk, &state)
			s, err := repo.Create(contracts.CreateSession{Name: "wire session 000000"}, "")
			check(err)
			rng := rand.New(rand.NewSource(41))
			var last string
			for i := 0; i < count; i++ {
				var text strings.Builder
				for j := 0; j < 12; j++ {
					fmt.Fprintf(&text, "task %06d stage %d: inspect internal/host/session_%04d.go line %d, elapsed=%dms.\n", i, j, rng.Intn(10000), rng.Intn(2048), rng.Intn(999))
				}
				last = text.String()
				repo.RecordInput(contracts.SendMessage{SessionID: s.ID, Text: last}, model.Message{Role: "user", Text: last, UserInput: true})
			}
			check(repo.Commit(s.ID))
			core, err := host.Open(host.Options{Storage: disk})
			check(err)
			defer core.Close()
			devices, err := remote.OpenDevices(b.TempDir())
			check(err)
			code, _, err := devices.BootstrapCode()
			check(err)
			handler, err := (remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: "probe", Name: "GCode", TLS: true}}).Handler()
			check(err)
			var stream atomic.Pointer[pacedEvents]
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/events" {
					meter := &pacedEvents{ResponseWriter: w}
					if stream.Swap(meter) != nil && r.Header.Get("Last-Event-ID") == "" {
						b.Error("missing cursor")
					}
					w = meter
				}
				time.Sleep(100 * time.Millisecond)
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()
			pin := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
			pair, err := Connect(server.URL+"#sha256="+hex.EncodeToString(pin[:]), code, "", "iPhone", "")
			check(err)
			saved := pair.Credential()
			pair.Close()
			client, err := Connect("", "", "", "iPhone", saved)
			check(err)
			defer client.Close()
			version := client.Watch(s.ID)
			verify := func(raw string, offline bool) {
				var v view
				check(json.Unmarshal([]byte(raw), &v))
				if v.Error != "" || v.Offline != offline || len(v.Sessions) != 1 || len(v.Messages) != count || v.Messages[count-1].Text != last {
					b.Fatalf("invalid mobile frame: offline=%v messages=%d error=%q", v.Offline, len(v.Messages), v.Error)
				}
			}
			verify(client.Next(version), false)
			var total int64
			for b.Loop() {
				before := stream.Load()
				server.CloseClientConnections()
				verify(client.Next(version), true)
				raw := client.Next(version)
				b.StopTimer()
				verify(raw, false)
				if stream.Load() == before {
					b.Fatal("missing reconnect")
				}
				total += stream.Load().sent.Load()
				b.StartTimer()
			}
			b.ReportMetric(float64(total)/float64(b.N), "SSE-B/op")
		})
	}
}
