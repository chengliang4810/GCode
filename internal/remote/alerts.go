package remote

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/projection"
)

type Alert struct {
	ID, Kind, Title                         string
	SessionID, BoardID, CardID, OperationID string
	At                                      int64
	Pending                                 bool
}

type AlertView struct {
	Alerts  []Alert
	Offline bool
	Error   string
}

// 每次重连重建待办集合和最近的运行结果，不消费其他设备的提醒。
func Alerts(s contracts.Snapshot) []Alert {
	out := []Alert{}
	sessions := make(map[string]string, len(s.Sessions))
	for _, v := range s.Sessions {
		if v.Archived {
			continue
		}
		if v.Status == contracts.AwaitingInput && v.PendingQuestionID != "" {
			out = append(out, Alert{ID: "question:" + v.PendingQuestionID, Kind: "question", SessionID: v.ID, Title: v.Title, Pending: true, At: v.UpdatedAt.UnixMilli()})
		}
		if !v.ManagedExecution() {
			sessions[v.ID] = v.Title
		}
	}
	const limit = 64
	results := make([]Alert, 0, min(limit, len(s.Runs)))
	compare := func(a, b Alert) int {
		if n := cmp.Compare(b.At, a.At); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	}
	for i := len(s.Runs) - 1; i >= 0; i-- {
		r := s.Runs[i]
		title, ok := sessions[r.SessionID]
		if !ok {
			continue
		}
		switch r.Status {
		case contracts.RunStatusCompleted, contracts.RunStatusFailed, contracts.RunStatusInterrupted:
		default:
			continue
		}
		at := r.StartedAt
		if r.FinishedAt != nil {
			at = *r.FinishedAt
		}
		candidate := Alert{Kind: r.Status, Title: title, SessionID: r.SessionID, At: at.UnixMilli()}
		if len(results) == limit && candidate.At < results[limit-1].At {
			continue
		}
		candidate.ID = r.Status + ":" + r.ID
		position, _ := slices.BinarySearchFunc(results, candidate, compare)
		if position == limit {
			continue
		}
		if len(results) == limit {
			results = results[:limit-1]
		}
		results = slices.Insert(results, position, candidate)
	}
	out = append(out, results...)
	for _, b := range s.Boards {
		for _, c := range b.Cards {
			if c.Column != contracts.BoardReview {
				continue
			}
			at := c.FinishedAt
			for i := len(c.History) - 1; i >= 0 && c.History[i].Column == contracts.BoardReview; i-- {
				at = c.History[i].At
			}
			if at.IsZero() {
				at = c.UpdatedAt
			}
			kind := "review"
			if c.Error != "" {
				kind = "failed"
			}
			out = append(out, Alert{ID: fmt.Sprintf("%s:%s:%s:%d", kind, b.ID, c.ID, at.UnixNano()), Kind: kind, BoardID: b.ID, CardID: c.ID, Title: c.Title, At: at.UnixMilli(), Pending: true})
		}
	}
	for _, op := range s.Legion.Operations {
		var kind string
		switch op.Stage {
		case contracts.LegionAwaitingPlan:
			kind = "approval"
		case contracts.LegionChangesRequested:
			kind = "changes"
		case contracts.LegionAwaitingAcceptance:
			kind = "acceptance"
		case contracts.LegionFailed:
			kind = "failed"
		default:
			continue
		}
		out = append(out, Alert{ID: fmt.Sprintf("%s:%s:%d:%d", kind, op.ID, op.Round, op.UpdatedAt.UnixNano()), Kind: kind, OperationID: op.ID, Title: op.SquadName, At: op.UpdatedAt.UnixMilli(), Pending: true})
	}
	return out
}

type alertProjection struct {
	state contracts.Snapshot
	last  []Alert
}

func (a *alertProjection) update(e contracts.Event) []byte {
	if e.Snapshot != nil {
		s := e.Snapshot
		a.state = contracts.Snapshot{Sessions: s.Sessions, Runs: s.Runs, Boards: s.Boards, Legion: s.Legion}
	} else {
		u, ok := e.Update.(*projection.Sections)
		if !ok {
			return nil
		}
		changed := false
		for _, d := range u.Domains {
			switch d {
			case contracts.DomainSessions:
				a.state.Sessions = u.State.Sessions
			case contracts.DomainRuns:
				a.state.Runs = u.State.Runs
			case contracts.DomainBoards:
				a.state.Boards = u.State.Boards
			case contracts.DomainLegion:
				a.state.Legion = u.State.Legion
			default:
				continue
			}
			changed = true
		}
		if !changed {
			return nil
		}
	}
	alerts := Alerts(a.state)
	if a.last != nil && slices.Equal(alerts, a.last) {
		return nil
	}
	a.last = alerts
	data, _ := json.Marshal(AlertView{Alerts: alerts})
	return data
}

func (c *Client) WatchAlerts(ctx context.Context, publish func(AlertView)) {
	ctx, cancel := c.streamContext(ctx)
	defer cancel()
	var backoff reconnectBackoff
	offline := false
	for ctx.Err() == nil {
		body, err := c.openEventStream(ctx, "/v1/alerts", eventCursor{}, eventReadTimeout)
		if errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrProtocol) || errors.Is(err, ErrScope) {
			publish(AlertView{Alerts: []Alert{}, Error: err.Error(), Offline: true})
			return
		}
		if err == nil {
			scanner := bufio.NewScanner(body)
			scanner.Buffer(nil, projectionLimit)
			for scanner.Scan() {
				data, ok := bytes.CutPrefix(scanner.Bytes(), []byte("data: "))
				if !ok {
					continue
				}
				var v AlertView
				if json.Unmarshal(data, &v) != nil || v.Alerts == nil {
					break
				}
				backoff.reset()
				offline = false
				publish(v)
			}
			_ = body.Close()
		}
		if ctx.Err() != nil {
			return
		}
		if !offline {
			publish(AlertView{Offline: true, Alerts: []Alert{}})
			offline = true
		}
		if !waitReconnect(ctx, c.wake, backoff.next()) {
			return
		}
	}
}
