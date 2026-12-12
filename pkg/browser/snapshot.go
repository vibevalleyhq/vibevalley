package browser

import (
	"encoding/json"
	"fmt"
	"strings"
)

const defaultMaxSnapshotNodes = 300

// AXValue represents a CDP Accessibility.AXValue object.
type AXValue struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value,omitempty"`
}

// String decodes AXValue into a compact human-readable string.
func (v *AXValue) String() string {
	if v == nil || len(v.Value) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(v.Value, &s); err == nil {
		return strings.TrimSpace(s)
	}
	raw := strings.TrimSpace(string(v.Value))
	if raw == "null" || raw == `""` {
		return ""
	}
	return raw
}

// AXProperty represents one named property on a CDP AXNode.
type AXProperty struct {
	Name  string   `json:"name"`
	Value *AXValue `json:"value,omitempty"`
}

// RawAXNode matches one node returned by CDP Accessibility.getFullAXTree.
type RawAXNode struct {
	NodeID           string       `json:"nodeId"`
	Ignored          bool         `json:"ignored"`
	Role             *AXValue     `json:"role,omitempty"`
	Name             *AXValue     `json:"name,omitempty"`
	Value            *AXValue     `json:"value,omitempty"`
	Description      *AXValue     `json:"description,omitempty"`
	BackendDOMNodeID int64        `json:"backendDOMNodeId,omitempty"`
	ChildIDs         []string     `json:"childIds,omitempty"`
	Properties       []AXProperty `json:"properties,omitempty"`
}

// Snapshot holds a distilled AX-tree view of the current page with short actionable
// element references ([e1], [e2], ...) bound to SnapshotID.
type Snapshot struct {
	SnapshotID string           `json:"snapshotId"`
	URL        string           `json:"url"`
	Title      string           `json:"title"`
	Text       string           `json:"text"`
	Refs       map[string]int64 `json:"-"`
	RefCount   int              `json:"refCount"`
}

// DistillAXTree converts a flat CDP Accessibility.getFullAXTree node slice into a
// compact, indentation-structured Snapshot with monotonic short refs ([e1]..[eN])
// assigned to interactive elements.
func DistillAXTree(snapshotID, pageURL, title string, nodes []RawAXNode, maxNodes int) Snapshot {
	if maxNodes <= 0 {
		maxNodes = defaultMaxSnapshotNodes
	}
	refs := make(map[string]int64)
	if len(nodes) == 0 {
		header := fmt.Sprintf("snapshotId=%s url=%s title=%q\n(empty accessibility tree)", snapshotID, pageURL, title)
		return Snapshot{
			SnapshotID: snapshotID,
			URL:        pageURL,
			Title:      title,
			Text:       header,
			Refs:       refs,
		}
	}

	byID := make(map[string]RawAXNode, len(nodes))
	hasParent := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		byID[n.NodeID] = n
		for _, cid := range n.ChildIDs {
			hasParent[cid] = true
		}
	}

	var roots []string
	for _, n := range nodes {
		if !hasParent[n.NodeID] {
			roots = append(roots, n.NodeID)
		}
	}
	if len(roots) == 0 {
		roots = append(roots, nodes[0].NodeID)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "snapshotId=%s url=%s title=%q\n", snapshotID, pageURL, title)

	emitted := 0
	nextRef := 1
	visited := make(map[string]bool, len(nodes))

	var walk func(id string, depth int)
	walk = func(id string, depth int) {
		if emitted >= maxNodes || visited[id] {
			return
		}
		visited[id] = true
		node, ok := byID[id]
		if !ok {
			return
		}

		role := strings.ToLower(node.Role.String())
		name := collapseSpaces(node.Name.String())
		val := collapseSpaces(node.Value.String())

		skipSelf := node.Ignored || isStructuralNoiseRole(role, name, val)
		childDepth := depth
		if !skipSelf {
			indent := strings.Repeat("  ", min(depth, 8))
			var line strings.Builder
			line.WriteString(indent)
			if isInteractiveRole(role) && node.BackendDOMNodeID > 0 {
				ref := fmt.Sprintf("e%d", nextRef)
				nextRef++
				refs[ref] = node.BackendDOMNodeID
				fmt.Fprintf(&line, "[%s] ", ref)
			}
			line.WriteString(role)
			if name != "" {
				fmt.Fprintf(&line, " %q", truncateRunes(name, 120))
			}
			if val != "" && val != name {
				fmt.Fprintf(&line, " value=%q", truncateRunes(val, 80))
			}
			for _, prop := range node.Properties {
				switch prop.Name {
				case "checked", "selected", "expanded", "disabled":
					pv := prop.Value.String()
					if pv == "true" || pv == "mixed" {
						fmt.Fprintf(&line, " %s=%s", prop.Name, pv)
					}
				}
			}
			b.WriteString(line.String())
			b.WriteByte('\n')
			emitted++
			childDepth = depth + 1
		}

		for _, cid := range node.ChildIDs {
			if emitted >= maxNodes {
				break
			}
			walk(cid, childDepth)
		}
	}

	for _, r := range roots {
		walk(r, 0)
	}
	if emitted >= maxNodes {
		fmt.Fprintf(&b, "... [snapshot capped at %d nodes]\n", maxNodes)
	}

	return Snapshot{
		SnapshotID: snapshotID,
		URL:        pageURL,
		Title:      title,
		Text:       strings.TrimRight(b.String(), "\n"),
		Refs:       refs,
		RefCount:   len(refs),
	}
}

func isInteractiveRole(role string) bool {
	switch role {
	case "button", "link", "textbox", "searchbox", "combobox", "checkbox",
		"radio", "switch", "menuitem", "menuitemcheckbox", "menuitemradio",
		"tab", "option", "slider", "spinbutton", "treeitem":
		return true
	default:
		return false
	}
}

func isStructuralNoiseRole(role, name, val string) bool {
	switch role {
	case "", "none", "generic", "presentation", "inlinetextbox", "linebreak":
		return name == "" && val == ""
	case "rootwebarea", "webarea":
		return false
	case "statictext":
		return name == ""
	default:
		return false
	}
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-1]) + "…"
}
