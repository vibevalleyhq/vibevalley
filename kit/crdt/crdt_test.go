package crdt

import (
	"slices"
	"testing"
)

//go:fix inline
func strPtr(s string) *string { return new(s) }

//go:fix inline
func intPtr(i int) *int { return new(i) }

func mustJSON(t *testing.T, raw string) Value {
	t.Helper()
	v, err := DecodeJSON([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeJSON(%s): %v", raw, err)
	}
	return v
}

func TestConcurrentTwoSessionsAndHumanConvergeAcrossTextMapAndTree(t *testing.T) {
	base, err := NewDocWithPeer(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := base.UpsertBlock("root-a", nil, nil, "heading", "Title", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := base.UpsertBlock("blk-1", new("root-a"), nil, "paragraph", "Hello world", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := base.UpsertBlock("blk-2", new("root-a"), nil, "paragraph", "Second item", nil); err != nil {
		t.Fatal(err)
	}
	if err := base.EntryPatchJSON("elements/card-1", mustJSON(t, `{"id":"card-1","type":"shape","x":100,"y":200,"style":{"fill":"#ffffff","stroke":"#111111"}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := base.Commit(UserCommitMeta("human", new("seed"), 1000)); err != nil {
		t.Fatal(err)
	}

	seed, err := base.ExportSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	human, err := DocFromSnapshotWithPeer(seed, 10)
	if err != nil {
		t.Fatal(err)
	}
	sessionA, err := DocFromSnapshotWithPeer(seed, 20)
	if err != nil {
		t.Fatal(err)
	}
	sessionB, err := DocFromSnapshotWithPeer(seed, 30)
	if err != nil {
		t.Fatal(err)
	}

	// Human edits prefix, x, creates blk-human.
	if err := human.TextInsert("blk-1", 0, "Prefix: "); err != nil {
		t.Fatal(err)
	}
	if err := human.EntryPatchJSON("elements/card-1", mustJSON(t, `{"x":250}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := human.UpsertBlock("blk-human", new("root-a"), new(0), "paragraph", "Human note", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := human.Commit(UserCommitMeta("human", new("human edit"), 2000)); err != nil {
		t.Fatal(err)
	}

	// Session A edits middle, style.fill, moves blk-2 -> blk-1.
	if err := sessionA.TextInsert("blk-1", 5, " brave"); err != nil {
		t.Fatal(err)
	}
	if err := sessionA.EntryPatchJSON("elements/card-1", mustJSON(t, `{"style":{"fill":"#22c55e"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := sessionA.TreeMove("blk-2", new("blk-1"), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionA.Commit(SessionCommitMeta("agent-a", "codex", "sess-a", 1, new("session A"), 2100)); err != nil {
		t.Fatal(err)
	}

	// Session B appends "!", y & style.stroke, and moves blk-1 -> blk-2 (concurrent opposite move!).
	if err := sessionB.TextInsert("blk-1", 11, "!"); err != nil {
		t.Fatal(err)
	}
	if err := sessionB.EntryPatchJSON("elements/card-1", mustJSON(t, `{"y":350,"style":{"stroke":"#3b82f6"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := sessionB.TreeMove("blk-1", new("blk-2"), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionB.Commit(SessionCommitMeta("agent-b", "antigravity", "sess-b", 1, new("session B"), 2200)); err != nil {
		t.Fatal(err)
	}

	uH, _ := human.ExportSnapshot()
	uA, _ := sessionA.ExportSnapshot()
	uB, _ := sessionB.ExportSnapshot()

	if err := human.ImportBytes(uA); err != nil {
		t.Fatal(err)
	}
	if err := human.ImportBytes(uB); err != nil {
		t.Fatal(err)
	}

	if err := sessionA.ImportBytes(uB); err != nil {
		t.Fatal(err)
	}
	if err := sessionA.ImportBytes(uH); err != nil {
		t.Fatal(err)
	}

	if err := sessionB.ImportBytes(uH); err != nil {
		t.Fatal(err)
	}
	if err := sessionB.ImportBytes(uA); err != nil {
		t.Fatal(err)
	}

	snapH := human.ProjectSnapshot()
	snapA := sessionA.ProjectSnapshot()
	snapB := sessionB.ProjectSnapshot()

	if !snapH.Equal(snapA) {
		t.Fatalf("human != sessionA:\nH=%+v\nA=%+v", snapH, snapA)
	}
	if !snapA.Equal(snapB) {
		t.Fatalf("sessionA != sessionB:\nA=%+v\nB=%+v", snapA, snapB)
	}

	if got := snapH.Texts["blk-1"]; got != "Prefix: Hello brave world!" {
		t.Fatalf("blk-1 text = %q, want %q", got, "Prefix: Hello brave world!")
	}

	card := snapH.Entries["elements/card-1"]
	if card.Map["x"].Int64 != 250 || card.Map["y"].Int64 != 350 {
		t.Fatalf("unexpected card coords: %+v", card)
	}
	style := card.Map["style"]
	if style.Map["fill"].Str != "#22c55e" || style.Map["stroke"].Str != "#3b82f6" {
		t.Fatalf("unexpected card style: %+v", style)
	}

	ids := make([]string, 0, len(snapH.Blocks))
	for _, b := range snapH.Blocks {
		ids = append(ids, b.ID)
	}
	slices.Sort(ids)
	wantIDs := []string{"blk-1", "blk-2", "blk-human", "root-a"}
	if !slices.Equal(ids, wantIDs) {
		t.Fatalf("blocks = %v, want %v", ids, wantIDs)
	}
	for _, n := range snapH.Tree {
		if n.OrderKey == "" {
			t.Fatalf("empty order key on node %s", n.ID)
		}
	}
}

func TestPersistentCursorAndCoalesceSuggestions(t *testing.T) {
	doc, _ := NewDocWithPeer(1)
	if err := doc.TextInsert("p1", 0, "The quick brown fox jumps over the lazy dog."); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Commit(UserCommitMeta("human", new("draft"), 1000)); err != nil {
		t.Fatal(err)
	}

	anchorMid, err := doc.AnchorTextRange("p1", 10, 19)
	if err != nil {
		t.Fatal(err)
	}
	anchorEOF, err := doc.AnchorTextRange("p1", 40, 44)
	if err != nil {
		t.Fatal(err)
	}

	// Upstream insert (+13), delete "quick " (-6), and append after EOF.
	if err := doc.TextInsert("p1", 0, "[Intro 2026] "); err != nil {
		t.Fatal(err)
	}
	if err := doc.TextDelete("p1", 17, 6); err != nil {
		t.Fatal(err)
	}
	curText, _ := doc.TextGet("p1")
	if err := doc.TextInsert("p1", len([]rune(curText)), " Always!"); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Commit(UserCommitMeta("human", new("revise"), 2000)); err != nil {
		t.Fatal(err)
	}

	text, _ := doc.TextGet("p1")
	runes := []rune(text)

	rMid, err := doc.ResolveTextRange(anchorMid)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(runes[rMid.Start:rMid.End]); got != "brown fox" {
		t.Fatalf("resolved mid = %q, want %q (in %q)", got, "brown fox", text)
	}

	rEOF, err := doc.ResolveTextRange(anchorEOF)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(runes[rEOF.Start:rEOF.End]); got != "dog." {
		t.Fatalf("resolved EOF = %q, want %q (in %q)", got, "dog.", text)
	}

	if _, err := doc.ApplyAnchoredReplacement(anchorMid, "golden wolf"); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Commit(SessionCommitMeta("agent", "claude", "s1", 1, new("accept"), 3000)); err != nil {
		t.Fatal(err)
	}
	got, _ := doc.TextGet("p1")
	want := "[Intro 2026] The golden wolf jumps over the lazy dog. Always!"
	if got != want {
		t.Fatalf("after replacement = %q, want %q", got, want)
	}

	collapsed := CoalesceSuggestions([]SuggestionSpan{
		{ID: "sug-1", Origin: "session:s1:turn:1", TextKey: "p1", Start: 0, End: 5, Replacement: "Hello", CursorStart: new("c0"), CursorEnd: new("c5")},
		{ID: "sug-other", Origin: "session:s2:turn:1", TextKey: "p1", Start: 0, End: 5, Replacement: "Other", CursorStart: new("o0"), CursorEnd: new("o5")},
		{ID: "sug-2", Origin: "session:s1:turn:1", TextKey: "p1", Start: 5, End: 11, Replacement: " world", CursorStart: new("c5"), CursorEnd: new("c11")},
		{ID: "sug-disjoint", Origin: "session:s1:turn:1", TextKey: "p1", Start: 20, End: 25, Replacement: "end", CursorStart: new("c20"), CursorEnd: new("c25")},
	})
	if len(collapsed) != 3 {
		t.Fatalf("collapsed len = %d, want 3", len(collapsed))
	}
	if collapsed[0].Start != 0 || collapsed[0].End != 11 || collapsed[0].Replacement != "Hello world" {
		t.Fatalf("unexpected collapsed[0]: %+v", collapsed[0])
	}
	if *collapsed[0].CursorStart != "c0" || *collapsed[0].CursorEnd != "c11" {
		t.Fatalf("unexpected cursors: %+v", collapsed[0])
	}
	if collapsed[1].Origin != "session:s2:turn:1" || collapsed[2].Start != 20 {
		t.Fatalf("unexpected ordering: %+v", collapsed)
	}
}

func TestTimeTravelCheckoutForkRestoreAndShallowCompaction(t *testing.T) {
	doc, _ := NewDocWithPeer(1)
	if err := doc.TextUpdateDiff("body", "<h1>v1</h1>"); err != nil {
		t.Fatal(err)
	}
	f1, err := doc.Commit(UserCommitMeta("alice", new("initial"), 1000))
	if err != nil {
		t.Fatal(err)
	}

	if err := doc.TextUpdateDiff("body", "<h1>v2</h1><p>draft</p>"); err != nil {
		t.Fatal(err)
	}
	f2, err := doc.Commit(SessionCommitMeta("coder", "antigravity", "s1", 1, new("add draft"), 2000))
	if err != nil {
		t.Fatal(err)
	}

	if err := doc.TextUpdateDiff("body", "<h1>v3</h1><p>final</p>"); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Commit(UserCommitMeta("alice", new("finalize"), 3000)); err != nil {
		t.Fatal(err)
	}

	// Base64 frontiers & VV roundtrip.
	f1b64 := EncodeFrontiers(f1)
	decodedF1, err := DecodeFrontiersBase64(f1b64)
	if err != nil || !decodedF1.Equal(f1) {
		t.Fatalf("frontiers roundtrip failed: err=%v got=%v want=%v", err, decodedF1, f1)
	}
	vvb64 := EncodeVersionVector(doc.VersionVector())
	decodedVV, err := DecodeVersionVectorBase64(vvb64)
	if err != nil || !decodedVV.Equal(doc.VersionVector()) {
		t.Fatalf("vv roundtrip failed: err=%v", err)
	}

	hist, err := doc.History()
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 3 {
		t.Fatalf("history len = %d, want 3", len(hist))
	}
	if hist[0].Meta.Origin != "user" || hist[1].Meta.Origin != "session:s1:turn:1" || *hist[1].Meta.Agent != "antigravity" || *hist[2].Meta.Summary != "finalize" {
		t.Fatalf("unexpected history meta: %+v", hist)
	}

	snap1, err := doc.CheckoutSnapshot(f1)
	if err != nil || snap1.Texts["body"] != "<h1>v1</h1>" {
		t.Fatalf("checkout f1: err=%v text=%q", err, snap1.Texts["body"])
	}
	snap2, err := doc.CheckoutSnapshot(f2)
	if err != nil || snap2.Texts["body"] != "<h1>v2</h1><p>draft</p>" {
		t.Fatalf("checkout f2: err=%v text=%q", err, snap2.Texts["body"])
	}
	if cur, _ := doc.TextGet("body"); cur != "<h1>v3</h1><p>final</p>" {
		t.Fatalf("live text mutated: %q", cur)
	}

	forked, err := doc.ForkAt(f2)
	if err != nil {
		t.Fatal(err)
	}
	if ft, _ := forked.TextGet("body"); ft != "<h1>v2</h1><p>draft</p>" {
		t.Fatalf("forked text = %q", ft)
	}
	fh, _ := forked.History()
	if len(fh) != 2 {
		t.Fatalf("forked history len = %d, want 2", len(fh))
	}

	fullBefore := doc.ProjectSnapshot()
	shallowBytes, err := doc.CompactShallowSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	compacted, err := DocFromSnapshot(shallowBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !compacted.IsShallow() {
		t.Fatal("expected shallow doc")
	}
	if !compacted.ProjectSnapshot().Equal(fullBefore) {
		t.Fatalf("shallow snapshot mismatch:\ngot=%+v\nwant=%+v", compacted.ProjectSnapshot(), fullBefore)
	}

	if _, err := doc.RestoreTo(f1, UserCommitMeta("alice", new("restore v1"), 4000)); err != nil {
		t.Fatal(err)
	}
	if cur, _ := doc.TextGet("body"); cur != "<h1>v1</h1>" {
		t.Fatalf("restored text = %q", cur)
	}
	histAfter, _ := doc.History()
	if len(histAfter) != 4 {
		t.Fatalf("history len after restore = %d, want 4", len(histAfter))
	}
}

func TestSelectiveUndoOriginAcrossInterleavedHistory(t *testing.T) {
	doc, _ := NewDocWithPeer(1)

	_ = doc.TextInsert("doc", 0, "Hello world")
	_ = doc.EntryPatchJSON("elements/n1", mustJSON(t, `{"x":10,"y":20,"color":"gray"}`))
	_, _ = doc.Commit(UserCommitMeta("human", new("base"), 1000))

	_ = doc.TextInsert("doc", 5, " brave")
	_ = doc.EntryPatchJSON("elements/n1", mustJSON(t, `{"color":"red"}`))
	_, _ = doc.Commit(SessionCommitMeta("agent-a", "codex", "A", 1, new("turn 1a"), 2000))

	_ = doc.TextInsert("doc", 0, "Hi, ")
	_ = doc.EntryPatchJSON("elements/n1", mustJSON(t, `{"x":100}`))
	_, _ = doc.Commit(UserCommitMeta("human", new("human prefix"), 3000))

	_ = doc.TextInsert("doc", 15, " new")
	_ = doc.EntryPatchJSON("elements/n1", mustJSON(t, `{"color":"crimson"}`))
	_, _ = doc.Commit(SessionCommitMeta("agent-a", "codex", "A", 1, new("turn 1b"), 4000))

	curText, _ := doc.TextGet("doc")
	_ = doc.TextInsert("doc", len([]rune(curText)), "!")
	_ = doc.EntryPatchJSON("elements/n1", mustJSON(t, `{"y":200}`))
	_, _ = doc.Commit(SessionCommitMeta("agent-b", "antigravity", "B", 1, new("session B"), 5000))

	if txt, _ := doc.TextGet("doc"); txt != "Hi, Hello brave new world!" {
		t.Fatalf("pre-undo text = %q", txt)
	}

	reverted, err := doc.UndoOrigin("session:A:turn:1", UndoCommitMeta("human", "session:A:turn:1", new("undo A turn 1"), 6000))
	if err != nil {
		t.Fatal(err)
	}
	if reverted != 2 {
		t.Fatalf("reverted = %d, want 2", reverted)
	}

	if txt, _ := doc.TextGet("doc"); txt != "Hi, Hello world!" {
		t.Fatalf("post-undo text = %q, want %q", txt, "Hi, Hello world!")
	}
	n1, ok := doc.EntryGetJSON("elements/n1")
	if !ok {
		t.Fatal("n1 missing")
	}
	if n1.Map["x"].Int64 != 100 || n1.Map["y"].Int64 != 200 || n1.Map["color"].Str != "gray" {
		t.Fatalf("unexpected n1 after undo: %+v", n1)
	}

	// Second undo is idempotent no-op.
	revertedAgain, err := doc.UndoOrigin("session:A:turn:1", UndoCommitMeta("human", "session:A:turn:1", new("undo again"), 7000))
	if err != nil {
		t.Fatal(err)
	}
	if revertedAgain != 0 {
		t.Fatalf("revertedAgain = %d, want 0", revertedAgain)
	}
}

func TestVersionVectorIncrementalSyncAndShallowFallback(t *testing.T) {
	server, _ := NewDocWithPeer(1)
	_ = server.EntryPutText("structure/index.md", "text/markdown", "Line 1\nLine 2\n")
	_ = server.EntryPatchJSON("elements/n1", mustJSON(t, `{"id":"n1","x":10,"y":20}`))
	_, _ = server.Commit(UserCommitMeta("user", new("seed"), 1000))

	cold, err := server.ExportSyncSince(nil)
	if err != nil || !cold.IsSnapshot {
		t.Fatalf("cold sync failed: err=%v snap=%v", err, cold.IsSnapshot)
	}
	client, err := DocFromSnapshotWithPeer(cold.Bytes, 2)
	if err != nil {
		t.Fatal(err)
	}
	baseVV := client.VersionVector()
	if !baseVV.Equal(cold.VersionVector) {
		t.Fatal("baseVV mismatch")
	}

	_ = server.TextInsert("structure/index.md", 0, "[Server] ")
	_ = server.EntryPatchJSON("elements/n1", mustJSON(t, `{"x":42}`))
	_, _ = server.Commit(SessionCommitMeta("agent", "codex", "s1", 1, new("server"), 2000))

	_ = client.TextInsert("structure/index.md", 14, " [Client]")
	_ = client.EntryPatchJSON("elements/n1", mustJSON(t, `{"y":99}`))
	_, _ = client.Commit(UserCommitMeta("user", new("client"), 2100))

	sDelta, err := server.ExportSyncSince(&baseVV)
	if err != nil || sDelta.IsSnapshot {
		t.Fatalf("server delta: err=%v snap=%v", err, sDelta.IsSnapshot)
	}
	cDelta, err := client.ExportSyncSince(&baseVV)
	if err != nil || cDelta.IsSnapshot {
		t.Fatalf("client delta: err=%v snap=%v", err, cDelta.IsSnapshot)
	}

	adv1, err := server.ImportBytesWithStatus(cDelta.Bytes)
	if err != nil || !adv1 {
		t.Fatalf("server import: err=%v adv=%v", err, adv1)
	}
	adv2, err := client.ImportBytesWithStatus(sDelta.Bytes)
	if err != nil || !adv2 {
		t.Fatalf("client import: err=%v adv=%v", err, adv2)
	}
	// Idempotent re-import.
	advDup, err := server.ImportBytesWithStatus(cDelta.Bytes)
	if err != nil || advDup {
		t.Fatalf("dup import: err=%v adv=%v", err, advDup)
	}

	if !server.VersionVector().Equal(client.VersionVector()) {
		t.Fatal("VV mismatch after sync")
	}
	if !server.ProjectSnapshot().Equal(client.ProjectSnapshot()) {
		t.Fatal("snapshot mismatch after sync")
	}
	if txt, _ := server.TextGet("structure/index.md"); txt != "[Server] Line 1\nLine 2\n [Client]" {
		t.Fatalf("merged text = %q", txt)
	}

	// Shallow compaction fallback.
	_ = server.TextInsert("structure/index.md", 0, "v3 ")
	_, _ = server.Commit(UserCommitMeta("user", new("extra"), 3000))
	shallowBytes, err := server.CompactShallowSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	shallowSrv, err := DocFromSnapshotWithPeer(shallowBytes, 3)
	if err != nil {
		t.Fatal(err)
	}
	fallback, err := shallowSrv.ExportSyncSince(&baseVV)
	if err != nil || !fallback.IsSnapshot {
		t.Fatalf("expected snapshot fallback: err=%v snap=%v", err, fallback.IsSnapshot)
	}
	lateClient, err := DocFromSnapshotWithPeer(fallback.Bytes, 4)
	if err != nil {
		t.Fatal(err)
	}
	if !lateClient.ProjectSnapshot().Equal(shallowSrv.ProjectSnapshot()) {
		t.Fatal("late client snapshot mismatch")
	}
}

func TestUndoManagerOriginIsolation(t *testing.T) {
	base, _ := NewDocWithPeer(1)
	_ = base.TextInsert("b1", 0, "Hello world")
	_, _ = base.Commit(UserCommitMeta("seed", nil, 1000))
	seed, _ := base.ExportSnapshot()

	humanA, _ := DocFromSnapshotWithPeer(seed, 101)
	humanB, _ := DocFromSnapshotWithPeer(seed, 102)
	agent, _ := DocFromSnapshotWithPeer(seed, 103)

	undoA := humanA.NewUndoManager([]string{"agent:", "session:"})

	_ = humanA.TextInsert("b1", 0, "[A] ")
	_, _ = humanA.Commit(UserCommitMeta("human-a", nil, 2000))
	if !undoA.CanUndo() {
		t.Fatal("expected CanUndo")
	}

	_ = humanB.TextInsert("b1", 5, " brave")
	_, _ = humanB.Commit(UserCommitMeta("human-b", nil, 2100))

	_ = agent.TextInsert("b1", 11, "!")
	_, _ = agent.Commit(SessionCommitMeta("coder", "codex", "s1", 1, nil, 2200))

	bA, _ := humanA.ExportSnapshot()
	bB, _ := humanB.ExportSnapshot()
	bAg, _ := agent.ExportSnapshot()

	_ = humanA.ImportBytes(bB)
	_ = humanA.ImportBytes(bAg)
	_ = humanB.ImportBytes(bAg)
	_ = humanB.ImportBytes(bA)
	_ = agent.ImportBytes(bA)
	_ = agent.ImportBytes(bB)

	if txt, _ := humanA.TextGet("b1"); txt != "[A] Hello brave world!" {
		t.Fatalf("merged = %q", txt)
	}

	ok, err := undoA.Undo()
	if err != nil || !ok {
		t.Fatalf("undo failed: err=%v ok=%v", err, ok)
	}
	if txt, _ := humanA.TextGet("b1"); txt != "Hello brave world!" {
		t.Fatalf("after undo = %q", txt)
	}

	ok, err = undoA.Redo()
	if err != nil || !ok {
		t.Fatalf("redo failed: err=%v ok=%v", err, ok)
	}
	if txt, _ := humanA.TextGet("b1"); txt != "[A] Hello brave world!" {
		t.Fatalf("after redo = %q", txt)
	}
}

func TestShallowSnapshotPreservesDeepRightOriginOrderAndParentClear(t *testing.T) {
	// Regression test for FugueMax shallow snapshot divergence when two right-children
	// of the same parent have rightOrigins deeper in the tree (BFS order previously
	// inserted them before their rightOrigins existed, swapping sibling order).
	base, err := NewDocWithPeer(1)
	if err != nil {
		t.Fatal(err)
	}
	_ = base.TextInsert("t", 0, "123")
	_, _ = base.Commit(UserCommitMeta("seed", nil, 100))
	seed, err := base.ExportSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	p0, _ := DocFromSnapshotWithPeer(seed, 100)
	p1, _ := DocFromSnapshotWithPeer(seed, 101)

	// p1 inserts "a" at 0 and replicates to p0.
	_ = p1.TextInsert("t", 0, "a")
	_, _ = p1.Commit(UserCommitMeta("p1", nil, 200))
	u1, _ := p1.ExportSnapshot()
	_ = p0.ImportBytes(u1)

	// p1 inserts "你好" after "a" (child of "1", left side -> deeper in tree),
	// then inserts " " between "a" and "你好" (parent="a", rightOrigin="你好").
	_ = p1.TextInsert("t", 1, "你好")
	_, _ = p1.Commit(UserCommitMeta("p1", nil, 300))
	_ = p1.TextInsert("t", 1, " ")
	_, _ = p1.Commit(UserCommitMeta("p1", nil, 400))

	// Concurrently, p0 (which has NOT seen "你好") inserts "🚀" after "a"
	// (parent="a", rightOrigin="1").
	_ = p0.TextInsert("t", 1, "🚀")
	_, _ = p0.Commit(UserCommitMeta("p0", nil, 450))

	// Also exercise LWWMap parentClear preserved across EnsureMap after Delete.
	_ = p0.EntryPatchJSON("e1", MapValue(map[string]Value{
		"style": MapValue(map[string]Value{"fill": StringValue("#111")}),
	}))
	_, _ = p0.Commit(UserCommitMeta("p0", nil, 500))
	p0.maps.Apply(MapOp{
		Stamp: LamportStamp{Lamport: 900, ID: OpID{Peer: 100, Counter: 900}},
		Path:  []string{"entries", "e1"},
		Key:   "style",
		Kind:  MapOpDelete,
	})
	p0.maps.Apply(MapOp{
		Stamp: LamportStamp{Lamport: 901, ID: OpID{Peer: 100, Counter: 901}},
		Path:  []string{"entries", "e1"},
		Key:   "style",
		Kind:  MapOpEnsureMap,
	})

	snap0, _ := p0.ExportSnapshot()
	snap1, _ := p1.ExportSnapshot()
	merged, _ := NewDocWithPeer(200)
	if err := merged.ImportBytes(snap0); err != nil {
		t.Fatal(err)
	}
	if err := merged.ImportBytes(snap1); err != nil {
		t.Fatal(err)
	}
	canonical := merged.ProjectSnapshot()

	shallowBytes, err := merged.CompactShallowSnapshot()
	if err != nil {
		t.Fatalf("CompactShallowSnapshot: %v", err)
	}
	compacted, err := DocFromSnapshotWithPeer(shallowBytes, 201)
	if err != nil {
		t.Fatalf("DocFromSnapshot(shallow): %v", err)
	}
	if !compacted.ProjectSnapshot().Equal(canonical) {
		t.Fatalf("shallow snapshot diverged:\ngot =%+v\nwant=%+v", compacted.ProjectSnapshot(), canonical)
	}
}
