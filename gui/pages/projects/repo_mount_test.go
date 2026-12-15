package projects

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestMountExistingRepoPreservesSessions(t *testing.T) {
	pg, sh, stub := newSeededProjectsHarness(t)
	first := BuildRepoEntry("", t.TempDir(), nil, nil)
	second := BuildRepoEntry("", t.TempDir(), nil, nil)
	first.Layout.OpenChatSession("saved", "claude", first.Path, nil)
	pg.Repos = []*RepoEntry{first, second}
	pg.selectRepo(sh, first)
	pg.ChatDraft.Set("draft one")
	pg.selectRepo(sh, second)
	pg.ChatDraft.Set("draft two")

	for _, target := range []*RepoEntry{first, first, second} {
		pg.ExpandedRepos[target.ID] = false
		pg.MountOpenSig.Set(true)
		pg.MountPathInput.Set(target.Path + "/.")
		pg.mountRepoPath(sh, pg.MountPathInput.Peek())
		if len(pg.Repos) != 2 || pg.ActiveRepoID != target.ID || !pg.ExpandedRepos[target.ID] || pg.MountOpenSig.Peek() || pg.MountPathInput.Peek() != "" {
			t.Fatalf("reopening %q did not focus the original row", target.Name)
		}
		want := "draft two"
		if target == first {
			want = "draft one"
			if first.Layout.ActiveSessionPtr().SessionID() != "saved" {
				t.Fatal("lost active session")
			}
		}
		if got := pg.ChatDraft.Peek(); got != want {
			t.Fatalf("draft %q, want %q", got, want)
		}
	}
	if slices.Contains(stub.ops, protocol.EndpointRepoMount.Op()) || slices.Contains(stub.ops, protocol.EndpointRepoValidate.Op()) {
		t.Fatalf("unexpected repository RPCs: %v", stub.ops)
	}
}

func TestMountRepoNameConflictAndLogicalProject(t *testing.T) {
	pg, sh, stub := newSeededProjectsHarness(t)
	dir := filepath.Join(t.TempDir(), "website")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := BuildRepoEntry("website", t.TempDir(), nil, nil)
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.MountOpenSig.Set(true)
	pg.MountPathInput.Set(dir)
	for _, linked := range []bool{false, true} {
		if linked {
			repo.Name, repo.ProjectID, repo.Repositories = "Site redesign", "p1", []string{"website"}
		}
		pg.mountRepoPath(sh, dir)
		if !pg.MountOpenSig.Peek() || pg.MountPathInput.Peek() != dir || pg.MountError != locales.ProjectsRepoNameInUse() || len(pg.Repos) != 1 || len(stub.ops) != 0 {
			t.Fatalf("conflicting path must leave the form editable, got %q and %v", pg.MountError, stub.ops)
		}
	}

	project := BuildLogicalProjectEntry(protocol.Project{Id: "p2", Name: "Launch", Repositories: []string{"website"}}, nil)
	pg.Repos = []*RepoEntry{project}
	pg.mountRepoPath(sh, dir)
	if len(pg.Repos) != 1 || project.Path != dir || pg.ActiveRepoID != project.ID || pg.MountError != "" || !slices.Contains(stub.ops, protocol.EndpointRepoMount.Op()) {
		t.Fatal("a pathless logical project must accept its missing repository")
	}
}
