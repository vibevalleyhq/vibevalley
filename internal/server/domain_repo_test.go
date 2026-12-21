package server

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func openTestRepoService(t *testing.T) *repoService {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	sqlSvc, err := store.OpenStore(ctx, home)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })
	return openRepoService(ctx, repoDeps{
		KV:       sqlSvc.KV,
		Clock:    kitcore.NewManualClock(1_735_000_000_000),
		WorkRoot: filepath.Join(home, "work"),
		GitHubToken: func() string {
			return "ghp_envtoken999999"
		},
	})
}

func TestRepoServiceLifecycleIsolated(t *testing.T) {
	ctx := context.Background()
	svc := openTestRepoService(t)

	if v := svc.Validate(protocol.NewRepo{Name: "my-demo"}); v.Problem != "" {
		t.Fatalf("validate failed: %s", v.Problem)
	}
	created, apiErr := svc.Create(ctx, protocol.NewRepo{Name: "my-demo"})
	if apiErr != nil || created.Name == "" {
		t.Fatalf("repo create: %+v err=%v", created, apiErr)
	}
	if len(svc.List(ctx)) == 0 {
		t.Fatalf("expected repo in list")
	}
	if _, apiErr := svc.Templates(ctx, created.Name); apiErr != nil {
		t.Fatalf("repo templates: %v", apiErr)
	}
	extDir := t.TempDir()
	extName := "ext-repo"
	mounted, apiErr := svc.Mount(ctx, protocol.MountRepo{Path: extDir, Name: &extName})
	if apiErr != nil || mounted.Name != extName {
		t.Fatalf("repo mount: %+v err=%v", mounted, apiErr)
	}
	if apiErr := svc.Unmount(ctx, mounted.Name); apiErr != nil {
		t.Fatalf("repo unmount: %v", apiErr)
	}
}

func TestRepoServicePathTraversalAndBoundedLanguages(t *testing.T) {
	ctx := context.Background()
	svc := openTestRepoService(t)

	for _, badID := range []string{"../..", "..", ".", "a/b", `a\b`, "/etc"} {
		if _, err := svc.Templates(ctx, badID); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
			t.Fatalf("Templates(%q) expected BizCodeInvalidInput, got %v", badID, err)
		}
	}

	if _, err := svc.Mount(ctx, protocol.MountRepo{Path: "../relative"}); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
		t.Fatalf("Mount relative path expected BizCodeInvalidInput, got %v", err)
	}
	if _, err := svc.Mount(ctx, protocol.MountRepo{Path: "/"}); err == nil || err.BizCode != protocol.BizCodeRepoRefused {
		t.Fatalf("Mount / expected BizCodeRepoRefused, got %v", err)
	}
	if _, err := svc.Mount(ctx, protocol.MountRepo{Path: "/etc"}); err == nil || err.BizCode != protocol.BizCodeRepoRefused {
		t.Fatalf("Mount /etc expected BizCodeRepoRefused, got %v", err)
	}
	validDir := t.TempDir()
	badName := "../escape"
	if _, err := svc.Mount(ctx, protocol.MountRepo{Path: validDir, Name: &badName}); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
		t.Fatalf("Mount bad name expected BizCodeInvalidInput, got %v", err)
	}

	goodName := "bounded-repo"
	if _, err := svc.Mount(ctx, protocol.MountRepo{Path: validDir, Name: &goodName}); err != nil {
		t.Fatalf("Mount valid dir failed: %v", err)
	}
}
