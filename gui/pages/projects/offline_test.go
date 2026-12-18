package projects

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/locales"
)

func TestEmptyProjectsConnectionChanges(t *testing.T) {
	pg, sh, _ := newSeededProjectsHarness(t)
	sh.Navigate("/projects")
	tt := myui.NewTester(sh.View, 1100, 720)
	defer tt.Close()
	tt.Frame()
	check := func(offline bool) {
		t.Helper()
		if tt.HasText(locales.ProjectOffline()) != offline || tt.HasText(locales.ProjectsNoProjectOpenYet()) == offline || tt.HasText(locales.ProjectOpenFolder()) == offline {
			t.Fatalf("wrong empty projects state offline=%t: %v", offline, tt.Texts())
		}
		for _, id := range []string{"header-toggle-right-pane", "projects-companion-pane", "project-drawer"} {
			if _, ok := tt.Find(id); ok {
				t.Fatalf("empty projects showed %q", id)
			}
		}
		if offline {
			for _, id := range []string{"sidebar-add-repo", "sidebar-manage-repos", "expand-left-sidebar"} {
				if _, ok := tt.Find(id); ok {
					t.Fatalf("offline projects showed %q", id)
				}
			}
		}
	}
	check(false)
	sh.ConnSig.Set(bridge.ConnReconnecting)
	tt.Frame()
	check(true)
	sh.Bridge.SetStatus(bridge.ConnFailed, "offline")
	sh.MarkDirty()
	tt.Frame()
	check(true)
	sh.Bridge.SetStatus(bridge.ConnReady, "")
	sh.MarkDirty()
	tt.Frame()
	check(false)
	if err := tt.Click(locales.ProjectOpenFolder()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if pg.MountOpenSig == nil || !pg.MountOpenSig.Peek() {
		t.Fatal("mount action did not recover")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}
