package core

import (
	"encoding/json"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type DagNode struct {
	Id    string
	After []string
}

type DagProblemKind string

const (
	DagProblemDuplicate DagProblemKind = "duplicate"
	DagProblemSelfLoop  DagProblemKind = "self_loop"
	DagProblemMissing   DagProblemKind = "missing"
	DagProblemCircle    DagProblemKind = "circle"
)

type DagProblem struct {
	Kind   DagProblemKind `json:"kind"`
	Id     string         `json:"id,omitempty"`
	Other  string         `json:"other,omitempty"`
	Circle []string       `json:"circle,omitempty"`
}

func (p DagProblem) MarshalJSON() ([]byte, error) {
	switch p.Kind {
	case DagProblemDuplicate, DagProblemSelfLoop:
		return json.Marshal(struct {
			Kind DagProblemKind `json:"kind"`
			Id   string         `json:"id"`
		}{p.Kind, p.Id})
	case DagProblemMissing:
		return json.Marshal(struct {
			Kind  DagProblemKind `json:"kind"`
			Id    string         `json:"id"`
			Other string         `json:"other"`
		}{p.Kind, p.Id, p.Other})
	case DagProblemCircle:
		return json.Marshal(struct {
			Kind   DagProblemKind `json:"kind"`
			Circle []string       `json:"circle"`
		}{p.Kind, protocol.NonNilSlice(p.Circle)})
	default:
		return nil, fmt.Errorf("DagProblem: invalid kind %q", p.Kind)
	}
}

func DagIDValid(id string) bool {
	if len(id) == 0 || len(id) > 32 {
		return false
	}
	for i := 0; i < len(id); i++ {
		b := id[i]
		isAlphaNum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if i == 0 {
			if !isAlphaNum {
				return false
			}
		} else {
			if !isAlphaNum && b != '_' && b != '-' {
				return false
			}
		}
	}
	return true
}

func DagProblems(nodes []DagNode) []DagProblem {
	var problems []DagProblem
	ids := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		if ids[n.Id] {
			problems = append(problems, DagProblem{Kind: DagProblemDuplicate, Id: n.Id})
		}
		ids[n.Id] = true
	}
	for _, n := range nodes {
		for _, x := range n.After {
			if x == n.Id {
				problems = append(problems, DagProblem{Kind: DagProblemSelfLoop, Id: n.Id})
			} else if !ids[x] {
				problems = append(problems, DagProblem{Kind: DagProblemMissing, Id: n.Id, Other: x})
			}
		}
	}
	if len(problems) > 0 {
		return problems
	}
	laid := make(map[string]bool, len(nodes))
	for _, layer := range dagLayers(nodes) {
		for _, id := range layer {
			laid[id] = true
		}
	}
	var circle []string
	for _, n := range nodes {
		if !laid[n.Id] {
			circle = append(circle, n.Id)
		}
	}
	if len(circle) > 0 {
		problems = append(problems, DagProblem{Kind: DagProblemCircle, Circle: circle})
	}
	return problems
}

func dagLayers(nodes []DagNode) [][]string {
	known := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		known[n.Id] = true
	}
	depth := make(map[string]int, len(nodes))
	changed := true
	for pass := 0; changed && pass <= len(nodes); pass++ {
		changed = false
		for _, n := range nodes {
			if _, ok := depth[n.Id]; ok {
				continue
			}
			d := 0
			ready := true
			for _, x := range n.After {
				if !known[x] || x == n.Id {
					continue
				}
				nd, ok := depth[x]
				if !ok {
					ready = false
					break
				}
				if nd+1 > d {
					d = nd + 1
				}
			}
			if ready {
				depth[n.Id] = d
				changed = true
			}
		}
	}
	var layers [][]string
	for _, n := range nodes {
		d, ok := depth[n.Id]
		if !ok {
			continue
		}
		for len(layers) <= d {
			layers = append(layers, nil)
		}
		layers[d] = append(layers[d], n.Id)
	}
	var out [][]string
	for _, l := range layers {
		if len(l) > 0 {
			out = append(out, l)
		}
	}
	return out
}

type IssueDepSpec struct {
	Id        protocol.IssueId
	Parent    *protocol.IssueId
	BlockedBy []protocol.IssueId
}

func DependencyProblems(issues []IssueDepSpec) []DagProblem {
	children := make(map[string][]string)
	for _, iss := range issues {
		if iss.Parent != nil {
			children[*iss.Parent] = append(children[*iss.Parent], iss.Id)
		}
	}
	nodes := make([]DagNode, 0, len(issues))
	for _, iss := range issues {
		after := make([]string, 0, len(iss.BlockedBy)+len(children[iss.Id]))
		after = append(after, iss.BlockedBy...)
		after = append(after, children[iss.Id]...)
		nodes = append(nodes, DagNode{Id: iss.Id, After: after})
	}
	return DagProblems(nodes)
}

func BlockedIssues(issue protocol.Issue, issues []protocol.Issue) []protocol.IssueId {
	settled := make(map[string]bool)
	for _, t := range issues {
		if t.Status.IsClosed() {
			settled[t.Id] = true
		}
	}
	out := make([]protocol.IssueId, 0)
	for _, id := range issue.BlockedBy {
		if !settled[id] {
			out = append(out, id)
		}
	}
	return out
}
