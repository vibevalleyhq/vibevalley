package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestProjectRepoCRUDAndOrdering(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	list, err := st.Project.List(ctx)
	if err != nil {
		t.Fatalf("Project.List empty: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected empty project list, got %d", len(list))
	}

	defA := "repo-a"
	defB := "repo-b"
	pB := protocol.Project{
		Id:                "proj_b",
		Name:              "Beta",
		Description:       "Second by name",
		Repositories:      []string{"repo-b", "repo-c"},
		DefaultRepository: &defB,
		CreatedAt:         2000,
		UpdatedAt:         2000,
	}
	pA := protocol.Project{
		Id:                "proj_a",
		Name:              "Alpha",
		Description:       "First by name",
		Repositories:      []string{"repo-a"},
		DefaultRepository: &defA,
		CreatedAt:         2000,
		UpdatedAt:         2000,
	}
	pEarly := protocol.Project{
		Id:           "proj_early",
		Name:         "Zeta",
		Repositories: []string{},
		CreatedAt:    1000,
		UpdatedAt:    1000,
	}

	if err := st.Project.UpsertBatch(ctx, []protocol.Project{pB, pA, pEarly}); err != nil {
		t.Fatalf("Project.UpsertBatch: %v", err)
	}

	list, err = st.Project.List(ctx)
	if err != nil {
		t.Fatalf("Project.List: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 projects, got %d", len(list))
	}
	if list[0].Id != "proj_early" || list[1].Id != "proj_a" || list[2].Id != "proj_b" {
		t.Fatalf("unexpected order: %v, %v, %v", list[0].Id, list[1].Id, list[2].Id)
	}

	// Update existing project via Upsert.
	pA.Name = "Alpha Renamed"
	pA.Archived = true
	pA.DefaultRepository = nil
	pA.Repositories = nil
	pA.UpdatedAt = 3000
	if err := st.Project.Upsert(ctx, pA); err != nil {
		t.Fatalf("Project.Upsert update: %v", err)
	}
	got, err := st.Project.Get(ctx, "proj_a")
	if err != nil || got == nil {
		t.Fatalf("Project.Get(proj_a): got=%v err=%v", got, err)
	}
	if got.Name != "Alpha Renamed" || !got.Archived || got.DefaultRepository != nil || got.Repositories == nil || len(got.Repositories) != 0 || got.UpdatedAt != 3000 {
		t.Fatalf("unexpected updated project: %+v", *got)
	}

	// Delete existing & missing.
	deleted, err := st.Project.Delete(ctx, "proj_a")
	if err != nil || !deleted {
		t.Fatalf("Project.Delete existing: deleted=%v err=%v", deleted, err)
	}
	deleted, err = st.Project.Delete(ctx, "proj_a")
	if err != nil || deleted {
		t.Fatalf("Project.Delete missing: deleted=%v err=%v", deleted, err)
	}
	if gone, err := st.Project.Get(ctx, "proj_a"); err != nil || gone != nil {
		t.Fatalf("expected proj_a absent after delete, got=%v err=%v", gone, err)
	}
}

func TestMigration0015MigratesLegacyKVProjects(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "server.db")

	st, err := OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenStoreAt init: %v", err)
	}
	// Seed legacy domain_kv ('project','registry'), drop project table & rewind migration 0015.
	legacyJSON := `[{"id":"proj_legacy","name":"Legacy","description":"From KV","repositories":["app"],"defaultRepository":"app","archived":false,"createdAt":1111,"updatedAt":2222}]`
	if err := st.KV.Put(ctx, "project", "registry", legacyJSON, 2222); err != nil {
		t.Fatalf("KV.Put legacy: %v", err)
	}
	if err := ExportStorePool(st).ExecScript(ctx, `
		DROP TABLE project;
		DELETE FROM schema_migrations WHERE version = '0005_projects_table';
	`); err != nil {
		t.Fatalf("rewind 0005: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened, err := OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen after 0015: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	got, err := reopened.Project.Get(ctx, "proj_legacy")
	if err != nil || got == nil {
		t.Fatalf("expected migrated project, got=%v err=%v", got, err)
	}
	if got.Name != "Legacy" || got.Description != "From KV" || !slices.Equal(got.Repositories, []string{"app"}) {
		t.Fatalf("unexpected migrated project: %+v", *got)
	}
	if _, ok, err := reopened.KV.Get(ctx, "project", "registry"); err != nil || ok {
		t.Fatalf("expected legacy KV entry deleted, ok=%v err=%v", ok, err)
	}
}

func TestIssueRepoListFilteredSQLAccuracy(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	repoA := "alpha"
	repoB := "beta"
	closedTs := int64(5000)
	dlv := protocol.LandingNone
	cnc := protocol.IssueCanceledDismissed

	mandate := protocol.IssueMandate{Strength: protocol.MandateStrengthExplicit, MaxBotReviewRounds: 2}
	seed := []protocol.Issue{
		{
			Id: "iss-1", Number: 1, Title: "Fix Login Crash", Description: "OAuth callback fails on Safari",
			Status: protocol.IssueStatusTodo, Priority: protocol.PriorityHigh, Deliver: protocol.DeliverableChange,
			Mandate: mandate, Repo: &repoA, Tags: []string{"ui", "p0"}, CreatedAt: 1000,
		},
		{
			Id: "iss-2", Number: 2, Title: "Refactor Storage Layer", Description: "Push WHERE filtering into SQLite",
			Status: protocol.IssueStatusInProgress, Priority: protocol.PriorityMedium, Deliver: protocol.DeliverableChange,
			Mandate: mandate, Repo: &repoA, Tags: []string{"backend", "build"}, CreatedAt: 2000,
		},
		{
			Id: "iss-3", Number: 3, Title: "Build GUI Dashboard", Description: "Shows metrics for alpha pipeline",
			Status: protocol.IssueStatusTodo, Priority: protocol.PriorityLow, Deliver: protocol.DeliverableChange,
			Mandate: mandate, Repo: &repoB, Tags: []string{"gui", `a"b`, "ui,extra"}, CreatedAt: 2000,
		},
		{
			Id: "iss-4", Number: 4, Title: "Done Task", Description: "Already landed",
			Status: protocol.IssueStatusDone, Priority: protocol.PriorityMedium, Deliver: protocol.DeliverableChange,
			Mandate: mandate, Repo: &repoA, Tags: []string{"ui"}, CreatedAt: 3000, ClosedAt: &closedTs, Delivered: &dlv,
		},
		{
			Id: "iss-5", Number: 5, Title: "Canceled Task", Description: "Dropped idea",
			Status: protocol.IssueStatusCanceled, Priority: protocol.PriorityLow, Deliver: protocol.DeliverableChange,
			Mandate: mandate, Repo: &repoB, Tags: []string{"ui"}, CreatedAt: 4000, ClosedAt: &closedTs, Canceled: &cnc,
		},
	}
	for i := range seed {
		seedTestIssue(t, st, &seed[i])
		if err := st.Issue.Put(ctx, &seed[i]); err != nil {
			t.Fatalf("Put %s: %v", seed[i].Id, err)
		}
	}

	idsOf := func(items []protocol.Issue) []string {
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = it.Id
		}
		return out
	}

	// 1. Default filter excludes done/canceled and orders by created_at DESC, id DESC.
	got, err := st.Issue.ListFiltered(ctx, protocol.IssueFilter{})
	if err != nil {
		t.Fatalf("ListFiltered default: %v", err)
	}
	if !slices.Equal(idsOf(got), []string{"iss-3", "iss-2", "iss-1"}) {
		t.Fatalf("default order mismatch: got %v, want [iss-3 iss-2 iss-1]", idsOf(got))
	}

	// 2. Closed: true includes done and canceled, newest first.
	closedTrue := true
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Closed: &closedTrue})
	if err != nil {
		t.Fatalf("ListFiltered closed=true: %v", err)
	}
	if !slices.Equal(idsOf(got), []string{"iss-5", "iss-4", "iss-3", "iss-2", "iss-1"}) {
		t.Fatalf("closed=true mismatch: got %v", idsOf(got))
	}

	// 3. Status filter works for open AND closed statuses (even when Closed is nil).
	stInProg := protocol.IssueStatusInProgress
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Status: &stInProg})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-2"}) {
		t.Fatalf("status=in_progress mismatch: got %v err=%v", idsOf(got), err)
	}
	stDone := protocol.IssueStatusDone
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Status: &stDone})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-4"}) {
		t.Fatalf("status=done mismatch: got %v err=%v", idsOf(got), err)
	}

	// 4. Repo filter.
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Repo: &repoB})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-3"}) {
		t.Fatalf("repo=beta mismatch: got %v err=%v", idsOf(got), err)
	}

	// 5. Tag filter: exact match only ("ui" must NOT match "gui" or "ui,extra" or "build").
	tagUI := "ui"
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Tag: &tagUI})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-1"}) {
		t.Fatalf("tag=ui (open) mismatch: got %v err=%v", idsOf(got), err)
	}
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Tag: &tagUI, Closed: &closedTrue})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-5", "iss-4", "iss-1"}) {
		t.Fatalf("tag=ui (all) mismatch: got %v err=%v", idsOf(got), err)
	}
	tagQuote := `a"b`
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Tag: &tagQuote})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-3"}) {
		t.Fatalf("tag with quote mismatch: got %v err=%v", idsOf(got), err)
	}

	// 6. Case-insensitive Text filter on Title and Description (via joined note.preview_json).
	textTitle := "LOGIN"
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Text: &textTitle})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-1"}) {
		t.Fatalf("text title match failed: got %v err=%v", idsOf(got), err)
	}
	textDesc := "sqlite"
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Text: &textDesc})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-2"}) {
		t.Fatalf("text description match failed: got %v err=%v", idsOf(got), err)
	}

	// 7. Limit (without Tag and with Tag).
	lim2 := int64(2)
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Limit: &lim2})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-3", "iss-2"}) {
		t.Fatalf("limit=2 mismatch: got %v err=%v", idsOf(got), err)
	}
	got, err = st.Issue.ListFiltered(ctx, protocol.IssueFilter{Tag: &tagUI, Closed: &closedTrue, Limit: &lim2})
	if err != nil || !slices.Equal(idsOf(got), []string{"iss-5", "iss-4"}) {
		t.Fatalf("tag+limit=2 mismatch: got %v err=%v", idsOf(got), err)
	}
}
