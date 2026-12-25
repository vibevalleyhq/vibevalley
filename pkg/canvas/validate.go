package canvas

import (
	"fmt"
	"strings"
)

// ValidationIssueKind classifies a JSON Canvas semantic validation error.
type validationIssueKind string

const (
	issueEmptyNodeID              validationIssueKind = "empty_node_id"
	issueDuplicateNodeID          validationIssueKind = "duplicate_node_id"
	issueNonPositiveNodeDimension validationIssueKind = "non_positive_node_dimensions"
	issueInvalidNodeColor         validationIssueKind = "invalid_node_color"
	issueEmptyFilePath            validationIssueKind = "empty_file_path"
	issueInvalidFileSubpath       validationIssueKind = "invalid_file_subpath"
	issueInvalidLinkURL           validationIssueKind = "invalid_link_url"
	issueEmptyGroupBackground     validationIssueKind = "empty_group_background"
	issueEmptyEdgeID              validationIssueKind = "empty_edge_id"
	issueDuplicateEdgeID          validationIssueKind = "duplicate_edge_id"
	issueDanglingEdgeSource       validationIssueKind = "dangling_edge_source"
	issueDanglingEdgeTarget       validationIssueKind = "dangling_edge_target"
	issueInvalidEdgeColor         validationIssueKind = "invalid_edge_color"
)

// ValidationIssue describes a single specification violation in a Canvas document.
type validationIssue struct {
	Kind           validationIssueKind
	Index          int
	FirstIndex     int
	DuplicateIndex int
	NodeID         intNodeID
	EdgeID         edgeID
	MissingNode    intNodeID
	Width          int64
	Height         int64
	Value          string
}

// Error formats the validation issue as a human-readable message.
func (i validationIssue) Error() string {
	switch i.Kind {
	case issueEmptyNodeID:
		return fmt.Sprintf("node at index %d has an empty id", i.Index)
	case issueDuplicateNodeID:
		return fmt.Sprintf("duplicate node id %q at index %d (first seen at %d)", i.NodeID, i.DuplicateIndex, i.FirstIndex)
	case issueNonPositiveNodeDimension:
		return fmt.Sprintf("node %q has non-positive dimensions (%dx%d)", i.NodeID, i.Width, i.Height)
	case issueInvalidNodeColor:
		return fmt.Sprintf("node %q has invalid color %q", i.NodeID, i.Value)
	case issueEmptyFilePath:
		return fmt.Sprintf("file node %q has an empty file path", i.NodeID)
	case issueInvalidFileSubpath:
		return fmt.Sprintf("file node %q has invalid subpath %q: must start with '#' followed by a heading or block target", i.NodeID, i.Value)
	case issueInvalidLinkURL:
		return fmt.Sprintf("link node %q has invalid url %q", i.NodeID, i.Value)
	case issueEmptyGroupBackground:
		return fmt.Sprintf("group node %q has an empty background path", i.NodeID)
	case issueEmptyEdgeID:
		return fmt.Sprintf("edge at index %d has an empty id", i.Index)
	case issueDuplicateEdgeID:
		return fmt.Sprintf("duplicate edge id %q at index %d (first seen at %d)", i.EdgeID, i.DuplicateIndex, i.FirstIndex)
	case issueDanglingEdgeSource:
		return fmt.Sprintf("edge %q references missing fromNode %q", i.EdgeID, i.MissingNode)
	case issueDanglingEdgeTarget:
		return fmt.Sprintf("edge %q references missing toNode %q", i.EdgeID, i.MissingNode)
	case issueInvalidEdgeColor:
		return fmt.Sprintf("edge %q has invalid color %q", i.EdgeID, i.Value)
	default:
		return fmt.Sprintf("unknown validation issue (%s)", i.Kind)
	}
}

// ValidationReport collects all validation issues discovered in a Canvas document.
type validationReport struct {
	Issues []validationIssue
}

// Len returns the number of validation issues.
func (r *validationReport) Len() int {
	if r == nil {
		return 0
	}
	return len(r.Issues)
}

// Error joins all validation issues into a single error message.
func (r *validationReport) Error() string {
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
func isValidSubpath(subpath string) bool {
	return strings.HasPrefix(subpath, "#") && len(subpath) > 1
}

// IsValidURL validates RFC 3986 URI scheme syntax (scheme:rest with no ASCII whitespace or control chars).
func isValidURL(raw string) bool {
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
func validateNode(node *intNode, index int, out *[]validationIssue) {
	if node.ID().IsEmpty() {
		*out = append(*out, validationIssue{Kind: issueEmptyNodeID, Index: index})
	}
	if !node.Bounds().IsPositive() {
		*out = append(*out, validationIssue{
			Kind:   issueNonPositiveNodeDimension,
			NodeID: node.ID(),
			Width:  node.Width(),
			Height: node.Height(),
		})
	}
	if c := node.Color(); c != nil && !c.IsValid() {
		*out = append(*out, validationIssue{
			Kind:   issueInvalidNodeColor,
			NodeID: node.ID(),
			Value:  c.String(),
		})
	}
	switch node.Type {
	case nodeTypeFile:
		if f := node.AsFile(); f != nil {
			if f.File == "" {
				*out = append(*out, validationIssue{Kind: issueEmptyFilePath, NodeID: f.ID})
			}
			if f.Subpath != nil && !isValidSubpath(*f.Subpath) {
				*out = append(*out, validationIssue{
					Kind:   issueInvalidFileSubpath,
					NodeID: f.ID,
					Value:  *f.Subpath,
				})
			}
		}
	case nodeTypeLink:
		if l := node.AsLink(); l != nil {
			if !isValidURL(l.URL) {
				*out = append(*out, validationIssue{
					Kind:   issueInvalidLinkURL,
					NodeID: l.ID,
					Value:  l.URL,
				})
			}
		}
	case nodeTypeGroup:
		if g := node.AsGroup(); g != nil {
			if g.Background != nil && *g.Background == "" {
				*out = append(*out, validationIssue{Kind: issueEmptyGroupBackground, NodeID: g.ID})
			}
		}
	}
}

// ValidateEdge appends any semantic issues on edge to out.
func validateEdge(edge *intEdge, index int, nodeIDs map[intNodeID]struct{}, out *[]validationIssue) {
	if edge.ID.IsEmpty() {
		*out = append(*out, validationIssue{Kind: issueEmptyEdgeID, Index: index})
	}
	if _, ok := nodeIDs[edge.FromNode]; !ok {
		*out = append(*out, validationIssue{
			Kind:        issueDanglingEdgeSource,
			EdgeID:      edge.ID,
			MissingNode: edge.FromNode,
		})
	}
	if _, ok := nodeIDs[edge.ToNode]; !ok {
		*out = append(*out, validationIssue{
			Kind:        issueDanglingEdgeTarget,
			EdgeID:      edge.ID,
			MissingNode: edge.ToNode,
		})
	}
	if edge.Color != nil && !edge.Color.IsValid() {
		*out = append(*out, validationIssue{
			Kind:   issueInvalidEdgeColor,
			EdgeID: edge.ID,
			Value:  edge.Color.String(),
		})
	}
}

// Validate checks all nodes and edges in canvas and returns *ValidationReport on failure.
func validate(canvas *intCanvas) error {
	if canvas == nil {
		return nil
	}
	var issues []validationIssue
	seenNodes := make(map[intNodeID]int, len(canvas.Nodes))

	for i := range canvas.Nodes {
		node := &canvas.Nodes[i]
		validateNode(node, i, &issues)
		id := node.ID()
		if !id.IsEmpty() {
			if first, dup := seenNodes[id]; dup {
				issues = append(issues, validationIssue{
					Kind:           issueDuplicateNodeID,
					NodeID:         id,
					FirstIndex:     first,
					DuplicateIndex: i,
				})
			} else {
				seenNodes[id] = i
			}
		}
	}

	nodeIDs := make(map[intNodeID]struct{}, len(seenNodes))
	for id := range seenNodes {
		nodeIDs[id] = struct{}{}
	}

	seenEdges := make(map[edgeID]int, len(canvas.Edges))
	for i := range canvas.Edges {
		edge := &canvas.Edges[i]
		validateEdge(edge, i, nodeIDs, &issues)
		if !edge.ID.IsEmpty() {
			if first, dup := seenEdges[edge.ID]; dup {
				issues = append(issues, validationIssue{
					Kind:           issueDuplicateEdgeID,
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
	return &validationReport{Issues: issues}
}
