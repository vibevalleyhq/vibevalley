package acp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/kit/oar/core"
)

//go:fix inline
func strPtr(s string) *string { return new(s) }

func TestAntigravityRejectsVersionsBelow150(t *testing.T) {
	bin := "/usr/local/bin/agy"
	if inst := CheckAntigravityInstallation(bin, new("1.4.9")); inst.Kind != core.InstallUnusable || !strings.Contains(inst.Reason, "1.5.0") {
		t.Fatalf("expected unusable for 1.4.9, got %+v", inst)
	}
	if inst := CheckAntigravityInstallation(bin, new("v1.1.0-beta")); inst.Kind != core.InstallUnusable {
		t.Fatalf("expected unusable for v1.1.0-beta, got %+v", inst)
	}
	if inst := CheckAntigravityInstallation(bin, nil); inst.Kind != core.InstallUnusable {
		t.Fatalf("expected unusable for nil version, got %+v", inst)
	}
	if inst := CheckAntigravityInstallation(bin, new("1.5.0")); inst.Kind != core.InstallAvailable || inst.Version == nil || *inst.Version != "1.5.0" {
		t.Fatalf("expected available for 1.5.0, got %+v", inst)
	}
	if inst := CheckAntigravityInstallation(bin, new("agy 1.5.14")); inst.Kind != core.InstallAvailable || inst.Version == nil || *inst.Version != "agy 1.5.14" {
		t.Fatalf("expected available for agy 1.5.14, got %+v", inst)
	}
}

func TestAntigravityNormalizesToolKeysStripsInlineImagesAndDropsDuplicateFormattedOutput(t *testing.T) {
	raw := json.RawMessage(`{
		"CommandLine": "cargo test",
		"WorkingDirectory": "/repo",
		"combinedOutput": "ok data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==",
		"formatted_output": "ok data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==",
		"exit_code": 0
	}`)
	norm := normalizeToolInput(raw, "execute")
	cmd, _ := strOf(norm, "command")
	cwd, _ := strOf(norm, "cwd")
	out, _ := strOf(norm, "output")
	kind, _ := strOf(norm, "kind")
	obj := decodeJSONObj(norm)
	if cmd != "cargo test" || cwd != "/repo" || out != "ok [inline image omitted]" || kind != "execute" {
		t.Fatalf("unexpected normalized input: %s", string(norm))
	}
	if string(obj["exitCode"]) != "0" {
		t.Fatalf("expected exitCode 0, got %s", string(obj["exitCode"]))
	}
	if _, hasDup := obj["formatted_output"]; hasDup {
		t.Fatalf("expected duplicate formatted_output dropped: %s", string(norm))
	}
	if got := core.ClassifyToolAction("custom_shell_title", norm); got != core.ToolActionRunCommand {
		t.Fatalf("expected RunCommand, got %v", got)
	}
}

func TestAntigravityTruncatesFieldAt8KiBPreservingTailAndCapsNodes(t *testing.T) {
	big := "HEAD-" + strings.Repeat("x", FieldTextLimit+4096) + "TAIL-END"
	raw := mustMarshalJSON(struct {
		CombinedOutput string `json:"combinedOutput"`
	}{CombinedOutput: big})
	out, ok := normalizeToolOutput(raw, "execute")
	if !ok {
		t.Fatalf("expected output")
	}
	if len(out) > FieldTextLimit {
		t.Fatalf("output exceeded limit: %d > %d", len(out), FieldTextLimit)
	}
	if !strings.HasSuffix(out, "TAIL-END") {
		t.Fatalf("expected tail preserved: %q", out)
	}
	if !strings.HasPrefix(out, "...[truncated]\n") {
		t.Fatalf("expected prefix marker: %q", out)
	}

	many := make([]int, 1000)
	for i := range many {
		many[i] = i
	}
	norm := normalizeToolInput(mustMarshalJSON(struct {
		Items []int `json:"items"`
	}{Items: many}), "search")
	obj := decodeJSONObj(norm)
	items := decodeJSONArray(obj["items"])
	if len(items) > PayloadNodeLimit {
		t.Fatalf("expected <= %d items, got %d", PayloadNodeLimit, len(items))
	}
	last, _ := decodeJSONString(items[len(items)-1])
	if last != "...[truncated]" {
		t.Fatalf("expected last item truncated marker, got %q", last)
	}
}

func TestAntigravityParsesInteractionAndPreservesSecurityWarnings(t *testing.T) {
	toolCall := json.RawMessage(`{
		"toolCallId": "interaction_42",
		"title": "Pick deployment target",
		"rawInput": { "question": "Where should we deploy?", "allowCustom": true }
	}`)
	if !isInteractionRequest(toolCall) {
		t.Fatalf("expected interaction request")
	}
	options := json.RawMessage(`[
		{
			"optionId": "prod",
			"name": "Production",
			"description": "Live cluster",
			"kind": "allow_once",
			"_meta": { "agy.security.warning": "Writes directly to production" }
		},
		{
			"optionId": "staging",
			"name": "Staging"
		}
	]`)
	question, parsed, allowCustom := parseInteraction(toolCall, options)
	if question != "Where should we deploy?" || !allowCustom || len(parsed) != 2 {
		t.Fatalf("unexpected parseInteraction: q=%q custom=%v opts=%+v", question, allowCustom, parsed)
	}
	if parsed[0].ID != "prod" || parsed[0].Warning == nil || *parsed[0].Warning != "Writes directly to production" {
		t.Fatalf("unexpected option 0: %+v", parsed[0])
	}
	warnings := extractSecurityWarnings(options)
	if !slices.Equal(warnings, []string{"Writes directly to production"}) {
		t.Fatalf("unexpected warnings: %q", warnings)
	}
}

func TestAntigravitySpawnArgsDangerouslySkipPermissionsOnlyInBypass(t *testing.T) {
	base := []string{"acp"}
	bypass := core.SessionOptions{
		PermissionMode:        core.PermissionBypass,
		AdditionalDirectories: []string{"/extra"},
	}
	want := []string{"acp", "--dangerously-skip-permissions", "--add-dir", "/extra"}
	if got := antigravitySpawnArgs(base, &bypass); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	already := []string{"acp", "--dangerously-skip-permissions"}
	if got := antigravitySpawnArgs(already, &bypass); !slices.Equal(got, want) {
		t.Fatalf("duplicate flag: got %q, want %q", got, want)
	}

	for _, mode := range []core.PermissionMode{core.PermissionAsk, core.PermissionAcceptEdits, core.PermissionPlan} {
		opts := core.SessionOptions{PermissionMode: mode}
		if got := antigravitySpawnArgs(base, &opts); !slices.Equal(got, base) {
			t.Fatalf("mode %s: got %q, want %q", mode, got, base)
		}
	}
}

func TestAntigravityWireModeNeverEmitsYoloOrAutoEdit(t *testing.T) {
	legacy := []string{"default", "plan", "yolo", "auto_edit"}
	if m, err := wireModeForAntigravity(core.PermissionBypass, legacy, false); err != nil || m != nil {
		t.Fatalf("Bypass legacy: got %v, %v", m, err)
	}
	if m, err := wireModeForAntigravity(core.PermissionAcceptEdits, legacy, false); err != nil || m != nil {
		t.Fatalf("AcceptEdits legacy: got %v, %v", m, err)
	}
	if m, err := wireModeForAntigravity(core.PermissionAsk, legacy, false); err != nil || m != nil {
		t.Fatalf("Ask legacy: got %v, %v", m, err)
	}
	if m, err := wireModeForAntigravity(core.PermissionPlan, legacy, false); err != nil || m == nil || *m != "plan" {
		t.Fatalf("Plan legacy: got %v, %v", m, err)
	}
	if m, err := wireModeForAntigravity(core.PermissionAsk, legacy, true); err != nil || m == nil || *m != "default" {
		t.Fatalf("Ask leaving plan: got %v, %v", m, err)
	}
	if _, err := wireModeForAntigravity(core.PermissionPlan, []string{"default"}, false); err == nil {
		t.Fatalf("expected error when plan mode missing")
	}

	modern := []string{"default", "accept-edits", "auto", "plan"}
	if m, err := wireModeForAntigravity(core.PermissionAcceptEdits, modern, false); err != nil || m == nil || *m != "accept-edits" {
		t.Fatalf("AcceptEdits modern: got %v, %v", m, err)
	}
	if m, err := wireModeForAntigravity(core.PermissionBypass, modern, false); err != nil || m != nil {
		t.Fatalf("Bypass modern: got %v, %v", m, err)
	}
}

func TestBackgroundTrackerTracksNonDaemonExecuteScheduleAndAsyncChildTools(t *testing.T) {
	var tracker BackgroundTracker
	tracker.OnToolUpdate("d1", "run_command", "execute", json.RawMessage(`{"IsDaemon":true}`), "in_progress")
	if tracker.HasOpen() {
		t.Fatalf("daemon command must not keep turn open")
	}

	tracker.OnToolUpdate("b1", "run_command", "execute", json.RawMessage(`{"CommandLine":"sleep 5"}`), "in_progress")
	if !tracker.HasOpen() {
		t.Fatalf("non-daemon execute must keep turn open")
	}
	tracker.OnToolUpdate("b1", "run_command", "execute", nil, "completed")
	if tracker.HasOpen() {
		t.Fatalf("completed execute must clear open")
	}

	tracker.OnToolUpdate("s1", "Running schedule", "other", nil, "in_progress")
	if !tracker.HasOpen() {
		t.Fatalf("schedule must keep turn open")
	}
	tracker.OnToolUpdate("s1", "Running schedule", "other", nil, "completed")
	if tracker.HasOpen() {
		t.Fatalf("completed schedule must clear open")
	}

	tracker.OnToolUpdate("s2", "schedule", "other", json.RawMessage(`{"IsDaemon":true}`), "in_progress")
	if tracker.HasOpen() {
		t.Fatalf("daemon schedule must not keep turn open")
	}

	for _, tc := range [][2]string{
		{"sub1", "invoke_subagent"},
		{"wf1", "default_api:run_workflow"},
		{"sw1", "swarm_wait"},
	} {
		tracker.OnToolUpdate(tc[0], tc[1], "other", nil, "in_progress")
		if !tracker.HasOpen() {
			t.Fatalf("%s should keep turn open", tc[1])
		}
		tracker.OnToolUpdate(tc[0], tc[1], "other", nil, "completed")
		if tracker.HasOpen() {
			t.Fatalf("%s completion should clear open", tc[1])
		}
	}
}

func TestAuthURLLineAndPickAuthMethod(t *testing.T) {
	if url, ok := authURLLine("Open the following link to authenticate the ACP server: https://example.com/auth"); !ok || url != "https://example.com/auth" {
		t.Fatalf("authURLLine mismatch: %q %v", url, ok)
	}
	if _, ok := authURLLine(`{"jsonrpc":"2.0","id":1,"result":{}}`); ok {
		t.Fatalf("JSON-RPC line must not match auth URL")
	}

	agyInit := json.RawMessage(`{
		"authMethods": [
			{ "id": "oauth-personal", "name": "Log in with Google" },
			{ "id": "gemini-api-key", "name": "Gemini API key" },
			{ "id": "agent-platform", "name": "Agent Platform" }
		]
	}`)
	if m, ok := pickAntigravityAuthMethod(agyInit, nil, nil, true); ok {
		t.Fatalf("expected no auth method without GEMINI_API_KEY, got %q", m)
	}
	if m, ok := pickAntigravityAuthMethod(agyInit, []core.EnvVar{{Key: "GEMINI_API_KEY", Value: "secret"}}, nil, true); !ok || m != "gemini-api-key" {
		t.Fatalf("expected gemini-api-key, got %q %v", m, ok)
	}
	if m, ok := pickAntigravityAuthMethod(agyInit, []core.EnvVar{{Key: "AGY_ACP_AUTH_METHOD", Value: "agent-platform"}}, nil, true); !ok || m != "agent-platform" {
		t.Fatalf("expected agent-platform override, got %q %v", m, ok)
	}
}

func TestChildActivityTrackerMapsSwarmAndSubagentToolCalls(t *testing.T) {
	var tracker ChildActivityTracker

	// 1. swarm(action: "add") emits SubagentSpawned + Running.
	matched, evs := tracker.OnToolUpdate("root-1", json.RawMessage(`{
		"toolCallId": "tc-add",
		"title": "swarm",
		"status": "in_progress",
		"rawInput": {"action": "add", "name": "verifier", "brief": "Run acceptance checks"}
	}`))
	if !matched || len(evs) != 2 {
		t.Fatalf("expected matched + 2 events, got %v %+v", matched, evs)
	}
	if evs[0].Type != core.EventSubagentSpawned || evs[0].ParentThreadID != "root-1" || evs[0].ThreadID != "verifier" ||
		evs[0].Task == nil || *evs[0].Task != "Run acceptance checks" || evs[0].AgentName == nil || *evs[0].AgentName != "verifier" {
		t.Fatalf("unexpected spawned event: %+v", evs[0])
	}
	if evs[1].Type != core.EventSubagentStatusChanged || evs[1].ThreadID != "verifier" || evs[1].Status != core.SubagentRunning {
		t.Fatalf("unexpected running event: %+v", evs[1])
	}
	matchedDone, evsDone := tracker.OnToolUpdate("root-1", json.RawMessage(`{"toolCallId":"tc-add","status":"completed"}`))
	if !matchedDone || len(evsDone) != 0 {
		t.Fatalf("expected no duplicate spawn events on completion: %v %+v", matchedDone, evsDone)
	}

	// 2. swarm(action: "kill") emits Shutdown.
	_, evsKill := tracker.OnToolUpdate("root-1", json.RawMessage(`{"toolCallId":"tc-kill","title":"default_api:swarm","status":"completed","rawInput":{"action":"kill","name":"verifier"}}`))
	if len(evsKill) != 1 || evsKill[0].Type != core.EventSubagentStatusChanged || evsKill[0].ThreadID != "verifier" || evsKill[0].Status != core.SubagentShutdown {
		t.Fatalf("unexpected kill events: %+v", evsKill)
	}

	// 3. invoke_subagent emits Spawned+Running then Completed.
	_, evsSubStart := tracker.OnToolUpdate("root-1", json.RawMessage(`{"toolCallId":"tc-sub","title":"invoke_subagent","status":"in_progress","rawInput":{"agent_type":"explore","prompt":"Scan repo"}}`))
	if len(evsSubStart) != 2 {
		t.Fatalf("expected 2 subagent start events, got %d", len(evsSubStart))
	}
	_, evsSubEnd := tracker.OnToolUpdate("root-1", json.RawMessage(`{"toolCallId":"tc-sub","status":"completed","rawOutput":{"summary":"Found 3 files"}}`))
	if len(evsSubEnd) != 1 || evsSubEnd[0].Status != core.SubagentCompleted || evsSubEnd[0].MessageOpt == nil || *evsSubEnd[0].MessageOpt != "Found 3 files" {
		t.Fatalf("unexpected subagent end events: %+v", evsSubEnd)
	}

	// 4. swarm_wait toggles waiting true -> false.
	_, w1 := tracker.OnToolUpdate("root-1", json.RawMessage(`{"toolCallId":"tc-wait","title":"swarm_wait","status":"in_progress"}`))
	_, w2 := tracker.OnToolUpdate("root-1", json.RawMessage(`{"toolCallId":"tc-wait","status":"completed"}`))
	if len(w1) != 1 || w1[0].Type != core.EventSubagentWait || !w1[0].Waiting || !slices.Equal(w1[0].Targets, []string{"board"}) {
		t.Fatalf("unexpected wait start: %+v", w1)
	}
	if len(w2) != 1 || w2[0].Type != core.EventSubagentWait || w2[0].Waiting {
		t.Fatalf("unexpected wait end: %+v", w2)
	}

	// 5. post_message emits SubagentMessage on swarm-board.
	_, pm := tracker.OnToolUpdate("root-1", json.RawMessage(`{"toolCallId":"tc-post","title":"post_message","status":"completed","rawInput":{"text":"@all ready"}}`))
	if len(pm) != 1 || pm[0].Type != core.EventSubagentMessage || pm[0].ThreadID != "swarm-board" || pm[0].TurnID != "tc-post" || pm[0].Text != "@all ready" {
		t.Fatalf("unexpected post_message: %+v", pm)
	}

	// 6. Unrelated tool returns matched=false.
	otherMatched, otherEvs := tracker.OnToolUpdate("root-1", json.RawMessage(`{"toolCallId":"tc-other","title":"read_file","status":"completed"}`))
	if otherMatched || len(otherEvs) != 0 {
		t.Fatalf("unrelated tool should not match: %v %+v", otherMatched, otherEvs)
	}
}

func TestAntigravityUsageParsesRealPayloadOrdersWindowsAndHandlesErrors(t *testing.T) {
	raw := `{
      "conversation_id": "",
      "status": "SUCCESS",
      "num_turns": 0,
      "command": {
        "name": "usage",
        "data": {
          "groups": [
            {
              "name": "Gemini Models",
              "buckets": [
                { "id": "gemini-weekly", "name": "Weekly Limit Remaining", "window": "weekly", "remaining_fraction": 0.6147, "reset_time": "2026-11-28T08:48:18Z" },
                { "id": "gemini-5h", "name": "Five Hour Limit Remaining", "window": "5h", "remaining_fraction": 0.8367, "reset_time": "2026-11-23T16:55:14Z" }
              ]
            },
            {
              "name": "Claude and GPT models",
              "buckets": [
                { "id": "3p-weekly", "window": "weekly", "remaining_fraction": 1, "reset_time": "2026-11-30T15:01:10Z" },
                { "id": "3p-5h", "window": "5h", "remaining_fraction": 1, "reset_time": "2026-11-23T20:01:10Z" }
              ]
            }
          ]
        }
      }
    }`
	usage, err := UsageOf(raw)
	if err != nil {
		t.Fatalf("UsageOf failed: %v", err)
	}
	if usage.Kind != core.AccountUsageAvailable || usage.Plan != nil || usage.Email != nil || usage.RateLimited {
		t.Fatalf("unexpected usage header: %+v", usage)
	}
	if len(usage.Windows) != 4 {
		t.Fatalf("expected 4 windows, got %d", len(usage.Windows))
	}
	wantLabels := []string{"Gemini · 5h", "Gemini · 7d", "Claude/GPT · 5h", "Claude/GPT · 7d"}
	wantRatios := []float64{0.1633, 0.3853, 0.0, 0.0}
	for i := range wantLabels {
		if usage.Windows[i].Label != wantLabels[i] || usage.Windows[i].UsedRatio != wantRatios[i] {
			t.Fatalf("window[%d] mismatch: got %+v, want %q / %v", i, usage.Windows[i], wantLabels[i], wantRatios[i])
		}
	}
	if usage.Windows[0].ID == nil || *usage.Windows[0].ID != "gemini-5h" || usage.Windows[0].DurationMs == nil || *usage.Windows[0].DurationMs != 5*3_600_000 {
		t.Fatalf("unexpected window[0] metadata: %+v", usage.Windows[0])
	}
	if usage.Windows[1].ID == nil || *usage.Windows[1].ID != "gemini-weekly" || usage.Windows[1].DurationMs == nil || *usage.Windows[1].DurationMs != 7*24*3_600_000 {
		t.Fatalf("unexpected window[1] metadata: %+v", usage.Windows[1])
	}

	// Partial exhaustion is not globally rate_limited; total exhaustion is.
	partial := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[
		{"name":"Gemini Models","buckets":[{"id":"g5","window":"5h","remaining_fraction":0}]},
		{"name":"Claude and GPT models","buckets":[{"id":"c5","window":"5h","remaining_fraction":0.9}]}
	]}}}`
	pu, err := UsageOf(partial)
	if err != nil || pu.Kind != core.AccountUsageAvailable || pu.RateLimited {
		t.Fatalf("partial exhaustion mismatch: %+v err=%v", pu, err)
	}

	total := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[
		{"name":"Gemini Models","buckets":[{"id":"g5","window":"5h","remaining_fraction":0}]},
		{"name":"Claude and GPT models","buckets":[{"id":"c7","window":"weekly","remaining_fraction":-0.1}]}
	]}}}`
	tu, err := UsageOf(total)
	if err != nil || tu.Kind != core.AccountUsageAvailable || !tu.RateLimited || tu.Windows[1].UsedRatio != 1.0 {
		t.Fatalf("total exhaustion mismatch: %+v err=%v", tu, err)
	}

	// Custom group strips " Models".
	custom := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[
		{"name":"Preview Models","buckets":[{"window":"5h","remaining_fraction":0.5}]}
	]}}}`
	cu, err := UsageOf(custom)
	if err != nil || len(cu.Windows) != 1 || cu.Windows[0].Label != "Preview · 5h" {
		t.Fatalf("custom group mismatch: %+v err=%v", cu, err)
	}

	// Auth hints -> ReauthRequired.
	for _, authRaw := range []string{
		"Open the following link to authenticate the ACP server: https://example.com/auth",
		"Error: not logged in. Run agy login.",
		"Authentication required to access quota",
		"Login required",
		`{"status":"ERROR","error":"Authentication required"}`,
		`{"status":"AUTH_REQUIRED","response":"Please sign in"}`,
	} {
		got, err := UsageOf(authRaw)
		if err != nil || got.Kind != core.AccountUsageReauthRequired || got.Reason != "not_authenticated" {
			t.Fatalf("auth input %q: got %+v err=%v", authRaw, got, err)
		}
	}

	// Empty / unsupported -> Unsupported.
	for _, unsupRaw := range []string{
		"",
		"{}",
		`{"status":"SUCCESS","command":{"name":"status","data":{"groups":[]}}}`,
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[]}}}`,
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[]}]}}}`,
	} {
		got, err := UsageOf(unsupRaw)
		if err != nil || got.Kind != core.AccountUsageUnsupported || got.Reason != "quota_unavailable" {
			t.Fatalf("unsupported input %q: got %+v err=%v", unsupRaw, got, err)
		}
	}
}

func TestAntigravityReadAccountUsageAndAcpRuntimeDispatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script test")
	}
	dir := t.TempDir()
	okScript := filepath.Join(dir, "fake-agy-ok")
	scriptBody := `#!/bin/sh
if [ "$AGY_CLI_DISABLE_AUTO_UPDATE" != "1" ]; then
  echo "missing disable auto update" >&2
  exit 1
fi
if [ "$1" != "usage" ] || [ "$2" != "--json" ]; then
  echo "bad args: $*" >&2
  exit 2
fi
cat <<'EOF'
{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.75,"reset_time":"2026-11-23T16:55:14Z"}]}]}}}
EOF
`
	if err := os.WriteFile(okScript, []byte(scriptBody), 0o755); err != nil {
		t.Fatalf("write okScript: %v", err)
	}
	usage, err := ReadAccountUsage(context.Background(), okScript)
	if err != nil {
		t.Fatalf("ReadAccountUsage failed: %v", err)
	}
	if usage.Kind != core.AccountUsageAvailable || len(usage.Windows) != 1 || usage.Windows[0].Label != "Gemini · 5h" || usage.Windows[0].UsedRatio != 0.25 {
		t.Fatalf("unexpected usage: %+v", usage)
	}

	authScript := filepath.Join(dir, "fake-agy-auth")
	if err := os.WriteFile(authScript, []byte("#!/bin/sh\necho 'Open the following link to authenticate: https://auth.local' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write authScript: %v", err)
	}
	authUsage, err := ReadAccountUsage(context.Background(), authScript)
	if err != nil || authUsage.Kind != core.AccountUsageReauthRequired || authUsage.Reason != "not_authenticated" {
		t.Fatalf("expected ReauthRequired, got %+v err=%v", authUsage, err)
	}

	generic := NewAcpRuntime(NewAcpAgentSpec("opencode", "OpenCode", "opencode", "acp"))
	genUsage, err := generic.AccountUsage(context.Background())
	if err != nil || genUsage.Kind != core.AccountUsageUnsupported || genUsage.Reason != "not_supported" {
		t.Fatalf("expected generic unsupported, got %+v err=%v", genUsage, err)
	}
}
