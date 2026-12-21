package notes

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (st *Page) blockRevSignal(blockID string) *myui.Signal[uint64] {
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

func (st *Page) bumpAllMountedBlocks(s *state.App) {
	if len(st.blockRevs) == 0 {
		return
	}
	sigs := make([]*myui.Signal[uint64], 0, len(st.blockRevs))
	for _, sig := range st.blockRevs {
		sigs = append(sigs, sig)
	}
	s.BumpLocal(sigs...)
}

func (st *Page) bump(s *state.App) {
	st.ensureSignalsInitialized()
	st.blockLayout = nil
	st.bumpAllMountedBlocks(s)
	s.BumpLocal(st.chromeRev, st.docRev, st.overlayRev)
}

func (st *Page) bumpChrome(s *state.App) {
	st.ensureSignalsInitialized()
	s.BumpLocal(st.chromeRev)
}

func (st *Page) bumpDoc(s *state.App) {
	st.ensureSignalsInitialized()
	st.blockLayout = nil
	st.bumpAllMountedBlocks(s)
	s.BumpLocal(st.docRev, st.overlayRev)
}

// bumpBlock refreshes only the specified block(s) without rebuilding the scroll
// container, 3D cover banner, collab rail, overlays, or sidebar/topbar chrome.
func (st *Page) bumpBlock(s *state.App, blockIDs ...string) {
	st.blockLayout = nil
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
	s.BumpLocal(sigs...)
}

func (st *Page) bumpOverlay(s *state.App) {
	st.ensureSignalsInitialized()
	s.BumpLocal(st.overlayRev)
}
