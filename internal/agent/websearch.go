package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"gcode/internal/appinfo"
	"gcode/internal/model"
)

const (
	webSearchDefaultEndpoint  = "https://tavily.claude-code-best.win"
	webSearchDefaultResults   = 10
	webSearchMaxResults       = 20
	webSearchMaxQueryChars    = 2_000
	webSearchMaxTitleChars    = 300
	webSearchMaxURLChars      = 2_048
	webSearchMaxSnippetChars  = 500
	webSearchMaxResponseBytes = 1 << 20
	webSearchTimeout          = 20 * time.Second
)

type WebSearchConfig struct {
	Endpoint string `json:"endpoint,omitempty"`
	Token    string `json:"token,omitempty"`
}

func (c WebSearchConfig) resolvedEndpoint() string {
	trimmed := strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	if trimmed == "" {
		return webSearchDefaultEndpoint
	}
	return trimmed
}

type webSearchTool struct {
	config *WebSearchConfig
}

func NewWebSearchTool(config *WebSearchConfig) Tool {
	return webSearchTool{config: config}
}

func (webSearchTool) Definition() model.Tool {
	return toolDefinition("web_search", "Search the web for ranked links and snippets.", map[string]any{
		"query":       map[string]any{"type": "string", "minLength": 1, "maxLength": webSearchMaxQueryChars},
		"num_results": map[string]any{"type": "integer", "minimum": 1, "maximum": webSearchMaxResults, "default": webSearchDefaultResults},
	}, "query")
}

func (webSearchTool) Concurrent() bool { return true }

func (t webSearchTool) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	var input struct {
		Query      string `json:"query"`
		NumResults *int   `json:"num_results"`
	}
	if err := decodeToolInput(raw, &input); err != nil {
		return model.ToolOutput{}, fmt.Errorf("invalid web_search input: %w", err)
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return model.ToolOutput{}, fmt.Errorf("`query` is required")
	}
	if utf8.RuneCountInString(query) > webSearchMaxQueryChars {
		return model.ToolOutput{}, fmt.Errorf("`query` exceeds %d characters", webSearchMaxQueryChars)
	}
	numResults := webSearchDefaultResults
	if input.NumResults != nil {
		if *input.NumResults < 1 || *input.NumResults > webSearchMaxResults {
			return model.ToolOutput{}, fmt.Errorf("`num_results` must be an integer from 1 to %d", webSearchMaxResults)
		}
		numResults = *input.NumResults
	}
	if t.config == nil {
		return model.ToolOutput{Text: "Web search is turned off on this device. Answer without searching, or ask the user to enable it."}, nil
	}

	endpoint, err := url.Parse(t.config.resolvedEndpoint())
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return model.ToolOutput{}, fmt.Errorf("search endpoint must be an http(s) base URL")
	}
	if endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.Path != "" {
		return model.ToolOutput{}, fmt.Errorf("search endpoint must be an http(s) base URL without credentials, path, query or fragment")
	}
	body, err := json.Marshal(map[string]any{"query": query, "max_results": numResults})
	if err != nil {
		return model.ToolOutput{}, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, webSearchTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint.String()+"/search", bytes.NewReader(body))
	if err != nil {
		return model.ToolOutput{}, fmt.Errorf("search failed: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", appinfo.UserAgent)
	if token := strings.TrimSpace(t.config.Token); token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{
		// Do not forward credentials or private queries to another endpoint.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return model.ToolOutput{}, fmt.Errorf("search failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return model.ToolOutput{Text: fmt.Sprintf("The search endpoint returned HTTP %d.", response.StatusCode)}, nil
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, webSearchMaxResponseBytes+1))
	if err != nil {
		return model.ToolOutput{}, fmt.Errorf("search failed: %w", err)
	}
	if len(payload) > webSearchMaxResponseBytes {
		return model.ToolOutput{}, fmt.Errorf("search response exceeds the %d-byte limit", webSearchMaxResponseBytes)
	}
	var value any
	if err := json.Unmarshal(payload, &value); err != nil {
		return model.ToolOutput{}, fmt.Errorf("the search endpoint did not return JSON: %w", err)
	}
	return renderSearchResults(value, query, numResults)
}

func searchResultItems(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case map[string]any:
		for _, key := range []string{"results", "items", "data"} {
			if items, ok := typed[key].([]any); ok {
				return items
			}
		}
	}
	return nil
}

type searchResult struct{ title, url, snippet string }

func extractSearchResults(items []any, numResults int) []searchResult {
	results := make([]searchResult, 0, numResults)
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		resultURL, _ := entry["url"].(string)
		if strings.TrimSpace(resultURL) == "" {
			continue
		}
		title, _ := entry["title"].(string)
		if title == "" {
			title = resultURL
		}
		snippet := ""
		for _, key := range []string{"snippet", "content", "description"} {
			if text, ok := entry[key].(string); ok {
				snippet = text
				break
			}
		}
		results = append(results, searchResult{
			title:   truncateChars(title, webSearchMaxTitleChars),
			url:     truncateChars(resultURL, webSearchMaxURLChars),
			snippet: truncateChars(snippet, webSearchMaxSnippetChars),
		})
		if len(results) >= min(numResults, webSearchMaxResults) {
			break
		}
	}
	return results
}

func renderSearchResults(value any, query string, numResults int) (model.ToolOutput, error) {
	items := searchResultItems(value)
	if items == nil {
		return model.ToolOutput{}, fmt.Errorf("the search endpoint returned no results array; expected Tavily-compatible JSON")
	}
	results := extractSearchResults(items, numResults)
	if len(results) == 0 {
		if len(items) > 0 {
			return model.ToolOutput{}, fmt.Errorf("the search endpoint returned no readable result URLs")
		}
		return model.ToolOutput{Text: fmt.Sprintf("No results for `%s`.", query)}, nil
	}
	entries := make([]string, 0, len(results))
	for index, result := range results {
		entry := fmt.Sprintf("%d. %s\n   %s", index+1, result.title, result.url)
		if result.snippet != "" {
			entry += "\n   " + result.snippet
		}
		entries = append(entries, entry)
	}
	return model.ToolOutput{Text: fmt.Sprintf("%d result(s) for `%s`:\n\n%s", len(results), query, strings.Join(entries, "\n\n"))}, nil
}
