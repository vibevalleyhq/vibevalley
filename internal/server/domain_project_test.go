package server

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestProjectServiceIsolatedCRUDAndPersistence(t *testing.T) {
	ctx := context.Background()
	sqlSvc, err := store.OpenStore(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	var synced protocol.SliceMask
	sqlSvc.SetOnDomainDirty(func(mask protocol.SliceMask, _ []protocol.DomainStampKind) {
		synced |= mask
	})
	clk := kitcore.NewManualClock(1_735_000_000_000)
	svc := openProjectService(ctx, projectDeps{
		Repo:  sqlSvc.Project,
		Clock: clk,
		ListRepos: func(_ context.Context) []protocol.RepoSummary {
			return []protocol.RepoSummary{{Name: "seeded-repo"}}
		},
	})

	// 1. Create a zero-repository logical project.
	desc := "Pure research project"
	research, apiErr := svc.Create(ctx, protocol.ProjectCreateInput{
		Name:        "Architecture Research",
		Description: &desc,
	})
	if apiErr != nil {
		t.Fatalf("create logical project: %v", apiErr)
	}
	if len(research.Repositories) != 0 || research.DefaultRepository != nil {
		t.Fatalf("expected 0 repos, got %+v", research)
	}
	if synced&protocol.SliceMaskSessions == 0 {
		t.Fatalf("expected Create to sync SliceMaskSessions")
	}

	// 2. Create a multi-repository project and verify normalization + default repo.
	multi, apiErr := svc.Create(ctx, protocol.ProjectCreateInput{
		Name:         "Cross-Stack Delivery",
		Repositories: []string{"backend", "mobile", "backend"},
	})
	if apiErr != nil {
		t.Fatalf("create multi-repo project: %v", apiErr)
	}
	if len(multi.Repositories) != 2 || multi.DefaultRepository == nil || *multi.DefaultRepository != "backend" {
		t.Fatalf("unexpected multi project: %+v", multi)
	}

	// 3. List lazily seeds unattached repos once and reloads cleanly from KV.
	list := svc.List(ctx)
	if len(list) != 3 {
		t.Fatalf("expected 3 projects (2 created + 1 seeded), got %d", len(list))
	}
	reloaded := openProjectService(ctx, projectDeps{Repo: sqlSvc.Project, Clock: clk})
	if got, ok := reloaded.Get(ctx, multi.Id); !ok || got.Name != multi.Name {
		t.Fatalf("expected SQLite persistence round-trip for %s, got ok=%v proj=%+v", multi.Id, ok, got)
	}

	// 4. Update & Delete.
	synced = 0
	archived := true
	updated, apiErr := svc.Update(ctx, protocol.ProjectUpdateInput{Id: research.Id, Archived: &archived})
	if apiErr != nil || !updated.Archived || synced&protocol.SliceMaskSessions == 0 {
		t.Fatalf("update failed: proj=%+v err=%v synced=%v", updated, apiErr, synced)
	}
	synced = 0
	if apiErr := svc.Delete(ctx, research.Id); apiErr != nil || synced&protocol.SliceMaskSessions == 0 {
		t.Fatalf("delete failed: err=%v synced=%v", apiErr, synced)
	}
	if _, ok := svc.Get(ctx, research.Id); ok {
		t.Fatalf("expected deleted project to be absent")
	}
}
