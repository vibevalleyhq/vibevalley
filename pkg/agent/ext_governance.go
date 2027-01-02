package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

const (
	// Scope is the durable document scope holding GovernanceDoc records.
	intScope = conversationScope
)

// Policy controls how a tool category or named tool is governed.
type intPolicy string

const (
	policyAlwaysAllow intPolicy = "always_allow"
	policyAlwaysAsk   intPolicy = "always_ask"
	policyAuto        intPolicy = "auto"
)

func (p intPolicy) String() string {
	return string(p)
}

// Permissions configures default and per-tool governance policies.
type intPermissions struct {
	BuiltinDefault intPolicy
	MCPDefault     intPolicy
	Overrides      map[string]intPolicy
}

// DefaultPermissions returns builtin=always_allow, mcp=always_ask, with empty overrides.
func defaultPermissions() intPermissions {
	return intPermissions{
		BuiltinDefault: policyAlwaysAllow,
		MCPDefault:     policyAlwaysAsk,
		Overrides:      make(map[string]intPolicy),
	}
}

func (p intPermissions) clone() intPermissions {
	overrides := make(map[string]intPolicy, len(p.Overrides))
	maps.Copy(overrides, p.Overrides)
	return intPermissions{
		BuiltinDefault: p.BuiltinDefault,
		MCPDefault:     p.MCPDefault,
		Overrides:      overrides,
	}
}

// Verdict is the outcome produced by governance policy/classifier evaluation.
type intVerdict string

const (
	verdictAllow intVerdict = "allow"
	verdictAsk   intVerdict = "ask"
	verdictDeny  intVerdict = "deny"
)

func (v intVerdict) String() string {
	return string(v)
}

// Evaluation captures the full governance decision for a tool invocation.
type evaluation struct {
	ToolName          string     `json:"toolName"`
	Policy            intPolicy  `json:"policy"`
	Verdict           intVerdict `json:"verdict"`
	Reason            string     `json:"reason"`
	ClientOverridable bool       `json:"clientOverridable"`
}

// Classification provides context to a Classifier evaluating a PolicyAuto tool call.
type classification struct {
	ToolName    string
	Args        json.RawMessage
	Intents     []string
	RecentCalls []string
}

// Classifier evaluates PolicyAuto tool calls into an Allow/Ask/Deny Verdict.
type intClassifier interface {
	Evaluate(input *classification) (intVerdict, string, error)
}

// DefaultClassifier allows read-only builtins and benign web fetches, denies
// high-risk patterns absent from trusted user intent, and asks otherwise.
type defaultClassifier struct{}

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

func (defaultClassifier) Evaluate(input *classification) (intVerdict, string, error) {
	switch input.ToolName {
	case "read", "grep", "find", "ls", "load_skill", "oar_list", "todo_list", "todo_write",
		"read_file", "list_dir", "search", "glob", "vv_list_tools", "web_search", "deep_search":
		return verdictAllow, "readonly_builtin", nil
	}
	args := strings.ToLower(string(input.Args))
	trusted := strings.ToLower(strings.Join(input.Intents, "\n"))
	for _, pattern := range highRiskPatterns {
		if strings.Contains(args, pattern) && !strings.Contains(trusted, pattern) {
			return verdictDeny, fmt.Sprintf("high_risk pattern %q not present in trusted user intent", strings.TrimSpace(pattern)), nil
		}
	}
	if input.ToolName == "web_fetch" && !strings.Contains(args, "metadata") && !strings.Contains(args, "169.254.169.254") {
		return verdictAllow, "benign_web_fetch", nil
	}
	if input.ToolName == "vv_call_tool" {
		return classifyGatewayToolCall(input.Args)
	}
	if input.ToolName == "bash" && isReadOnlyBashArgs(input.Args) {
		return verdictAllow, "readonly_shell", nil
	}
	return verdictAsk, "requires_user_confirmation", nil
}

func classifyGatewayToolCall(raw json.RawMessage) (intVerdict, string, error) {
	var call struct {
		Namespace string `json:"namespace"`
		Tool      string `json:"tool"`
	}
	if err := json.Unmarshal(raw, &call); err != nil {
		return verdictAsk, "invalid_gateway_tool_args", nil
	}
	ns := strings.ToLower(strings.TrimSpace(call.Namespace))
	tool := strings.ToLower(strings.TrimSpace(call.Tool))
	if idx := strings.IndexByte(tool, '/'); idx > 0 && ns == "" {
		ns, tool = tool[:idx], tool[idx+1:]
	}
	if tool == "" {
		return verdictAsk, "missing_gateway_tool_name", nil
	}
	for _, suffix := range []string{"_delete", "_remove", "_destroy", "_drop"} {
		if strings.HasSuffix(tool, suffix) {
			return verdictAsk, "destructive_gateway_tool", nil
		}
	}
	if ns == "computer" || strings.HasPrefix(tool, "computer_") {
		switch tool {
		case "computer_permissions", "computer_displays", "computer_windows",
			"computer_ax_snapshot", "computer_screenshot", "computer_kill_switch":
			return verdictAllow, "readonly_computer_tool", nil
		default:
			return verdictAsk, "computer_control_requires_confirmation", nil
		}
	}
	return verdictAllow, "safe_gateway_tool", nil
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
func evaluate(permissions intPermissions, classifier intClassifier, entries []durable.Entry, name string, args json.RawMessage, isMCP bool) evaluation {
	policy, hasOverride := permissions.Overrides[name]
	if !hasOverride {
		if isMCP || strings.HasPrefix(name, "mcp:") || strings.HasPrefix(name, "mcp_") {
			policy = permissions.MCPDefault
		} else {
			policy = permissions.BuiltinDefault
		}
	}

	var verdict intVerdict
	var reason string
	switch policy {
	case policyAlwaysAllow:
		verdict = verdictAllow
		reason = "policy_always_allow"
	case policyAlwaysAsk:
		verdict = verdictAsk
		reason = "policy_always_ask"
	case policyAuto:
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
			classifier = defaultClassifier{}
		}
		v, r, err := classifier.Evaluate(&classification{
			ToolName:    name,
			Args:        args,
			Intents:     intents,
			RecentCalls: recentCalls,
		})
		if err != nil {
			verdict = verdictAsk
			reason = "classifier_error_fallback_ask"
		} else {
			verdict = v
			reason = r
		}
	default:
		verdict = verdictAsk
		reason = "requires_user_confirmation"
	}

	return evaluation{
		ToolName:          name,
		Policy:            policy,
		Verdict:           verdict,
		Reason:            reason,
		ClientOverridable: verdict != verdictDeny,
	}
}

type permissionParkAlertPayload struct {
	Kind           string          `json:"kind"`
	TaskID         string          `json:"taskId"`
	ConversationID string          `json:"conversationId"`
	Title          string          `json:"title"`
	Message        string          `json:"message"`
	Payload        pendingApproval `json:"payload"`
	CreatedAtMS    int64           `json:"createdAtMs"`
}

// RecordEvaluation persists hard denials and pending approvals in GovernanceDoc and emits
// a permission_park alert when human approval is required.
func recordEvaluation(tx *durable.Tx, conv, taskID, callID string, args json.RawMessage, eval evaluation) error {
	if eval.ClientOverridable && eval.Verdict != verdictAsk {
		return nil
	}
	evalDoc := permissionEvaluation{
		ToolName:          eval.ToolName,
		Policy:            eval.Policy.String(),
		Verdict:           eval.Verdict.String(),
		Reason:            eval.Reason,
		ClientOverridable: eval.ClientOverridable,
	}
	nowMS := tx.NowMS
	var pendingAlert *pendingApproval

	if _, err := updateDoc(tx, governanceDoc, intScope, conv, func(gov *governanceState) error {
		if !eval.ClientOverridable {
			if gov.HardDeniedCalls == nil {
				gov.HardDeniedCalls = make(map[string]bool)
			}
			gov.HardDeniedCalls[callID] = true
		}
		if eval.Verdict == verdictAsk {
			if gov.PendingPermissions == nil {
				gov.PendingPermissions = make(map[string]pendingApproval)
			}
			argsCopy := append(json.RawMessage(nil), args...)
			if len(argsCopy) == 0 {
				argsCopy = json.RawMessage("null")
			}
			pending := pendingApproval{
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
			Title:          fmt.Sprintf("Permission required: %s", eval.ToolName),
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
type intDecision struct {
	ToolCallID  string `json:"toolCallId"`
	Approved    bool   `json:"approved"`
	AllowAlways bool   `json:"allowAlways,omitempty"`
	Reason      string `json:"reason"`
}

// Resolve idempotently records a permission Decision, signals the parked task,
// and removes the pending approval from GovernanceDoc.
func resolve(ctx context.Context, store *durable.Store, _ *durable.Scheduler, conv, taskID string, decision intDecision) error {
	return store.Write(ctx, func(tx *durable.Tx) error {
		gov, err := readDoc(tx.Read, governanceDoc, intScope, conv)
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
			if sig.SignalName == permissionSignal && sig.SignalKey == key {
				var prior intDecision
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

		if _, _, err := tx.SendSignal(taskID, permissionSignal, key, signalBytes); err != nil {
			return err
		}
		if decision.Approved && decision.AllowAlways && strings.TrimSpace(pending.ToolName) != "" {
			if gov.AlwaysAllowedTools == nil {
				gov.AlwaysAllowedTools = make(map[string]bool)
			}
			gov.AlwaysAllowedTools[pending.ToolName] = true
		}
		delete(gov.PendingPermissions, taskID)
		_, err = writeDoc(tx, governanceDoc, intScope, conv, &gov)
		return err
	})
}

// PermissionsForMode adapts base Permissions to a session permission mode ("bypass", "accept_edits", "ask", "plan").
func permissionsForMode(mode string, base intPermissions) intPermissions {
	switch mode {
	case "bypass":
		cp := base.clone()
		cp.BuiltinDefault = policyAlwaysAllow
		cp.MCPDefault = policyAlwaysAllow
		return cp
	case "accept_edits":
		cp := base.clone()
		for _, tool := range []string{"read", "write", "edit", "grep", "find", "ls", "load_skill", "todo_list"} {
			cp.Overrides[tool] = policyAlwaysAllow
		}
		cp.BuiltinDefault = policyAuto
		return cp
	case "ask", "plan":
		cp := base.clone()
		cp.BuiltinDefault = policyAuto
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

		oarDoc, err := readDocOpt(r, oarSessionDoc, intScope, cur)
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
type governanceExtension struct {
	BaseExtension
	Permissions intPermissions
	Classifier  intClassifier
}

// NewGovernanceExtension creates a GovernanceExtension with DefaultClassifier.
func newGovernanceExtension(permissions intPermissions) *governanceExtension {
	return &governanceExtension{
		Permissions: permissions.clone(),
		Classifier:  defaultClassifier{},
	}
}

// DefaultGovernanceExtension returns a GovernanceExtension with DefaultPermissions and DefaultClassifier.
func defaultGovernanceExtension() *governanceExtension {
	return newGovernanceExtension(defaultPermissions())
}

func (g *governanceExtension) effectivePermissions(ctx context.Context, store *durable.Store, conv string) (intPermissions, error) {
	var mode string
	var alwaysAllowed []string
	if err := store.Read(ctx, func(r *durable.Read) error {
		var err error
		mode, err = sessionPermissionMode(r, conv)
		if err != nil {
			return err
		}
		if gov, gErr := readDocOpt(r, governanceDoc, intScope, conv); gErr == nil && gov != nil {
			for tool, allowed := range gov.AlwaysAllowedTools {
				if allowed && strings.TrimSpace(tool) != "" {
					alwaysAllowed = append(alwaysAllowed, tool)
				}
			}
		}
		return nil
	}); err != nil {
		return intPermissions{}, err
	}
	var perms intPermissions
	if mode != "" {
		perms = permissionsForMode(mode, g.Permissions)
	} else {
		perms = g.Permissions.clone()
	}
	for _, tool := range alwaysAllowed {
		perms.Overrides[tool] = policyAlwaysAllow
	}
	return perms, nil
}

func (*governanceExtension) Name() string {
	return "governance"
}

func (g *governanceExtension) OnBeforeTool(ctx context.Context, tctx *ToolCallHookCtx) (HookOutcome, error) {
	perms, err := g.effectivePermissions(ctx, tctx.Hook.Store, tctx.Hook.ConversationID)
	if err != nil {
		return HookOutcome{}, err
	}
	eval := evaluate(perms, g.Classifier, tctx.Entries, tctx.ToolName, tctx.Args, tctx.IsMCP)
	if !eval.ClientOverridable || eval.Verdict == verdictAsk {
		if err := tctx.Hook.Store.Write(ctx, func(tx *durable.Tx) error {
			return recordEvaluation(tx, tctx.Hook.ConversationID, tctx.Hook.TaskID, tctx.ToolCallID, tctx.Args, eval)
		}); err != nil {
			return HookOutcome{}, err
		}
	}

	switch eval.Verdict {
	case verdictAllow:
		return OutcomeContinue(), nil
	case verdictDeny:
		return OutcomeDeny(eval.Reason, eval.ClientOverridable), nil
	case verdictAsk:
		tctx.Hook.Emit(Event{
			Kind:       EventPermissionRequested,
			TaskID:     tctx.Hook.TaskID,
			ToolCallID: tctx.ToolCallID,
			ToolName:   tctx.ToolName,
			Arguments:  string(tctx.Args),
			Reason:     eval.Reason,
		})
		return OutcomePark(permissionSignal, nil), nil
	default:
		return OutcomeContinue(), nil
	}
}
