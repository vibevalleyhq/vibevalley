package note

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestReadPathsSelfHealFromCollabSnapshot(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	host := newFakeNoteHost()
	t.Cleanup(func() { host.tasks.Shutdown(time.Second) })
	mgr := OpenNoteManager(host, OpenNoteStorage(home, host.clock))

	md := "# Recovery Check\n\nSurvives disk wipe via CRDT snapshot."
	created, err := mgr.Create(ctx, Maker{From: NoteUserOrigin, By: NoteUserOrigin}, protocol.NoteRequest{
		Title:    "Self-heal Doc",
		NoteType: protocol.NoteTypeDoc,
		Markdown: &md,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	dir, err := mgr.Storage.NoteDir(string(created.ID))
	if err != nil {
		t.Fatalf("NoteDir: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	if exists, err := mgr.Storage.HasDirectory(string(created.ID)); err != nil || exists {
		t.Fatalf("expected directory deleted, exists=%v err=%v", exists, err)
	}

	// Read, DocView, ListFiles, and GetFile all self-heal the missing directory from note_collab.
	content, err := mgr.Read(ctx, protocol.NoteReadRequest{ID: created.ID})
	if err != nil || !strings.Contains(content.Content, "Survives disk wipe") {
		t.Fatalf("Read after wipe: content=%q err=%v", content.Content, err)
	}
	if exists, err := mgr.Storage.HasDirectory(string(created.ID)); err != nil || !exists {
		t.Fatalf("expected directory restored after Read, exists=%v err=%v", exists, err)
	}

	// Remove again and test DocView, ListFiles, GetFile independently.
	for _, tc := range []struct {
		name string
		fn   func() error
	}{
		{"DocView", func() error {
			dv, err := mgr.DocView(ctx, created.ID)
			if err != nil {
				return err
			}
			if len(dv.Blocks) == 0 {
				t.Fatalf("expected non-empty blocks after DocView self-heal")
			}
			return nil
		}},
		{"ListFiles", func() error {
			res, err := mgr.ListFiles(ctx, protocol.NoteFileListRequest{ID: created.ID})
			if err != nil {
				return err
			}
			if len(res.Files) == 0 {
				t.Fatalf("expected non-empty files after ListFiles self-heal")
			}
			return nil
		}},
		{"GetFile", func() error {
			fc, err := mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: created.ID, Path: DocFilePath})
			if err != nil {
				return err
			}
			if !strings.Contains(fc.Content, "Survives disk wipe") {
				t.Fatalf("unexpected GetFile content after self-heal: %q", fc.Content)
			}
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.RemoveAll(dir); err != nil {
				t.Fatalf("RemoveAll: %v", err)
			}
			if err := tc.fn(); err != nil {
				t.Fatalf("%s failed: %v", tc.name, err)
			}
			if exists, err := mgr.Storage.HasDirectory(string(created.ID)); err != nil || !exists {
				t.Fatalf("expected directory restored after %s, exists=%v err=%v", tc.name, exists, err)
			}
		})
	}
}

func TestReadPathsFailLoudlyWhenDiskAndCollabMissing(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	host := newFakeNoteHost()
	t.Cleanup(func() { host.tasks.Shutdown(time.Second) })
	mgr := OpenNoteManager(host, OpenNoteStorage(home, host.clock))

	zombieID := protocol.NoteId("issue-iss_zombie_test")
	host.mu.Lock()
	host.notes[zombieID] = Row{
		ID:        zombieID,
		Title:     "Zombie Stub",
		NoteType:  protocol.NoteTypeDoc,
		ByID:      NoteUserOrigin,
		ByName:    "User",
		Version:   0,
		Seq:       0,
		CreatedAt: 1000,
		UpdatedAt: 1000,
	}
	host.mu.Unlock()

	assertNotFound := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: expected BizCodeNoteNotFound, got nil", name)
		}
		if apiErr := AsAPIError(err); apiErr == nil || apiErr.BizCode != protocol.BizCodeNoteNotFound {
			t.Fatalf("%s: expected BizCodeNoteNotFound, got %+v (raw=%v)", name, apiErr, err)
		}
	}

	_, err := mgr.Read(ctx, protocol.NoteReadRequest{ID: zombieID})
	assertNotFound("Read", err)
	_, err = mgr.DocView(ctx, zombieID)
	assertNotFound("DocView", err)
	_, err = mgr.ListFiles(ctx, protocol.NoteFileListRequest{ID: zombieID})
	assertNotFound("ListFiles", err)
	_, err = mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: zombieID, Path: DocFilePath})
	assertNotFound("GetFile", err)
}
