package tree

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
)

type Target struct {
	Head  string
	Count int
}

// Decode only identity fields, never tool bodies, reasoning or attachments.
type historyLink struct {
	Role      string   `json:"role"`
	ReplyID   string   `json:"replyId"`
	UserInput bool     `json:"userInput"`
	InputIDs  []string `json:"inputIds"`
}

func (j *Journal) View(ctx context.Context) (View, map[string]Target, error) {
	view := View{SessionID: j.Header.ID}
	anchors := make(map[string]Target)
	positions := make(map[string]int)
	recorded := make(map[string]string)
	var active, pending []string
	var head string
	var last json.RawMessage
	var tail previewTail
	link := func(id, role string) {
		if id == "" || recorded[id] != "" {
			return
		}
		recorded[id] = role
		// A streaming message may precede its execution record by a commit.
		// Its first usable revision must include both, even if a new turn starts.
		if n := anchors[id].Count; n > 0 && n <= len(active) && active[n-1] == id {
			pending = append(pending, id)
		}
	}
	for _, e := range j.entries {
		if err := ctx.Err(); err != nil {
			return View{}, nil, err
		}
		switch e.Type {
		case History:
			if e.Cut {
				continue
			}
			var row historyLink
			if err := json.Unmarshal(e.Value, &row); err != nil {
				return View{}, nil, err
			}
			if row.Role == "assistant" {
				link(row.ReplyID, "assistant")
			}
			if row.UserInput {
				for _, id := range row.InputIDs {
					link(id, "user")
				}
			}
		case navigate:
			var target string
			if err := json.Unmarshal(e.Value, &target); err != nil {
				return View{}, nil, err
			}
			if anchors[target].Head != e.ParentID || target == "" {
				return View{}, nil, errors.New("invalid selected session node")
			}
			active = active[:0]
			for id := target; id != ""; id = view.Nodes[positions[id]].ParentID {
				active = append(active, id)
			}
			slices.Reverse(active)
			head, last, tail = e.ParentID, nil, previewTail{}
		case Message:
			if e.Index > len(active) {
				return View{}, nil, errors.New("invalid session message position")
			}
			if e.Cut {
				if e.Index < len(active) {
					last, tail = nil, previewTail{}
				}
				active = active[:max(0, e.Index)]
				continue
			}
			var previousID string
			if e.Prefix != 0 || e.Suffix != 0 {
				if e.Index != len(active)-1 {
					return View{}, nil, errors.New("invalid message delta position")
				}
				previousID = active[e.Index]
				// A different branch may have overwritten this ID. Resolve the
				// selected revision only if a delta needs its original bytes.
				if last == nil {
					rows, _, err := j.Project(head)
					if err != nil {
						return View{}, nil, err
					}
					if e.Index >= len(rows[Message]) {
						return View{}, nil, errors.New("invalid message delta position")
					}
					last = rows[Message][e.Index]
				}
			}
			node, value, err := tail.preview(e, previousID, last)
			if err != nil {
				return View{}, nil, err
			}
			if node.ID == "" {
				node.ID = e.ID
			}
			if node.CreatedAt.IsZero() {
				node.CreatedAt = e.Timestamp
			}
			if e.Index > 0 {
				node.ParentID = active[e.Index-1]
			}
			if i, ok := positions[node.ID]; ok {
				if view.Nodes[i].ParentID != node.ParentID {
					return View{}, nil, errors.New("session node has conflicting parents")
				}
				view.Nodes[i] = node
				if e.Index == len(active)-1 {
					pending = append(pending, node.ID)
				}
			} else {
				positions[node.ID] = len(view.Nodes)
				view.Nodes = append(view.Nodes, node)
				pending = append(pending, node.ID)
				anchors[node.ID] = Target{Count: e.Index + 1}
			}
			if e.Index == len(active) {
				active = append(active, node.ID)
			} else {
				active[e.Index] = node.ID
			}
			if e.Index == len(active)-1 {
				last = value
			}
		case commit:
			head = e.ID
			for _, id := range pending {
				anchors[id] = Target{Head: e.ID, Count: anchors[id].Count}
			}
			pending = pending[:0]
			view.LeafID = ""
			if len(active) > 0 {
				view.LeafID = active[len(active)-1]
				anchors[view.LeafID] = Target{Head: e.ID, Count: len(active)}
			}
		}
	}
	view.keepRecorded(recorded, anchors)
	return view, anchors, nil
}

// Replay needs the original positions, including presentation-only messages.
// Collapse those edges only after all branches have been reconstructed.
func (view *View) keepRecorded(recorded map[string]string, anchors map[string]Target) {
	parents := make(map[string]string)
	visible := view.Nodes[:0]
	for _, node := range view.Nodes {
		if parent, hidden := parents[node.ParentID]; hidden {
			node.ParentID = parent
		}
		if role, found := recorded[node.ID]; !found || role != node.Role {
			parents[node.ID] = node.ParentID
			delete(anchors, node.ID)
			continue
		}
		visible = append(visible, node)
	}
	if parent, hidden := parents[view.LeafID]; hidden {
		view.LeafID = parent
	}
	clear(view.Nodes[len(visible):])
	view.Nodes = visible
}
