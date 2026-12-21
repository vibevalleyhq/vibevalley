package clientstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	clientstore "vibevalley.dev/vibevalley/internal/store/client"
)

func TestWorkspaceStoreCRUD(t *testing.T) {
	ctx := context.Background()
	s, err := clientstore.OpenInMemoryWorkspaceStore(ctx)
	if err != nil {
		t.Fatalf("open in-memory workspace store: %v", err)
	}
	defer func() { _ = s.Close() }()

	p1, err := s.AddProject(ctx, "/tmp/alpha/")
	if err != nil {
		t.Fatalf("add p1: %v", err)
	}
	if p1.Path != "/tmp/alpha" || p1.Name != "alpha" || p1.Position != 0 {
		t.Fatalf("unexpected p1: %+v", p1)
	}
	// Idempotent re-add returns same row.
	p1Again, err := s.AddProject(ctx, "/tmp/alpha")
	if err != nil || p1Again.ID != p1.ID {
		t.Fatalf("idempotent add failed: %+v err=%v", p1Again, err)
	}

	p2, err := s.AddProject(ctx, "/tmp/beta")
	if err != nil || p2.Position != 1 {
		t.Fatalf("add p2: %+v err=%v", p2, err)
	}

	if err := s.ReorderProjects(ctx, []int64{p2.ID, p1.ID}); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	list, err := s.Projects(ctx)
	if err != nil || len(list) != 2 || list[0].ID != p2.ID || list[1].ID != p1.ID {
		t.Fatalf("unexpected order: %+v err=%v", list, err)
	}

	if err := s.SetLayout(ctx, p1.ID, json.RawMessage(`{"tabs":1}`)); err != nil {
		t.Fatalf("set layout: %v", err)
	}
	raw, ok, err := s.Layout(ctx, p1.ID)
	if err != nil || !ok || string(raw) != `{"tabs":1}` {
		t.Fatalf("get layout: ok=%v raw=%q err=%v", ok, raw, err)
	}

	title := "shell"
	if err := s.SetTerminals(ctx, p1.ID, []clientstore.SavedTerminalRow{
		{ID: "t1", ProjectID: p1.ID, CWD: "/tmp/alpha", Title: &title, Scrollback: "hello"},
	}); err != nil {
		t.Fatalf("set terminals: %v", err)
	}
	terms, err := s.Terminals(ctx, p1.ID)
	if err != nil || len(terms) != 1 || terms[0].Title == nil || *terms[0].Title != "shell" {
		t.Fatalf("get terminals: %+v err=%v", terms, err)
	}

	if err := s.SetSetting(ctx, "theme", json.RawMessage(`"dark"`)); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	val, ok, err := s.Setting(ctx, "theme")
	if err != nil || !ok || string(val) != `"dark"` {
		t.Fatalf("get setting: ok=%v val=%q err=%v", ok, val, err)
	}
	if err := s.SetSetting(ctx, "theme", json.RawMessage(`null`)); err != nil {
		t.Fatalf("delete setting: %v", err)
	}
	if _, ok, err := s.Setting(ctx, "theme"); err != nil || ok {
		t.Fatalf("expected deleted setting, ok=%v err=%v", ok, err)
	}

	if err := s.RenameProject(ctx, p1.ID, "alpha-renamed"); err != nil {
		t.Fatalf("rename p1: %v", err)
	}
	if err := s.RelocateProject(ctx, p1.ID, "/tmp/alpha-moved/"); err != nil {
		t.Fatalf("relocate p1: %v", err)
	}
	if err := s.TouchProject(ctx, p1.ID); err != nil {
		t.Fatalf("touch p1: %v", err)
	}
	gotP1, err := s.Project(ctx, p1.ID)
	if err != nil || gotP1.Name != "alpha-renamed" || gotP1.Path != "/tmp/alpha-moved" {
		t.Fatalf("unexpected updated p1: %+v err=%v", gotP1, err)
	}
	if err := s.RenameProject(ctx, 999999, "missing"); !errors.Is(err, clientstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on rename missing, got %v", err)
	}
	if err := s.RelocateProject(ctx, 999999, "/tmp/missing"); !errors.Is(err, clientstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on relocate missing, got %v", err)
	}
	if err := s.TouchProject(ctx, 999999); !errors.Is(err, clientstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on touch missing, got %v", err)
	}

	if err := s.RemoveProject(ctx, p1.ID); err != nil {
		t.Fatalf("remove p1: %v", err)
	}
	if _, err := s.Project(ctx, p1.ID); !errors.Is(err, clientstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after remove, got %v", err)
	}
}
