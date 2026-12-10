package domains

import (
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestProjectDecoupledFromRepositoryAndSessionAttachments(t *testing.T) {
	env := newTestEnv(t)
	projectSvc := OpenProject(env.store, env.repo)

	// 1. Create a pure logical Project with zero Repositories (research / docs / planning).
	desc := "Architecture research without local git checkout"
	research, apiErr := projectSvc.Create(env.ctx, protocol.ProjectCreateInput{
		Name:        "Architecture Research",
		Description: &desc,
	})
	if apiErr != nil {
		t.Fatalf("create logical project: %v", apiErr)
	}
	if len(research.Repositories) != 0 || research.DefaultRepository != nil {
		t.Fatalf("expected 0 repositories on pure logical project, got %+v", research)
	}

	// Open a zero-repository Session bound directly to ProjectId (not mounted under a Repository).
	wsZero, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		ProjectId: &research.Id,
		Runtime:   "vivian",
	})
	if apiErr != nil {
		t.Fatalf("open zero-repository project session: %v", apiErr)
	}
	if gotPID, ok := wsZero.Session.ProjectId(); !ok || gotPID != research.Id {
		t.Fatalf("expected session ProjectId=%q, got %q (ok=%v)", research.Id, gotPID, ok)
	}
	if len(wsZero.Session.Repositories()) != 0 {
		t.Fatalf("expected 0 repositories on session, got %v", wsZero.Session.Repositories())
	}
	// Verify SQL round-trip preserves Project subject & bindings.
	reloaded, err := env.store.SQL.Session.Get(env.ctx, wsZero.Id)
	if err != nil || reloaded == nil {
		t.Fatalf("reload session from SQL: err=%v sess=%v", err, reloaded)
	}
	if gotPID, ok := reloaded.ProjectId(); !ok || gotPID != research.Id {
		t.Fatalf("reloaded session lost ProjectId: got %q (ok=%v)", gotPID, ok)
	}

	// 2. Create a multi-repository Project and attach multiple Repositories to a single Session.
	multi, apiErr := projectSvc.Create(env.ctx, protocol.ProjectCreateInput{
		Name:         "Cross-Stack Delivery",
		Repositories: []string{"backend", "mobile"},
	})
	if apiErr != nil {
		t.Fatalf("create multi-repository project: %v", apiErr)
	}
	if len(multi.Repositories) != 2 || multi.DefaultRepository == nil || *multi.DefaultRepository != "backend" {
		t.Fatalf("unexpected multi-repository project: %+v", multi)
	}
	wsMulti, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		ProjectId:    &multi.Id,
		Repositories: []string{"backend", "mobile"},
		Runtime:      "vivian",
	})
	if apiErr != nil {
		t.Fatalf("open multi-repository session: %v", apiErr)
	}
	if gotRepos := wsMulti.Session.Repositories(); len(gotRepos) != 2 || gotRepos[0] != "backend" || gotRepos[1] != "mobile" {
		t.Fatalf("expected session repositories [backend mobile], got %v", gotRepos)
	}

	// 3. Verify SessionToView projects ProjectId / Repositories and Project mutations sync SessionsSlice.
	if env.syncedMask()&protocol.SliceMaskSessions == 0 {
		t.Fatalf("expected project/session mutations to trigger SliceMaskSessions sync")
	}
	if got := projectSvc.List(env.ctx); len(got) < 2 {
		t.Fatalf("expected >= 2 logical projects, got %d", len(got))
	}
	sv := SessionToView(wsMulti.Session)
	if sv.ProjectId == nil || *sv.ProjectId != multi.Id {
		t.Fatalf("expected SessionView.ProjectId=%q, got %v", multi.Id, sv.ProjectId)
	}
	if len(sv.Repositories) != 2 {
		t.Fatalf("expected SessionView.Repositories len=2, got %v", sv.Repositories)
	}

	// 4. Deleting a logical Project leaves repositories untouched and removes only the Project.
	if apiErr := projectSvc.Delete(env.ctx, research.Id); apiErr != nil {
		t.Fatalf("delete project: %v", apiErr)
	}
	if _, ok := projectSvc.Get(research.Id); ok {
		t.Fatalf("expected deleted project to be absent")
	}
}
