package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"gcode/internal/model"
)

//go:embed servers.md
var serverInstructions string

type Tool interface {
	Definition() model.Tool
	Concurrent() bool
	Execute(context.Context, string, json.RawMessage) (model.ToolOutput, error)
}

type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*session
	closed   bool
}

type session struct {
	mu           sync.Mutex
	ctx          context.Context
	cancel       context.CancelFunc
	servers      map[string]*connection
	deferred     map[string]*searchItem
	instructions string
}

type connection struct {
	config     Config
	cwd        string
	client     *Client
	tools      []RemoteTool
	dropped    uint64
	listenDone <-chan struct{}
}

func (m *Manager) session(owner string) (*session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errors.New("MCP manager closed")
	}
	if s := m.sessions[owner]; s != nil {
		return s, nil
	}
	if m.sessions == nil {
		m.sessions = map[string]*session{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{ctx: ctx, cancel: cancel}
	m.sessions[owner] = s
	return s, nil
}

func (m *Manager) Release(owner string) {
	if closeSession := m.Detach(owner); closeSession != nil {
		closeSession()
	}
}

func (m *Manager) Detach(owner string) func() {
	m.mu.Lock()
	s := m.sessions[owner]
	delete(m.sessions, owner)
	m.mu.Unlock()
	if s == nil {
		return nil
	}
	return s.close
}

func (m *Manager) Close() {
	m.mu.Lock()
	sessions := m.sessions
	m.sessions = nil
	m.closed = true
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range sessions {
		wg.Go(s.close)
	}
	wg.Wait()
}

func (s *session) close() {
	s.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range s.servers {
		wg.Go(func() { _ = c.client.Close() })
	}
	wg.Wait()
	s.servers = nil
	s.deferred = nil
}

func (m *Manager) lookup(owner string) *session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessions[owner]
}

func (m *Manager) RedactionValues(owner string) []string {
	s := m.lookup(owner)
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var values []string
	for _, c := range s.servers {
		values = append(values, c.client.sensitiveValues()...)
	}
	return values
}

func (m *Manager) Active(owner, name string) bool {
	s := m.lookup(owner)
	if s == nil {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.deferred[name]
	return item == nil || item.loaded
}

// RestoreDiscovery only exposes matching tools from the new session's own catalog.
func (m *Manager) RestoreDiscovery(owner string, prefix []model.Tool) {
	s := m.lookup(owner)
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, tool := range prefix {
		item := s.deferred[tool.Name]
		if item == nil || item.loaded || tool.Description != item.Description {
			continue
		}
		if tool.MCP.Server != "" && tool.MCP != item.MCP {
			continue
		}
		if reflect.DeepEqual(tool.Parameters, item.Parameters) {
			item.loaded = true
		}
	}
}

func (m *Manager) Instructions(owner string) string {
	s := m.lookup(owner)
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.instructions
}

func (m *Manager) Tools(ctx context.Context, owner, cwd string, configs []Config) ([]Tool, []string, error) {
	if owner == "" {
		return nil, nil, errors.New("MCP requires a session ID")
	}
	s, err := m.session(owner)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	next := make([]*connection, len(configs))
	failures := make([]error, len(configs))
	for i, config := range configs {
		if config.Disabled {
			continue
		}
		existing := s.servers[config.Name]
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			if existing != nil && existing.matches(cwd, config) {
				if !existing.changed() {
					next[i] = existing
					return
				}
				next[i], failures[i] = existing.refresh(ctx)
				return
			}
			client, err := connectServer(ctx, context.Background(), config, cwd)
			if err != nil {
				failures[i] = err
				return
			}
			c := &connection{client: client, config: config.Clone(), cwd: cwd}
			next[i], failures[i] = c.refresh(ctx)
			if failures[i] != nil {
				_ = client.Close()
			}
		})
	}
	wg.Wait()
	var warnings []string
	active := map[string]*connection{}
	for i, c := range next {
		if err := failures[i]; err != nil {
			warnings = append(warnings, SanitizeText(fmt.Sprintf("MCP %q: %s", configs[i].Name, err), configs[i]))
		}
		if c == nil {
			continue
		}
		active[c.config.Name] = c
		for _, diagnostic := range c.client.ToolDiagnostics() {
			warnings = append(warnings, diagnostic.Message)
		}
	}
	for name, old := range s.servers {
		if old != active[name] {
			wg.Go(func() { _ = old.client.Close() })
		}
	}
	wg.Wait()
	s.servers = active
	tools := s.collect(next)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return tools, warnings, nil
}

func (c *connection) matches(cwd string, config Config) bool {
	select {
	case <-c.client.Done():
		return false
	default:
		return c.cwd == cwd && reflect.DeepEqual(c.config, config)
	}
}

func (c *connection) changed() bool {
	dirty := c.dropped != c.client.DroppedNotifications()
	select {
	case <-c.listenDone:
		c.listenDone = nil
		dirty = true
	default:
	}
	for {
		select {
		case event, ok := <-c.client.Notifications():
			if !ok {
				return true
			}
			dirty = dirty || event.Method == "notifications/tools/list_changed"
		default:
			return dirty
		}
	}
}

func (c *connection) refresh(ctx context.Context) (*connection, error) {
	caps := c.client.capabilities
	if caps["tools"] == nil && caps["resources"] != nil {
		return c, nil
	}
	c.dropped = c.client.DroppedNotifications()
	toolsCapability, _ := caps["tools"].(map[string]any)
	if c.listenDone == nil && toolsCapability["listChanged"] == true && (c.config.URL != "" || c.client.ProtocolVersion() == ModernProtocolVersion) {
		done := make(chan struct{})
		c.listenDone = done
		c.client.workers.Go(func() {
			defer close(done)
			_ = c.client.ListenNotifications(c.client.lifetime, NotificationFilter{ToolsListChanged: true})
		})
	}
	tools, err := c.client.listTools(ctx)
	if err != nil {
		return nil, err
	}
	c.tools = tools
	return c, nil
}

func (s *session) collect(connections []*connection) []Tool {
	var visible []RemoteTool
	deferred := make(map[int]string)
	var summaries []string
	var resources []*Client
	direct := false
	for _, c := range connections {
		if c == nil {
			continue
		}
		config := c.config
		summary := strings.TrimSpace(config.Description)
		if summary == "" {
			summary = strings.TrimSpace(c.client.instructions)
		}
		summary, _, _ = strings.Cut(c.client.scrub(summary), "\n")
		start := len(deferred)
		for _, tool := range c.tools {
			exposure := config.toolExposure(tool.definition.MCP.Tool)
			if exposure == "hidden" {
				continue
			}
			if exposure != "direct" {
				deferred[len(visible)] = summary
			}
			visible = append(visible, tool)
		}
		if config.Exposure != "hidden" && c.client.capabilities["resources"] != nil {
			resources = append(resources, c.client)
			direct = direct || config.Exposure == "direct"
		}
		if len(deferred) > start || (config.Exposure != "hidden" && config.Exposure != "direct" && c.client.capabilities["resources"] != nil) {
			summaries = append(summaries, strings.TrimSpace(config.Name+" "+summary))
		}
	}
	slices.Sort(summaries)
	summaries = slices.Compact(summaries)
	disambiguate(visible)
	tools := make([]Tool, 0, len(visible)+1)
	index := make([]searchItem, 0, len(deferred))
	for i, tool := range visible {
		tools = append(tools, tool)
		if summary, ok := deferred[i]; ok {
			index = append(index, searchItem{Tool: tool.Definition(), summary: summary, client: tool.client})
		}
	}
	if len(resources) > 0 {
		for _, tool := range resourceTools(resources) {
			tools = append(tools, tool)
			if !direct {
				index = append(index, searchItem{Tool: tool.Definition(), summary: strings.Join(summaries, " ")})
			}
		}
	}
	slices.SortFunc(index, func(a, b searchItem) int { return strings.Compare(a.Name, b.Name) })
	next := make(map[string]*searchItem, len(index))
	for i := range index {
		item := &index[i]
		prev := s.deferred[item.Name]
		item.loaded = item.sameSource(prev) && prev.loaded
		next[item.Name] = item
	}
	s.deferred = next
	s.instructions = ""
	if len(index) > 0 {
		tools = append(tools, SearchTool{session: s, index: index})
		s.instructions = fmt.Sprintf(strings.TrimSpace(serverInstructions), strings.Join(summaries, "\n"))
	}
	return tools
}
