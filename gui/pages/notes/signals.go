package notes

import (
	"slices"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func bumpSignal(sig *myui.Signal[uint64]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func (st *Page) blockRevSignal(blockID string) *myui.Signal[uint64] {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.blockRevs == nil {
		st.blockRevs = make(map[string]*myui.Signal[uint64])
	}
	sig, ok := st.blockRevs[blockID]
	if !ok {
		sig = myui.NewSignal(uint64(0))
		st.blockRevs[blockID] = sig
	}
	return sig
}

func findTopLevelBlockID(blocks []protocol.DocBlock, targetID string) string {
	if targetID == "" {
		return ""
	}
	for i := range blocks {
		if blocks[i].ID == targetID {
			return targetID
		}
		if blocks[i].Children != nil && note.FindBlock(*blocks[i].Children, targetID) != nil {
			return blocks[i].ID
		}
	}
	return targetID
}

func (st *Page) syncBlockOrder() {
	if st.blockOrderRev == nil {
		return
	}
	st.mu.Lock()
	ids := make([]string, len(st.DocBlocks))
	for i := range st.DocBlocks {
		ids[i] = st.DocBlocks[i].ID
	}
	changed := !slices.Equal(st.lastBlockOrder, ids)
	if changed {
		st.lastBlockOrder = ids
	}
	st.mu.Unlock()
	if changed {
		bumpSignal(st.blockOrderRev)
	}
}

func (st *Page) bumpAllMountedBlocks() {
	st.mu.Lock()
	sigs := make([]*myui.Signal[uint64], 0, len(st.blockRevs))
	for _, sig := range st.blockRevs {
		sigs = append(sigs, sig)
	}
	st.mu.Unlock()
	for _, sig := range sigs {
		bumpSignal(sig)
	}
}

func (st *Page) bump(s *shell.Shell) {
	st.syncPopoverSignals()
	st.syncBlockOrder()
	bumpSignal(st.rev)
	bumpSignal(st.chromeRev)
	bumpSignal(st.docRev)
	bumpSignal(st.coverRev)
	bumpSignal(st.outlineRev)
	bumpSignal(st.overlayRev)
	st.bumpAllMountedBlocks()
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *Page) bumpChrome(s *shell.Shell) {
	st.syncPopoverSignals()
	bumpSignal(st.chromeRev)
	bumpSignal(st.rev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *Page) bumpDoc(s *shell.Shell) {
	st.syncBlockOrder()
	bumpSignal(st.docRev)
	bumpSignal(st.outlineRev)
	bumpSignal(st.overlayRev)
	st.bumpAllMountedBlocks()
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

// bumpBlock refreshes only the specified block(s) without rebuilding the scroll
// container, 3D cover banner, outline rail, overlays, or sidebar/topbar chrome.
func (st *Page) bumpBlock(s *shell.Shell, blockIDs ...string) {
	st.syncBlockOrder()
	st.mu.Lock()
	seen := make(map[string]struct{}, len(blockIDs))
	sigs := make([]*myui.Signal[uint64], 0, len(blockIDs))
	if st.blockRevs == nil {
		st.blockRevs = make(map[string]*myui.Signal[uint64])
	}
	for _, rawID := range blockIDs {
		if rawID == "" {
			continue
		}
		topID := findTopLevelBlockID(st.DocBlocks, rawID)
		if _, dup := seen[topID]; dup {
			continue
		}
		seen[topID] = struct{}{}
		sig, ok := st.blockRevs[topID]
		if !ok {
			sig = myui.NewSignal(uint64(0))
			st.blockRevs[topID] = sig
		}
		sigs = append(sigs, sig)
	}
	st.mu.Unlock()
	for _, sig := range sigs {
		bumpSignal(sig)
	}
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *Page) bumpOverlay(s *shell.Shell) {
	bumpSignal(st.overlayRev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}
