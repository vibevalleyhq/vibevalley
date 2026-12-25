package projects

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/git"
	"vibevalley.dev/vibevalley/pkg/x/date"
)

func TestBlankProjectFromEmptyStateAndDraftOnly(t *testing.T) {
	pg, sh, tr := newSeededProjectsHarness(t)
	const title = "Product research"
	created := false
	tr.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpProjectCreate.Op() {
			var req protocol.ProjectCreateInput
			if err := json.Unmarshal(payload, &req); err != nil {
				return bridge.CallReply{}, err
			}
			if req.Name != title || len(req.Repositories) != 0 {
				t.Errorf("unexpected create input: %+v", req)
			}
			created = true
			raw, err := json.Marshal(protocol.Project{Id: "research", Name: req.Name})
			return bridge.CallReply{Payload: raw}, err
		}
		return bridge.CallReply{}, nil
	}
	sh.Navigate("/projects")
	tt := myui.NewTester(sh.View, 1280, 760)
	defer tt.Close()
	tt.Frame()
	click := func(id string) {
		t.Helper()
		if err := tt.Click(id); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("projects-new-blank")
	if !tt.HasText(locales.ProjectsNoRepositoryRequired()) || !tt.HasText(locales.ProjectsConfirmCreation()) {
		t.Fatalf("missing project form: %v", tt.Texts())
	}
	tt.Type(title)
	click("projects-create-confirm")
	if !created || !tt.HasText(title) || !tt.HasText(locales.ProjectsOrganizeRequirements()) || tt.HasText(locales.ChatReviewUncommittedGitChanges()) {
		t.Fatalf("wrong blank project: %v", tt.Texts())
	}
	click("chat-empty-example-0")
	if pg.ChatDraft.Peek() != locales.ProjectsOrganizeRequirementsPrompt() {
		t.Fatalf("draft %q", pg.ChatDraft.Peek())
	}
	if cards := BuildContextStarterPrompts(&RepoEntry{Path: "/repo", IsGit: true}, nil, true); cards[1].Title != locales.ChatReviewUncommittedGitChanges() {
		t.Fatalf("missing repository suggestions: %+v", cards)
	}
}

func TestWelcomeReadinessRequiresProviderOrAvailableCLI(t *testing.T) {
	pg, sh, _ := newSeededProjectsHarness(t)
	rt := protocol.RuntimeInfo{Id: "codex", Installation: protocol.NewInstallationNotFound(), Settings: protocol.RuntimeSettings{Enabled: true}}
	runtime := myui.NewSignal(new(rt))
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{
		Seq: 1,
		Ops: protocol.OpsSlice{Seq: 1, ChatProviderReady: false},
	})
	sh.Store.SyncSignalsFromBridge(protocol.SliceMaskOps)
	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			pg.Runtimes = []protocol.RuntimeInfo{*runtime.Get()}
			renderChatFeedEmptyState(design.LightPalette, sh, pg, &RepoEntry{IsLogical: true}, "codex")
		})
	}, 900, 700)
	defer tt.Close()
	check := func(want bool) {
		t.Helper()
		tt.Frame()
		_, hasBanner := tt.Find("no-provider-onboarding-banner")
		if hasBanner != want {
			t.Fatalf("expected onboarding=%v, saw hasBanner=%v texts=%v", want, hasBanner, tt.Texts())
		}
	}
	check(true)

	rt.Installation = protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "codex"})
	rt.Settings.Enabled = false
	runtime.Set(new(rt))
	check(true)
	rt.Settings.Enabled = true
	runtime.Set(new(rt))
	check(false)
	rt.Installation = protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaBundled})
	runtime.Set(new(rt))
	check(true)
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{
		Seq: 2,
		Ops: protocol.OpsSlice{Seq: 2, ChatProviderReady: true},
	})
	sh.Store.SyncSignalsFromBridge(protocol.SliceMaskOps)
	check(false)
}

func TestTreeCountAndGitCommitTimestamp(t *testing.T) {
	marks := computeGitTreeStatus([]GitChange{
		{Path: "a/b/c.go", Status: "M", Staged: true},
		{Path: "a/b/c.go", Status: "M"},
		{Path: "a/new.go", Status: "A"},
	})
	if marks["a"].count != 2 || marks["a/b"].count != 1 || marks["a/new.go"].code != "A" || marks["a/b/c.go"].code != "M" {
		t.Fatalf("bad marks: %+v", marks)
	}
	repo := initTempGitRepoUX(t)
	commits := git.Open(repo).Commits(1)
	if len(commits) != 1 || commits[0].Author != "Tester" || commits[0].ShortHash == "" || commits[0].Hash == "" {
		t.Fatalf("expected commit: %+v", commits)
	}
	if got := date.RelativeAgo(commits[0].CommittedAtMs, time.Now().UnixMilli(), i18n.Locale()); got != locales.DashboardJustNow() {
		t.Fatalf("relative age=%q", got)
	}
}
