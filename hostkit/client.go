// Package hostkit binds the GCode remote client to Compose and SwiftUI.
// Only a device credential persists. Host state lives in the event mirror.
package hostkit

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/i18n"
	"gcode/internal/i18n/service"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
	"gcode/internal/transcript"
)

type credential struct{ Address, Password, Token string }
type Client struct {
	client  *remote.Client
	auth    credential
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex
	watch   context.CancelFunc
	version int64
	updates chan string
	pending map[string]*Submission
}

func IsPairingQR(raw string) bool {
	invite, ok := contracts.ParseConnectLink(strings.TrimSpace(raw))
	if !ok || invite.Code == "" {
		return false
	}
	target, err := contracts.ParseTarget(invite.Host)
	return err == nil && strings.HasPrefix(target.Origin, "https://") && (!target.Relay || strings.HasPrefix(target.RelayURL, "wss://"))
}

func Connect(address, code, password, deviceName, saved string) (*Client, error) {
	auth := credential{Address: strings.TrimSpace(address), Password: password}
	if saved != "" {
		if json.Unmarshal([]byte(saved), &auth) != nil || auth.Token == "" {
			return nil, errors.New("设备凭据无效")
		}
	} else if invite, ok := contracts.ParseConnectLink(auth.Address); ok {
		auth.Address = invite.Host
		if invite.Code != "" {
			code = invite.Code
		}
	}
	target, err := contracts.ParseTarget(auth.Address)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(target.Origin, "https://") || target.Relay && !strings.HasPrefix(target.RelayURL, "wss://") {
		return nil, errors.New("需要 HTTPS 或 WSS 地址")
	}
	target.RelayPassword = auth.Password
	auth.Address = target.Raw
	if auth.Token == "" {
		if strings.TrimSpace(code) == "" {
			return nil, errors.New("请输入配对码")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		paired, err := relaydial.Pair(ctx, target, strings.TrimSpace(code), deviceName)
		// Native bindings retain the error text, not the Go error chain.
		if errors.Is(err, remote.ErrPairingCode) {
			return nil, remote.ErrPairingCode
		}
		if err != nil {
			return nil, err
		}
		auth.Token = paired.Token
	}
	client, err := relaydial.NewClient(target, auth.Token)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Client{client: client, auth: auth, ctx: ctx, cancel: cancel}, nil
}

// Credential must only be written to the platform's protected credential store.
func (c *Client) Credential() string { b, _ := json.Marshal(c.auth); return string(b) }
func (c *Client) DeviceID() string   { return c.client.DeviceID() }
func (c *Client) Close()             { c.cancel(); _ = c.client.Close() }

// NetworkChanged is called when the phone switches its default route.
func (c *Client) NetworkChanged() { c.client.NetworkChanged() }
func (c *Client) Wake()           { c.client.WakeNow() }

type row struct {
	ID, Title, Project, Status string
	UpdatedAt                  int64 `json:",omitempty"`
	Pinned, Archived           bool
}
type sessionRow struct {
	row
	TopLevel, CanSend bool
	RunID             string `json:",omitempty"`
	RetryableRunID    string `json:",omitempty"`
	QueuePauseID      string `json:",omitempty"`
}
type projectRow struct {
	row
	Catalog *modelCatalog `json:",omitempty"`
}
type modelOption struct{ ID, Title string }
type modelCatalog struct {
	Models    []modelOption
	Preferred string
	Error     string
}

func projectCatalog(choices contracts.ModelChoices, picker contracts.ModelPickerSettings) *modelCatalog {
	catalog := &modelCatalog{Models: []modelOption{}, Error: choices.Error}
	if choices.Error != "" {
		return catalog
	}
	catalog.Preferred = choices.Preferred(picker).ModelID
	for _, m := range choices.Models {
		catalog.Models = append(catalog.Models, modelOption{ID: m.ID, Title: m.Label})
	}
	return catalog
}

type workAgent struct {
	ID, Title string
	ReadOnly  bool
}
type item struct {
	VisualRef                        string `json:",omitempty"`
	VisualHeight                     int    `json:",omitempty"`
	Browser                          bool   `json:",omitempty"`
	Activity                         []item `json:",omitempty"`
	Glyph, Status, Caption, Duration string `json:",omitempty"`
	Expanded, File                   bool   `json:",omitempty"`

	ID, Role, Text                    string
	Detail                            string `json:",omitempty"`
	AttachmentRef, AttachmentMIME     string `json:",omitempty"`
	AttachmentWidth, AttachmentHeight int    `json:",omitempty"`
}
type questionPrompt struct {
	*contracts.Question
	StopRunID string `json:"stopRunId,omitempty"`
}

type view struct {
	Alerts        []remote.Alert
	Question      *questionPrompt
	AnswerTargets []row                  `json:",omitempty"`
	Agents        []workAgent            `json:",omitempty"`
	Boards        *[]contracts.Board     `json:",omitempty"`
	Legion        *contracts.LegionState `json:",omitempty"`
	Memory        *contracts.MemoryState `json:",omitempty"`

	WorkPending     bool
	CanManageMemory bool

	SessionID string
	Sessions  []sessionRow
	Projects  []projectRow
	Catalog   *modelCatalog `json:",omitempty"`
	Terminals []row
	Messages  []item
	Offline   bool
	Error     string
}

func workPending(boards []contracts.Board, operations []contracts.LegionOperation) bool {
	for i := range operations {
		switch operations[i].Stage {
		case contracts.LegionAwaitingPlan, contracts.LegionChangesRequested, contracts.LegionAwaitingAcceptance, contracts.LegionFailed:
			return true
		}
	}
	for _, board := range boards {
		for i := range board.Cards {
			if board.Cards[i].Column == contracts.BoardReview {
				return true
			}
		}
	}
	return false
}

func project(s contracts.Snapshot, id string, scope hostauth.Scope, offline, work bool) (string, bool) {
	control := hostauth.Allows(scope, hostauth.Control)
	var stopRunID string
	v := view{SessionID: id, Offline: offline, Sessions: []sessionRow{}, Projects: []projectRow{}, Messages: []item{}}
	v.Alerts = remote.Alerts(s)
	v.WorkPending = workPending(s.Boards, s.Legion.Operations)
	v.CanManageMemory = hostauth.Allows(scope, hostauth.Admin) && !s.Memory.Restricted
	v.Catalog = projectCatalog(s.ChoicesFor(""), s.Settings.ModelPicker)
	if work {
		v.Boards, v.Legion, v.Memory = &s.Boards, &s.Legion, &s.Memory
		for _, profile := range contracts.EffectiveSubagentProfiles(s.Settings.Subagents) {
			if profile.Disabled {
				continue
			}
			title := profile.Name
			if contracts.IsBuiltinSubagent(profile.ID) {
				title = i18n.In("zh", title)
			}
			v.Agents = append(v.Agents, workAgent{ID: profile.ID, Title: title, ReadOnly: contracts.IsReadOnlySubagent(profile.ID)})
		}
	}
	for _, p := range s.Projects {
		entry := projectRow{row: row{ID: p.ID, Title: p.Name}}
		if p.ModelChoices != nil {
			entry.Catalog = projectCatalog(*p.ModelChoices, s.Settings.ModelPicker)
		}
		v.Projects = append(v.Projects, entry)
	}
	for _, r := range s.Sessions {
		entry := row{ID: r.ID, Title: r.Title, UpdatedAt: r.UpdatedAt.UnixMilli(), Project: r.ProjectID,
			Status: string(r.Status), Pinned: r.Pinned, Archived: r.Archived}
		item := sessionRow{row: entry, TopLevel: r.TopLevel(), CanSend: control && !r.ManagedExecution()}
		if id != "" && r.ID == id && item.CanSend {
			item.RunID = contracts.ActiveRunID(s, id)
			if !offline && s.HasSessionModel(id) {
				item.RetryableRunID = contracts.RetryableRunID(s, id)
			}
			if !offline && r.Status == contracts.AwaitingInput {
				stopRunID = item.RunID
			}
			item.QueuePauseID = r.QueuePauseID
		}
		v.Sessions = append(v.Sessions, item)
		if control && id != "" && r.ParentSessionID == id && r.ManagedExecution() && r.Status == contracts.AwaitingInput {
			v.AnswerTargets = append(v.AnswerTargets, entry)
		}
	}
	for _, t := range s.Terminals {
		v.Terminals = append(v.Terminals, row{ID: t.ID, Title: t.Title, Project: t.ProjectID, Status: t.Status})
	}
	liveDuration := v.appendMessages(s.Messages[id], s.Settings.General.CompactMode, s.Settings.General.AutoExpandToolGroups)
	if i := s.SessionIndex(id); !control || i < 0 || s.Sessions[i].Status != contracts.AwaitingInput {
		v.Question = nil
	} else if v.Question != nil {
		v.Question.StopRunID = stopRunID
	}
	for _, q := range s.Queue {
		if q.SessionID == id && !q.Internal() {
			role := "queue"
			if q.Steering() {
				role = "user"
			}
			v.Messages = append(v.Messages, item{ID: "queue:" + q.ID, Role: role, Text: q.Text})
		}
	}
	b, _ := json.Marshal(v)
	return string(b), liveDuration
}

// Watch supersedes the prior view. The stream supplies a scoped initial
// snapshot, then patches and reconnect receipts, just like the desktop client.
func (c *Client) Watch(id string) int64 {
	return c.watchState(id, false, false)
}

// WatchWork includes board, squad and memory management data only while
// the corresponding mobile page is open.
func (c *Client) WatchWork() int64 {
	return c.watchState("", true, false)
}

func (c *Client) WatchAlerts() int64 { return c.watchState("", false, true) }

func (c *Client) watchState(id string, work, alerts bool) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.watch != nil {
		c.watch()
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.watch = cancel
	c.version++
	updates := make(chan string, 1)
	c.updates = updates
	go func() {
		defer close(updates)
		defer cancel()
		publish := func(value string) {
			select {
			case <-updates:
			default:
			}
			updates <- value
		}
		if alerts {
			c.client.WatchAlerts(ctx, func(v remote.AlertView) {
				data, _ := json.Marshal(v)
				publish(string(data))
			})
			return
		}
		var scope []string
		if id != "" {
			scope = []string{id}
		}
		events, err := c.client.Subscribe(ctx, scope...)
		if err != nil {
			b, _ := json.Marshal(view{Error: err.Error()})
			publish(string(b))
			return
		}
		offline := false
		var batch, tick <-chan time.Time
		var toolMessage *contracts.Message
		for {
			select {
			case <-ctx.Done():
				return
			case e, ok := <-events:
				if !ok {
					return
				}
				if e.Kind == contracts.EventCommandApplied {
					c.observeReceipt(e)
					if e.OK == nil || *e.OK {
						continue
					}
				}
				if e.Kind == contracts.EventError && e.Error != "" {
					data, _ := json.Marshal(view{Error: e.Error})
					publish(string(data))
					return
				}
				if e.Kind == contracts.EventConnectionDisconnected {
					offline = true
				}
				if e.Kind == contracts.EventConnectionConnected {
					offline = false
				}
				// 工具开始和结束由单条消息通知，直到宿主替换消息域才进入镜像。
				if e.Replaces(contracts.DomainMessages) {
					toolMessage = nil
				} else if m := e.Message; m != nil && id != "" && m.SessionID == id {
					if slices.ContainsFunc(m.Blocks, func(b contracts.Block) bool { return b.Tool != nil }) {
						toolMessage = m
					}
				}
				if batch == nil {
					batch = time.After(33 * time.Millisecond)
				}
				continue
			case <-batch:
			case <-tick:
				tick = nil
			}
			batch = nil
			value, liveDuration := project(c.viewSnapshot(toolMessage), id, c.client.DeviceScope(), offline, work)
			publish(value)
			if !liveDuration {
				tick = nil
			} else if tick == nil {
				tick = time.After(time.Second)
			}
		}
	}()
	return c.version
}

func (c *Client) viewSnapshot(toolMessage *contracts.Message) contracts.Snapshot {
	s := c.client.LocalSnapshot()
	if toolMessage == nil || toolMessage.TurnID == "" {
		return s
	}
	id := toolMessage.SessionID
	messages, ok := s.Messages[id]
	if !ok || contracts.ActiveRunID(s, id) != toolMessage.TurnID {
		return s
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].ID == toolMessage.ID {
			messages[i] = *toolMessage
			return s
		}
	}
	s.Messages[id] = append(messages, *toolMessage)
	return s
}

// Next blocks off the UI thread; an empty result ends this subscription.
func (c *Client) Next(version int64) string {
	c.mu.Lock()
	ch, v := c.updates, c.version
	c.mu.Unlock()
	if version != v || ch == nil {
		return ""
	}
	return <-ch
}

func controlError(err error) error {
	if err != nil {
		if message := service.ErrorMessage(i18n.Chinese, err); message != "" {
			return errors.New(message)
		}
	}
	return err
}

func (c *Client) Stop(id, runID, questionID string) error {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	return controlError(c.client.StopMessage(ctx, contracts.StopMessage{SessionID: id, RunID: runID, QuestionID: questionID}))
}

// Resume binds the request to the run shown when the user chose to continue.
func (c *Client) Resume(id, runID string) error {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	return controlError(c.client.RetryMessage(ctx, contracts.RetryMessage{SessionID: id, RunID: runID}))
}

func (c *Client) Answer(id, questionID, answers string) error {
	var pages []contracts.QuestionAnswer
	if err := json.Unmarshal([]byte(answers), &pages); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	return controlError(c.client.AnswerQuestion(ctx, contracts.AnswerQuestion{SessionID: id, ID: questionID, QuestionAnswers: pages}))
}

func (v *view) appendMessages(messages []contracts.Message, compact, autoExpand bool) bool {
	liveDuration := false
	for _, m := range transcript.Entries(messages) {
		rows := transcript.LayoutRows(m, compact && m.Role == "assistant")
		for n, row := range rows {
			id := row.ID
			if strings.HasSuffix(id, ":") {
				id += strconv.Itoa(n)
			}
			out := item{ID: id, Role: m.Role}
			if b := row.Block; b != nil {
				out.Text = b.Text
				switch {
				case b.Question != nil:
					if !b.Question.Resolved {
						v.Question = &questionPrompt{Question: b.Question}
					}
					var pages []string
					for _, page := range b.Question.Pages {
						pages = append(pages, page.Question)
					}
					out.Text = strings.Join(pages, "\n")
				case b.Kind == "html-render" && b.Attachment != nil:
					out.Role, out.VisualRef, out.VisualHeight = "html-render", b.Attachment.AssetRef, b.Attachment.Height
				case b.Attachment != nil:
					out.Role = "attachment"
					out.Text = b.Attachment.Name
					out.AttachmentRef = b.Attachment.AssetRef
					out.AttachmentMIME = b.Attachment.MIME
					out.AttachmentWidth = b.Attachment.Width
					out.AttachmentHeight = b.Attachment.Height
				case b.Subagent != nil:
					out.Role = "agent"
					out.Text = b.Subagent.Name + " " + b.Subagent.Status
					out.Detail = b.Text
				case b.Kind == "thinking":
					out.Role = "reasoning"
					out.Text = "思考"
				}
			} else {
				out.Role = "activity"
				out.Text = transcript.SummaryLabel("zh", row.Summary)
				out.Expanded = autoExpand && !row.Compact && row.LiveTail
				for j, block := range row.Activity {
					if block.Subagent != nil {
						if len(out.Activity) > 0 {
							v.Messages = append(v.Messages, out)
						}
						v.Messages = append(v.Messages, item{ID: id + ":" + block.ID, Role: "agent", Text: block.Subagent.Name + " " + block.Subagent.Status, Detail: block.Subagent.Task})
						out = item{ID: id, Role: "activity", Text: transcript.SummaryLabel("zh", row.Summary), Expanded: autoExpand && !row.Compact && row.LiveTail}
						continue
					}
					r, ok := transcript.RowOf(block, row.LiveTail && j == len(row.Activity)-1, i18n.Chinese)
					if !ok {
						continue
					}
					step := item{ID: r.ID, Role: "tool", Glyph: r.Glyph, Text: i18n.In("zh", r.Label), Caption: r.Detail, Detail: r.Body, Status: string(r.Status), File: r.File}
					if block.Tool != nil && block.Tool.Category() == contracts.ToolBrowser && block.Tool.Command != "close" {
						step.Browser, out.Browser = true, true
					}
					if step.ID == "" {
						step.ID = id + ":" + strconv.Itoa(j)
					}
					if r.Kind == transcript.KindReasoning {
						step.Caption = ""
						step.Detail = ""
						step.Text = "思考"
					}
					if r.Status == transcript.StatusFailed || r.Status == transcript.StatusInterrupted {
						step.Role = "tool-error"
					}
					if r.Kind == transcript.KindTool && r.Status == transcript.StatusRunning && !block.Tool.StartedAt.IsZero() {
						liveDuration = true
					}
					if r.Duration >= time.Second {
						step.Duration = i18n.Duration("zh", r.Duration.Milliseconds())
					}
					if r.ExitCode != nil {
						step.Detail += "\n退出码 " + strconv.Itoa(*r.ExitCode)
					}
					out.Activity = append(out.Activity, step)
				}
				if len(out.Activity) == 0 {
					continue
				}
			}
			v.Messages = append(v.Messages, out)
		}
	}
	return liveDuration
}
