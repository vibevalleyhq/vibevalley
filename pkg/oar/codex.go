package oar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	codexID         = "codex"
	codexRPCTimeout = 60 * time.Second
)

// CodexRuntime drives Codex via `codex app-server --listen stdio://`.
type CodexRuntime struct{}

func NewCodexRuntime() *CodexRuntime { return &CodexRuntime{} }

func (r *CodexRuntime) ID() string          { return codexID }
func (r *CodexRuntime) DisplayName() string { return "Codex" }
func (r *CodexRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(codexID)
}
func (r *CodexRuntime) ProbesStartAgent() bool { return false }

func (r *CodexRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(codexID)
	return spec.Capabilities
}

// CodexLoginStatus interprets `codex login status` output.
func CodexLoginStatus(ok bool, text string) core.LoginStatus {
	for line := range strings.SplitSeq(text, "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "not logged in") {
			return core.LoginSignedOut
		}
	}
	if ok {
		return core.LoginSignedIn
	}
	return core.LoginUnknown
}

var codexLoginCheck = &core.LoginCheck{
	Args:   []string{"login", "status"},
	Status: CodexLoginStatus,
}

// CodexPolicy maps PermissionMode to Codex thread/start (approvalPolicy, sandbox).
func CodexPolicy(mode core.PermissionMode) (approvalPolicy, sandbox string) {
	switch mode.Effective() {
	case core.PermissionAcceptEdits:
		return "untrusted", "workspace-write"
	case core.PermissionBypass:
		return "never", "danger-full-access"
	case core.PermissionPlan:
		return "never", "read-only"
	default:
		return "untrusted", "read-only"
	}
}

// CodexTurnPolicy maps PermissionMode to Codex turn/start (approvalPolicy, SandboxPolicy.type).
func CodexTurnPolicy(mode core.PermissionMode) (approvalPolicy, sandboxType string) {
	switch mode.Effective() {
	case core.PermissionAcceptEdits:
		return "untrusted", "workspaceWrite"
	case core.PermissionBypass:
		return "never", "dangerFullAccess"
	case core.PermissionPlan:
		return "never", "readOnly"
	default:
		return "untrusted", "readOnly"
	}
}

func trimNonEmptyPtr(s *string) *string {
	if s == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func validateCodexServiceTier(tier *string) (string, error) {
	if tier == nil || strings.TrimSpace(*tier) == "" {
		return "", nil
	}
	v := strings.ToLower(strings.TrimSpace(*tier))
	switch v {
	case "priority", "flex", "default":
		return v, nil
	default:
		return "", core.UnsupportedError("service_tier", fmt.Sprintf("codex supports service_tier `priority`, `flex`, or `default`, got %q", *tier))
	}
}

// CodexOpenRequest builds the initial `thread/start`, `thread/resume`, or `thread/fork` JSON-RPC method and params.
func CodexOpenRequest(opts *core.SessionOptions) (string, json.RawMessage) {
	fields := map[string]json.RawMessage{
		"cwd": mustMarshalRaw(opts.Cwd),
	}
	if !opts.InheritsNativePermissions() {
		approval, sandbox := CodexPolicy(opts.PermissionMode)
		fields["approvalPolicy"] = mustMarshalRaw(approval)
		fields["sandbox"] = mustMarshalRaw(sandbox)
	}
	if opts.Ephemeral {
		fields["ephemeral"] = mustMarshalRaw(true)
	}
	if m := trimNonEmptyPtr(opts.Model); m != nil {
		fields["model"] = mustMarshalRaw(*m)
	}
	if st, err := validateCodexServiceTier(opts.ServiceTier); err == nil && st != "" {
		if st == "default" {
			fields["serviceTier"] = json.RawMessage("null")
		} else {
			fields["serviceTier"] = mustMarshalRaw(st)
		}
	}
	if opts.SystemPrompt != nil {
		fields["baseInstructions"] = mustMarshalRaw(*opts.SystemPrompt)
	}
	if opts.AppendSystemPrompt != nil {
		fields["developerInstructions"] = mustMarshalRaw(*opts.AppendSystemPrompt)
	}
	cfg := map[string]json.RawMessage{}
	if eff := trimNonEmptyPtr(opts.Effort); eff != nil {
		cfg["model_reasoning_effort"] = mustMarshalRaw(*eff)
	}
	if len(opts.DisallowedTools) > 0 {
		cfg["disallowed_tools"] = mustMarshalRaw(opts.DisallowedTools)
	}
	if len(opts.McpServers) > 0 {
		servers := make(map[string]json.RawMessage, len(opts.McpServers))
		for _, s := range opts.McpServers {
			if s.Kind == core.McpServerHttp || (s.Kind == 0 && s.URL != "") {
				hdrs := make(map[string]string, len(s.Headers))
				for _, h := range s.Headers {
					hdrs[h.Key] = h.Value
				}
				servers[s.Name] = mustMarshalRaw(struct {
					URL         string            `json:"url"`
					HTTPHeaders map[string]string `json:"http_headers"`
				}{URL: s.URL, HTTPHeaders: hdrs})
			} else {
				env := make(map[string]string, len(s.Env))
				for _, e := range s.Env {
					env[e.Key] = e.Value
				}
				args := s.Args
				if args == nil {
					args = []string{}
				}
				servers[s.Name] = mustMarshalRaw(struct {
					Command string            `json:"command"`
					Args    []string          `json:"args"`
					Env     map[string]string `json:"env"`
					Cwd     *string           `json:"cwd,omitempty"`
				}{Command: s.Command, Args: args, Env: env, Cwd: s.Cwd})
			}
		}
		cfg["mcp_servers"] = mustMarshalRaw(servers)
	}
	if len(cfg) > 0 {
		fields["config"] = mustMarshalRaw(cfg)
	}
	if opts.Fork != nil && strings.TrimSpace(opts.Fork.SessionID) != "" {
		fields["threadId"] = mustMarshalRaw(strings.TrimSpace(opts.Fork.SessionID))
		return "thread/fork", mustMarshalRaw(fields)
	}
	if opts.Resume != nil {
		fields["threadId"] = mustMarshalRaw(*opts.Resume)
		fields["excludeTurns"] = mustMarshalRaw(true)
		return "thread/resume", mustMarshalRaw(fields)
	}
	return "thread/start", mustMarshalRaw(fields)
}

var codexToolItems = []string{
	"commandExecution",
	"fileChange",
	"mcpToolCall",
	"dynamicToolCall",
	"webSearch",
	"collabAgentToolCall",
	"imageView",
}

func (r *CodexRuntime) Installation(ctx context.Context) core.Installation {
	return core.ProbeInstallationWith(ctx, codexID, codexLoginCheck)
}

func (r *CodexRuntime) AccountUsage(ctx context.Context) (core.AccountUsage, error) {
	binary, err := core.RequireBinary(codexID)
	if err != nil {
		return core.AccountUsage{}, err
	}
	shared, err := connectCodex(ctx, binary, os.TempDir(), nil)
	if err != nil {
		return core.AccountUsage{}, err
	}
	defer shared.proc.KillChild(context.Background())

	var acct struct {
		Account *struct {
			Type  string  `json:"type"`
			Email *string `json:"email"`
		} `json:"account"`
		RequiresOpenAIAuth *bool `json:"requiresOpenaiAuth"`
	}
	if rawAcct, aErr := shared.call(ctx, "account/read", struct{}{}); aErr == nil {
		_ = json.Unmarshal(rawAcct, &acct)
	}
	nonSub := (acct.Account != nil && (acct.Account.Type == "apiKey" || acct.Account.Type == "amazonBedrock")) ||
		(acct.RequiresOpenAIAuth != nil && !*acct.RequiresOpenAIAuth)
	if nonSub {
		return core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: "unsupported_auth_mode"}, nil
	}
	var email *string
	if acct.Account != nil && acct.Account.Type == "chatgpt" {
		email = acct.Account.Email
	}
	limits, err := shared.call(ctx, "account/rateLimits/read", struct{}{})
	if err != nil {
		if ae, ok := err.(*core.AgentError); ok && ae.Kind == core.ErrProtocol && strings.Contains(strings.ToLower(ae.Message), "auth") {
			return core.AccountUsage{Kind: core.AccountUsageReauthRequired, Reason: "not_authenticated"}, nil
		}
		return core.AccountUsage{}, err
	}
	usage, ok := CodexUsageOf(limits, email)
	if !ok {
		return core.AccountUsage{}, core.ProtocolError("codex returned no usable account usage windows")
	}
	return *usage, nil
}

func (r *CodexRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	binary, err := core.RequireBinary(codexID)
	if err != nil {
		return nil, err
	}
	shared, err := connectCodex(ctx, binary, os.TempDir(), nil)
	if err != nil {
		return nil, err
	}
	defer shared.proc.KillChild(context.Background())

	var models []core.ModelInfo
	cursor := json.RawMessage("null")
	for {
		pageRaw, err := shared.call(ctx, "model/list", struct {
			Cursor json.RawMessage `json:"cursor"`
			Limit  int             `json:"limit"`
		}{Cursor: cursor, Limit: 100})
		if err != nil {
			return nil, err
		}
		var page struct {
			Data []struct {
				Hidden                    bool   `json:"hidden"`
				Model                     string `json:"model"`
				ID                        string `json:"id"`
				DisplayName               string `json:"displayName"`
				SupportedReasoningEfforts []struct {
					ReasoningEffort string `json:"reasoningEffort"`
				} `json:"supportedReasoningEfforts"`
				DefaultReasoningEffort *string `json:"defaultReasoningEffort"`
				IsDefault              bool    `json:"isDefault"`
			} `json:"data"`
			NextCursor json.RawMessage `json:"nextCursor"`
		}
		_ = json.Unmarshal(pageRaw, &page)
		for _, m := range page.Data {
			if m.Hidden {
				continue
			}
			id := m.Model
			if id == "" {
				id = m.ID
			}
			if id == "" {
				continue
			}
			name := m.DisplayName
			if name == "" {
				name = id
			}
			info := core.NewModelInfo(id, name)
			for _, e := range m.SupportedReasoningEfforts {
				if e.ReasoningEffort != "" {
					info.EffortLevels = append(info.EffortLevels, e.ReasoningEffort)
				}
			}
			info.DefaultEffort = m.DefaultReasoningEffort
			info.IsDefault = m.IsDefault
			models = append(models, info)
		}
		trimmed := bytes.TrimSpace(page.NextCursor)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			break
		}
		cursor = trimmed
	}
	var cfgReply struct {
		Config struct {
			Model                *string `json:"model"`
			ModelReasoningEffort *string `json:"model_reasoning_effort"`
		} `json:"config"`
	}
	if cfgRaw, cfgErr := shared.call(ctx, "config/read", struct{}{}); cfgErr == nil {
		_ = json.Unmarshal(cfgRaw, &cfgReply)
	}
	return ApplyCodexConfiguredDefault(models, cfgReply.Config.Model, cfgReply.Config.ModelReasoningEffort), nil
}

// ApplyCodexConfiguredDefault reconciles Codex's model/list catalog with the user's
// configured model and reasoning effort from config/read (~/.codex/config.toml).
func ApplyCodexConfiguredDefault(models []core.ModelInfo, configuredModel, configuredEffort *string) []core.ModelInfo {
	var targetModel string
	if m := trimNonEmptyPtr(configuredModel); m != nil {
		targetModel = *m
	}
	var targetEffort string
	if e := trimNonEmptyPtr(configuredEffort); e != nil {
		targetEffort = *e
	}
	if targetModel == "" {
		if targetEffort != "" {
			for i := range models {
				if models[i].IsDefault && (len(models[i].EffortLevels) == 0 || slices.Contains(models[i].EffortLevels, targetEffort)) {
					eff := targetEffort
					models[i].DefaultEffort = &eff
				}
			}
		}
		return models
	}
	matchedIdx := -1
	for i := range models {
		if models[i].ID == targetModel {
			matchedIdx = i
			break
		}
	}
	if matchedIdx < 0 {
		for i := range models {
			if strings.EqualFold(models[i].ID, targetModel) {
				matchedIdx = i
				break
			}
		}
	}
	for i := range models {
		models[i].IsDefault = (i == matchedIdx)
	}
	if matchedIdx >= 0 {
		if targetEffort != "" && (len(models[matchedIdx].EffortLevels) == 0 || slices.Contains(models[matchedIdx].EffortLevels, targetEffort)) {
			eff := targetEffort
			models[matchedIdx].DefaultEffort = &eff
		}
		return models
	}
	custom := core.NewModelInfo(targetModel, targetModel)
	custom.IsDefault = true
	if targetEffort != "" {
		eff := targetEffort
		custom.DefaultEffort = &eff
		custom.EffortLevels = []string{targetEffort}
	}
	return append([]core.ModelInfo{custom}, models...)
}

func (r *CodexRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(codexID); err != nil {
		return nil, err
	}
	serviceTier, err := validateCodexServiceTier(opts.ServiceTier)
	if err != nil {
		return nil, err
	}
	binary, err := opts.ResolveBinary(codexID)
	if err != nil {
		return nil, err
	}
	shared, err := connectCodex(ctx, binary, opts.Cwd, &opts)
	if err != nil {
		return nil, err
	}
	method, params := CodexOpenRequest(&opts)
	reply, err := shared.call(ctx, method, params)
	if err != nil {
		shared.proc.KillChild(ctx)
		if opts.Resume != nil {
			if ae, ok := err.(*core.AgentError); ok && ae.Kind == core.ErrProtocol {
				return nil, core.RejectedError("session_not_found: " + ae.Message)
			}
		}
		return nil, err
	}
	var opened struct {
		Thread *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"thread"`
		Model *string `json:"model"`
	}
	_ = json.Unmarshal(reply, &opened)
	if opened.Thread == nil || opened.Thread.ID == "" {
		shared.proc.KillChild(ctx)
		return nil, core.ProtocolError(fmt.Sprintf("codex %s returned no thread id", method))
	}
	threadID := opened.Thread.ID
	reqModel := trimNonEmptyPtr(opts.Model)
	if reqModel != nil && opened.Model != nil && *reqModel != *opened.Model {
		shared.proc.KillChild(ctx)
		return nil, core.UnsupportedError("model", fmt.Sprintf("codex runs `%s` although `%s` was requested", *opened.Model, *reqModel))
	}
	sc, err := core.OpenSessionCore(codexID, threadID, &opts, opened.Model)
	if err != nil {
		shared.proc.KillChild(ctx)
		return nil, err
	}
	if opts.Resume != nil || opts.Fork != nil {
		sc.ResumeMeter(reply, "missing_codex_resume_baseline")
	}
	if opts.Ephemeral {
		sc.MarkUnresumable()
	}
	sc.EmitRoot(core.EventKind{Type: core.EventSessionStarted, SessionID: threadID, Model: opened.Model})
	var initialTitle *string
	if trimmed := strings.TrimSpace(opened.Thread.Name); trimmed != "" {
		initialTitle = &trimmed
	}
	var tierPtr *string
	if serviceTier != "" && serviceTier != "default" {
		tierPtr = &serviceTier
	}
	sess := &codexSessionState{
		core:               sc,
		projector:          NewCodexProjector(threadID),
		threadID:           threadID,
		sessionTitle:       initialTitle,
		approvals:          core.NewPendingTable[codexPendingApproval](),
		questions:          core.NewPendingTable[codexPendingQuestion](),
		inheritPermissions: opts.InheritsNativePermissions(),
		hostQuestions:      opts.HostsUserQuestions(),
		cwd:                opts.Cwd,
		outputSchema:       opts.OutputSchema,
		model:              reqModel,
		effort:             trimNonEmptyPtr(opts.Effort),
		serviceTier:        tierPtr,
	}
	shared.sessionMu.Lock()
	shared.session = sess
	held := shared.early
	shared.early = nil
	shared.sessionMu.Unlock()

	for _, item := range held {
		shared.onNotification(sess, item.method, item.params, item.line)
	}
	if msg, ok := shared.proc.ExitMessage(); ok {
		shared.proc.FinishExit(sess.core, msg)
	}
	cs := core.NewCoreSession(sc, &codexDriver{shared: shared}, r.Capabilities())
	cs.ApplySessionOptions(&opts)
	return cs, nil
}

func codexWindowLabel(minutes *float64) string {
	if minutes == nil || *minutes <= 0 {
		return "Usage limit"
	}
	m := uint64(*minutes)
	unit := func(n uint64, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	switch {
	case m%(7*24*60) == 0:
		return unit(m/(7*24*60), "week", "weeks")
	case m%(24*60) == 0:
		return unit(m/(24*60), "day", "days")
	case m%60 == 0:
		return unit(m/60, "hour", "hours")
	default:
		return fmt.Sprintf("%d minutes", m)
	}
}

type wireCodexRateWindow struct {
	UsedPercent       *float64 `json:"usedPercent"`
	WindowDurationMin *float64 `json:"windowDurationMins"`
	ResetsAt          *int64   `json:"resetsAt"`
}

type wireCodexRateBucket struct {
	LimitID              *string              `json:"limitId"`
	LimitName            *string              `json:"limitName"`
	PlanType             *string              `json:"planType"`
	RateLimitReachedType json.RawMessage      `json:"rateLimitReachedType"`
	Primary              *wireCodexRateWindow `json:"primary"`
	Secondary            *wireCodexRateWindow `json:"secondary"`
}

// CodexUsageOf projects Codex's `account/rateLimits/read` result into AccountUsage.
func CodexUsageOf(result json.RawMessage, email *string) (*core.AccountUsage, bool) {
	cleanText := func(s *string) (string, bool) {
		if s == nil {
			return "", false
		}
		t := strings.TrimSpace(*s)
		if t == "" || len(t) > 80 {
			return "", false
		}
		return t, true
	}
	var parsed struct {
		RateLimits          *wireCodexRateBucket            `json:"rateLimits"`
		RateLimitsByLimitID map[string]*wireCodexRateBucket `json:"rateLimitsByLimitId"`
	}
	if json.Unmarshal(result, &parsed) != nil {
		return nil, false
	}
	var buckets []*wireCodexRateBucket
	var primaryID string
	var hasPrimaryID bool
	if parsed.RateLimits != nil {
		buckets = append(buckets, parsed.RateLimits)
		primaryID, hasPrimaryID = cleanText(parsed.RateLimits.LimitID)
	}
	if len(parsed.RateLimitsByLimitID) > 0 {
		keys := make([]string, 0, len(parsed.RateLimitsByLimitID))
		for k := range parsed.RateLimitsByLimitID {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			b := parsed.RateLimitsByLimitID[k]
			if b == nil {
				continue
			}
			bID, hasBID := cleanText(b.LimitID)
			if hasPrimaryID && (primaryID == k || (hasBID && primaryID == bID)) {
				continue
			}
			buckets = append(buckets, b)
		}
	}
	var windows []core.UsageWindow
	var rateLimited bool
	var plan *string
	for _, b := range buckets {
		limitID, hasLimitID := cleanText(b.LimitID)
		source, hasSource := cleanText(b.LimitName)
		if !hasSource && hasLimitID {
			if limitID == "codex" {
				source = "Codex"
			} else {
				source = limitID
			}
			hasSource = true
		}
		if plan == nil {
			if p, ok := cleanText(b.PlanType); ok {
				plan = &p
			}
		}
		if len(bytes.TrimSpace(b.RateLimitReachedType)) > 0 && !bytes.Equal(bytes.TrimSpace(b.RateLimitReachedType), []byte("null")) {
			rateLimited = true
		}
		for _, pair := range []struct {
			kind string
			w    *wireCodexRateWindow
		}{{"primary", b.Primary}, {"secondary", b.Secondary}} {
			if pair.w == nil || pair.w.UsedPercent == nil {
				continue
			}
			used := *pair.w.UsedPercent
			if used < 0.0 || used > 100.0 {
				continue
			}
			dur := codexWindowLabel(pair.w.WindowDurationMin)
			label := dur
			if hasSource {
				label = fmt.Sprintf("%s · %s", source, dur)
			}
			var resetsAt *string
			if pair.w.ResetsAt != nil {
				ts := time.Unix(*pair.w.ResetsAt, 0).UTC().Format("2006-01-02T15:04:05.000Z")
				resetsAt = &ts
			}
			var id *string
			if hasLimitID {
				v := fmt.Sprintf("%s:%s", limitID, pair.kind)
				id = &v
			}
			var durMs *uint64
			if pair.w.WindowDurationMin != nil && *pair.w.WindowDurationMin > 0 {
				ms := uint64(*pair.w.WindowDurationMin * 60_000.0)
				durMs = &ms
			}
			windows = append(windows, core.UsageWindow{
				Label:      label,
				UsedRatio:  core.RatioFromPercent(used),
				ResetsAt:   resetsAt,
				ID:         id,
				DurationMs: durMs,
			})
			if used >= 100.0 {
				rateLimited = true
			}
		}
	}
	if len(windows) == 0 {
		return nil, false
	}
	return &core.AccountUsage{
		Kind:        core.AccountUsageAvailable,
		Plan:        plan,
		Email:       email,
		RateLimited: rateLimited,
		Windows:     windows,
	}, true
}

func mustMarshalRaw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func rawOrNullLocal(r json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(r)) == 0 {
		return json.RawMessage("null")
	}
	return r
}

func jsonIDToString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(bytes.TrimSpace(raw))
}

type codexRPCOutcome struct {
	ok    bool
	value json.RawMessage
	err   string
}

type codexPendingApproval struct {
	nativeID json.RawMessage
	method   string
	params   json.RawMessage
}

type codexPendingQuestion struct {
	nativeID json.RawMessage
	prompt   core.UserQuestionPrompt
}

type codexEarlyNotification struct {
	method string
	params json.RawMessage
	line   string
}

type codexSessionState struct {
	core               *core.SessionCore
	projMu             sync.Mutex
	projector          *CodexProjector
	threadID           string
	titleMu            sync.Mutex
	sessionTitle       *string
	turnMu             sync.Mutex
	turnID             *string
	abortWanted        atomic.Bool
	approvals          *core.PendingTable[codexPendingApproval]
	questions          *core.PendingTable[codexPendingQuestion]
	inheritPermissions bool
	hostQuestions      bool
	cwd                string
	outputSchema       json.RawMessage
	cfgMu              sync.Mutex
	model              *string
	effort             *string
	serviceTier        *string
	permissionOverride *core.PermissionMode
}

type codexSandboxPolicy struct {
	Type string `json:"type"`
}

type codexTurnStartWire struct {
	ThreadID       string              `json:"threadId"`
	Input          []json.RawMessage   `json:"input"`
	Model          *string             `json:"model,omitempty"`
	Effort         *string             `json:"effort,omitempty"`
	ServiceTier    *string             `json:"serviceTier,omitempty"`
	ApprovalPolicy *string             `json:"approvalPolicy,omitempty"`
	SandboxPolicy  *codexSandboxPolicy `json:"sandboxPolicy,omitempty"`
	OutputSchema   json.RawMessage     `json:"outputSchema,omitempty"`
}

func (s *codexSessionState) buildTurnStartWire(input []json.RawMessage) codexTurnStartWire {
	s.cfgMu.Lock()
	curModel := copyStringPtr(s.model)
	curEffort := copyStringPtr(s.effort)
	curTier := copyStringPtr(s.serviceTier)
	var curPerm *core.PermissionMode
	if s.permissionOverride != nil {
		pm := *s.permissionOverride
		curPerm = &pm
	}
	s.cfgMu.Unlock()

	params := codexTurnStartWire{
		ThreadID:    s.threadID,
		Input:       input,
		Model:       curModel,
		Effort:      curEffort,
		ServiceTier: curTier,
	}
	if curPerm != nil {
		approval, sandboxType := CodexTurnPolicy(*curPerm)
		params.ApprovalPolicy = &approval
		params.SandboxPolicy = &codexSandboxPolicy{Type: sandboxType}
	}
	if len(bytes.TrimSpace(s.outputSchema)) > 0 && !bytes.Equal(bytes.TrimSpace(s.outputSchema), []byte("null")) {
		params.OutputSchema = s.outputSchema
	}
	return params
}

type codexShared struct {
	proc      *core.ChildProcess
	calls     *core.PendingRPCCalls[string, codexRPCOutcome]
	timeout   time.Duration
	sessionMu sync.Mutex
	session   *codexSessionState
	early     []codexEarlyNotification
}

func (s *codexShared) getSession() *codexSessionState {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	return s.session
}

func (s *codexShared) child() (*core.LineChild, error) {
	return s.proc.Require(codexID)
}

func (s *codexShared) sendRequest(method string, params any) (<-chan codexRPCOutcome, func(), error) {
	id := s.calls.NextSeq()
	ch, cleanup := s.calls.Register(core.NumericJSONRPCIDKey(id))
	child, err := s.child()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	err = child.WriteJSON(core.JSONRPCRequest{
		ID:     id,
		Method: method,
		Params: params,
	})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return ch, cleanup, nil
}

func (s *codexShared) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ch, cleanup, err := s.sendRequest(method, params)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	timer := time.NewTimer(s.timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.ok {
			return res.value, nil
		}
		return nil, core.ProtocolError(fmt.Sprintf("codex %s: %s", method, res.err))
	case <-timer.C:
		return nil, core.ProtocolError(fmt.Sprintf("codex did not answer %s in time", method))
	case <-ctx.Done():
		return nil, core.ProtocolError(ctx.Err().Error())
	}
}

func (s *codexShared) notify(method string, params any) error {
	child, err := s.child()
	if err != nil {
		return err
	}
	return child.WriteJSON(core.JSONRPCNotification{
		Method: method,
		Params: params,
	})
}

func (s *codexShared) replyOK(id json.RawMessage, result any) {
	child, err := s.child()
	if err != nil {
		slog.Warn("codex JSON-RPC reply dropped: child process unavailable", "request_id", string(id), "error", err)
		return
	}
	if result == nil {
		result = json.RawMessage("null")
	}
	if err := child.WriteJSON(core.JSONRPCResponse{
		ID:     id,
		Result: result,
	}); err != nil {
		slog.Error("codex JSON-RPC reply write failed", "request_id", string(id), "error", err)
	}
}

func (s *codexShared) replyErr(id json.RawMessage, code int64, msg string) {
	child, err := s.child()
	if err != nil {
		slog.Warn("codex JSON-RPC reply dropped: child process unavailable", "request_id", string(id), "error", err)
		return
	}
	if err := child.WriteJSON(core.JSONRPCResponse{
		ID:    id,
		Error: &core.JSONRPCError{Code: code, Message: msg},
	}); err != nil {
		slog.Error("codex JSON-RPC reply write failed", "request_id", string(id), "error", err)
	}
}

func (s *codexShared) interrupt(sess *codexSessionState, turnID string) {
	id := s.calls.NextSeq()
	child, err := s.child()
	if err == nil {
		err = child.WriteJSON(core.JSONRPCRequest{
			ID:     id,
			Method: "turn/interrupt",
			Params: struct {
				ThreadID string `json:"threadId"`
				TurnID   string `json:"turnId"`
			}{ThreadID: sess.threadID, TurnID: turnID},
		})
	}
	if err != nil {
		slog.Warn("codex turn/interrupt call failed", "thread_id", sess.threadID, "turn_id", turnID, "error", err)
	}
}

func (s *codexShared) onLine(line string) {
	raw, ok := core.ParseStdoutJSON(codexID, line)
	if !ok {
		return
	}
	env, err := core.DecodeJSONRPCEnvelope(raw)
	if err != nil {
		return
	}
	switch {
	case env.IsResponse():
		key := core.CanonicalJSONRPCIDKey(env.ID)
		if key == "" {
			return
		}
		var out codexRPCOutcome
		if rpcErr := env.DecodeError(); rpcErr != nil {
			out = codexRPCOutcome{ok: false, err: rpcErr.Message}
		} else {
			out = codexRPCOutcome{ok: true, value: env.ResultOrNull()}
		}
		s.calls.Resolve(key, out)
	case env.IsRequest():
		s.onServerRequest(env.Method, env.ID, env.ParamsOrNull())
	case env.IsNotification():
		params := env.ParamsOrNull()
		s.sessionMu.Lock()
		sess := s.session
		if sess == nil {
			s.early = append(s.early, codexEarlyNotification{method: env.Method, params: params, line: line})
			s.sessionMu.Unlock()
			return
		}
		s.sessionMu.Unlock()
		s.onNotification(sess, env.Method, params, line)
	}
}

func (s *codexShared) onNotification(sess *codexSessionState, method string, params json.RawMessage, line string) {
	sess.projMu.Lock()
	projected, keep := sess.projector.project(method, params)
	path := sess.projector.Path(params)
	if keep {
		for _, item := range projected {
			if item.Kind.Type == core.EventSubagentSpawned {
				if _, seen := sess.projector.recordedChildren[item.Kind.ThreadID]; !seen {
					sess.projector.recordedChildren[item.Kind.ThreadID] = struct{}{}
					sess.core.ChildSession(item.Kind.ParentThreadID, item.Kind.ThreadID, item.Path)
				}
			}
		}
		var relay struct {
			ThreadID         string `json:"threadId"`
			SubAgentActivity *struct {
				AgentThreadID string `json:"agentThreadId"`
			} `json:"subAgentActivity"`
		}
		if json.Unmarshal(params, &relay) == nil &&
			relay.SubAgentActivity != nil && relay.SubAgentActivity.AgentThreadID != "" &&
			relay.ThreadID != "" && relay.SubAgentActivity.AgentThreadID != relay.ThreadID &&
			len(path) > 0 {
			child := relay.SubAgentActivity.AgentThreadID
			if _, seen := sess.projector.recordedChildren[child]; !seen {
				sess.projector.recordedChildren[child] = struct{}{}
				sess.core.ChildSession(relay.ThreadID, child, path)
			}
		}
	}
	sess.projMu.Unlock()

	root := len(path) == 0
	if root {
		var nextTitle string
		switch method {
		case "thread/name/updated":
			if t, ok := core.StrOf(params, "threadName"); ok {
				nextTitle = t
			} else if t, ok := core.StrOf(params, "name"); ok {
				nextTitle = t
			}
		case "thread/started":
			var p struct {
				Thread struct {
					Name string `json:"name"`
				} `json:"thread"`
			}
			if json.Unmarshal(params, &p) == nil {
				nextTitle = p.Thread.Name
			}
		}
		if trimmed := strings.TrimSpace(nextTitle); trimmed != "" {
			sess.titleMu.Lock()
			t := trimmed
			sess.sessionTitle = &t
			sess.titleMu.Unlock()
		}
	}

	guard := sess.core.RecordRaw(method, path, line, params)
	if !keep {
		guard.Close()
		return
	}

	var interruptTurnID string
	if root && method == "turn/started" {
		var p struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Turn.ID != "" {
			tid := p.Turn.ID
			sess.turnMu.Lock()
			sess.turnID = &tid
			sess.turnMu.Unlock()
		} else {
			sess.turnMu.Lock()
			sess.turnID = nil
			sess.turnMu.Unlock()
		}
		_ = sess.core.BeginTurn("")
		if p.Turn.ID != "" && sess.abortWanted.Load() {
			interruptTurnID = p.Turn.ID
		}
	}

	for _, ev := range projected {
		if len(ev.Path) == 0 && ev.Kind.Type == core.EventTurnFinished {
			sess.turnMu.Lock()
			sess.turnID = nil
			sess.turnMu.Unlock()
			sess.abortWanted.Store(false)
			s.proc.OnTurnFinished()
			sess.approvals.Clear()
			sess.questions.Clear()
		}
		guard.Emit(ev.Path, ev.Kind)
	}

	if method == "serverRequest/resolved" {
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(params, &p) == nil && len(bytes.TrimSpace(p.RequestID)) > 0 && !bytes.Equal(bytes.TrimSpace(p.RequestID), []byte("null")) {
			reqID := jsonIDToString(p.RequestID)
			sess.approvals.WithdrawPermission(reqID, sess.core, func(codexPendingApproval) []string { return nil }, "withdrawn by codex")
		}
	}
	guard.Close()

	if interruptTurnID != "" {
		s.interrupt(sess, interruptTurnID)
	}
}

func (s *codexShared) onServerRequest(method string, id json.RawMessage, params json.RawMessage) {
	sess := s.getSession()
	if sess == nil {
		s.replyErr(id, -32601, "method not found")
		return
	}
	sess.projMu.Lock()
	req := sess.projector.ServerRequest(method, params)
	sess.projMu.Unlock()
	switch req.Kind {
	case CodexReqPermission:
		if sess.inheritPermissions {
			s.replyOK(id, CodexDecisionReply(method, params, core.Deny(nil)))
			return
		}
		reqID := jsonIDToString(id)
		sess.approvals.Insert(reqID, codexPendingApproval{
			nativeID: append(json.RawMessage(nil), id...),
			method:   method,
			params:   append(json.RawMessage(nil), params...),
		})
		sess.core.Emit(req.AgentPath, core.EventKind{
			Type:      core.EventPermissionRequested,
			RequestID: reqID,
			Tool:      req.Tool,
			Input:     req.Input,
			Summary:   req.Summary,
		})
	case CodexReqQuestion:
		if len(req.Questions) == 0 || !sess.hostQuestions {
			type emptyAnswerItem struct {
				Answers []string `json:"answers"`
			}
			s.replyOK(id, struct {
				Answers map[string]emptyAnswerItem `json:"answers"`
			}{Answers: map[string]emptyAnswerItem{}})
			return
		}
		reqID := jsonIDToString(id)
		prompt := core.UserQuestionPrompt{
			RequestID: reqID,
			Questions: req.Questions,
		}
		sess.questions.Insert(reqID, codexPendingQuestion{
			nativeID: append(json.RawMessage(nil), id...),
			prompt:   core.CloneQuestionPrompt(prompt),
		})
		sess.core.Emit(req.AgentPath, core.NewQuestionRequestedEvent(prompt))
	default:
		s.replyErr(id, -32601, "method not found")
	}
}

func (s *codexShared) onExit(code *int, stderr string) {
	msg := core.FormatExitMessage("codex app-server", code, stderr)
	s.calls.ResolveAllWith(func(string) codexRPCOutcome {
		return codexRPCOutcome{ok: false, err: msg}
	})
	s.proc.RecordExit(msg)
	var sc *core.SessionCore
	if sess := s.getSession(); sess != nil {
		sc = sess.core
	}
	s.proc.FinishExit(sc, msg)
}

func codexUserInput(cwd string, content []core.ContentBlock) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(content))
	for _, blk := range content {
		switch blk.Kind {
		case core.ContentText:
			out = append(out, mustMarshalRaw(struct {
				Type         string   `json:"type"`
				Text         string   `json:"text"`
				TextElements []string `json:"text_elements"`
			}{Type: "text", Text: blk.Text, TextElements: []string{}}))
		case core.ContentFile:
			text, err := core.FileAsText(cwd, blk.Path, blk.Lines)
			if err != nil {
				return nil, err
			}
			out = append(out, mustMarshalRaw(struct {
				Type         string   `json:"type"`
				Text         string   `json:"text"`
				TextElements []string `json:"text_elements"`
			}{Type: "text", Text: text, TextElements: []string{}}))
		case core.ContentImage:
			full := core.AbsolutePath(cwd, blk.Path)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() {
				return nil, core.Rejected(core.RejectionUnsupported, fmt.Sprintf("%s is not a file", full))
			}
			out = append(out, mustMarshalRaw(struct {
				Type string `json:"type"`
				Path string `json:"path"`
			}{Type: "localImage", Path: full}))
		}
	}
	return out, nil
}

type codexDriver struct {
	core.BaseDriver

	shared *codexShared
}

func (d *codexDriver) sess() *codexSessionState { return d.shared.getSession() }

func (d *codexDriver) ProcessGroupID() *uint32 { return d.shared.proc.PID() }

func (d *codexDriver) ReadSubagent(ctx context.Context, threadID string, turnID *string) (core.SubagentSnapshot, error) {
	reply, err := d.shared.call(ctx, "thread/read", struct {
		ThreadID     string `json:"threadId"`
		IncludeTurns bool   `json:"includeTurns"`
	}{ThreadID: threadID, IncludeTurns: turnID != nil})
	if err != nil {
		return core.SubagentSnapshot{}, err
	}
	return CodexReadSubagentSnapshot(reply, threadID, turnID)
}

func (d *codexDriver) SessionTitle() *string {
	s := d.sess()
	s.titleMu.Lock()
	defer s.titleMu.Unlock()
	return copyStringPtr(s.sessionTitle)
}

func (d *codexDriver) CheckContent(content []core.ContentBlock) error {
	_, err := codexUserInput(d.sess().cwd, content)
	return err
}

func (d *codexDriver) StartTurn(_ context.Context, content []core.ContentBlock) error {
	sess := d.sess()
	input, err := codexUserInput(sess.cwd, content)
	if err != nil {
		return err
	}
	params := sess.buildTurnStartWire(input)
	ch, cleanup, err := d.shared.sendRequest("turn/start", params)
	if err != nil {
		return err
	}
	sess.core.Spawn(func() {
		defer cleanup()
		res, ok := <-ch
		if !ok {
			return
		}
		if res.ok {
			var p struct {
				Turn struct {
					ID string `json:"id"`
				} `json:"turn"`
			}
			if json.Unmarshal(res.value, &p) == nil && p.Turn.ID != "" {
				sess.turnMu.Lock()
				if sess.turnID == nil {
					tid := p.Turn.ID
					sess.turnID = &tid
				}
				sess.turnMu.Unlock()
			}
		} else {
			sess.core.EmitRoot(core.EventKind{Type: core.EventError, Message: "codex refused the turn: " + res.err})
			sess.core.EmitRoot(core.EventKind{Type: core.EventTurnFinished, Reason: core.StopError})
		}
	})
	return nil
}

func (d *codexDriver) Steer(_ context.Context, content []core.ContentBlock) error {
	sess := d.sess()
	sess.turnMu.Lock()
	tid := copyStringPtr(sess.turnID)
	sess.turnMu.Unlock()
	if tid == nil {
		return core.Rejected(core.RejectionNoActiveTurn, "codex has not reported the running turn's id yet")
	}
	input, err := codexUserInput(sess.cwd, content)
	if err != nil {
		return err
	}
	ch, cleanup, err := d.shared.sendRequest("turn/steer", struct {
		ThreadID       string            `json:"threadId"`
		ExpectedTurnID string            `json:"expectedTurnId"`
		Input          []json.RawMessage `json:"input"`
	}{ThreadID: sess.threadID, ExpectedTurnID: *tid, Input: input})
	if err != nil {
		return err
	}
	sess.core.Spawn(func() {
		defer cleanup()
		res, ok := <-ch
		if ok && !res.ok {
			sess.core.EmitRoot(core.EventKind{Type: core.EventError, Message: "codex refused the steer: " + res.err})
		}
	})
	return nil
}

func (d *codexDriver) Abort(_ context.Context) error {
	sess := d.sess()
	sess.abortWanted.Store(true)
	sess.turnMu.Lock()
	tid := copyStringPtr(sess.turnID)
	sess.turnMu.Unlock()
	if tid != nil {
		d.shared.interrupt(sess, *tid)
	}
	d.shared.proc.ArmAbort(sess.core)
	return nil
}

func (d *codexDriver) RespondPermission(_ context.Context, requestID string, decision core.PermissionDecision) error {
	pending, err := d.sess().approvals.Take(requestID, codexID)
	if err != nil {
		return err
	}
	d.shared.replyOK(pending.nativeID, CodexDecisionReply(pending.method, pending.params, decision))
	return nil
}

func (d *codexDriver) AnswerQuestion(_ context.Context, requestID string, answer core.UserQuestionAnswer) (*core.UserQuestionPrompt, error) {
	sess := d.sess()
	var pending codexPendingQuestion
	type wireItem struct {
		Answers []string `json:"answers"`
	}
	answersMap := make(map[string]wireItem)

	err := sess.questions.WithLock(func(entries map[string]codexPendingQuestion) error {
		cur, ok := entries[requestID]
		if !ok {
			return core.Rejected(core.RejectionUnknownRequest, fmt.Sprintf("codex question `%s` is no longer waiting", requestID))
		}
		if !answer.Declined {
			for _, q := range cur.prompt.Questions {
				itemAns, hasAns := cur.prompt.LookupItemAnswer(q)(answer)
				if !hasAns {
					continue
				}
				vals, vErr := core.FormatQuestionItemValues(q, itemAns)
				if vErr != nil {
					return vErr
				}
				answersMap[q.ID] = wireItem{Answers: vals}
			}
		}
		delete(entries, requestID)
		pending = cur
		return nil
	})
	if err != nil {
		return nil, err
	}
	promptCopy := core.CloneQuestionPrompt(pending.prompt)
	d.shared.replyOK(pending.nativeID, struct {
		Answers map[string]wireItem `json:"answers"`
	}{Answers: answersMap})
	return &promptCopy, nil
}

func (d *codexDriver) Compact(ctx context.Context) error {
	_, err := d.shared.call(ctx, "thread/compact/start", struct {
		ThreadID string `json:"threadId"`
	}{ThreadID: d.sess().threadID})
	return err
}

func (d *codexDriver) SetConfig(_ context.Context, model *string, effort *string, permissionMode *core.PermissionMode) error {
	sess := d.sess()
	if sess == nil {
		return core.IoError("codex session is not initialized")
	}
	sess.cfgMu.Lock()
	if model != nil {
		sess.model = trimNonEmptyPtr(model)
	}
	if effort != nil {
		sess.effort = trimNonEmptyPtr(effort)
	}
	if permissionMode != nil {
		pm := *permissionMode
		sess.permissionOverride = &pm
	}
	sess.cfgMu.Unlock()
	return nil
}

func (d *codexDriver) Dispose(ctx context.Context) {
	d.shared.proc.Dispose(ctx, d.sess().core)
}

func (d *codexDriver) SignalDispose() {
	d.shared.proc.SignalDispose(d.sess().core)
}

func connectCodex(ctx context.Context, binary, cwd string, opts *core.SessionOptions) (*codexShared, error) {
	timeout := codexRPCTimeout
	if opts != nil && opts.RequestTimeout != nil {
		timeout = *opts.RequestTimeout
	}
	shared := &codexShared{
		proc:    core.NewChildProcess(),
		calls:   core.NewPendingRPCCalls[string, codexRPCOutcome](),
		timeout: timeout,
	}
	var env []core.EnvVar
	if opts != nil {
		env = opts.Env
	}
	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:   codexID,
		Binary:  binary,
		Args:    []string{"app-server", "--listen", "stdio://"},
		Cwd:     cwd,
		Env:     env,
		Options: opts,
	}, shared.onLine, shared.onExit)
	if err != nil {
		return nil, err
	}
	shared.proc.Attach(child)
	_, err = shared.call(ctx, "initialize", struct {
		ClientInfo struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"clientInfo"`
		Capabilities struct {
			ExperimentalAPI bool `json:"experimentalApi"`
		} `json:"capabilities"`
	}{
		ClientInfo: struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			Version string `json:"version"`
		}{Name: "vibevalley", Title: "VibeValley", Version: "0.1.0"},
		Capabilities: struct {
			ExperimentalAPI bool `json:"experimentalApi"`
		}{ExperimentalAPI: true},
	})
	if err == nil {
		err = shared.notify("initialized", struct{}{})
	}
	if err != nil {
		child.Kill(ctx)
		return nil, err
	}
	return shared, nil
}
