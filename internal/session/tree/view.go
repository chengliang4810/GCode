package tree

import (
	"encoding/json"
	"errors"
	"slices"
)

type Target struct {
	Head  string
	Count int
}

func (j *Journal) View(preview func(json.RawMessage) (Node, error)) (View, map[string]Target, error) {
	view := View{SessionID: j.Header.ID}
	anchors := make(map[string]Target)
	positions := make(map[string]int)
	latest := make(map[string]json.RawMessage)
	var active, pending []string
	for _, e := range j.entries {
		switch e.Type {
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
		case Message:
			if e.Index > len(active) {
				return View{}, nil, errors.New("invalid session message position")
			}
			if e.Cut {
				active = active[:max(0, e.Index)]
				continue
			}
			value := e.Value
			if e.Prefix != 0 || e.Suffix != 0 {
				if e.Index != len(active)-1 {
					return View{}, nil, errors.New("invalid message delta position")
				}
				var err error
				value, err = e.expand(latest[active[e.Index]])
				if err != nil {
					return View{}, nil, err
				}
			}
			node, err := preview(value)
			if err != nil {
				return View{}, nil, err
			}
			if node.ID == "" {
				node.ID = e.ID
			}
			if node.CreatedAt.IsZero() {
				node.CreatedAt = e.Timestamp
			}
			latest[node.ID] = value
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
		case commit:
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
	return view, anchors, nil
}
