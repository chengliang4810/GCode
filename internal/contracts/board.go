package contracts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

type BoardColumn string

const (
	BoardTodo        BoardColumn = "todo"
	BoardDoing       BoardColumn = "doing"
	BoardReview      BoardColumn = "review"
	BoardDone        BoardColumn = "done"
	BoardMaxParallel             = 20
)

type Board struct {
	ID        string      `json:"id"`
	ProjectID string      `json:"projectId"`
	Name      string      `json:"name"`
	Agent     string      `json:"agent,omitempty"`
	ModelID   string      `json:"modelId,omitempty"`
	AutoRun   bool        `json:"autoRun"`
	Parallel  int         `json:"parallel"`
	Pause     string      `json:"pause,omitempty"`
	Cards     []BoardCard `json:"cards"`
	CreatedAt time.Time   `json:"createdAt"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

type BoardCard struct {
	ID             string           `json:"id"`
	Title          string           `json:"title"`
	Body           string           `json:"body,omitempty"`
	Agent          string           `json:"agent,omitempty"`
	AssignedAgent  string           `json:"assignedAgent,omitempty"`
	ModelID        string           `json:"modelId,omitempty"`
	ReasoningLevel string           `json:"reasoningLevel,omitempty"`
	Column         BoardColumn      `json:"column"`
	SessionID      string           `json:"sessionId,omitempty"`
	DispatchID     string           `json:"dispatchId,omitempty"`
	NeedsYou       bool             `json:"needsYou,omitempty"`
	Result         string           `json:"result,omitempty"`
	Error          string           `json:"error,omitempty"`
	Feedback       string           `json:"feedback,omitempty"`
	History        []BoardCardEvent `json:"history,omitempty"`
	CreatedAt      time.Time        `json:"createdAt"`
	UpdatedAt      time.Time        `json:"updatedAt"`
	StartedAt      time.Time        `json:"startedAt,omitzero"`
	FinishedAt     time.Time        `json:"finishedAt,omitzero"`
}

type BoardCardEvent struct {
	At        time.Time   `json:"at"`
	Column    BoardColumn `json:"column"`
	SessionID string      `json:"sessionId,omitempty"`
	Note      string      `json:"note,omitempty"`
}

func (b Board) Clone() Board {
	b.Cards = slices.Clone(b.Cards)
	for i := range b.Cards {
		b.Cards[i].History = slices.Clone(b.Cards[i].History)
	}
	return b
}

type EditBoardAction string

const (
	SaveBoard       EditBoardAction = "saveBoard"
	DeleteBoard     EditBoardAction = "deleteBoard"
	SetBoardAutoRun EditBoardAction = "setAutoRun"
	SaveBoardCard   EditBoardAction = "saveCard"
	DeleteBoardCard EditBoardAction = "deleteCard"
	MoveBoardCard   EditBoardAction = "moveCard"
	StartBoardCard  EditBoardAction = "startCard"
	AcceptBoardCard EditBoardAction = "acceptCard"
	RejectBoardCard EditBoardAction = "rejectCard"
)

// SaveBoard and SaveBoardCard use the payload ID for updates, or an empty ID for creation.
// Index is zero-based within Column. A nil index preserves order in the same column.
type EditBoard struct {
	Action   EditBoardAction `json:"action"`
	BoardID  string          `json:"boardId,omitempty"`
	CardID   string          `json:"cardId,omitempty"`
	Board    *Board          `json:"board,omitempty"`
	Card     *BoardCard      `json:"card,omitempty"`
	Column   BoardColumn     `json:"column,omitempty"`
	Index    *int            `json:"index,omitempty"`
	Feedback string          `json:"feedback,omitempty"`
	AutoRun  *bool           `json:"autoRun,omitempty"`
}

func (c EditBoard) Apply(ctx context.Context, service Mutations) error {
	return service.EditBoard(ctx, c)
}

func (c EditBoard) Clone() EditBoard {
	if c.Board != nil {
		b := c.Board.Clone()
		c.Board = &b
	}
	if c.Card != nil {
		c.Card = copyPointer(c.Card)
		c.Card.History = slices.Clone(c.Card.History)
	}
	c.AutoRun = copyPointer(c.AutoRun)
	c.Index = copyPointer(c.Index)
	return c
}

func (c EditBoard) Freeze() Operation { return c.Clone() }

func (c EditBoard) Validate() error {
	if c.Action != SaveBoard && strings.TrimSpace(c.BoardID) == "" {
		return errors.New("board ID is required")
	}
	if (c.Board != nil) != (c.Action == SaveBoard) || (c.Card != nil) != (c.Action == SaveBoardCard) {
		return errors.New("invalid board edit payload")
	}
	if (c.AutoRun != nil) != (c.Action == SetBoardAutoRun) {
		return errors.New("invalid board auto-run payload")
	}
	if c.Index != nil && *c.Index < 0 {
		return errors.New("invalid board card index")
	}
	switch c.Action {
	case SaveBoard:
		if c.BoardID != "" && c.BoardID != c.Board.ID {
			return errors.New("board ID does not match its payload")
		}
		if strings.TrimSpace(c.Board.ProjectID) == "" || strings.TrimSpace(c.Board.Name) == "" {
			return errors.New("board project ID and name are required")
		}
		if c.Board.Parallel < 0 || c.Board.Parallel > BoardMaxParallel {
			return errors.New("invalid board parallel limit")
		}
	case DeleteBoard, SetBoardAutoRun:
	case SaveBoardCard:
		if c.CardID != "" && c.CardID != c.Card.ID {
			return errors.New("card ID does not match its payload")
		}
		if strings.TrimSpace(c.Card.Title) == "" {
			return errors.New("board card title is required")
		}
	case MoveBoardCard, StartBoardCard, AcceptBoardCard, RejectBoardCard, DeleteBoardCard:
		if strings.TrimSpace(c.CardID) == "" {
			return errors.New("board card ID is required")
		}
		if c.Action == MoveBoardCard {
			switch c.Column {
			case BoardTodo, BoardDoing, BoardReview, BoardDone:
			default:
				return errors.New("invalid board column")
			}
		}
	default:
		return errors.New("unknown board edit action")
	}
	return nil
}
