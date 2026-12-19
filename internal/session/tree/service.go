package tree

import (
	"context"
	"errors"
)

type Service interface {
	SessionTree(context.Context, string) (View, error)
	SwitchSessionNode(context.Context, string, string) error
	ForkSessionNode(context.Context, Fork) (string, error)
}

type Fork struct {
	SessionID string `json:"sessionId"`
	NodeID    string `json:"nodeId"`
	RequestID string `json:"requestId"`
	Title     string `json:"title"`
	SideChat  bool   `json:"sideChat"`
}

var ErrBusy = errors.New("finish the current task before switching messages")

type Row struct {
	Node
	Depth  int
	Branch bool
	OnPath bool
}

func (v View) Rows() []Row {
	children := make(map[string][]int)
	parents := make(map[string]string, len(v.Nodes))
	for i, node := range v.Nodes {
		children[node.ParentID] = append(children[node.ParentID], i)
		parents[node.ID] = node.ParentID
	}
	path := make(map[string]bool)
	for id := v.LeafID; id != "" && !path[id]; id = parents[id] {
		path[id] = true
	}
	type branch struct{ index, depth int }
	var stack []branch
	push := func(parent string, depth int) {
		next := children[parent]
		if len(next) > 1 && parent != "" {
			depth++
		}
		for i := len(next) - 1; i >= 0; i-- {
			stack = append(stack, branch{next[i], depth})
		}
	}
	push("", 0)
	rows := make([]Row, 0, len(v.Nodes))
	for len(stack) > 0 && len(rows) < len(v.Nodes) {
		last := len(stack) - 1
		item := stack[last]
		stack = stack[:last]
		node := v.Nodes[item.index]
		rows = append(rows, Row{Node: node, Depth: item.depth, Branch: len(children[node.ParentID]) > 1, OnPath: path[node.ID]})
		push(node.ID, item.depth)
	}
	return rows
}
