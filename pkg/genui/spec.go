package genui

// KindName returns the canonical snake_case kind name.
func (k *NodeKind) KindName() string {
	return string(k.Kind)
}

// NewNode constructs a Node with generation 0.
func newNode(id string, kind NodeKind) Node {
	return Node{ID: id, Kind: kind}
}
