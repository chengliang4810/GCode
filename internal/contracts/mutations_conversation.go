package contracts

import (
	"context"
	"errors"
	"slices"
	"strings"
)

type ConversationMutations interface {
	CreateSession(context.Context, CreateSession) error
	ForkSession(context.Context, ForkSession) error
	UpdateSession(context.Context, UpdateSession) error
	AcknowledgeSession(context.Context, AcknowledgeSession) error
	ArchiveSession(context.Context, ArchiveSession) error
	DeleteSession(context.Context, DeleteSession) error
	RetrySessionStorage(context.Context, RetrySessionStorage) error
	ReorderSession(context.Context, ReorderSession) error
	ReorderProjectSession(context.Context, ReorderProjectSession) error
	CreateGroup(context.Context, CreateGroup) error
	RenameGroup(context.Context, RenameGroup) error
	DeleteGroup(context.Context, DeleteGroup) error
	ReorderGroup(context.Context, ReorderGroup) error
	SendMessage(context.Context, SendMessage) error
	StopMessage(context.Context, StopMessage) error
	RetryMessage(context.Context, RetryMessage) error
	AnswerQuestion(context.Context, AnswerQuestion) error
	RemoveQueuedMessage(context.Context, RemoveQueuedMessage) error
	SteerQueuedMessage(context.Context, SteerQueuedMessage) error
	EditQueuedMessage(context.Context, EditQueuedMessage) error
	MoveQueuedMessage(context.Context, MoveQueuedMessage) error
	StopTask(context.Context, StopTask) error
	ReleaseAttachment(context.Context, ReleaseAttachment) error
	UpdateGoal(context.Context, UpdateGoal) error
}

type CreateSession struct {
	ProjectID string `json:"projectId,omitempty"`
	Name      string `json:"name,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

func (c CreateSession) Apply(ctx context.Context, to Mutations) error {
	return to.CreateSession(ctx, c)
}

func (c CreateSession) Freeze() Operation { return c }

type ForkSessionAction uint8

const (
	ForkBranch ForkSessionAction = iota + 1
	ForkSideChat
)

type ForkSession struct {
	Action    ForkSessionAction `json:"-"`
	SessionID string            `json:"sessionId,omitempty"`
	Name      string            `json:"name,omitempty"`
	RequestID string            `json:"requestId,omitempty"`
	Checkout  *CheckoutPlan     `json:"checkout,omitempty"`
}

func (c ForkSession) Apply(ctx context.Context, to Mutations) error { return to.ForkSession(ctx, c) }

func (c ForkSession) Clone() ForkSession {
	c.Checkout = copyPointer(c.Checkout)
	return c
}

func (c ForkSession) Freeze() Operation { return c.Clone() }

func (c ForkSession) TargetSessionID() string { return c.SessionID }

func (c ForkSession) Validate() error {
	switch c.Action {
	case ForkBranch:
		if c.SessionID == "" {
			return errors.New("parent session ID is required")
		}
		if c.Checkout != nil {
			if err := c.Checkout.Validate(); err != nil {
				return err
			}
			if c.Checkout.Kind != CheckoutNew {
				return errors.New("a new conversation branch requires a new checkout")
			}
		}
		return nil
	case ForkSideChat:
		if c.Checkout != nil {
			return errors.New("a side chat uses its parent checkout")
		}
		if c.SessionID == "" {
			return errors.New("parent session ID is required")
		}
		return nil
	}
	return errors.New("unknown fork session action")
}

type UpdateSession struct {
	Session *SessionUpdate `json:"session,omitempty"`
	Version uint64         `json:"version,omitempty"`
	ID      string         `json:"id,omitempty"`
}

func (c UpdateSession) Apply(ctx context.Context, to Mutations) error {
	return to.UpdateSession(ctx, c)
}

func (c UpdateSession) Clone() UpdateSession {
	if c.Session != nil {
		v := *c.Session
		v.Title = copyPointer(v.Title)
		v.Pinned = copyPointer(v.Pinned)
		v.Archived = copyPointer(v.Archived)
		v.Unread = copyPointer(v.Unread)
		v.PinOrder = copyPointer(v.PinOrder)
		v.GroupID = copyPointer(v.GroupID)
		v.GroupOrder = copyPointer(v.GroupOrder)
		v.ModelID = copyPointer(v.ModelID)
		v.ReasoningLevel = copyPointer(v.ReasoningLevel)
		v.Branch = copyPointer(v.Branch)
		v.DeviceID = copyPointer(v.DeviceID)
		v.WorktreeID = copyPointer(v.WorktreeID)
		c.Session = &v
	}
	return c
}

func (c UpdateSession) Freeze() Operation { return c.Clone() }

func (c UpdateSession) TargetSessionID() string {
	if c.Session == nil {
		return ""
	}
	return c.Session.ID
}

func (c UpdateSession) Validate() error {
	if c.Session == nil || c.Session.ID == "" {
		return errors.New("session payload with ID is required")
	}
	return nil
}

type AcknowledgeSession struct {
	SessionID string `json:"sessionId,omitempty"`
}

func (c AcknowledgeSession) Apply(ctx context.Context, to Mutations) error {
	return to.AcknowledgeSession(ctx, c)
}

func (c AcknowledgeSession) Freeze() Operation { return c }

func (c AcknowledgeSession) TargetSessionID() string { return c.SessionID }

func (c AcknowledgeSession) Validate() error {
	if c.SessionID == "" {
		return errors.New("session ID is required")
	}
	return nil
}

type ArchiveSession struct {
	ID      string `json:"id,omitempty"`
	Enabled bool   `json:"enabled"`
}

func (c ArchiveSession) Apply(ctx context.Context, to Mutations) error {
	return to.ArchiveSession(ctx, c)
}

func (c ArchiveSession) Freeze() Operation { return c }

func (c ArchiveSession) TargetSessionID() string { return c.ID }

func (c ArchiveSession) Validate() error {
	if c.ID == "" {
		return errors.New("object ID is required")
	}
	return nil
}

type DeleteSession struct {
	ID string `json:"id,omitempty"`
}

func (c DeleteSession) Apply(ctx context.Context, to Mutations) error {
	return to.DeleteSession(ctx, c)
}

func (c DeleteSession) Freeze() Operation { return c }

func (c DeleteSession) TargetSessionID() string { return c.ID }

func (c DeleteSession) Validate() error {
	if c.ID == "" {
		return errors.New("object ID is required")
	}
	return nil
}

type RetrySessionStorage struct {
	SessionID string `json:"sessionId,omitempty"`
}

func (c RetrySessionStorage) Apply(ctx context.Context, to Mutations) error {
	return to.RetrySessionStorage(ctx, c)
}

func (c RetrySessionStorage) Freeze() Operation { return c }

func (c RetrySessionStorage) TargetSessionID() string { return c.SessionID }

func (c RetrySessionStorage) Validate() error {
	if c.SessionID == "" {
		return errors.New("session ID is required")
	}
	return nil
}

type ReorderSession struct {
	Reorder *ReorderInput `json:"reorder,omitempty"`
}

func (c ReorderSession) Apply(ctx context.Context, to Mutations) error {
	return to.ReorderSession(ctx, c)
}

func (c ReorderSession) Clone() ReorderSession {
	c.Reorder = copyPointer(c.Reorder)
	return c
}

func (c ReorderSession) Freeze() Operation { return c.Clone() }

func (c ReorderSession) Validate() error {
	if c.Reorder == nil {
		return errors.New("reorder payload is required")
	}
	return c.Reorder.Validate(SessionOrder)
}

type ReorderProjectSession struct {
	Reorder *ReorderInput `json:"reorder,omitempty"`
}

func (c ReorderProjectSession) Apply(ctx context.Context, to Mutations) error {
	return to.ReorderProjectSession(ctx, c)
}

func (c ReorderProjectSession) Clone() ReorderProjectSession {
	c.Reorder = copyPointer(c.Reorder)
	return c
}

func (c ReorderProjectSession) Freeze() Operation { return c.Clone() }

func (c ReorderProjectSession) Validate() error {
	if c.Reorder == nil {
		return errors.New("reorder payload is required")
	}
	return c.Reorder.Validate(ProjectSessionOrder)
}

type CreateGroup struct {
	Text string `json:"text,omitempty"`
}

func (c CreateGroup) Apply(ctx context.Context, to Mutations) error { return to.CreateGroup(ctx, c) }

func (c CreateGroup) Freeze() Operation { return c }

func (c CreateGroup) Validate() error {
	if strings.TrimSpace(c.Text) == "" {
		return errors.New("group title is required")
	}
	return nil
}

type RenameGroup struct {
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"`
}

func (c RenameGroup) Apply(ctx context.Context, to Mutations) error { return to.RenameGroup(ctx, c) }

func (c RenameGroup) Freeze() Operation { return c }

func (c RenameGroup) Validate() error {
	if c.ID == "" {
		return errors.New("group ID is required")
	}
	if strings.TrimSpace(c.Text) == "" {
		return errors.New("group title is required")
	}
	return nil
}

type DeleteGroup struct {
	ID string `json:"id,omitempty"`
}

func (c DeleteGroup) Apply(ctx context.Context, to Mutations) error { return to.DeleteGroup(ctx, c) }

func (c DeleteGroup) Freeze() Operation { return c }

func (c DeleteGroup) Validate() error {
	if c.ID == "" {
		return errors.New("group ID is required")
	}
	return nil
}

type ReorderGroup struct {
	Reorder *ReorderInput `json:"reorder,omitempty"`
}

func (c ReorderGroup) Apply(ctx context.Context, to Mutations) error { return to.ReorderGroup(ctx, c) }

func (c ReorderGroup) Clone() ReorderGroup {
	c.Reorder = copyPointer(c.Reorder)
	return c
}

func (c ReorderGroup) Freeze() Operation { return c.Clone() }

func (c ReorderGroup) Validate() error {
	if c.Reorder == nil {
		return errors.New("reorder payload is required")
	}
	return c.Reorder.Validate(GroupOrder)
}

type SendMessage struct {
	ProjectID string       `json:"projectId,omitempty"`
	Send      *SendRequest `json:"send,omitempty"`
}

func (c SendMessage) Apply(ctx context.Context, to Mutations) error { return to.SendMessage(ctx, c) }

func (c SendMessage) Clone() SendMessage {
	if c.Send != nil {
		v := *c.Send
		v.Checkout = copyPointer(v.Checkout)
		v.Annotations = slices.Clone(v.Annotations)
		for i := range v.Annotations {
			v.Annotations[i] = v.Annotations[i].Bounded()
		}
		v.Attachments = slices.Clone(v.Attachments)
		c.Send = &v
	}
	return c
}

func (c SendMessage) Freeze() Operation { return c.Clone() }

func (c SendMessage) TargetSessionID() string {
	if c.Send == nil {
		return ""
	}
	return c.Send.SessionID
}

func (c SendMessage) Validate() error {
	if c.Send == nil {
		return errors.New("send payload is required")
	}
	if c.Send.Delivery != "" && c.Send.Delivery != DeliveryFollowUp && c.Send.Delivery != DeliverySteer {
		return errors.New("invalid message delivery")
	}
	if c.Send.Checkout != nil {
		if err := c.Send.Checkout.Validate(); err != nil {
			return err
		}
	}
	if c.Send.ReplaceMessageID != "" && (c.Send.SessionID == "" || c.Send.RequestID == "" || c.Send.Delivery != "" || c.Send.Checkout != nil) {
		return errors.New("message replacement requires an existing session and a new request")
	}
	return nil
}

type StopMessage struct {
	SessionID string `json:"sessionId,omitempty"`
}

func (c StopMessage) Apply(ctx context.Context, to Mutations) error { return to.StopMessage(ctx, c) }

func (c StopMessage) Freeze() Operation { return c }

func (c StopMessage) TargetSessionID() string { return c.SessionID }

func (c StopMessage) Validate() error {
	if c.SessionID == "" {
		return errors.New("session ID is required")
	}
	return nil
}

type RetryMessage struct {
	SessionID string `json:"sessionId,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

func (c RetryMessage) Apply(ctx context.Context, to Mutations) error { return to.RetryMessage(ctx, c) }

func (c RetryMessage) Freeze() Operation { return c }

func (c RetryMessage) TargetSessionID() string { return c.SessionID }

func (c RetryMessage) Validate() error {
	if c.SessionID == "" {
		return errors.New("session ID is required")
	}
	return nil
}

type AnswerQuestion struct {
	SessionID       string           `json:"sessionId,omitempty"`
	ID              string           `json:"id,omitempty"`
	QuestionAnswers []QuestionAnswer `json:"questionAnswers,omitempty"`
}

func (c AnswerQuestion) Apply(ctx context.Context, to Mutations) error {
	return to.AnswerQuestion(ctx, c)
}

func (c AnswerQuestion) Clone() AnswerQuestion {
	c.QuestionAnswers = CloneQuestionAnswers(c.QuestionAnswers)
	return c
}

func (c AnswerQuestion) Freeze() Operation { return c.Clone() }

func (c AnswerQuestion) TargetSessionID() string { return c.SessionID }

func (c AnswerQuestion) Validate() error {
	if c.SessionID == "" || c.ID == "" {
		return errors.New("session and question IDs are required")
	}
	return nil
}

type RemoveQueuedMessage struct {
	ID        string `json:"id,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
}

func (c RemoveQueuedMessage) Apply(ctx context.Context, to Mutations) error {
	return to.RemoveQueuedMessage(ctx, c)
}

func (c RemoveQueuedMessage) Freeze() Operation { return c }

func (c RemoveQueuedMessage) TargetSessionID() string { return c.SessionID }

func (c RemoveQueuedMessage) Validate() error {
	if c.ID == "" {
		return errors.New("object ID is required")
	}
	return nil
}

type SteerQueuedMessage struct {
	ID        string `json:"id,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
}

func (c SteerQueuedMessage) Apply(ctx context.Context, to Mutations) error {
	return to.SteerQueuedMessage(ctx, c)
}

func (c SteerQueuedMessage) Freeze() Operation { return c }

func (c SteerQueuedMessage) TargetSessionID() string { return c.SessionID }

func (c SteerQueuedMessage) Validate() error {
	if c.ID == "" {
		return errors.New("object ID is required")
	}
	return nil
}

type EditQueuedMessage struct {
	ID        string `json:"id,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Text      string `json:"text,omitempty"`
}

func (c EditQueuedMessage) Apply(ctx context.Context, to Mutations) error {
	return to.EditQueuedMessage(ctx, c)
}

func (c EditQueuedMessage) Freeze() Operation { return c }

func (c EditQueuedMessage) TargetSessionID() string { return c.SessionID }

func (c EditQueuedMessage) Validate() error {
	if c.ID == "" {
		return errors.New("object ID is required")
	}
	return nil
}

type MoveQueuedMessage struct {
	SessionID string        `json:"sessionId,omitempty"`
	Reorder   *ReorderInput `json:"reorder,omitempty"`
}

func (c MoveQueuedMessage) Apply(ctx context.Context, to Mutations) error {
	return to.MoveQueuedMessage(ctx, c)
}

func (c MoveQueuedMessage) Clone() MoveQueuedMessage {
	c.Reorder = copyPointer(c.Reorder)
	return c
}

func (c MoveQueuedMessage) Freeze() Operation { return c.Clone() }

func (c MoveQueuedMessage) TargetSessionID() string { return c.SessionID }

func (c MoveQueuedMessage) Validate() error {
	if c.Reorder == nil {
		return errors.New("reorder payload is required")
	}
	return c.Reorder.Validate(QueueOrder)
}

type StopTask struct {
	SessionID string `json:"sessionId,omitempty"`
	ID        string `json:"id,omitempty"`
}

func (c StopTask) Apply(ctx context.Context, to Mutations) error { return to.StopTask(ctx, c) }

func (c StopTask) Freeze() Operation { return c }

func (c StopTask) TargetSessionID() string { return c.SessionID }

func (c StopTask) Validate() error {
	if c.SessionID == "" || c.ID == "" {
		return errors.New("session ID and task ID are required")
	}
	return nil
}

type ReleaseAttachment struct {
	ID string `json:"id,omitempty"`
}

func (c ReleaseAttachment) Apply(ctx context.Context, to Mutations) error {
	return to.ReleaseAttachment(ctx, c)
}

func (c ReleaseAttachment) Freeze() Operation { return c }

func (c ReleaseAttachment) Validate() error {
	if c.ID == "" {
		return errors.New("object ID is required")
	}
	return nil
}

type GoalAction uint8

const (
	GoalSet GoalAction = iota + 1
	GoalReplace
	GoalEdit
	GoalPause
	GoalResume
	GoalClear
)

type UpdateGoal struct {
	Action    GoalAction     `json:"-"`
	ID        string         `json:"id,omitempty"`
	SessionID string         `json:"sessionId,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
	Goal      *GoalInput     `json:"goal,omitempty"`
	GoalEdit  *GoalEditInput `json:"goalEdit,omitempty"`
}

func (c UpdateGoal) Apply(ctx context.Context, to Mutations) error { return to.UpdateGoal(ctx, c) }

func (c UpdateGoal) Clone() UpdateGoal {
	c.Goal = copyPointer(c.Goal)
	if c.Goal != nil {
		c.Goal.References = slices.Clone(c.Goal.References)
		c.Goal.TokenBudget = copyPointer(c.Goal.TokenBudget)
	}
	c.GoalEdit = copyPointer(c.GoalEdit)
	if c.GoalEdit != nil {
		c.GoalEdit.TokenBudget = copyPointer(c.GoalEdit.TokenBudget)
	}
	return c
}

func (c UpdateGoal) Freeze() Operation { return c.Clone() }

func (c UpdateGoal) TargetSessionID() string { return c.SessionID }

func (c UpdateGoal) Validate() error {
	switch c.Action {
	case GoalSet, GoalReplace:
		if c.SessionID == "" || c.Goal == nil || c.GoalEdit != nil {
			return errors.New("a session and goal payload are required")
		}
		return c.Goal.Validate()
	case GoalEdit:
		if c.SessionID == "" || c.ID == "" || c.GoalEdit == nil || c.Goal != nil {
			return errors.New("a session, goal ID and edit payload are required")
		}
		return c.GoalEdit.Validate()
	case GoalPause, GoalResume, GoalClear:
		if c.SessionID == "" || c.ID == "" || c.Goal != nil || c.GoalEdit != nil {
			return errors.New("a session and goal ID are required")
		}
		return nil
	}
	return errors.New("unknown goal action")
}
