package profile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

type stubProfileHost struct {
	tasks     *kitcore.TaskGroup
	mu        sync.Mutex
	published []protocol.RuntimeInfo
}

func (h *stubProfileHost) Now() int64                                              { return 1700000000000 }
func (h *stubProfileHost) Tasks() *kitcore.TaskGroup                               { return h.tasks }
func (h *stubProfileHost) PublishNotice(_ int64, _ protocol.NoticeLevel, _ string) {}
func (h *stubProfileHost) PublishRuntime(_ int64, info protocol.RuntimeInfo) {
	h.mu.Lock()
	h.published = append(h.published, info)
	h.mu.Unlock()
}

type stubRuntime struct {
	id string
}

func (r *stubRuntime) ID() string                                { return r.id }
func (r *stubRuntime) DisplayName() string                       { return r.id }
func (r *stubRuntime) Capabilities() oarcore.Capabilities        { return oarcore.Capabilities{Resume: true} }
func (r *stubRuntime) RefusedOptions() []oarcore.RefusableOption { return nil }
func (r *stubRuntime) Installation(_ context.Context) oarcore.Installation {
	return oarcore.Installation{Kind: oarcore.InstallAvailable, Path: "/bin/" + r.id}
}
func (r *stubRuntime) ProbesStartAgent() bool { return false }
func (r *stubRuntime) ListModels(_ context.Context) ([]oarcore.ModelInfo, error) {
	return []oarcore.ModelInfo{oarcore.NewModelInfo("m-1", "Model 1")}, nil
}
func (r *stubRuntime) Open(_ context.Context, _ oarcore.SessionOptions) (oarcore.Session, error) {
	return nil, oarcore.UnsupportedError("open", "stub")
}
func (r *stubRuntime) AccountUsage(_ context.Context) (oarcore.AccountUsage, error) {
	return oarcore.AccountUsage{
		Kind: oarcore.AccountUsageAvailable,
		Windows: []oarcore.UsageWindow{
			{Label: "5h", UsedRatio: 0.25},
		},
	}, nil
}

type stubProvider struct {
	rts []oarcore.Runtime
}

func (p *stubProvider) List() []oarcore.Runtime       { return p.rts }
func (p *stubProvider) Get(id string) oarcore.Runtime { return oarcore.FindRuntime(p.rts, id) }

func TestProfileStoreLifecycleAndCorruptedConfigBackup(t *testing.T) {
	home := t.TempDir()

	// Seed a corrupted config.json and ensure OpenProfileStore backs it up as config.json.unreadable-<ms>.
	cfgPath := filepath.Join(home, "config.json")
	if err := os.WriteFile(cfgPath, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := OpenProfileStore(home, []string{"backend"}, "zh")
	if err != nil {
		t.Fatalf("OpenProfileStore: %v", err)
	}

	entries, _ := os.ReadDir(home)
	foundBackup := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "config.json.unreadable-") {
			foundBackup = true
		}
	}
	if !foundBackup {
		t.Fatal("expected corrupted config.json to be backed up as config.json.unreadable-<ms>")
	}

	// Default orchestrator must exist and cannot be deleted.
	if !store.IsOrchestrator(DefaultOrchestratorID) {
		t.Fatal("expected default orchestrator")
	}
	if apiErr := store.Remove(DefaultOrchestratorID); apiErr == nil {
		t.Fatal("default orchestrator must not be deletable")
	}

	// External agent registration is idempotent and excluded from ManagedWorkers.
	rt := "claude"
	ext1, apiErr := store.RegisterExternal(protocol.AgentRegisterInput{Name: "CLI Helper", Runtime: &rt})
	if apiErr != nil {
		t.Fatalf("RegisterExternal: %v", apiErr)
	}
	ext2, apiErr := store.RegisterExternal(protocol.AgentRegisterInput{Name: "CLI Helper", Runtime: &rt})
	if apiErr != nil {
		t.Fatalf("RegisterExternal idempotent: %v", apiErr)
	}
	if ext1.Id != ext2.Id || ext1.Code != ext2.Code {
		t.Fatalf("expected idempotent external agent: %+v vs %+v", ext1, ext2)
	}
	for _, mw := range store.ManagedWorkers() {
		if mw.Id == ext1.Id {
			t.Fatal("external agent must never appear in ManagedWorkers")
		}
	}

	// User skill creation & deletion atomically strips references from agents.
	sk, apiErr := store.CreateSkill(protocol.Skill{Name: "Custom Checks", Description: "desc", Body: "run checks"})
	if apiErr != nil {
		t.Fatalf("CreateSkill: %v", apiErr)
	}
	backend := store.Agent("backend")
	if backend == nil {
		t.Fatal("expected starter backend agent")
	}
	backend.Skills = append(backend.Skills, sk.Id)
	if _, apiErr := store.Save(*backend); apiErr != nil {
		t.Fatalf("Save backend: %v", apiErr)
	}
	if apiErr := store.RemoveSkill(sk.Id); apiErr != nil {
		t.Fatalf("RemoveSkill: %v", apiErr)
	}
	reloaded := store.Agent("backend")
	for _, s := range reloaded.Skills {
		if s == sk.Id {
			t.Fatal("deleted skill reference was not stripped from agent")
		}
	}

	// Template update preserves custom name while refreshing duty.
	reloaded.Name = "My Custom Backend"
	reloaded.Duty = "old duty"
	if _, apiErr := store.Save(*reloaded); apiErr != nil {
		t.Fatal(apiErr)
	}
	updated, apiErr := store.UpdateFromTemplate("backend")
	if apiErr != nil {
		t.Fatalf("UpdateFromTemplate: %v", apiErr)
	}
	if updated.Name != "My Custom Backend" || updated.Duty == "old duty" {
		t.Fatalf("UpdateFromTemplate mismatch: name=%q duty=%q", updated.Name, updated.Duty)
	}
}

func TestProfileFleetProbeAndChooseAgent(t *testing.T) {
	home := t.TempDir()
	tg := kitcore.NewTaskGroup(context.Background())
	defer tg.Shutdown(time.Second)

	host := &stubProfileHost{tasks: tg}
	prov := &stubProvider{rts: []oarcore.Runtime{&stubRuntime{id: "claude"}, &stubRuntime{id: "codex"}}}
	prof, err := Open(host, home, []string{"frontend", "backend"}, prov, false)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer prof.Close()

	info, apiErr := prof.RuntimeRefresh(context.Background(), "claude")
	if apiErr != nil {
		t.Fatalf("RuntimeRefresh: %v", apiErr)
	}
	if info.Installation.Status != protocol.InstallationStatusAvailable {
		t.Fatalf("expected available installation, got %s", info.Installation.Status)
	}
	if info.Quota == nil || info.Quota.Left == nil || float64(*info.Quota.Left) != 75.0 {
		t.Fatalf("expected 75%% quota left, got %+v", info.Quota)
	}

	// Daily spend limit triggers MoneyStop.
	budget := protocol.JsNumber(10.0)
	prof.Fleet.RecordSpend("claude", 12.0)
	info.Settings.DailyBudget = &budget
	spent := protocol.JsNumber(12.0)
	info.SpentToday = &spent
	if stop := MoneyStop(&info, "zh"); stop == "" {
		t.Fatal("expected MoneyStop when daily spend >= budget")
	}

	// ChooseAgent priority order.
	cands := []Candidate{
		{Agent: protocol.Agent{Id: "a1", Code: "W-01", Name: "UI", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Enabled: true, Runtime: "claude", Tags: []string{"css", "react"}}},
		{Agent: protocol.Agent{Id: "a2", Code: "W-02", Name: "API", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Enabled: true, Runtime: "codex", Tags: []string{"sql", "postgres", "api"}}},
	}
	if got := ChooseAgent(cands, "W-02", "", "", "fix css"); got == nil || got.Agent.Id != "a2" {
		t.Fatalf("explicit agent must win: %+v", got)
	}
	if got := ChooseAgent(cands, "", "codex", "", "fix css"); got == nil || got.Agent.Id != "a2" {
		t.Fatalf("explicit runtime must win: %+v", got)
	}
	if got := ChooseAgent(cands, "", "", "a1", "fix sql api"); got == nil || got.Agent.Id != "a1" {
		t.Fatalf("selected profile must win over tags: %+v", got)
	}
	if got := ChooseAgent(cands, "", "", "", "optimize sql postgres api query"); got == nil || got.Agent.Id != "a2" {
		t.Fatalf("tag matching must pick a2: %+v", got)
	}

	// ResolveExternalCaller maps agy -> antigravity default profile.
	if agy := prof.ResolveExternalCaller("agy"); agy == nil || agy.Runtime != "antigravity" {
		t.Fatalf("expected agy to resolve to antigravity profile, got %+v", agy)
	}
}
