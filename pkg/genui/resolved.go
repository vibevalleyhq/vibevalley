package genui

// FindNode searches the resolved tree for a node with matching id.
func (d *ResolvedDoc) FindNode(id string) *ResolvedNode {
	if d == nil || d.Root == nil {
		return nil
	}
	return d.Root.FindByID(id)
}

// FindByID searches n and its descendants for a node with matching id.
func (n *ResolvedNode) FindByID(id string) *ResolvedNode {
	if n == nil {
		return nil
	}
	if n.ID == id {
		return n
	}
	switch n.Kind.Kind {
	case KindStack, KindGrid:
		for i := range n.Kind.Children {
			if found := n.Kind.Children[i].FindByID(id); found != nil {
				return found
			}
		}
	case KindTabs:
		for i := range n.Kind.Tabs {
			for j := range n.Kind.Tabs[i].Children {
				if found := n.Kind.Tabs[i].Children[j].FindByID(id); found != nil {
					return found
				}
			}
		}
	}
	return nil
}
