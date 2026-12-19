package contracts

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"gcode/internal/model"
)

// Clone freezes a command before it crosses a goroutine/queue boundary.
func (c Command) Clone() Command {
	c.Automation = copyPointer(c.Automation)
	c.QuestionAnswers = CloneQuestionAnswers(c.QuestionAnswers)
	c.Resource = c.Resource.Clone()
	c.Goal = copyPointer(c.Goal)
	c.GoalEdit = copyPointer(c.GoalEdit)
	if c.Goal != nil {
		c.Goal.References = slices.Clone(c.Goal.References)
		c.Goal.TokenBudget = copyPointer(c.Goal.TokenBudget)
	}
	if c.GoalEdit != nil {
		c.GoalEdit.TokenBudget = copyPointer(c.GoalEdit.TokenBudget)
	}
	c.Provider = copyPointer(c.Provider)
	c.Reorder = copyPointer(c.Reorder)
	c.Checkout = copyPointer(c.Checkout)
	if c.Provider != nil {
		c.Provider.Provider = model.CloneProvider(c.Provider.Provider)
	}
	c.ProjectCreate = copyPointer(c.ProjectCreate)
	c.Git = copyPointer(c.Git)
	c.Adjustment = copyPointer(c.Adjustment)
	if c.Settings != nil {
		v := *c.Settings
		v.Shortcuts = slices.Clone(v.Shortcuts)
		v.Subagents = CloneSubagentProfiles(v.Subagents)
		v.Hooks = CloneHookRules(v.Hooks)
		v.ModelPicker.Selections = maps.Clone(v.ModelPicker.Selections)
		v.WorkspaceLayouts = CloneWorkspaceLayouts(v.WorkspaceLayouts)
		c.Settings = &v
	}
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
	c.TerminalSize = copyPointer(c.TerminalSize)
	return c
}
func copyPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Validate rejects ambiguous tagged payloads before any state is mutated.
// Per-kind metadata (accepted payloads, validator, tail event and patch
// domains) lives in commandSpecs.
func (c Command) Validate() error {
	spec, ok := CommandSpecFor(c.Kind)
	if !ok {
		return fmt.Errorf("unsupported command %q", c.Kind)
	}
	if err := c.validatePayloads(spec); err != nil {
		return err
	}
	if c.RequestID != "" && !commandAllowsRequestID(spec) {
		return errors.New("conversation request ID does not match command")
	}
	if c.Send != nil {
		if c.Send.Checkout != nil {
			if err := c.Send.Checkout.Validate(); err != nil {
				return err
			}
		}
		if s := c.Send; s.ReplaceMessageID != "" &&
			(s.SessionID == "" || s.RequestID == "" || s.Delivery != "" || s.Checkout != nil) {
			return errors.New("message replacement requires an existing session and a new request")
		}
	}
	if spec.validate != nil {
		return spec.validate(c)
	}
	return nil
}

// CommandSubmission is the request envelope of POST /v1/commands. It exists only
// on the remote boundary: a local same-process caller passes Command straight to
// the core, so the envelope never reaches business code (AGENTS.md §3).
//
// CommandID is what makes a retry safe: the host keeps the first result of an id
// for a bounded window and replays that result instead of executing again (gate
// R14). It is required — a command without one would be a silent hole in the
// idempotency story, so the host refuses it rather than running it unguarded.
//
// ExpectedRevision is required for settings.update and refers to the revision
// of the settings the caller edited. Append-only commands omit it.
type CommandSubmission struct {
	CommandID        string  `json:"commandId"`
	ExpectedRevision uint64  `json:"expectedRevision,omitempty"`
	Command          Command `json:"command"`
}
