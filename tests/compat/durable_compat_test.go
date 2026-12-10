package compat_test

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

func TestCompatDurableReadsSeededReferenceServerDB(t *testing.T) {
	ctx := context.Background()
	dbPath, rawDB := buildReferenceSQLiteDB(t, true)
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	store, err := durable.OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("durable.OpenSQLiteFileStore on reference server.db: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	err = store.Read(ctx, func(r *durable.Read) error {
		conv, err := r.Conversation("dconv_1")
		if err != nil {
			return err
		}
		if conv.OwnerTaskID != "dtask_1" || conv.ProviderAffinity != "anthropic" || conv.NextSeq != 2 {
			t.Errorf("unexpected seeded conversation: %+v", conv)
		}

		entries, err := r.Entries("dconv_1", 1)
		if err != nil {
			return err
		}
		if len(entries) != 1 || entries[0].Kind != "user_message" {
			t.Errorf("unexpected seeded entries: %+v", entries)
		}

		doc, err := r.Document("conversation", "dconv_1", "agent.state")
		if err != nil {
			return err
		}
		if doc == nil || doc.Rev != 1 {
			t.Errorf("unexpected seeded document: %+v", doc)
		}

		sub, err := r.Submission("dsub_1")
		if err != nil {
			return err
		}
		if sub.RequestID != "req_1" || sub.ConversationID != "dconv_1" {
			t.Errorf("unexpected seeded submission: %+v", sub)
		}

		tasksPage, err := r.QueryTasks(durable.QuerySpec{})
		if err != nil {
			return err
		}
		if len(tasksPage.Items) != 1 || tasksPage.Items[0].ID != "dtask_1" || !tasksPage.Items[0].IsModelTask {
			t.Errorf("unexpected seeded tasks: %+v", tasksPage.Items)
		}

		sigPage, err := r.QuerySignals(durable.QuerySpec{})
		if err != nil {
			return err
		}
		if len(sigPage.Items) != 1 || sigPage.Items[0].ID != "dsig_1" || !sigPage.Items[0].Consumed {
			t.Errorf("unexpected seeded signals: %+v", sigPage.Items)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("durable Read on reference server.db: %v", err)
	}
}

func TestCompatDurableFreshSchemaMatchesManifest(t *testing.T) {
	ctx := context.Background()
	manifest := loadJSONFixture[SchemaManifest](t, "schema_manifest.json")

	// Build a durable-only sub-manifest from the frozen 37-table manifest.
	durManifest := SchemaManifest{
		Tables: make(map[string]TableSchema),
	}
	for name, tbl := range manifest.Tables {
		if tbl.Category == "durable" {
			durManifest.Tables[name] = tbl
		}
	}
	if len(durManifest.Tables) != 6 {
		t.Fatalf("expected 6 durable tables in manifest, got %d", len(durManifest.Tables))
	}

	freshPath := filepath.Join(t.TempDir(), "durable_fresh.db")
	store, err := durable.OpenSQLiteFileStore(ctx, freshPath)
	if err != nil {
		t.Fatalf("durable.OpenSQLiteFileStore fresh: %v", err)
	}
	if err := store.Close(ctx); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	raw := openSQLiteForCompat(t, freshPath)
	assertSQLiteSchemaParity(t, raw, durManifest)
}
