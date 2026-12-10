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
type CodexRuntime struct{}

func NewCodexRuntime() *CodexRuntime { return &CodexRuntime{} }

func (r *CodexRuntime) ID() string                        { return codexID }
func (r *CodexRuntime) DisplayName() string               { return "Codex" }
func (r *CodexRuntime) RefusedOptions() []RefusableOption { return RuntimeRefusedOptions(codexID) }
func (r *CodexRuntime) ProbesStartAgent() bool            { return false }

func (r *CodexRuntime) Capabilities() Capabilities {
	spec, _ := LookupRuntimeSpec(codexID)
	return spec.Capabilities
}

// CodexLoginStatus interprets `codex login status` output.
func CodexLoginStatus(ok bool, text string) LoginStatus {
	for line := range strings.SplitSeq(text, "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "not logged in") {
			return LoginSignedOut
		}
	}
	if ok {
		return LoginSignedIn
	}
	return LoginUnknown
}

var codexLoginCheck = &LoginCheck{
	Args:   []string{"login", "status"},
	Status: CodexLoginStatus,
}

// CodexPolicy maps PermissionMode to Codex (approvalPolicy, sandbox).
func CodexPolicy(mode PermissionMode) (approvalPolicy, sandbox string) {
	switch mode.Effective() {
	case PermissionAcceptEdits:
		return "untrusted", "workspace-write"
	case PermissionBypass:
		return "never", "danger-full-access"
	case PermissionPlan:
		return "never", "read-only"
	default:
		return "untrusted", "read-only"
	}
}

// CodexOpenRequest builds the initial `thread/start` or `thread/resume` JSON-RPC method and params.
func CodexOpenRequest(opts *SessionOptions) (string, json.RawMessage) {
	approval, sandbox := CodexPolicy(opts.PermissionMode)
	fields := map[string]json.RawMessage{
		"cwd":            mustMarshalRaw(opts.Cwd),
		"approvalPolicy": mustMarshalRaw(approval),
		"sandbox":        mustMarshalRaw(sandbox),
	}
	if opts.Model != nil {
		fields["model"] = mustMarshalRaw(*opts.Model)
	}
	if opts.SystemPrompt != nil {
		fields["baseInstructions"] = mustMarshalRaw(*opts.SystemPrompt)
	}
	if opts.AppendSystemPrompt != nil {
		fields["developerInstructions"] = mustMarshalRaw(*opts.AppendSystemPrompt)
	}
	cfg := map[string]json.RawMessage{}
	if opts.Effort != nil {
		cfg["model_reasoning_effort"] = mustMarshalRaw(*opts.Effort)
	}
	if len(opts.DisallowedTools) > 0 {
		cfg["disallowed_tools"] = mustMarshalRaw(opts.DisallowedTools)
	}
	if len(opts.McpServers) > 0 {
		servers := make(map[string]json.RawMessage, len(opts.McpServers))
		for _, s := range opts.McpServers {
			if s.Kind == McpServerHttp || (s.Kind == 0 && s.URL != "") {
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

func (r *CodexRuntime) Installation(ctx context.Context) Installation {
	return core.ProbeInstallationWith(ctx, codexID, codexLoginCheck)
}

func (r *CodexRuntime) AccountUsage(ctx context.Context) (AccountUsage, error) {
	binary, err := RequireBinary(codexID)
	if err != nil {
		return AccountUsage{}, err
	}
	shared, err := connectCodex(ctx, binary, os.TempDir(), nil)
	if err != nil {
		return AccountUsage{}, err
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
		return AccountUsage{Kind: AccountUsageUnsupported, Reason: "unsupported_auth_mode"}, nil
	}
	var email *string
	if acct.Account != nil && acct.Account.Type == "chatgpt" {
		email = acct.Account.Email
	}
	limits, err := shared.call(ctx, "account/rateLimits/read", struct{}{})
	if err != nil {
		if ae, ok := err.(*AgentError); ok && ae.Kind == ErrProtocol && strings.Contains(strings.ToLower(ae.Message), "auth") {
			return AccountUsage{Kind: AccountUsageReauthRequired, Reason: "not_authenticated"}, nil
		}
		return AccountUsage{}, err
	}
	usage, ok := CodexUsageOf(limits, email)
	if !ok {
		return AccountUsage{}, ProtocolError("codex returned no usable account usage windows")
	}
	return *usage, nil
}

func (r *CodexRuntime) ListModels(ctx context.Context) ([]ModelInfo, error) {
	binary, err := RequireBinary(codexID)
	if err != nil {
		return nil, err
	}
	shared, err := connectCodex(ctx, binary, os.TempDir(), nil)
	if err != nil {
		return nil, err
	}
	defer shared.proc.KillChild(context.Background())

	var models []ModelInfo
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
			info := NewModelInfo(id, name)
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
	return models, nil
}

func (r *CodexRuntime) Open(ctx context.Context, opts SessionOptions) (Session, error) {
	if err := opts.Prepare(codexID); err != nil {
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
			if ae, ok := err.(*AgentError); ok && ae.Kind == ErrProtocol {
				return nil, RejectedError("session_not_found: " + ae.Message)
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
		return nil, ProtocolError(fmt.Sprintf("codex %s returned no thread id", method))
	}
	threadID := opened.Thread.ID
	if opts.Model != nil && opened.Model != nil && *opts.Model != *opened.Model {
		shared.proc.KillChild(ctx)
		return nil, UnsupportedError("model", fmt.Sprintf("codex runs `%s` although `%s` was requested", *opened.Model, *opts.Model))
	}
	sc, err := core.OpenSessionCore(codexID, threadID, &opts, opened.Model)
	if err != nil {
		shared.proc.KillChild(ctx)
		return nil, err
	}
	if opts.Resume != nil {
		sc.ResumeMeter(reply, "missing_codex_resume_baseline")
	}
	sc.EmitRoot(EventKind{Type: EventSessionStarted, SessionID: threadID, Model: opened.Model})
	var initialTitle *string
	if trimmed := strings.TrimSpace(opened.Thread.Name); trimmed != "" {
		initialTitle = &trimmed
	}
	sess := &codexSessionState{
		core:         sc,
		projector:    NewCodexProjector(threadID),
		threadID:     threadID,
		sessionTitle: initialTitle,
		approvals:    core.NewPendingTable[codexPendingApproval](),
		cwd:          opts.Cwd,
		outputSchema: opts.OutputSchema,
		effort:       opts.Effort,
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
	return NewCoreSession(sc, &codexDriver{shared: shared}, r.Capabilities()), nil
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
func CodexUsageOf(result json.RawMessage, email *string) (*AccountUsage, bool) {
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
	var windows []UsageWindow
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
			windows = append(windows, UsageWindow{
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
	return &AccountUsage{
		Kind:        AccountUsageAvailable,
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
