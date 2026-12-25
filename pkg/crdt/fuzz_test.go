package crdt

import (
	"testing"
	"unicode/utf8"
)

func FuzzCRDTTextAndDocOps(f *testing.F) {
	type seed struct {
		ops      []byte
		payloadA string
		payloadB string
	}
	seeds := []seed{
		{
			ops:      []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11},
			payloadA: "Hello VibeValley CRDT!",
			payloadB: "Concurrent edit from peer B 🚀",
		},
		{
			ops:      []byte{1, 0, 5, 2, 3, 9, 4, 7, 11, 6, 8, 12, 13, 14},
			payloadA: "```go\nfunc unclosed() {\n  // LLM stream chunk\n",
			payloadB: "[[[[{{{{deeply_nested_brackets}}}}]]]]\n9999999999999999999999999999999999",
		},
		{
			ops:      []byte{},
			payloadA: "",
			payloadB: "",
		},
		{
			ops:      []byte{0xff, 0xfe, 0xfd, 0x00, 0x01, 0x7f, 0x80, 0x99, 0xaa, 0x55},
			payloadA: "\x00\x01\x07\x08\x1b[31m\x7f\nline2",
			payloadB: "\xff\xfe\xfd\x80\x81\xc3\x28 invalid utf8",
		},
		{
			ops:      []byte{10, 10, 11, 11, 12, 12, 13, 14, 2, 3, 2, 3},
			payloadA: "日本語と絵文字🧪👨‍👩‍👧‍👦とソフトハイフン\u00ad\u200b",
			payloadB: "{\"partial\": [1, -1e309, 9999999999999999999999999999",
		},
	}
	for _, s := range seeds {
		f.Add(s.ops, s.payloadA, s.payloadB)
	}

	f.Fuzz(func(t *testing.T, ops []byte, payloadA, payloadB string) {
		if len(ops) > 256 || len(payloadA) > 1024 || len(payloadB) > 1024 {
			return
		}

		// 1. Exercise all wire/JSON/order-key decoders against arbitrary malformed bytes.
		_, _ = DocFromSnapshot(ops)
		probe := NewDoc()
		_ = probe.ImportBytes(ops)
		_, _ = decodeCursor(ops)
		_, _ = decodeCursorBase64(payloadA)
		_, _ = decodeFrontiers(ops)
		_, _ = DecodeFrontiersBase64(payloadA)
		_, _ = decodeVersionVector(ops)
		_, _ = DecodeVersionVectorBase64(payloadA)
		_, _ = decodeJSON(ops)
		_ = isValidOrderKey(payloadA)
		if isValidOrderKey(payloadA) && isValidOrderKey(payloadB) && payloadA < payloadB {
			_, _ = orderKeyBetween(payloadA, payloadB)
		}

		// 2. Standalone TextCRDT insert/delete/cursor roundtrip.
		txt := newTextCRDT()
		cleanA := sanitizeValidUTF8(payloadA)
		cleanB := sanitizeValidUTF8(payloadB)
		if op, ok := txt.PrepareInsert("body", OpID{Peer: 1, Counter: 1}, 0, cleanA); ok {
			txt.ApplyInsert(op)
		}
		cur := txt.GetCursor("body", txt.LenUnicode()/2, sideLeft)
		_, _ = txt.ResolveCursor(cur)
		for _, del := range txt.PrepareDelete("body", 0, min(txt.LenUnicode(), 3)) {
			txt.ApplyDelete(del)
		}

		// 3. Two-peer concurrent Doc operations, sync merge, and snapshot roundtrip.
		docA, err := intNewDocWithPeer(1)
		if err != nil {
			t.Fatalf("NewDocWithPeer(1): %v", err)
		}
		docB, err := intNewDocWithPeer(2)
		if err != nil {
			t.Fatalf("NewDocWithPeer(2): %v", err)
		}

		blockIDs := [3]string{"blk-a", "blk-b", "blk-c"}
		maxSteps := min(len(ops), 24)
		for i := 0; i < maxSteps; i++ {
			b := ops[i]
			target := docA
			chunk := cleanA
			if b&1 == 1 {
				target = docB
				chunk = cleanB
			}
			sub := sliceRunesBounded(chunk, int(b>>4), int((b&0x0f)+1))
			curText, _ := target.TextGet("body")
			runeLen := utf8.RuneCountInString(curText)
			pos := 0
			if runeLen > 0 {
				pos = int(b) % (runeLen + 1)
			}

			switch (b >> 1) % 8 {
			case 0:
				_ = target.TextInsert("body", pos, sub)
			case 1:
				delLen := int(b&0x07) + 1
				_ = target.TextDelete("body", pos, delLen)
			case 2:
				delLen := int(b & 0x03)
				_ = target.TextSplice("body", pos, delLen, sub)
			case 3:
				_ = target.TextUpdateDiff("body", sub)
			case 4:
				anchor, err := target.AnchorTextRange("body", 0, pos)
				if err == nil {
					_, _ = target.ResolveTextRange(anchor)
				}
			case 5:
				id := blockIDs[int(b)%len(blockIDs)]
				_, _ = target.TreeCreate(id, nil, nil, nil)
				parent := blockIDs[(int(b)+1)%len(blockIDs)]
				_ = target.TreeMove(id, &parent, nil)
			case 6:
				_ = target.EntryPutText("notes/doc.md", "text/markdown", sub)
			case 7:
				_, _ = target.Commit(userCommitMeta("fuzzer", nil, int64(1700000000+i)))
			}
		}

		// Seal any pending operations on both peers before exporting delta updates.
		_, _ = docA.Commit(userCommitMeta("peer-a", nil, 1700001000))
		_, _ = docB.Commit(userCommitMeta("peer-b", nil, 1700001001))

		vvEmpty := NewVersionVector()
		upA, err := docA.ExportUpdatesSince(vvEmpty)
		if err != nil {
			t.Fatalf("docA.ExportUpdatesSince: %v", err)
		}
		upB, err := docB.ExportUpdatesSince(vvEmpty)
		if err != nil {
			t.Fatalf("docB.ExportUpdatesSince: %v", err)
		}
		if err := docB.ImportBytes(upA); err != nil {
			t.Fatalf("docB.ImportBytes(upA): %v", err)
		}
		if err := docA.ImportBytes(upB); err != nil {
			t.Fatalf("docA.ImportBytes(upB): %v", err)
		}

		gotA, _ := docA.TextGet("body")
		gotB, _ := docB.TextGet("body")
		if gotA != gotB {
			t.Fatalf("CRDT text failed to converge after bidirectional sync: A=%q vs B=%q", gotA, gotB)
		}

		// Full snapshot + shallow snapshot encode/decode roundtrips.
		snap, err := docA.ExportSnapshot()
		if err != nil {
			t.Fatalf("ExportSnapshot: %v", err)
		}
		reloaded, err := DocFromSnapshot(snap)
		if err != nil {
			t.Fatalf("DocFromSnapshot: %v", err)
		}
		gotReloaded, _ := reloaded.TextGet("body")
		if gotReloaded != gotA {
			t.Fatalf("snapshot roundtrip mismatch: got %q, want %q", gotReloaded, gotA)
		}

		shallow, err := docA.CompactShallowSnapshot()
		if err != nil {
			t.Fatalf("CompactShallowSnapshot: %v", err)
		}
		shallowDoc, err := DocFromSnapshot(shallow)
		if err != nil {
			t.Fatalf("DocFromSnapshot(shallow): %v", err)
		}
		gotShallow, _ := shallowDoc.TextGet("body")
		if gotShallow != gotA {
			t.Fatalf("shallow snapshot roundtrip mismatch: got %q, want %q", gotShallow, gotA)
		}
	})
}

func sanitizeValidUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return string([]rune(s))
}

func sliceRunesBounded(s string, start, count int) string {
	if s == "" || count <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	from := start % len(r)
	end := min(from+count, len(r))
	return string(r[from:end])
}
