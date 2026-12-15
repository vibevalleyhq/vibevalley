package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/extensions"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
	"vibevalley.dev/vibevalley/pkg/agent/harness"
	"vibevalley.dev/vibevalley/pkg/agent/prompts"
	"vibevalley.dev/vibevalley/pkg/agent/resources"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

// ID is the canonical OAR runtime identifier for VibeValley's built-in agent runtime.
const ID = "vivian"

const defaultSystemPrompt = "You are a careful software engineer working in the user's repository through tools. Read before you change; keep changes small and focused; run the project's tests when they exist; say plainly what you did and what you could not do."

// KeySource resolves the API key used by the built-in DeepSeek model client.
type KeySource func() string

// DefaultRegistry returns an OAR Registry containing every external runtime plus `vivian`.
func DefaultRegistry() *oar.Registry {
	reg := oar.DefaultRuntimes()
	reg.Register(NewUnconfiguredRuntime())
	return reg
}

// ChatRouting supplies live multi-provider routing, available models, and default model
// resolution from VibeValley's ProviderService into Vivian.
type ChatRouting struct {
	Resolve      func(model string) ai.RoutedPlan
	ListModels   func() []oarcore.ModelInfo
	DefaultModel func() string
	HasReadyKey  func() bool
	DeepSeekBase func() string
}

// VibeValleyRuntime implements oar.Runtime for the built-in durable `vivian` agent.
type VibeValleyRuntime struct {
	key     KeySource
	dir     string
	client  ai.ModelClient
	routing *ChatRouting
	search  tools.SearchResolver

	execMu    sync.Mutex
	execution *harness.SharedExecution
	gateway   *vivianplugin.GatewayExtension
}

// NewUnconfiguredRuntime constructs a standalone runtime storing conversations under
// `<os.TempDir()>/v-agent-conversations` with no configured API key.
func NewUnconfiguredRuntime() *VibeValleyRuntime {
	return NewVibeValleyRuntime(func() string { return "" }, filepath.Join(os.TempDir(), "v-agent-conversations"))
}

// NewVibeValleyRuntime constructs a `vivian` OAR runtime backed by SQLite storage under dir.
func NewVibeValleyRuntime(key KeySource, dir string) *VibeValleyRuntime {
	if key == nil {
		key = func() string { return "" }
	}
	return &VibeValleyRuntime{
		key:    key,
		dir:    dir,
		search: tools.SearchSettingsFromEnv,
	}
}

// WithSearch overrides the web search settings resolver and returns r.
func (r *VibeValleyRuntime) WithSearch(resolver tools.SearchResolver) *VibeValleyRuntime {
	if resolver != nil {
		r.search = resolver
	}
	return r
}

// WithExecution binds a pre-initialized SharedExecution harness and returns r.
func (r *VibeValleyRuntime) WithExecution(exec *harness.SharedExecution) *VibeValleyRuntime {
	r.execMu.Lock()
	r.execution = exec
	if exec != nil && exec.Harness != nil && r.gateway != nil {
		exec.Harness.RegisterExtension(r.gateway)
	}
	r.execMu.Unlock()
	return r
}

// WithGateway binds a 2-tool progressive GatewayExtension (Vivian JS/TS plugins
// plus optional native/platform tool sources) onto Vivian's durable Harness.
func (r *VibeValleyRuntime) WithGateway(ext *vivianplugin.GatewayExtension) *VibeValleyRuntime {
	r.execMu.Lock()
	r.gateway = ext
	if r.execution != nil && r.execution.Harness != nil && ext != nil {
		r.execution.Harness.RegisterExtension(ext)
	}
	r.execMu.Unlock()
	return r
}

// Gateway returns the bound 2-tool progressive GatewayExtension, if any.
func (r *VibeValleyRuntime) Gateway() *vivianplugin.GatewayExtension {
	r.execMu.Lock()
	defer r.execMu.Unlock()
	return r.gateway
}

// WithClient overrides the underlying ModelClient (primarily for deterministic tests).
func (r *VibeValleyRuntime) WithClient(client ai.ModelClient) *VibeValleyRuntime {
	r.client = client
	return r
}

// WithChatRouting binds live multi-provider routing and model discovery from ProviderService.
func (r *VibeValleyRuntime) WithChatRouting(routing *ChatRouting) *VibeValleyRuntime {
	r.routing = routing
	return r
}

func (r *VibeValleyRuntime) resolveClient() ai.ModelClient {
	if r.client != nil {
		return r.client
	}
	if r.routing != nil && r.routing.Resolve != nil {
		return ai.NewRoutedModelClient(r.routing.Resolve)
	}
	key := r.key
	return ai.NewDeepSeekClient(func() string { return key() })
}

// NewSharedExecution builds Vivian's durable worker harness over store, registers
// its standard built-in extensions (plus any extra extensions), and calls Recover
// so the durable scheduler is active before the first turn is submitted.
func NewSharedExecution(ctx context.Context, store *durable.Store, extra ...core.Extension) (*harness.SharedExecution, error) {
	h := harness.FromStore(store, harness.WorkersOnly{})
	h.RegisterExtension(extensions.DefaultGovernanceExtension())
	h.RegisterExtension(extensions.NewBudgetExtension())
	h.RegisterExtension(extensions.DefaultGraderExtension())
	h.RegisterExtension(extensions.DefaultTodoExtension().WithoutGlobalTools())
	h.RegisterExtension(extensions.NewSubagentExtension("VibeValley").WithoutGlobalTools())
	h.RegisterExtension(extensions.NewCodeModeExtension())
	for _, ext := range extra {
		if ext != nil {
			h.RegisterExtension(ext)
		}
	}
	if err := h.Recover(ctx); err != nil {
		h.Close(ctx)
		return nil, err
	}
	return harness.NewSharedExecution(h), nil
}

func (r *VibeValleyRuntime) ensureExecution(ctx context.Context) (*harness.SharedExecution, error) {
	r.execMu.Lock()
	defer r.execMu.Unlock()
	if r.execution != nil {
		return r.execution, nil
	}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		return nil, oarcore.IoError(err.Error())
	}
	store, err := durable.OpenSQLiteFileStore(ctx, filepath.Join(r.dir, "execution.db"))
	if err != nil {
		return nil, oarcore.IoError(err.Error())
	}
	var extra []core.Extension
	if r.gateway != nil {
		extra = append(extra, r.gateway)
	}
	exec, err := NewSharedExecution(ctx, store, extra...)
	if err != nil {
		_ = store.Close(ctx)
		return nil, oarcore.IoError(err.Error())
	}
	r.execution = exec
	return r.execution, nil
}

// Close shuts down the lazily initialized harness and durable store, if opened.
func (r *VibeValleyRuntime) Close(ctx context.Context) {
	r.execMu.Lock()
	exec := r.execution
	r.execution = nil
	r.execMu.Unlock()
	if exec != nil {
		exec.Harness.Close(ctx)
		_ = exec.Store().Close(ctx)
	}
}

func (r *VibeValleyRuntime) ID() string          { return ID }
func (r *VibeValleyRuntime) DisplayName() string { return "Vivian" }

func (r *VibeValleyRuntime) Capabilities() oarcore.Capabilities {
	if spec, ok := oarcore.LookupRuntimeSpec(ID); ok && spec != nil {
		return spec.Capabilities
	}
	return oarcore.Capabilities{
		Resume:             true,
		Steer:              true,
		Queue:              true,
		PermissionRequests: true,
		ModelSelection:     true,
		Subagents:          true,
		Usage:              true,
	}
}

func (r *VibeValleyRuntime) RefusedOptions() []oarcore.RefusableOption {
	return oarcore.RuntimeRefusedOptions(ID)
}

func (r *VibeValleyRuntime) ProbesStartAgent() bool { return false }

func (r *VibeValleyRuntime) Installation(_ context.Context) oarcore.Installation {
	ready := r.client != nil || strings.TrimSpace(r.key()) != ""
	if !ready && r.routing != nil && r.routing.HasReadyKey != nil {
		ready = r.routing.HasReadyKey()
	}
	if ready {
		ver := "0.1.0"
		return oarcore.Installation{
			Kind:    oarcore.InstallAvailable,
			Version: &ver,
			Path:    "(built in)",
		}
	}
	return oarcore.Installation{Kind: oarcore.InstallMissingApiKey}
}

func (r *VibeValleyRuntime) ListModels(_ context.Context) ([]oarcore.ModelInfo, error) {
	if r.routing != nil && r.routing.ListModels != nil {
		if routed := r.routing.ListModels(); len(routed) > 0 {
			return routed, nil
		}
	}
	cat := ai.Catalog()
	models := make([]oarcore.ModelInfo, 0, len(cat))
	for _, spec := range cat {
		info := oarcore.NewModelInfo(spec.ID, spec.DisplayName)
		if len(spec.EffortLevels) > 0 {
			info.EffortLevels = append([]string(nil), spec.EffortLevels...)
		}
		info.IsDefault = spec.IsDefault
		models = append(models, info)
	}
	return models, nil
}

func (r *VibeValleyRuntime) AccountUsage(ctx context.Context) (oarcore.AccountUsage, error) {
	if r.client != nil {
		return oarcore.AccountUsage{
			Kind:   oarcore.AccountUsageUnsupported,
			Reason: "capability_unavailable",
		}, nil
	}
	key := strings.TrimSpace(r.key())
	if key == "" {
		if r.routing != nil && r.routing.HasReadyKey != nil && r.routing.HasReadyKey() {
			return oarcore.AccountUsage{
				Kind:   oarcore.AccountUsageUnsupported,
				Reason: "capability_unavailable",
			}, nil
		}
		return oarcore.AccountUsage{
			Kind:   oarcore.AccountUsageReauthRequired,
			Reason: "credentials_missing",
		}, nil
	}
	var client *ai.OpenAiClient
	if r.routing != nil && r.routing.DeepSeekBase != nil {
		if base := strings.TrimSpace(r.routing.DeepSeekBase()); base != "" {
			client = ai.NewOpenAiClient(base, func() string { return key })
		}
	}
	if client == nil {
		client = ai.NewDeepSeekClient(func() string { return key })
	}
	balance, err := client.FetchBalance(ctx)
	if err != nil {
		return oarcore.AccountUsage{
			Kind:   oarcore.AccountUsageUnsupported,
			Reason: err.Error(),
		}, nil
	}
	parts := make([]string, 0, len(balance.BalanceInfos))
	for _, b := range balance.BalanceInfos {
		parts = append(parts, fmt.Sprintf("%.2f %s", b.TotalBalance, b.Currency))
	}
	plan := "DeepSeek API"
	if len(parts) > 0 {
		plan = fmt.Sprintf("DeepSeek API (%s)", strings.Join(parts, ", "))
	}
	return oarcore.AccountUsage{
		Kind:        oarcore.AccountUsageAvailable,
		Plan:        &plan,
		RateLimited: !balance.IsAvailable,
		Windows:     []oarcore.UsageWindow{},
	}, nil
}

func isValidSessionID(id string) bool {
	if !strings.HasPrefix(id, "vv-") {
		return false
	}
	for i := 0; i < len(id); i++ {
		b := id[i]
		isAlnum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if !isAlnum && b != '-' {
			return false
		}
	}
	return true
}

func (r *VibeValleyRuntime) Open(ctx context.Context, opts oarcore.SessionOptions) (oarcore.Session, error) {
	if err := oarcore.CheckCwd(opts.Cwd); err != nil {
		return nil, err
	}

	var requestedRaw string
	if opts.Model != nil {
		requestedRaw = strings.TrimSpace(*opts.Model)
	}
	var model string
	switch {
	case requestedRaw == "":
		if r.routing != nil && r.routing.DefaultModel != nil {
			if m := strings.TrimSpace(r.routing.DefaultModel()); m != "" {
				model = m
			}
		}
		if model == "" {
			if spec, ok := ai.FindModel(ai.DefaultModel); ok {
				model = spec.ID
			} else {
				model = ai.DefaultModel
			}
		}
	case strings.HasPrefix(requestedRaw, "deepseek-official/"):
		stripped := strings.TrimPrefix(requestedRaw, "deepseek-official/")
		if spec, ok := ai.FindModel(stripped); ok {
			model = spec.ID
		} else if strings.TrimSpace(ai.StripProviderPrefix(requestedRaw)) == "" {
			return nil, oarcore.UnsupportedError("model", fmt.Sprintf("%s has no model `%s`", ID, requestedRaw))
		} else {
			model = requestedRaw
		}
	case strings.TrimSpace(ai.StripProviderPrefix(requestedRaw)) == "":
		return nil, oarcore.UnsupportedError("model", fmt.Sprintf("%s has no model `%s`", ID, requestedRaw))
	default:
		model = requestedRaw
	}

	shared, err := r.ensureExecution(ctx)
	if err != nil {
		return nil, err
	}

	if opts.Resume != nil {
		id := *opts.Resume
		if !isValidSessionID(id) {
			return nil, oarcore.RejectedError("session_not_found: " + id)
		}
		conv := harness.WorkerConversation(id)
		if err := shared.Store().Read(ctx, func(rd *durable.Read) error {
			_, err := rd.Conversation(conv)
			return err
		}); err != nil {
			if durable.IsKind(err, durable.ErrMissing) {
				return nil, oarcore.RejectedError("session_not_found: " + id)
			}
			return nil, oarcore.IoError(err.Error())
		}
	}

	sessionID := "vv-" + kitcore.NewToken()
	if opts.Resume != nil {
		sessionID = *opts.Resume
	}

	system := defaultSystemPrompt
	if opts.SystemPrompt != nil {
		system = *opts.SystemPrompt
	}
	if opts.AppendSystemPrompt != nil {
		system += "\n\n" + *opts.AppendSystemPrompt
	}

	dirs := resources.DefaultSkillDirs(opts.Cwd)
	skills := resources.ScanSkills(dirs)
	if len(skills) > 0 {
		system += prompts.Get().Skills.SectionHeading
		system += resources.SkillIndex(skills, 160)
	}

	ws := tools.NewWorkspace(opts.Cwd)
	if len(opts.Env) > 0 {
		ws.Env = make(map[string]string, len(opts.Env))
		for _, kv := range opts.Env {
			ws.Env[kv.Key] = kv.Value
		}
	}

	permMode := opts.PermissionMode.Effective()
	brain := core.NewBrain(r.resolveClient(), model, system)
	brain.Effort = opts.Effort
	brain.Cwd = opts.Cwd
	if permMode == oarcore.PermissionPlan {
		brain.Tools = tools.ReadOnlyTools(ws)
	} else {
		brain.Tools = tools.CodingTools(ws)
	}
	brain.Tools = append(brain.Tools, resources.NewLoadSkill(func() []resources.SkillInfo {
		return resources.ScanSkills(dirs)
	}))
	brain.Tools = append(brain.Tools, extensions.TodoTools(extensions.NewTodoGraph())...)
	brain.Tools = append(brain.Tools, tools.WebTools(r.search)...)
	if permMode != oarcore.PermissionPlan {
		brain.Tools = append(brain.Tools, core.AdaptTypedTool(&extensions.SpawnAgent{Parent: "VibeValley"}))
	}

	if len(opts.McpServers) > 0 {
		var cfg resources.McpConfig
		if err := json.Unmarshal(oarcore.McpConfig(opts.McpServers), &cfg); err != nil {
			return nil, oarcore.UnsupportedError("mcp_servers", err.Error())
		}
		hub := resources.ConnectMcpHub(ctx, cfg)
		brain.Tools = append(brain.Tools, hub.Tools()...)
	}

	if len(opts.DisallowedTools) > 0 {
		filtered := brain.Tools[:0]
		for _, t := range brain.Tools {
			if !slices.Contains(opts.DisallowedTools, t.Spec().Name) {
				filtered = append(filtered, t)
			}
		}
		brain.Tools = filtered
	}

	var recFile *oarcore.RecordFile
	if opts.RecordTo != "" {
		recFile, err = oarcore.OpenRecordFile(opts.RecordTo)
		if err != nil {
			return nil, err
		}
	}
	modelCopy := model
	recorder := oarcore.StartRecorder(recFile, ID, sessionID, opts.Cwd, &modelCopy)
	sc := oarcore.NewSessionCore(ID, sessionID, recorder)
	sc.EmitRoot(oarcore.EventKind{
		Type:      oarcore.EventSessionStarted,
		SessionID: sessionID,
		Model:     &modelCopy,
	})
	return openWorkerDriver(ctx, shared, sessionID, brain, sc, opts.Cwd, permMode, r.Capabilities())
}
