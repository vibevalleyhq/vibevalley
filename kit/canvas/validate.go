package canvas

import (
	"fmt"
	"strings"
)

// ValidationIssueKind classifies a JSON Canvas semantic validation error.
type ValidationIssueKind string

const (
	IssueEmptyNodeID              ValidationIssueKind = "empty_node_id"
	IssueDuplicateNodeID          ValidationIssueKind = "duplicate_node_id"
	IssueNonPositiveNodeDimension ValidationIssueKind = "non_positive_node_dimensions"
	IssueInvalidNodeColor         ValidationIssueKind = "invalid_node_color"
	IssueEmptyFilePath            ValidationIssueKind = "empty_file_path"
	IssueInvalidFileSubpath       ValidationIssueKind = "invalid_file_subpath"
	IssueInvalidLinkURL           ValidationIssueKind = "invalid_link_url"
	IssueEmptyGroupBackground     ValidationIssueKind = "empty_group_background"
	IssueEmptyEdgeID              ValidationIssueKind = "empty_edge_id"
	IssueDuplicateEdgeID          ValidationIssueKind = "duplicate_edge_id"
	IssueDanglingEdgeSource       ValidationIssueKind = "dangling_edge_source"
	IssueDanglingEdgeTarget       ValidationIssueKind = "dangling_edge_target"
	IssueInvalidEdgeColor         ValidationIssueKind = "invalid_edge_color"
)

// ValidationIssue describes a single specification violation in a Canvas document.
type ValidationIssue struct {
	Kind           ValidationIssueKind
	Index          int
	FirstIndex     int
	DuplicateIndex int
	NodeID         NodeID
	EdgeID         EdgeID
	MissingNode    NodeID
	Width          int64
	Height         int64
	Value          string
}

// Error formats the validation issue as a human-readable message.
func (i ValidationIssue) Error() string {
	switch i.Kind {
	case IssueEmptyNodeID:
		return fmt.Sprintf("node at index %d has an empty id", i.Index)
	case IssueDuplicateNodeID:
		return fmt.Sprintf("duplicate node id %q at index %d (first seen at %d)", i.NodeID, i.DuplicateIndex, i.FirstIndex)
	case IssueNonPositiveNodeDimension:
		return fmt.Sprintf("node %q has non-positive dimensions (%dx%d)", i.NodeID, i.Width, i.Height)
	case IssueInvalidNodeColor:
		return fmt.Sprintf("node %q has invalid color %q", i.NodeID, i.Value)
	case IssueEmptyFilePath:
		return fmt.Sprintf("file node %q has an empty file path", i.NodeID)
	case IssueInvalidFileSubpath:
		return fmt.Sprintf("file node %q has invalid subpath %q: must start with '#' followed by a heading or block target", i.NodeID, i.Value)
	case IssueInvalidLinkURL:
		return fmt.Sprintf("link node %q has invalid url %q", i.NodeID, i.Value)
	case IssueEmptyGroupBackground:
		return fmt.Sprintf("group node %q has an empty background path", i.NodeID)
	case IssueEmptyEdgeID:
		return fmt.Sprintf("edge at index %d has an empty id", i.Index)
	case IssueDuplicateEdgeID:
		return fmt.Sprintf("duplicate edge id %q at index %d (first seen at %d)", i.EdgeID, i.DuplicateIndex, i.FirstIndex)
	case IssueDanglingEdgeSource:
		return fmt.Sprintf("edge %q references missing fromNode %q", i.EdgeID, i.MissingNode)
	case IssueDanglingEdgeTarget:
		return fmt.Sprintf("edge %q references missing toNode %q", i.EdgeID, i.MissingNode)
	case IssueInvalidEdgeColor:
		return fmt.Sprintf("edge %q has invalid color %q", i.EdgeID, i.Value)
	default:
		return fmt.Sprintf("unknown validation issue (%s)", i.Kind)
	}
}

// ValidationReport collects all validation issues discovered in a Canvas document.
type ValidationReport struct {
	Issues []ValidationIssue
}

// IsEmpty reports whether there are zero validation issues.
func (r *ValidationReport) IsEmpty() bool {
	return r == nil || len(r.Issues) == 0
}

// Len returns the number of validation issues.
func (r *ValidationReport) Len() int {
	if r == nil {
		return 0
	}
	return len(r.Issues)
}

// Error joins all validation issues into a single error message.
func (r *ValidationReport) Error() string {
	if r == nil || len(r.Issues) == 0 {
		return ""
	}
	var b strings.Builder
	for i, issue := range r.Issues {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(issue.Error())
	}
	return b.String()
}

// IsValidSubpath reports whether subpath starts with '#' and has a non-empty target.
func IsValidSubpath(subpath string) bool {
	return strings.HasPrefix(subpath, "#") && len(subpath) > 1
}

// IsValidURL validates RFC 3986 URI scheme syntax (scheme:rest with no ASCII whitespace or control chars).
func IsValidURL(raw string) bool {
	if raw == "" {
		return false
	}
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b <= 0x20 || b == 0x7f {
			return false
		}
	}
	scheme, rest, ok := strings.Cut(raw, ":")
	if !ok || scheme == "" || rest == "" {
		return false
	}
	first := scheme[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z')) {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		b := scheme[i]
		isAlphaNum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if !isAlphaNum && b != '+' && b != '-' && b != '.' {
			return false
		}
	}
	if afterSlashes, hasSlashes := strings.CutPrefix(rest, "//"); hasSlashes {
		return afterSlashes != ""
	}
	return true
}

// ValidateNode appends any semantic issues on node to out.
func ValidateNode(node *Node, index int, out *[]ValidationIssue) {
	if node.ID().IsEmpty() {
		*out = append(*out, ValidationIssue{Kind: IssueEmptyNodeID, Index: index})
	}
	if !node.Bounds().IsPositive() {
		*out = append(*out, ValidationIssue{
			Kind:   IssueNonPositiveNodeDimension,
			NodeID: node.ID(),
			Width:  node.Width(),
			Height: node.Height(),
		})
	}
	if c := node.Color(); c != nil && !c.IsValid() {
		*out = append(*out, ValidationIssue{
			Kind:   IssueInvalidNodeColor,
			NodeID: node.ID(),
			Value:  c.String(),
		})
	}
	switch node.Type {
	case NodeTypeFile:
		if f := node.AsFile(); f != nil {
			if f.File == "" {
				*out = append(*out, ValidationIssue{Kind: IssueEmptyFilePath, NodeID: f.ID})
			}
			if f.Subpath != nil && !IsValidSubpath(*f.Subpath) {
				*out = append(*out, ValidationIssue{
					Kind:   IssueInvalidFileSubpath,
					NodeID: f.ID,
					Value:  *f.Subpath,
				})
			}
		}
	case NodeTypeLink:
		if l := node.AsLink(); l != nil {
			if !IsValidURL(l.URL) {
				*out = append(*out, ValidationIssue{
					Kind:   IssueInvalidLinkURL,
					NodeID: l.ID,
					Value:  l.URL,
				})
			}
		}
	case NodeTypeGroup:
		if g := node.AsGroup(); g != nil {
			if g.Background != nil && *g.Background == "" {
				*out = append(*out, ValidationIssue{Kind: IssueEmptyGroupBackground, NodeID: g.ID})
			}
		}
	}
}

// ValidateEdge appends any semantic issues on edge to out.
func ValidateEdge(edge *Edge, index int, nodeIDs map[NodeID]struct{}, out *[]ValidationIssue) {
	if edge.ID.IsEmpty() {
		*out = append(*out, ValidationIssue{Kind: IssueEmptyEdgeID, Index: index})
	}
	if _, ok := nodeIDs[edge.FromNode]; !ok {
		*out = append(*out, ValidationIssue{
			Kind:        IssueDanglingEdgeSource,
			EdgeID:      edge.ID,
			MissingNode: edge.FromNode,
		})
	}
	if _, ok := nodeIDs[edge.ToNode]; !ok {
		*out = append(*out, ValidationIssue{
			Kind:        IssueDanglingEdgeTarget,
			EdgeID:      edge.ID,
			MissingNode: edge.ToNode,
		})
	}
	if edge.Color != nil && !edge.Color.IsValid() {
		*out = append(*out, ValidationIssue{
			Kind:   IssueInvalidEdgeColor,
			EdgeID: edge.ID,
			Value:  edge.Color.String(),
		})
	}
}

// Validate checks all nodes and edges in canvas and returns *ValidationReport on failure.
func Validate(canvas *Canvas) error {
	if canvas == nil {
		return nil
	}
	var issues []ValidationIssue
	seenNodes := make(map[NodeID]int, len(canvas.Nodes))

	for i := range canvas.Nodes {
		node := &canvas.Nodes[i]
		ValidateNode(node, i, &issues)
		id := node.ID()
		if !id.IsEmpty() {
			if first, dup := seenNodes[id]; dup {
				issues = append(issues, ValidationIssue{
					Kind:           IssueDuplicateNodeID,
					NodeID:         id,
					FirstIndex:     first,
					DuplicateIndex: i,
				})
			} else {
				seenNodes[id] = i
			}
		}
	}

	nodeIDs := make(map[NodeID]struct{}, len(seenNodes))
	for id := range seenNodes {
		nodeIDs[id] = struct{}{}
	}

	seenEdges := make(map[EdgeID]int, len(canvas.Edges))
	for i := range canvas.Edges {
		edge := &canvas.Edges[i]
		ValidateEdge(edge, i, nodeIDs, &issues)
		if !edge.ID.IsEmpty() {
			if first, dup := seenEdges[edge.ID]; dup {
				issues = append(issues, ValidationIssue{
					Kind:           IssueDuplicateEdgeID,
					EdgeID:         edge.ID,
					FirstIndex:     first,
					DuplicateIndex: i,
				})
			} else {
				seenEdges[edge.ID] = i
			}
		}
	}

	if len(issues) == 0 {
		return nil
	}
	return &ValidationReport{Issues: issues}
}
