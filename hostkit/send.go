package hostkit

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/remote"
)

// Submission owns one immutable command. Only resubmitting this handle retries it.
type Submission struct {
	client        *Client
	command       contracts.SendMessage
	followUpRunID string

	// Protected by client.mu, also used by the event subscription.
	inFlight, attempted, settled bool
	result                       error
	receipt                      *contracts.Event
}

func prepareCommand(s contracts.Snapshot, id, projectID, modelID, text, delivery, runID string) (contracts.SendMessage, error) {
	send := contracts.SendMessage{RequestID: "mobile:" + rand.Text(), SessionID: id, Text: text}
	if id != "" {
		i := s.SessionIndex(id)
		if i < 0 {
			return send, errors.New("会话已不可用")
		}
		session := s.Sessions[i]
		if session.ManagedExecution() {
			return send, errors.New("受托会话不能发送普通消息")
		}
		send.Delivery = delivery
		if (delivery == contracts.DeliverySteer || delivery == contracts.DeliveryFollowUp) &&
			(runID == "" || contracts.ActiveRunID(s, id) != runID) {
			return send, contracts.ErrRunChanged
		}
		if delivery == contracts.DeliverySteer {
			send.RunID = runID
		}
		if err := send.Validate(); err != nil {
			return send, err
		}
		send.ProjectID, send.ModelID, send.ReasoningLevel = session.ProjectID, session.ModelID, session.ReasoningLevel
		return send, nil
	}
	if projectID != "" && !slices.ContainsFunc(s.Projects, func(p contracts.Project) bool { return p.ID == projectID }) {
		return send, errors.New("项目已不可用")
	}
	choices := s.ChoicesFor(projectID)
	if choices.Error != "" {
		return send, fmt.Errorf("项目模型加载失败（%s）", choices.Error)
	}
	send.ProjectID, send.ModelID = projectID, modelID
	if send.ModelID == "" {
		send.ModelID = choices.Preferred(s.Settings.ModelPicker).ModelID
	}
	if contracts.ModelByID(choices.Models, send.ModelID).ID == "" {
		return send, errors.New("请为当前项目选择可用模型")
	}
	return send, nil
}

// PrepareSend freezes the selected model and imports attachments exactly once.
func (c *Client) PrepareSend(id, projectID, modelID, text, delivery, runID, name string, file []byte) (*Submission, error) {
	if c.client.DeviceScope() == hostauth.Read {
		return nil, errors.New("此设备没有控制电脑的权限。")
	}
	if strings.TrimSpace(text) == "" && len(file) == 0 {
		return nil, errors.New("消息不能为空")
	}
	if len(file) > contracts.MaxAttachmentBytes {
		return nil, errors.New("附件最大 24 MiB")
	}
	command, err := prepareCommand(c.client.LocalSnapshot(), id, projectID, modelID, text, delivery, runID)
	if err != nil {
		return nil, controlError(err)
	}
	if len(file) != 0 {
		ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
		defer cancel()
		command.Attachments, err = c.client.ImportAttachments(ctx, contracts.AttachmentImportRequest{
			SessionID: id, Clipboard: &contracts.ClipboardAttachment{Name: name, Data: file},
		})
		if err != nil {
			return nil, err
		}
	}
	p := &Submission{client: c, command: command}
	if command.Delivery == contracts.DeliveryFollowUp {
		p.followUpRunID = runID
	}
	return p, nil
}

func (c *Client) observeReceipt(e contracts.Event) {
	if e.OK == nil || e.CommandID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.pending[e.SessionID]; p != nil && p.command.RequestID == e.CommandID {
		p.receipt = &e
		if !p.inFlight {
			delete(c.pending, e.SessionID)
		}
	}
}

// Pending remains true until the caller observes the final result through Submit.
func (p *Submission) Pending() bool {
	p.client.mu.Lock()
	defer p.client.mu.Unlock()
	return p.attempted && !p.settled
}

func (p *Submission) Submit() error {
	c := p.client
	id := p.command.SessionID
	c.mu.Lock()
	if p.settled {
		c.mu.Unlock()
		return p.result
	}
	if active := c.pending[id]; active != nil && active.inFlight {
		c.mu.Unlock()
		return errors.New("消息正在发送")
	}
	// An upload can outlive the run. An explicit retry still needs to
	// reconcile the original request, even after that run has ended.
	if !p.attempted && p.followUpRunID != "" && contracts.ActiveRunID(c.client.LocalSnapshot(), id) != p.followUpRunID {
		p.result, p.settled = controlError(contracts.ErrRunChanged), true
		c.mu.Unlock()
		return p.result
	}
	if c.pending == nil {
		c.pending = make(map[string]*Submission)
	}
	retry := p.attempted
	p.attempted, p.inFlight = true, true
	c.pending[id] = p
	c.mu.Unlock()

	err := p.dispatch(retry)
	c.mu.Lock()
	defer c.mu.Unlock()
	p.inFlight = false
	if e := p.receipt; err != nil && e != nil {
		err = remote.SendReceiptResult(*e.OK, e.Error)
	}
	var rejected *remote.SendRejected
	if err == nil || errors.As(err, &rejected) {
		p.settled, p.result = true, err
		delete(c.pending, id)
		return err
	}
	return fmt.Errorf("发送结果未确认，重试原草稿将先核对宿主（%w）", err)
}

func (p *Submission) dispatch(retry bool) error {
	c := p.client
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	if retry {
		if settled, err := c.reconcileSend(ctx, p, c.client.LocalSnapshot()); err != nil || settled {
			return err
		}
	}
	err := c.client.SendMessage(ctx, p.command)
	var rejected *remote.SendRejected
	if err != nil && !errors.As(err, &rejected) && p.accepted(c.client.LocalSnapshot()) {
		return nil
	}
	return err
}

func (p *Submission) accepted(s contracts.Snapshot) bool {
	id := p.command.RequestID
	for _, r := range s.Runs {
		if r.RequestID == id {
			return true
		}
	}
	for _, q := range s.Queue {
		if q.RequestID == id {
			return true
		}
	}
	for _, messages := range s.Messages {
		if slices.ContainsFunc(messages, func(m contracts.Message) bool { return m.RequestID == id }) {
			return true
		}
	}
	return false
}

// Read only the relevant domains without replacing the active watch's mirror.
// A queued message can become a run between reads, so check the queue first.
func (c *Client) reconcileSend(ctx context.Context, p *Submission, s contracts.Snapshot) (bool, error) {
	c.mu.Lock()
	receipt := p.receipt
	c.mu.Unlock()
	if receipt != nil {
		if err := remote.SendReceiptResult(*receipt.OK, receipt.Error); !errors.Is(err, remote.ErrCommandOutcomeUnknown) {
			return true, err
		}
	}
	if p.accepted(s) {
		return true, nil
	}
	var scope []string
	domains := []contracts.Domain{contracts.DomainRuns}
	if p.command.SessionID != "" {
		scope = []string{p.command.SessionID}
		domains = []contracts.Domain{contracts.DomainQueue, contracts.DomainRuns}
	}
	for _, domain := range domains {
		reply, err := c.client.State(ctx, string(domain), scope...)
		if err != nil {
			return false, err
		}
		var entries []struct{ RequestID string }
		if err := json.Unmarshal(reply.Value, &entries); err != nil {
			return false, err
		}
		for _, entry := range entries {
			if entry.RequestID == p.command.RequestID {
				return true, nil
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := p.receipt; e != nil {
		return true, remote.SendReceiptResult(*e.OK, e.Error)
	}
	return false, nil
}
