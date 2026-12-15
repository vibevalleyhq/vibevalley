package projects

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestProjectFolderChoiceRequiresConfirmation(t *testing.T) {
	pg, sh, stub := newSeededProjectsHarness(t)
	sh.Navigate("/board")
	pg.SidebarVisible = false
	pg.MountError = "old mount error"
	pg.bumpDomains(sh, DomainNav)

	dir := t.TempDir()
	var mounts []string
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointRepoMount.Op() {
			var req protocol.MountRepo
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Error(err)
			}
			mounts = append(mounts, req.Path)
		}
		return bridge.CallReply{}, nil
	}
	pg.pickLocalProject(sh, func(title string) (string, error) {
		if sh.CurrentRoute() != shell.RouteBoard || title != locales.ProjectsSelectLocalGitRepository() {
			t.Fatalf("picker opened from %q with title %q", sh.CurrentRoute(), title)
		}
		pg.pickLocalProject(sh, func(string) (string, error) {
			t.Fatal("a second click opened another picker")
			return "", nil
		})
		return dir, nil
	})
	if sh.CurrentRoute() != shell.RouteProjects || pg.MountPathInput.Peek() != dir || !pg.MountOpenSig.Peek() || !pg.SidebarVisible || pg.MountError != "" {
		t.Fatalf("missing prefilled mount form: %s %q %q", sh.CurrentRoute(), pg.MountPathInput.Peek(), pg.MountError)
	}
	// Simulate a collapsed sidebar preference arriving after the folder choice.
	pg.SidebarVisible = false
	pg.bumpDomains(sh, DomainNav)
	tt := myui.NewTester(sh.View, 1060, 720)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find(locales.ProjectsMount()); !ok {
		t.Fatalf("missing confirmation button: %v", tt.Texts())
	}
	if !tt.HasText(filepath.Base(dir)) {
		t.Fatal("the folder name must remain visible for long paths")
	}
	if !tt.Focused(locales.ProjectsAbsolutePathToRepo()) {
		t.Fatal("the prefilled path should have focus")
	}
	if len(mounts) != 0 {
		t.Fatal("folder selection must not mount without confirmation")
	}
	if err := tt.Click(locales.ProjectsMount()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(mounts, []string{dir}) || pg.MountOpenSig.Peek() {
		t.Fatalf("expected a single mount with the picked path, got %q", mounts)
	}
}

func TestProjectFolderCancelErrorAndLateResultStayPut(t *testing.T) {
	pg, sh, _ := newSeededProjectsHarness(t)
	sh.Navigate("/board")
	pg.MountPathInput.Set("prior draft")
	check := func(want shell.RouteID) {
		t.Helper()
		if sh.CurrentRoute() != want || pg.MountOpenSig.Peek() || pg.MountPathInput.Peek() != "prior draft" || pg.pickingFolder {
			t.Fatalf("unexpected state on picker return: %s %q", sh.CurrentRoute(), pg.MountPathInput.Peek())
		}
	}
	pg.pickLocalProject(sh, func(string) (string, error) { return "", nil })
	check(shell.RouteBoard)
	if len(sh.Toasts.Items()) != 0 {
		t.Fatal("cancel should be silent")
	}
	pg.pickLocalProject(sh, func(string) (string, error) { return "", errors.New("cannot show picker") })
	check(shell.RouteBoard)
	if notices := sh.Toasts.Items(); len(notices) != 1 || notices[0].Body != "cannot show picker" || notices[0].Title != locales.ProjectOpenFolder() {
		t.Fatalf("missing failure toast: %v", notices)
	}
	pg.pickLocalProject(sh, func(string) (string, error) { sh.Navigate("/notes"); return "late selection", nil })
	check(shell.RouteNotes)
}
