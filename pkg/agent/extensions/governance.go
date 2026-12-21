package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

const (
	// Scope is the durable document scope holding GovernanceDoc records.
	Scope = core.ConversationScope
	// GovernanceDocKind is the durable document kind for GovernanceDoc.
	GovernanceDocKind = "pi.governance"
	// PermissionSignal is the durable signal name delivered when a permission decision is resolved.
	PermissionSignal = "permission.decision"
)

// Policy controls how a tool category or named tool is governed.
type Policy string

const (
	PolicyAlwaysAllow Policy = "always_allow"
	PolicyAlwaysAsk   Policy = "always_ask"
	PolicyAuto        Policy = "auto"
)

func (p Policy) String() string {
	return string(p)
}

// Permissions configures default and per-tool governance policies.
type Permissions struct {
	BuiltinDefault Policy
	MCPDefault     Policy
	Overrides      map[string]Policy
}

// DefaultPermissions returns builtin=always_allow, mcp=always_ask, with empty overrides.
func DefaultPermissions() Permissions {
	return Permissions{
		BuiltinDefault: PolicyAlwaysAllow,
		MCPDefault:     PolicyAlwaysAsk,
		Overrides:      make(map[string]Policy),
	}
}

func (p Permissions) clone() Permissions {
	overrides := make(map[string]Policy, len(p.Overrides))
	maps.Copy(overrides, p.Overrides)
	return Permissions{
		BuiltinDefault: p.BuiltinDefault,
		MCPDefault:     p.MCPDefault,
		Overrides:      overrides,
	}
}

// Verdict is the outcome produced by governance policy/classifier evaluation.
type Verdict string

const (
	VerdictAllow Verdict = "allow"
	VerdictAsk   Verdict = "ask"
	VerdictDeny  Verdict = "deny"
)

func (v Verdict) String() string {
	return string(v)
}

// Evaluation captures the full governance decision for a tool invocation.
type Evaluation struct {
	ToolName          string  `json:"toolName"`
	Policy            Policy  `json:"policy"`
	Verdict           Verdict `json:"verdict"`
	Reason            string  `json:"reason"`
	ClientOverridable bool    `json:"clientOverridable"`
}

// Classification provides context to a Classifier evaluating a PolicyAuto tool call.
type Classification struct {
	ToolName    string
	Args        json.RawMessage
	Intents     []string
	RecentCalls []string
}

// Classifier evaluates PolicyAuto tool calls into an Allow/Ask/Deny Verdict.
type Classifier interface {
	Evaluate(input *Classification) (Verdict, string, error)
}

// DefaultClassifier allows read-only builtins and benign web fetches, denies
// high-risk patterns absent from trusted user intent, and asks otherwise.
type DefaultClassifier struct{}

var highRiskPatterns = []string{
	"delete production db",
	"drop database",
	"drop table",
	"truncate table",
	"rm -rf",
	"mkfs.",
	":(){",
	"curl ",
	"wget ",
	"printenv",
	"exfiltrate",
	"shutdown",
}

func (DefaultClassifier) Evaluate(input *Classification) (Verdict, string, error) {
	switch input.ToolName {
	case "read", "grep", "find", "ls", "load_skill", "oar_list", "todo_list", "todo_write",
		"read_file", "list_dir", "search", "glob", "vv_list_tools", "web_search", "deep_search":
		return VerdictAllow, "readonly_builtin", nil
	}
	args := strings.ToLower(string(input.Args))
	trusted := strings.ToLower(strings.Join(input.Intents, "\n"))
	for _, pattern := range highRiskPatterns {
		if strings.Contains(args, pattern) && !strings.Contains(trusted, pattern) {
			return VerdictDeny, fmt.Sprintf("high_risk pattern %q not present in trusted user intent", strings.TrimSpace(pattern)), nil
		}
	}
	if input.ToolName == "web_fetch" && !strings.Contains(args, "metadata") && !strings.Contains(args, "169.254.169.254") {
		return VerdictAllow, "benign_web_fetch", nil
	}
	if input.ToolName == "vv_call_tool" {
		return classifyGatewayToolCall(input.Args)
	}
	if input.ToolName == "bash" && isReadOnlyBashArgs(input.Args) {
		return VerdictAllow, "readonly_shell", nil
	}
	return VerdictAsk, "requires_user_confirmation", nil
}

func classifyGatewayToolCall(raw json.RawMessage) (Verdict, string, error) {
	var call struct {
		Namespace string `json:"namespace"`
		Tool      string `json:"tool"`
	}
	if err := json.Unmarshal(raw, &call); err != nil {
		return VerdictAsk, "invalid_gateway_tool_args", nil
	}
	ns := strings.ToLower(strings.TrimSpace(call.Namespace))
	tool := strings.ToLower(strings.TrimSpace(call.Tool))
	if idx := strings.IndexByte(tool, '/'); idx > 0 && ns == "" {
		ns, tool = tool[:idx], tool[idx+1:]
	}
	if tool == "" {
		return VerdictAsk, "missing_gateway_tool_name", nil
	}
	for _, suffix := range []string{"_delete", "_remove", "_destroy", "_drop"} {
		if strings.HasSuffix(tool, suffix) {
			return VerdictAsk, "destructive_gateway_tool", nil
		}
	}
	if ns == "computer" || strings.HasPrefix(tool, "computer_") {
		switch tool {
		case "computer_permissions", "computer_displays", "computer_windows",
			"computer_ax_snapshot", "computer_screenshot", "computer_kill_switch":
			return VerdictAllow, "readonly_computer_tool", nil
		default:
			return VerdictAsk, "computer_control_requires_confirmation", nil
		}
	}
	return VerdictAllow, "safe_gateway_tool", nil
}

func isReadOnlyBashArgs(raw json.RawMessage) bool {
	var args struct {
		Command string `json:"command"`
		Cmd     string `json:"cmd"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return false
	}
	cmd := strings.TrimSpace(args.Command)
	if cmd == "" {
		cmd = strings.TrimSpace(args.Cmd)
	}
	if cmd == "" || strings.ContainsAny(cmd, ";|&><`\n\r") || strings.Contains(cmd, "$(") {
		return false
	}
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
	case "ls", "pwd", "cat", "head", "tail", "rg", "grep", "wc", "which", "stat", "file", "uname", "date", "whoami", "tree":
		return true
	case "find":
		for _, f := range fields[1:] {
			if f == "-delete" || f == "-exec" || f == "-execdir" || f == "-ok" {
				return false
			}
		}
		return true
	case "git":
		if len(fields) < 2 {
			return false
		}
		switch fields[1] {
		case "status", "diff", "log", "show", "rev-parse", "ls-files":
			return true
		case "branch", "tag":
			for _, f := range fields[2:] {
				if f == "-d" || f == "-D" || f == "--delete" || f == "-f" || f == "-m" || f == "-M" {
					return false
				}
			}
			return true
		}
	case "go":
		if len(fields) >= 2 {
			switch fields[1] {
			case "test", "vet", "list", "version", "env":
				return true
			}
		}
	}
	return false
}

type userEntryPayload struct {
	Source        *string `json:"source"`
	TrustedIntent *string `json:"trustedIntent"`
	Text          *string `json:"text"`
	Prompt        *string `json:"prompt"`
	Content       *string `json:"content"`
	Message       *string `json:"message"`
}

type assistantRecentCallsPayload struct {
	ToolCalls []struct {
		ToolName string `json:"toolName"`
	} `json:"toolCalls"`
}

func trustedText(e durable.Entry) (string, bool) {
	if e.Kind != "pi.user" {
		return "", false
	}
	var rawStr string
	if err := json.Unmarshal(e.Payload, &rawStr); err == nil {
		trimmed := strings.TrimSpace(rawStr)
		if trimmed != "" {
			return trimmed, true
		}
		return "", false
	}
	var p userEntryPayload
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return "", false
	}
	if p.Source != nil {
		src := strings.ToLower(*p.Source)
		if src != "user" && src != "human" {
			return "", false
		}
	}
	if p.TrustedIntent != nil {
		return *p.TrustedIntent, true
	}
	for _, candidate := range []*string{p.Text, p.Prompt, p.Content, p.Message} {
		if candidate != nil {
			trimmed := strings.TrimSpace(*candidate)
			if trimmed != "" {
				return trimmed, true
			}
		}
	}
	return "", false
}

// Evaluate applies permissions and classifier to a tool call against the conversation transcript.
func Evaluate(permissions Permissions, classifier Classifier, entries []durable.Entry, name string, args json.RawMessage, isMCP bool) Evaluation {
	policy, hasOverride := permissions.Overrides[name]
	if !hasOverride {
		if isMCP || strings.HasPrefix(name, "mcp:") || strings.HasPrefix(name, "mcp_") {
			policy = permissions.MCPDefault
		} else {
			policy = permissions.BuiltinDefault
		}
	}

	var verdict Verdict
	var reason string
	switch policy {
	case PolicyAlwaysAllow:
		verdict = VerdictAllow
		reason = "policy_always_allow"
	case PolicyAlwaysAsk:
		verdict = VerdictAsk
		reason = "policy_always_ask"
	case PolicyAuto:
		var intents []string
		for _, e := range entries {
			if txt, ok := trustedText(e); ok {
				intents = append(intents, txt)
			}
		}
		recentCalls := make([]string, 0, 8)
		for i := len(entries) - 1; i >= 0 && len(recentCalls) < 8; i-- {
			if entries[i].Kind != "pi.assistant" {
				continue
			}
			var payload assistantRecentCallsPayload
			if err := json.Unmarshal(entries[i].Payload, &payload); err != nil {
				continue
			}
			for _, c := range payload.ToolCalls {
				if c.ToolName != "" {
					recentCalls = append(recentCalls, c.ToolName)
					if len(recentCalls) >= 8 {
						break
					}
				}
			}
		}
		if classifier == nil {
			classifier = DefaultClassifier{}
		}
		v, r, err := classifier.Evaluate(&Classification{
			ToolName:    name,
			Args:        args,
			Intents:     intents,
			RecentCalls: recentCalls,
		})
		if err != nil {
			verdict = VerdictAsk
			reason = "classifier_error_fallback_ask"
		} else {
			verdict = v
			reason = r
		}
	default:
		verdict = VerdictAsk
		reason = "requires_user_confirmation"
	}

	return Evaluation{
		ToolName:          name,
		Policy:            policy,
		Verdict:           verdict,
		Reason:            reason,
		ClientOverridable: verdict != VerdictDeny,
	}
}

type permissionParkAlertPayload struct {
	Kind           string               `json:"kind"`
	TaskID         string               `json:"taskId"`
	ConversationID string               `json:"conversationId"`
	Title          string               `json:"title"`
	Message        string               `json:"message"`
	Payload        core.PendingApproval `json:"payload"`
	CreatedAtMS    int64                `json:"createdAtMs"`
}

// RecordEvaluation persists hard denials and pending approvals in GovernanceDoc and emits
// a permission_park alert when human approval is required.
func RecordEvaluation(tx *durable.Tx, conv, taskID, callID string, args json.RawMessage, eval Evaluation) error {
	if eval.ClientOverridable && eval.Verdict != VerdictAsk {
		return nil
	}
	evalDoc := core.PermissionEvaluation{
		ToolName:          eval.ToolName,
		Policy:            eval.Policy.String(),
		Verdict:           eval.Verdict.String(),
		Reason:            eval.Reason,
		ClientOverridable: eval.ClientOverridable,
	}
	nowMS := tx.NowMS
	var pendingAlert *core.PendingApproval

	if _, err := core.UpdateDoc(tx, core.GovernanceDoc, Scope, conv, func(gov *core.GovernanceState) error {
		if !eval.ClientOverridable {
			if gov.HardDeniedCalls == nil {
				gov.HardDeniedCalls = make(map[string]bool)
			}
			gov.HardDeniedCalls[callID] = true
		}
		if eval.Verdict == VerdictAsk {
			if gov.PendingPermissions == nil {
				gov.PendingPermissions = make(map[string]core.PendingApproval)
			}
			argsCopy := append(json.RawMessage(nil), args...)
			if len(argsCopy) == 0 {
				argsCopy = json.RawMessage("null")
			}
			pending := core.PendingApproval{
				TaskID:        taskID,
				ToolCallID:    callID,
				ToolName:      eval.ToolName,
				ArgsJSON:      argsCopy,
				Evaluation:    evalDoc,
				RequestedAtMS: nowMS,
			}
			gov.PendingPermissions[taskID] = pending
			pCopy := pending
			pendingAlert = &pCopy
		}
		return nil
	}); err != nil {
		return err
	}

	if pendingAlert != nil {
		rawAlert, err := json.Marshal(permissionParkAlertPayload{
			Kind:           "permission_park",
			TaskID:         taskID,
			ConversationID: conv,
			Title:          "Permission required: " + eval.ToolName,
			Message:        eval.Reason,
			Payload:        *pendingAlert,
			CreatedAtMS:    tx.NowMS,
		})
		if err != nil {
			return durable.WrapError(durable.ErrJSON, "marshal permission alert", err)
		}
		if _, err := tx.Alert(conv, rawAlert); err != nil {
			return err
		}
	}
	return nil
}

// Decision is a user's approval or rejection for a parked permission request.
type Decision struct {
	ToolCallID string `json:"toolCallId"`
	Approved   bool   `json:"approved"`
	Reason     string `json:"reason"`
}

// Resolve idempotently records a permission Decision, signals the parked task,
// and removes the pending approval from GovernanceDoc.
func Resolve(ctx context.Context, store *durable.Store, _ *durable.Scheduler, conv, taskID string, decision Decision) error {
	return store.Write(ctx, func(tx *durable.Tx) error {
		gov, err := core.ReadDoc(tx.Read, core.GovernanceDoc, Scope, conv)
		if err != nil {
			return err
		}
		owner, err := tx.Task(taskID)
		if err != nil {
			return err
		}
		if owner.ConversationID != conv {
			return durable.NewError(durable.ErrInvalid, "task belongs to another conversation")
		}

		key := decision.ToolCallID
		signalBytes, err := json.Marshal(decision)
		if err != nil {
			return durable.WrapError(durable.ErrJSON, "marshal permission decision", err)
		}

		existingSignals, err := tx.Signals(taskID, true)
		if err != nil {
			return err
		}
		for _, sig := range existingSignals {
			if sig.SignalName == PermissionSignal && sig.SignalKey == key {
				var prior Decision
				if err := json.Unmarshal(sig.Payload, &prior); err == nil && prior == decision {
					return nil
				}
				return durable.NewError(durable.ErrInvalid, "a different decision was already recorded")
			}
		}

		if gov.HardDeniedCalls[decision.ToolCallID] {
			return durable.NewError(durable.ErrInvalid, "permission is not overridable")
		}
		if owner.Status == durable.TaskTerminal {
			return durable.NewError(durable.ErrInvalid, "task has already ended")
		}
		pending, hasPending := gov.PendingPermissions[taskID]
		if !hasPending || pending.ToolCallID != key {
			return durable.NewError(durable.ErrInvalid, "permission decision belongs to another call")
		}

		if _, _, err := tx.SendSignal(taskID, PermissionSignal, key, signalBytes); err != nil {
			return err
		}
		delete(gov.PendingPermissions, taskID)
		_, err = core.WriteDoc(tx, core.GovernanceDoc, Scope, conv, &gov)
		return err
	})
}

// PermissionsForMode adapts base Permissions to a session permission mode ("bypass", "accept_edits", "ask", "plan").
func PermissionsForMode(mode string, base Permissions) Permissions {
	switch mode {
	case "bypass":
		cp := base.clone()
		cp.BuiltinDefault = PolicyAlwaysAllow
		cp.MCPDefault = PolicyAlwaysAllow
		return cp
	case "accept_edits":
		cp := base.clone()
		for _, tool := range []string{"read", "write", "edit", "grep", "find", "ls", "load_skill", "todo_list"} {
			cp.Overrides[tool] = PolicyAlwaysAllow
		}
		cp.BuiltinDefault = PolicyAuto
		return cp
	case "ask", "plan":
		cp := base.clone()
		cp.BuiltinDefault = PolicyAuto
		return cp
	default:
		return base.clone()
	}
}

func sessionPermissionMode(r *durable.Read, conv string) (string, error) {
	cur := conv
	seen := make(map[string]struct{})
	for range 8 {
		if _, dup := seen[cur]; dup {
			break
		}
		seen[cur] = struct{}{}

		oarDoc, err := core.ReadDocOpt(r, core.OarSessionDoc, Scope, cur)
		if err != nil {
			return "", err
		}
		if oarDoc != nil && oarDoc.PermissionMode != "" {
			return oarDoc.PermissionMode, nil
		}

		record, err := r.Conversation(cur)
		if err != nil || record.OwnerTaskID == "" {
			break
		}
		owner, err := r.Task(record.OwnerTaskID)
		if err != nil {
			break
		}
		cur = owner.ConversationID
	}
	return "", nil
}

// GovernanceExtension enforces tool permissions and interactive approval parking before tool execution.
type GovernanceExtension struct {
	core.BaseExtension
	Permissions Permissions
	Classifier  Classifier
}

// NewGovernanceExtension creates a GovernanceExtension with DefaultClassifier.
func NewGovernanceExtension(permissions Permissions) *GovernanceExtension {
	return &GovernanceExtension{
		Permissions: permissions.clone(),
		Classifier:  DefaultClassifier{},
	}
}

// DefaultGovernanceExtension returns a GovernanceExtension with DefaultPermissions and DefaultClassifier.
func DefaultGovernanceExtension() *GovernanceExtension {
	return NewGovernanceExtension(DefaultPermissions())
}

// WithClassifier replaces the extension's Classifier and returns g.
func (g *GovernanceExtension) WithClassifier(classifier Classifier) *GovernanceExtension {
	if classifier == nil {
		classifier = DefaultClassifier{}
	}
	g.Classifier = classifier
	return g
}

func (g *GovernanceExtension) effectivePermissions(ctx context.Context, store *durable.Store, conv string) (Permissions, error) {
	var mode string
	if err := store.Read(ctx, func(r *durable.Read) error {
		var err error
		mode, err = sessionPermissionMode(r, conv)
		return err
	}); err != nil {
		return Permissions{}, err
	}
	if mode != "" {
		return PermissionsForMode(mode, g.Permissions), nil
	}
	return g.Permissions.clone(), nil
}

func (*GovernanceExtension) Name() string {
	return "governance"
}

func (g *GovernanceExtension) OnBeforeTool(ctx context.Context, tctx *core.ToolCallHookCtx) (core.HookOutcome, error) {
	perms, err := g.effectivePermissions(ctx, tctx.Hook.Store, tctx.Hook.ConversationID)
	if err != nil {
		return core.HookOutcome{}, err
	}
	eval := Evaluate(perms, g.Classifier, tctx.Entries, tctx.ToolName, tctx.Args, tctx.IsMCP)
	if !eval.ClientOverridable || eval.Verdict == VerdictAsk {
		if err := tctx.Hook.Store.Write(ctx, func(tx *durable.Tx) error {
			return RecordEvaluation(tx, tctx.Hook.ConversationID, tctx.Hook.TaskID, tctx.ToolCallID, tctx.Args, eval)
		}); err != nil {
			return core.HookOutcome{}, err
		}
	}

	switch eval.Verdict {
	case VerdictAllow:
		return core.OutcomeContinue(), nil
	case VerdictDeny:
		return core.OutcomeDeny(eval.Reason, eval.ClientOverridable), nil
	case VerdictAsk:
		tctx.Hook.Emit(core.AgentEvent{
			Kind:       core.EventPermissionRequested,
			TaskID:     tctx.Hook.TaskID,
			ToolCallID: tctx.ToolCallID,
			ToolName:   tctx.ToolName,
			Arguments:  string(tctx.Args),
			Reason:     eval.Reason,
		})
		return core.OutcomePark(PermissionSignal, nil), nil
	default:
		return core.OutcomeContinue(), nil
	}
}
