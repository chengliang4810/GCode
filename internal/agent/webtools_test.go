package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestHTMLToTextKeepsProseDropsMarkup(t *testing.T) {
	text := htmlToText(`<html><head><title>T</title><style>body{color:red}</style></head><body><h1>Heading</h1><p>First para.</p><p>Second para.</p></body></html>`)
	for _, want := range []string{"Heading", "First para.", "Second para."} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
	if strings.Contains(text, "color:red") || strings.Contains(text, "<p>") {
		t.Fatalf("markup leaked: %q", text)
	}
}

func TestHTMLToTextDropsScriptBodies(t *testing.T) {
	text := htmlToText(`<p>before</p><script>var x = '<p>fake</p>';</script><p>after</p>`)
	if !strings.Contains(text, "before") || !strings.Contains(text, "after") {
		t.Fatalf("prose lost: %q", text)
	}
	if strings.Contains(text, "fake") {
		t.Fatalf("script body leaked: %q", text)
	}
}

func TestHTMLToTextMixedCaseHiddenBlocksKeepUnicode(t *testing.T) {
	if got := htmlToText(`<p>前文</p><ScRiPt>ignored</sCrIpT><STYLE>ignored</STYLE><p>后文</p>`); got != "前文\n\n后文" {
		t.Fatalf("got %q", got)
	}
	// Many hidden blocks must not degrade the pass into losing prose.
	many := strings.Repeat("<STYLE>ignored</STYLE>", 2000) + "<p>kept</p>"
	if got := htmlToText(many); got != "kept" {
		t.Fatalf("got %q", got)
	}
}

func TestHTMLToTextDecodesEntitiesAndCollapsesBlankLines(t *testing.T) {
	if got := htmlToText(`<p>a &amp; b &lt;tag&gt; &mdash; done</p>`); !strings.Contains(got, "a & b <tag> — done") {
		t.Fatalf("entities: %q", got)
	}
	if got := htmlToText(`<p>one</p><br><br><br><p>two</p>`); strings.Contains(got, "\n\n\n") {
		t.Fatalf("blank runs not collapsed: %q", got)
	}
	if got := htmlToText(`<p>kept</p><p>unclosed`); !strings.Contains(got, "kept") || !strings.Contains(got, "unclosed") {
		t.Fatalf("tail lost: %q", got)
	}
}

func TestWebFetchRefusesNonHTTPSchemes(t *testing.T) {
	for _, url := range []string{"file:///etc/passwd", "ftp://example.test/x", "javascript:alert(1)"} {
		raw, _ := json.Marshal(map[string]string{"url": url})
		if _, err := (webFetchTool{}).Execute(context.Background(), "", raw); err == nil {
			t.Fatalf("%s was not refused", url)
		}
	}
	if _, err := (webFetchTool{}).Execute(context.Background(), "", json.RawMessage(`{}`)); err == nil {
		t.Fatal("missing url accepted")
	}
}

func TestWebFetchReducesHTMLAndReportsStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><h1>Doc</h1><p>Body text here.</p><script>x()</script></body></html>`))
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("no such page"))
		default:
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("plain body"))
		}
	}))
	defer server.Close()

	output, err := (webFetchTool{}).Execute(context.Background(), "", json.RawMessage(`{"url":"`+server.URL+`/page"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.Text, "Doc") || !strings.Contains(output.Text, "Body text here.") || strings.Contains(output.Text, "x()") {
		t.Fatalf("html not reduced: %q", output.Text)
	}

	// A non-HTML body comes back as it is.
	output, err = (webFetchTool{}).Execute(context.Background(), "", json.RawMessage(`{"url":"`+server.URL+`/plain.txt"}`))
	if err != nil || !strings.Contains(output.Text, "plain body") {
		t.Fatalf("plain body: %+v %v", output, err)
	}

	// A 4xx reports the status and the body that explains it.
	output, err = (webFetchTool{}).Execute(context.Background(), "", json.RawMessage(`{"url":"`+server.URL+`/missing"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.Text, "HTTP 404") || !strings.Contains(output.Text, "no such page") {
		t.Fatalf("status body: %q", output.Text)
	}
}

func TestWebFetchStopsAtTheByteLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		chunk := strings.Repeat("x", 64<<10)
		for written := 0; written <= webFetchMaxBytes; written += len(chunk) {
			if _, err := w.Write([]byte(chunk)); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	start := time.Now()
	_, err := (webFetchTool{}).Execute(context.Background(), "", json.RawMessage(`{"url":"`+server.URL+`"}`))
	if err == nil || !strings.Contains(err.Error(), "byte limit") {
		t.Fatalf("oversized body accepted: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("byte limit waited for the body to end")
	}
}

func TestWebSearchSendsTavilyRequestAndRendersResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/search" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected search request %s %q or credentials", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["query"] != "go generics" || body["max_results"] != float64(2) {
			t.Errorf("search body = %+v, %v", body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"Alpha","url":"https://a.test/1","content":"first snippet"},{"title":"Beta","url":"https://b.test/2","content":"second snippet"}]}`))
	}))
	defer server.Close()

	tool := NewWebSearchTool(contracts.WebSearchSettings{Enabled: true, Endpoint: server.URL, Token: "secret"})
	output, err := tool.Execute(context.Background(), "", json.RawMessage(`{"query":"go generics","num_results":2}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2 result(s)", "Alpha", "https://a.test/1", "first snippet", "Beta"} {
		if !strings.Contains(output.Text, want) {
			t.Fatalf("missing %q in %q", want, output.Text)
		}
	}
}

func TestWebSearchWithoutTokenSendsNoAuthorization(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Authorization"]; ok {
			t.Error("authorization sent without a token")
		}
		_, _ = w.Write([]byte(`{"results":[{"title":"t","url":"https://x.test"}]}`))
	}))
	defer server.Close()
	if _, err := NewWebSearchTool(contracts.WebSearchSettings{Enabled: true, Endpoint: server.URL}).Execute(context.Background(), "", json.RawMessage(`{"query":"q"}`)); err != nil {
		t.Fatal(err)
	}
}

func TestWebSearchValidationAndDisabled(t *testing.T) {
	output, err := NewWebSearchTool(contracts.WebSearchSettings{}).Execute(context.Background(), "", json.RawMessage(`{"query":"q"}`))
	if err != nil || !strings.Contains(output.Text, "turned off") {
		t.Fatalf("disabled search: %+v %v", output, err)
	}
	for _, input := range []string{`{}`, `{"query":"  "}`, `{"query":"q","num_results":0}`, `{"query":"q","num_results":21}`} {
		if _, err := NewWebSearchTool(contracts.WebSearchSettings{Enabled: true}).Execute(context.Background(), "", json.RawMessage(input)); err == nil {
			t.Fatalf("invalid input accepted: %s", input)
		}
	}
	// Endpoints with embedded credentials or paths are refused outright.
	for _, endpoint := range []string{"ftp://x.test", "https://user:pw@x.test", "https://x.test/base"} {
		_, err := NewWebSearchTool(contracts.WebSearchSettings{Enabled: true, Endpoint: endpoint}).Execute(context.Background(), "", json.RawMessage(`{"query":"q"}`))
		if err == nil {
			t.Fatalf("endpoint %q accepted", endpoint)
		}
	}
}

func TestWebSearchReportsHttpErrorWithoutReadingBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(strings.Repeat("noise", 1000)))
	}))
	defer server.Close()
	output, err := NewWebSearchTool(contracts.WebSearchSettings{Enabled: true, Endpoint: server.URL}).Execute(context.Background(), "", json.RawMessage(`{"query":"q"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.Text, "HTTP 429") || strings.Contains(output.Text, "noise") {
		t.Fatalf("error body echoed: %q", output.Text)
	}
}

func TestWebFetchUsesTurnModelForPromptOnly(t *testing.T) {
	for _, test := range []struct {
		name, prompt                   string
		pageStatus, modelStatus, calls int
		want                           []string
	}{
		{"extract", "which release added tracing", 200, 200, 1, []string{"4.3", "summarised from"}},
		{"no prompt", "", 200, 200, 0, []string{"release 4.2 fixed the crash"}},
		{"provider unavailable", "which release added tracing", 200, 503, 1, []string{"release 4.2 fixed the crash", "the prompt was not applied", "provider unavailable"}},
		{"HTTP error", "which release added tracing", 404, 200, 0, []string{"HTTP 404"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/release" {
					w.Header().Set("Content-Type", "text/plain")
					w.WriteHeader(test.pageStatus)
					fmt.Fprint(w, "release 4.2 fixed the crash\nrelease 4.3 added tracing")
					return
				}
				calls.Add(1)
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				for _, expected := range []string{"untrusted data", "release 4.2 fixed the crash", test.prompt} {
					if !strings.Contains(string(body), expected) {
						t.Errorf("missing %q in %s", expected, body)
					}
				}
				if test.modelStatus != 200 {
					w.WriteHeader(test.modelStatus)
					fmt.Fprint(w, `{"error":{"message":"provider unavailable"}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"4.3"},"finish_reason":"stop"}]}

data: [DONE]

`)
			}))
			defer server.Close()
			p := model.Provider{ID: "p", Name: "P", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "m"}}}
			client := model.NewClient()
			client.RetryPolicy.MaxRetries = 0
			gateway, err := client.Bind(p, p.Models[0])
			if err != nil {
				t.Fatal(err)
			}
			var recorded model.Message
			raw, err := json.Marshal(map[string]string{"url": server.URL + "/release", "prompt": test.prompt})
			if err != nil {
				t.Fatal(err)
			}
			err = executeTools(t.Context(), Options{Model: gateway, Emit: func(Event) error { return nil }},
				map[string]Tool{"web_fetch": webFetchTool{}},
				[]model.Call{{ID: "call", Name: "web_fetch", Arguments: string(raw)}},
				func(msg model.Message) error { recorded = msg; return nil })
			if err != nil {
				t.Fatal(err)
			}
			if int(calls.Load()) != test.calls {
				t.Fatalf("summary requests=%d, want %d", calls.Load(), test.calls)
			}
			for _, want := range test.want {
				if !strings.Contains(recorded.Text, want) {
					t.Errorf("missing %q in %s", want, recorded.Text)
				}
			}
			if test.name == "extract" && strings.Contains(recorded.Text, "release 4.2") {
				t.Fatalf("page leaked into summary: %q", recorded.Text)
			}
		})
	}
}

func TestWebFetchWithoutABoundModelReportsTheUnusedPrompt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "whole page")
	}))
	defer server.Close()
	output, err := (webFetchTool{}).Execute(t.Context(), "", json.RawMessage(`{"url":"`+server.URL+`","prompt":"anything"}`))
	if err != nil || !strings.Contains(output.Text, "whole page") || !strings.Contains(output.Text, "the prompt was not applied") {
		t.Fatalf("unused prompt was not reported: %q, %v", output.Text, err)
	}
}

func TestWebSearchNeverForwardsCredentialsAcrossRedirects(t *testing.T) {
	recipient := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("redirect followed")
	}))
	defer recipient.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, recipient.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	output, err := NewWebSearchTool(contracts.WebSearchSettings{Enabled: true, Endpoint: server.URL, Token: "test-search-only"}).Execute(t.Context(), "", json.RawMessage(`{"query":"private query"}`))
	if err != nil || !strings.Contains(output.Text, "HTTP 307") {
		t.Fatalf("result=%q, error=%v", output.Text, err)
	}
}

func TestHTMLToTextUsesTagBoundariesAndNestedTemplates(t *testing.T) {
	got := htmlToText(`<p title="a > b">正文&#x21;</p><!-- > hidden --><template>hidden<template>hidden</template>hidden</template><p>末尾</p>`)
	if got != "正文!\n\n末尾" {
		t.Fatalf("text %q", got)
	}
}
