package crdt

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func TestRapidOrderKeyBetween(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		keys := []string{initialOrderKey()}
		steps := rapid.IntRange(1, 60).Draw(t, "steps")
		for i := range steps {
			pos := rapid.IntRange(0, len(keys)).Draw(t, fmt.Sprintf("pos_%d", i))
			var left, right string
			if pos > 0 {
				left = keys[pos-1]
			}
			if pos < len(keys) {
				right = keys[pos]
			}
			mid, err := orderKeyBetween(left, right)
			if err != nil {
				t.Fatalf("OrderKeyBetween(%q, %q) failed: %v", left, right, err)
			}
			if !isValidOrderKey(mid) {
				t.Fatalf("invalid order key %q", mid)
			}
			if left != "" && !(left < mid) {
				t.Fatalf("expected left %q < mid %q", left, mid)
			}
			if right != "" && !(mid < right) {
				t.Fatalf("expected mid %q < right %q", mid, right)
			}
			// Determinism: calling again yields exact same key (jitter-free).
			mid2, err := orderKeyBetween(left, right)
			if err != nil || mid2 != mid {
				t.Fatalf("non-deterministic order key: %q vs %q (err=%v)", mid, mid2, err)
			}
			keys = append(keys[:pos], append([]string{mid}, keys[pos:]...)...)
		}
	})
}

func TestRapidVersionVectorAndFrontiersCodec(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		vv := NewVersionVector()
		n := rapid.IntRange(0, 25).Draw(t, "n")
		for range n {
			peer := PeerID(rapid.Uint64Range(1, 1000).Draw(t, "peer"))
			ctr := Counter(rapid.Uint32Range(0, 500).Draw(t, "ctr"))
			vv.Set(peer, ctr)
		}
		enc := EncodeVersionVector(vv)
		dec, err := DecodeVersionVectorBase64(enc)
		if err != nil {
			t.Fatalf("DecodeVersionVectorBase64: %v", err)
		}
		if !vv.Equal(dec) {
			t.Fatalf("VV mismatch: got %v want %v", dec, vv)
		}

		fCount := rapid.IntRange(0, 12).Draw(t, "fCount")
		ids := make([]OpID, fCount)
		for i := range fCount {
			ids[i] = OpID{
				Peer:    PeerID(rapid.Uint64Range(1, 1000).Draw(t, "fpeer")),
				Counter: Counter(rapid.Uint32Range(0, 500).Draw(t, "fctr")),
			}
		}
		f := newFrontiers(ids...)
		fEnc := EncodeFrontiers(f)
		fDec, err := DecodeFrontiersBase64(fEnc)
		if err != nil {
			t.Fatalf("DecodeFrontiersBase64: %v", err)
		}
		if !f.Equal(fDec) {
			t.Fatalf("Frontiers mismatch: got %v want %v", fDec, f)
		}
	})
}

func TestRapidFugueMaxNonInterleaving(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s1 := rapid.StringMatching(`[A-Z]{2,8}`).Draw(t, "s1")
		s2 := rapid.StringMatching(`[a-z]{2,8}`).Draw(t, "s2")
		backward1 := rapid.Bool().Draw(t, "backward1")
		backward2 := rapid.Bool().Draw(t, "backward2")

		p1, _ := intNewDocWithPeer(1)
		p2, _ := intNewDocWithPeer(2)

		// Type char-by-char forward or backward concurrently at index 0.
		r1 := []rune(s1)
		for i := range r1 {
			if backward1 {
				_ = p1.TextInsert("doc", 0, string(r1[len(r1)-1-i]))
			} else {
				_ = p1.TextInsert("doc", i, string(r1[i]))
			}
			_, _ = p1.Commit(userCommitMeta("p1", nil, int64(i+1)))
		}
		r2 := []rune(s2)
		for i := range r2 {
			if backward2 {
				_ = p2.TextInsert("doc", 0, string(r2[len(r2)-1-i]))
			} else {
				_ = p2.TextInsert("doc", i, string(r2[i]))
			}
			_, _ = p2.Commit(userCommitMeta("p2", nil, int64(i+1)))
		}

		b1, _ := p1.ExportSnapshot()
		b2, _ := p2.ExportSnapshot()
		if err := p1.ImportBytes(b2); err != nil {
			t.Fatal(err)
		}
		if err := p2.ImportBytes(b1); err != nil {
			t.Fatal(err)
		}

		t1, _ := p1.TextGet("doc")
		t2, _ := p2.TextGet("doc")
		if t1 != t2 {
			t.Fatalf("diverged: %q vs %q", t1, t2)
		}
		// Non-interleaving invariant: merged string must be s1+s2 or s2+s1!
		if t1 != s1+s2 && t1 != s2+s1 {
			t.Fatalf("FugueMax interleaved! s1=%q (back=%v) s2=%q (back=%v) -> %q", s1, backward1, s2, backward2, t1)
		}
	})
}

type crdtClusterMachine struct {
	peers     []*Doc
	nodeIDs   []string
	origins   []string
	pending   [][]byte // network packets in flight (can be delivered out-of-order or duplicated)
	ts        int64
	nodeSeq   int
	snapshots []struct {
		peerIdx   int
		frontiers Frontiers
		snap      DocSnapshot
	}
}

func (m *crdtClusterMachine) init(t *rapid.T) {
	base, err := intNewDocWithPeer(1)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = base.UpsertBlock("n0", nil, nil, "heading", "Root", nil)
	_, _ = base.UpsertBlock("n1", new("n0"), nil, "paragraph", "Hello 世界", nil)
	_, _ = base.UpsertBlock("n2", new("n0"), nil, "paragraph", "Alpha", nil)
	_, _ = base.UpsertBlock("n3", new("n0"), nil, "paragraph", "Beta", nil)
	_ = base.EntryPatchJSON("elements/e1", MapValue(map[string]Value{
		"x":     intValue(0),
		"y":     intValue(0),
		"color": StringValue("gray"),
		"style": MapValue(map[string]Value{"fill": StringValue("#fff")}),
	}))
	_, _ = base.Commit(userCommitMeta("seed", nil, 100))

	seed, err := base.ExportSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	m.peers = make([]*Doc, 3)
	for i := range m.peers {
		m.peers[i], err = docFromSnapshotWithPeer(seed, PeerID(100+i))
		if err != nil {
			t.Fatal(err)
		}
	}
	m.nodeIDs = []string{"n0", "n1", "n2", "n3"}
	m.origins = []string{"user", "session:A:turn:1", "session:B:turn:1"}
	m.ts = 1000
}

func (m *crdtClusterMachine) drawOrigin(t *rapid.T) CommitMeta {
	m.ts += 10
	origin := rapid.SampledFrom(m.origins).Draw(t, "origin")
	switch origin {
	case "user":
		return userCommitMeta("human", nil, m.ts)
	case "session:A:turn:1":
		return sessionCommitMeta("agent-a", "codex", "A", 1, nil, m.ts)
	default:
		return sessionCommitMeta("agent-b", "claude", "B", 1, nil, m.ts)
	}
}

func (m *crdtClusterMachine) emitUpdate(t *rapid.T, peerIdx int, beforeVV VersionVector) {
	delta, err := m.peers[peerIdx].ExportUpdatesSince(beforeVV)
	if err != nil {
		t.Fatalf("ExportUpdatesSince: %v", err)
	}
	if len(delta) > 0 {
		m.pending = append(m.pending, delta)
	}
}

func (m *crdtClusterMachine) TextInsert(t *rapid.T) {
	pIdx := rapid.IntRange(0, len(m.peers)-1).Draw(t, "peer")
	p := m.peers[pIdx]
	beforeVV := p.VersionVector()

	cur, _ := p.TextGet("n1")
	curLen := len([]rune(cur))
	pos := rapid.IntRange(0, curLen).Draw(t, "pos")
	txt := rapid.SampledFrom([]string{"a", "xy", "你好", "🚀", " ", "123"}).Draw(t, "txt")
	if err := p.TextInsert("n1", pos, txt); err != nil {
		t.Fatal(err)
	}
	f, err := p.Commit(m.drawOrigin(t))
	if err != nil {
		t.Fatal(err)
	}
	m.emitUpdate(t, pIdx, beforeVV)
	if len(m.snapshots) < 8 {
		m.snapshots = append(m.snapshots, struct {
			peerIdx   int
			frontiers Frontiers
			snap      DocSnapshot
		}{pIdx, f, p.ProjectSnapshot()})
	}
}

func (m *crdtClusterMachine) TextDelete(t *rapid.T) {
	pIdx := rapid.IntRange(0, len(m.peers)-1).Draw(t, "peer")
	p := m.peers[pIdx]
	cur, _ := p.TextGet("n1")
	curLen := len([]rune(cur))
	if curLen == 0 {
		return
	}
	beforeVV := p.VersionVector()
	pos := rapid.IntRange(0, curLen-1).Draw(t, "pos")
	delLen := rapid.IntRange(1, min(4, curLen-pos)).Draw(t, "delLen")
	if err := p.TextDelete("n1", pos, delLen); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Commit(m.drawOrigin(t)); err != nil {
		t.Fatal(err)
	}
	m.emitUpdate(t, pIdx, beforeVV)
}

func (m *crdtClusterMachine) TreeMove(t *rapid.T) {
	pIdx := rapid.IntRange(0, len(m.peers)-1).Draw(t, "peer")
	p := m.peers[pIdx]
	beforeVV := p.VersionVector()

	child := rapid.SampledFrom(m.nodeIDs).Draw(t, "child")
	toRoot := rapid.Bool().Draw(t, "toRoot")
	var parent *string
	if !toRoot {
		pid := rapid.SampledFrom(m.nodeIDs).Draw(t, "parent")
		parent = &pid
	}
	useIdx := rapid.Bool().Draw(t, "useIdx")
	var idx *int
	if useIdx {
		v := rapid.IntRange(0, 4).Draw(t, "idx")
		idx = &v
	}
	err := p.TreeMove(child, parent, idx)
	if err != nil {
		// Cycle rejection or missing node (if concurrently deleted) is expected and valid.
		if !isKind(err, errCycle) && !isKind(err, errNotFound) {
			t.Fatalf("unexpected TreeMove error: %v", err)
		}
		return
	}
	if _, err := p.Commit(m.drawOrigin(t)); err != nil {
		t.Fatal(err)
	}
	m.emitUpdate(t, pIdx, beforeVV)
}

func (m *crdtClusterMachine) TreeCreateNode(t *rapid.T) {
	if len(m.nodeIDs) >= 8 {
		return
	}
	pIdx := rapid.IntRange(0, len(m.peers)-1).Draw(t, "peer")
	p := m.peers[pIdx]
	beforeVV := p.VersionVector()
	m.nodeSeq++
	newID := fmt.Sprintf("dyn_%d", m.nodeSeq)
	if _, err := p.UpsertBlock(newID, new("n0"), nil, "paragraph", "new", nil); err != nil {
		if isKind(err, errNotFound) {
			return
		}
		t.Fatal(err)
	}
	if _, err := p.Commit(m.drawOrigin(t)); err != nil {
		t.Fatal(err)
	}
	m.nodeIDs = append(m.nodeIDs, newID)
	m.emitUpdate(t, pIdx, beforeVV)
}

func (m *crdtClusterMachine) MapPatch(t *rapid.T) {
	pIdx := rapid.IntRange(0, len(m.peers)-1).Draw(t, "peer")
	p := m.peers[pIdx]
	beforeVV := p.VersionVector()

	field := rapid.SampledFrom([]string{"x", "y", "color", "style"}).Draw(t, "field")
	var patch Value
	switch field {
	case "x", "y":
		v := rapid.Int64Range(-100, 100).Draw(t, "num")
		patch = MapValue(map[string]Value{field: intValue(v)})
	case "color":
		c := rapid.SampledFrom([]string{"red", "blue", "green", "gray"}).Draw(t, "color")
		patch = MapValue(map[string]Value{"color": StringValue(c)})
	case "style":
		sf := rapid.SampledFrom([]string{"fill", "stroke"}).Draw(t, "sf")
		sv := rapid.SampledFrom([]string{"#111", "#222", "#333"}).Draw(t, "sv")
		patch = MapValue(map[string]Value{"style": MapValue(map[string]Value{sf: StringValue(sv)})})
	}
	if err := p.EntryPatchJSON("elements/e1", patch); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Commit(m.drawOrigin(t)); err != nil {
		t.Fatal(err)
	}
	m.emitUpdate(t, pIdx, beforeVV)
}

func (m *crdtClusterMachine) DeliverRandomPacket(t *rapid.T) {
	if len(m.pending) == 0 {
		return
	}
	pktIdx := rapid.IntRange(0, len(m.pending)-1).Draw(t, "pkt")
	pIdx := rapid.IntRange(0, len(m.peers)-1).Draw(t, "targetPeer")
	if err := m.peers[pIdx].ImportBytes(m.pending[pktIdx]); err != nil {
		t.Fatalf("ImportBytes: %v", err)
	}
}

func (m *crdtClusterMachine) SelectiveUndoOrigin(t *rapid.T) {
	pIdx := rapid.IntRange(0, len(m.peers)-1).Draw(t, "peer")
	p := m.peers[pIdx]
	beforeVV := p.VersionVector()
	targetOrigin := rapid.SampledFrom([]string{"session:A:turn:1", "session:B:turn:1"}).Draw(t, "undoOrigin")
	m.ts += 10
	reverted, err := p.UndoOrigin(targetOrigin, undoCommitMeta("human", targetOrigin, nil, m.ts))
	if err != nil {
		t.Fatalf("UndoOrigin: %v", err)
	}
	if reverted > 0 {
		m.emitUpdate(t, pIdx, beforeVV)
	}
}

func (m *crdtClusterMachine) Check(t *rapid.T) {
	// 1. Invariant on every peer at every step: tree is strictly acyclic!
	for i, p := range m.peers {
		snap := p.ProjectSnapshot()
		seen := make(map[string]bool, len(snap.Tree))
		for _, n := range snap.Tree {
			if seen[n.TreeID] {
				t.Fatalf("peer %d duplicate/cycled tree node %s", i, n.TreeID)
			}
			seen[n.TreeID] = true
			if n.OrderKey == "" || !isValidOrderKey(n.OrderKey) {
				t.Fatalf("peer %d invalid order key %q on node %s", i, n.OrderKey, n.ID)
			}
		}
		// Check live node count matches Tree projection (no hidden cycles disconnected from root!).
		liveCount := len(p.TreeLiveNodes())
		if len(snap.Tree) != liveCount {
			t.Fatalf("peer %d tree cycle detected! liveNodes=%d projected=%d", i, liveCount, len(snap.Tree))
		}
	}
}

func (m *crdtClusterMachine) VerifyFullConvergence(t *rapid.T) {
	// 1. Historical checkout invariant: every previously recorded frontier still
	//    checks out identically on its originating peer!
	for _, rec := range m.snapshots {
		checked, err := m.peers[rec.peerIdx].CheckoutSnapshot(rec.frontiers)
		if err != nil {
			t.Fatalf("CheckoutSnapshot failed: %v", err)
		}
		if !checked.Equal(rec.snap) {
			t.Fatalf("historical checkout drifted!\ngot=%+v\nwant=%+v", checked, rec.snap)
		}
	}

	// 2. Deliver all full snapshots to all peers in distinct orders and verify
	// Strong Eventual Consistency + shallow compaction fidelity.
	snaps := make([][]byte, len(m.peers))
	for i, p := range m.peers {
		b, err := p.ExportSnapshot()
		if err != nil {
			t.Fatalf("ExportSnapshot peer %d: %v", i, err)
		}
		snaps[i] = b
	}

	perms := [][]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}}
	if os.Getenv("VV_TEST_STRESS") == "1" {
		perms = [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	}
	var canonical *DocSnapshot
	var canonicalVV VersionVector
	for idx, perm := range perms {
		replica, err := intNewDocWithPeer(PeerID(9000 + idx))
		if err != nil {
			t.Fatal(err)
		}
		for _, pIdx := range perm {
			if err := replica.ImportBytes(snaps[pIdx]); err != nil {
				t.Fatalf("replica %d import peer %d: %v", idx, pIdx, err)
			}
		}
		s := replica.ProjectSnapshot()
		if len(s.Tree) != len(replica.TreeLiveNodes()) {
			t.Fatalf("perm %v produced disconnected cycle: projected=%d live=%d", perm, len(s.Tree), len(replica.TreeLiveNodes()))
		}
		if canonical == nil {
			sCopy := s
			canonical = &sCopy
			canonicalVV = replica.VersionVector()
		} else {
			if !s.Equal(*canonical) {
				t.Fatalf("SEC VIOLATION across perm %v!\ngot=%+v\nwant=%+v", perm, s, *canonical)
			}
			if !replica.VersionVector().Equal(canonicalVV) {
				t.Fatalf("VV diverged on perm %v", perm)
			}
		}

		// Verify shallow compaction preserves exact snapshot.
		shallowBytes, err := replica.CompactShallowSnapshot()
		if err != nil {
			t.Fatalf("CompactShallowSnapshot: %v", err)
		}
		compacted, err := DocFromSnapshot(shallowBytes)
		if err != nil {
			t.Fatalf("DocFromSnapshot(shallow): %v", err)
		}
		if !compacted.ProjectSnapshot().Equal(*canonical) {
			t.Fatalf("shallow snapshot diverged from canonical\ngot=%+v\nwant=%+v", compacted.ProjectSnapshot(), *canonical)
		}
	}
}

func TestRapidCRDTStateMachineSEC(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		m := &crdtClusterMachine{}
		m.init(t)
		t.Repeat(rapid.StateMachineActions(m))
		m.VerifyFullConvergence(t)
	})
}

func TestRapidSelectiveUndoPreservesHumanEdits(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		doc, _ := intNewDocWithPeer(1)
		baseText := rapid.StringMatching(`[a-z]{4,12}`).Draw(t, "base")
		_ = doc.TextInsert("t", 0, baseText)
		_ = doc.EntryPatchJSON("m", MapValue(map[string]Value{
			"humanKey": StringValue("h0"),
			"agentKey": StringValue("a0"),
		}))
		_, _ = doc.Commit(userCommitMeta("human", nil, 100))

		// Interleave agent and human edits.
		agentTok1 := rapid.StringMatching(`[A-Z]{2,5}`).Draw(t, "a1")
		agentTok2 := rapid.StringMatching(`[A-Z]{2,5}`).Draw(t, "a2")
		humanPrefix := rapid.StringMatching(`[0-9]{2,4}`).Draw(t, "hp")
		humanSuffix := rapid.StringMatching(`[0-9]{2,4}`).Draw(t, "hs")

		// Agent inserts in middle.
		_ = doc.TextInsert("t", len([]rune(baseText))/2, agentTok1)
		_ = doc.EntryPatchJSON("m", MapValue(map[string]Value{"agentKey": StringValue("a1")}))
		_, _ = doc.Commit(sessionCommitMeta("agent", "codex", "s1", 1, nil, 200))

		// Human prepends & updates humanKey.
		_ = doc.TextInsert("t", 0, humanPrefix)
		_ = doc.EntryPatchJSON("m", MapValue(map[string]Value{"humanKey": StringValue("h1")}))
		_, _ = doc.Commit(userCommitMeta("human", nil, 300))

		// Agent inserts again & updates agentKey again.
		cur, _ := doc.TextGet("t")
		_ = doc.TextInsert("t", len([]rune(cur)), agentTok2)
		_ = doc.EntryPatchJSON("m", MapValue(map[string]Value{"agentKey": StringValue("a2")}))
		_, _ = doc.Commit(sessionCommitMeta("agent", "codex", "s1", 1, nil, 400))

		// Human appends humanSuffix.
		cur, _ = doc.TextGet("t")
		_ = doc.TextInsert("t", len([]rune(cur)), humanSuffix)
		_, _ = doc.Commit(userCommitMeta("human", nil, 500))

		// Undo ONLY session:s1:turn:1.
		reverted, err := doc.UndoOrigin("session:s1:turn:1", undoCommitMeta("human", "session:s1:turn:1", nil, 600))
		if err != nil {
			t.Fatal(err)
		}
		if reverted != 2 {
			t.Fatalf("reverted = %d, want 2", reverted)
		}

		got, _ := doc.TextGet("t")
		want := humanPrefix + baseText + humanSuffix
		if got != want {
			t.Fatalf("after UndoOrigin: got %q, want %q (contains agent? %v/%v)",
				got, want, strings.Contains(got, agentTok1), strings.Contains(got, agentTok2))
		}
		mv, _ := doc.EntryGetJSON("m")
		if mv.Map["humanKey"].Str != "h1" {
			t.Fatalf("humanKey clobbered: %+v", mv)
		}
		if mv.Map["agentKey"].Str != "a0" {
			t.Fatalf("agentKey not reverted: %+v", mv)
		}
	})
}
