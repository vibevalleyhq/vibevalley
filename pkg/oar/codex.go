package oar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	codexID         = "codex"
	codexRPCTimeout = 60 * time.Second
)

// CodexRuntime drives Codex via `codex app-server --listen stdio://`.
type codexRuntime struct{}

func newCodexRuntime() *codexRuntime { return &codexRuntime{} }

func (r *codexRuntime) ID() string          { return codexID }
func (r *codexRuntime) DisplayName() string { return "Codex" }
func (r *codexRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(codexID)
}
func (r *codexRuntime) ProbesStartAgent() bool { return false }

func (r *codexRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(codexID)
	return spec.Capabilities
}

// CodexLoginStatus interprets `codex login status` output.
func codexLoginStatus(ok bool, text string) core.LoginStatus {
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
	Status: codexLoginStatus,
}

// CodexPolicy maps PermissionMode to Codex thread/start (approvalPolicy, sandbox).
func codexPolicy(mode core.PermissionMode) (approvalPolicy, sandbox string) {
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
func codexTurnPolicy(mode core.PermissionMode) (approvalPolicy, sandboxType string) {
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
func codexOpenRequest(opts *core.SessionOptions) (string, json.RawMessage) {
	fields := map[string]json.RawMessage{
		"cwd": mustMarshalRaw(opts.Cwd),
	}
	if !opts.InheritsNativePermissions() {
		approval, sandbox := codexPolicy(opts.PermissionMode)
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
					if strings.EqualFold(h.Key, "MCP-Protocol-Version") {
						continue
					}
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

func (r *codexRuntime) Installation(ctx context.Context) core.Installation {
	return core.ProbeInstallationWith(ctx, codexID, codexLoginCheck)
}

func (r *codexRuntime) AccountUsage(ctx context.Context) (core.AccountUsage, error) {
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
	usage, ok := codexUsageOf(limits, email)
	if !ok {
		return core.AccountUsage{}, core.ProtocolError("codex returned no usable account usage windows")
	}
	return *usage, nil
}

func (r *codexRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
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
	return applyCodexConfiguredDefault(models, cfgReply.Config.Model, cfgReply.Config.ModelReasoningEffort), nil
}

// ApplyCodexConfiguredDefault reconciles Codex's model/list catalog with the user's
// configured model and reasoning effort from config/read (~/.codex/config.toml).
func applyCodexConfiguredDefault(models []core.ModelInfo, configuredModel, configuredEffort *string) []core.ModelInfo {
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

func (r *codexRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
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
	method, params := codexOpenRequest(&opts)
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
		projector:          newCodexProjector(threadID),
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
func codexUsageOf(result json.RawMessage, email *string) (*core.AccountUsage, bool) {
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
