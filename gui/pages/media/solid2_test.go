package media

import (
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestMediaStampTriggersAutomaticLibraryRefresh(t *testing.T) {
	_, s, tr, tt := workflowPage(t, true)
	initialCalls := len(tr.requests(protocol.EndpointLibraryItemList))
	if initialCalls == 0 {
		t.Fatalf("expected initial library.item.list call")
	}

	// Simulate an external actor (MCP/CLI/Mobile) uploading a new library item and bumping Stamps.Media.
	newAtt := protocol.Attachment{Id: "att-external", Name: "外部同步.png", Type: "image/png"}
	tr.items = append(tr.items, protocol.LibraryItem{
		Attachment: newAtt,
		Origin:     protocol.LibraryOriginUploaded(nil, nil),
	})

	var bundle protocol.SliceBundle
	bundle.Ops = tr.bundle.Ops
	bundle.Ops.Seq = 2
	bundle.Ops.Stamps = protocol.DomainStamps{Media: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()
	tt.Frame()

	if got := len(tr.requests(protocol.EndpointLibraryItemList)); got != initialCalls+1 {
		t.Fatalf("expected Stamps.Media bump to trigger library.item.list (%d -> %d)", initialCalls, got)
	}
	if !tt.HasText("外部同步.png") {
		t.Fatalf("expected externally added library item to render after Stamps.Media bump, got %v", tt.Texts())
	}

	// Unrelated stamp bumps must not re-fetch the media library.
	bundle.Ops.Seq = 3
	bundle.Ops.Stamps = protocol.DomainStamps{Media: 1, Notes: 1}
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	s.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := len(tr.requests(protocol.EndpointLibraryItemList)); got != initialCalls+1 {
		t.Fatalf("unrelated stamp bump should not re-fetch library (%d -> %d)", initialCalls+1, got)
	}
	checkMediaReads(t, tt)
}
