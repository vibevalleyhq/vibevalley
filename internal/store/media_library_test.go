package store

import (
	"reflect"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestMediaLibraryRestorePreservesOrigin(t *testing.T) {
	ctx := t.Context()
	svc, err := OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	for _, origin := range []protocol.LibraryOrigin{
		protocol.LibraryOriginGenerated("job-1", protocol.JobKindImage),
		protocol.LibraryOriginFetched("user", nil, protocol.LibraryOriginFetchedFromPath("/sample/river.png")),
		protocol.LibraryOriginUploaded(protocol.Ptr("design"), protocol.Ptr(protocol.MessageId("message-1"))),
	} {
		t.Run(string(origin.Kind), func(t *testing.T) {
			id := "att-" + string(origin.Kind)
			if err := svc.Storage.InsertAttachment(ctx, id, "river.png", "image/png", 100, 100); err != nil {
				t.Fatal(err)
			}
			if origin.Job != "" {
				if err := svc.Media.RecordGeneratedLibraryItem(ctx, id, origin.Job, origin, 101); err != nil {
					t.Fatal(err)
				}
			} else if err := svc.Media.KeepLibraryItem(ctx, id, origin, 101); err != nil {
				t.Fatal(err)
			}
			if err := svc.Media.RemoveLibraryItem(ctx, id, 102); err != nil {
				t.Fatal(err)
			}
			if origin.Job != "" {
				if err := svc.Media.RecordGeneratedLibraryItem(ctx, id, origin.Job, origin, 103); err != nil {
					t.Fatal(err)
				}
			}
			if item, err := svc.Media.FindLibraryItem(ctx, id); err != nil || item != nil {
				t.Fatalf("removed item visible: %+v, %v", item, err)
			}
			refs, err := svc.Storage.ListReferencedAttachmentIDs(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := refs[id]; ok {
				t.Fatal("removed item still pins its attachment")
			}

			// LibraryAdd with an attachment ID supplies an unqualified uploaded origin.
			if err := svc.Media.KeepLibraryItem(ctx, id, protocol.LibraryOriginUploaded(nil, nil), 104); err != nil {
				t.Fatal(err)
			}
			items, err := svc.Media.ListLibraryItems(ctx, protocol.LibraryListRequest{Origin: &origin.Kind}, 20)
			if err != nil || len(items) != 1 || !reflect.DeepEqual(items[0].Origin, origin) || items[0].AddedAt != 101 || items[0].LastAt != 104 {
				t.Fatalf("restored library items %+v, %v", items, err)
			}
		})
	}
}

func TestMediaRemovedImportDoesNotMaskNewSource(t *testing.T) {
	ctx := t.Context()
	svc, err := OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	const id = "same-bytes"
	insert := func() {
		t.Helper()
		if err := svc.Storage.InsertAttachment(ctx, id, "river.png", "image/png", 100, 100); err != nil {
			t.Fatal(err)
		}
	}
	insert()
	origin := protocol.LibraryOriginFetched("user", nil, protocol.LibraryOriginFetchedFromPath("/sample/old.png"))
	if err := svc.Media.KeepLibraryItem(ctx, id, origin, 101); err != nil {
		t.Fatal(err)
	}
	if err := svc.Media.RemoveLibraryItem(ctx, id, 102); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.Storage.DeleteAttachmentsBatch(ctx, []string{id}); err != nil || n != 1 {
		t.Fatalf("GC count %d, %v", n, err)
	}
	insert()
	if err := svc.Media.KeepLibraryItem(ctx, id, protocol.LibraryOriginUploaded(nil, nil), 103); err != nil {
		t.Fatal(err)
	}
	if item, err := svc.Media.FindLibraryItem(ctx, id); err != nil || item == nil || item.Origin.Kind != protocol.LibraryOriginKindUploaded {
		t.Fatalf("retained old origin after GC: %+v, %v", item, err)
	}
	if err := svc.Media.RemoveLibraryItem(ctx, id, 104); err != nil {
		t.Fatal(err)
	}
	generated := protocol.LibraryOriginGenerated("job-2", protocol.JobKindImage)
	if err := svc.Media.RecordGeneratedLibraryItem(ctx, id, generated.Job, generated, 105); err != nil {
		t.Fatal(err)
	}
	if item, err := svc.Media.FindLibraryItem(ctx, id); err != nil || item == nil || !reflect.DeepEqual(item.Origin, generated) {
		t.Fatalf("new generated item missing: %+v, %v", item, err)
	}
}
