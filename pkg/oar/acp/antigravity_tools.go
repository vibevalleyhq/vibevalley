package acp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	FieldTextLimit   = 8 * 1024
	PayloadByteLimit = 64 * 1024
	PayloadNodeLimit = 512
)

// ---- Tool payload normalization & truncation --------------------------------

var dataImageRE = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+(?:;base64)?,[A-Za-z0-9+/=_%-]+`)

func stripInlineDataImages(text string) string {
	if !strings.Contains(text, "data:image/") {
		return text
	}
	return dataImageRE.ReplaceAllString(text, "[inline image omitted]")
}

func truncateUTF8Head(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	const suffix = "\n...[truncated]"
	if maxBytes <= len(suffix) {
		end := maxBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		return text[:end]
	}
	end := maxBytes - len(suffix)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + suffix
}

func truncateUTF8Tail(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	const prefix = "...[truncated]\n"
	if maxBytes <= len(prefix) {
		start := max(len(text)-maxBytes, 0)
		for start < len(text) && !utf8.RuneStart(text[start]) {
			start++
		}
		return text[start:]
	}
	start := len(text) - (maxBytes - len(prefix))
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return prefix + text[start:]
}

func canonicalToolKey(key string) string {
	switch key {
	case "CommandLine", "command_line", "commandLine", "command":
		return "command"
	case "Cwd", "WorkingDirectory", "working_dir", "workingDir", "cwd":
		return "cwd"
	case "combinedOutput", "combined_output":
		return "output"
	case "exitCode", "exit_code":
		return "exitCode"
	default:
		return key
	}
}

func preferTailKey(key string) bool {
	switch key {
	case "output", "stdout", "stderr", "combinedOutput", "combined_output":
		return true
	default:
		return false
	}
}

type payloadBudget struct {
	nodes int
	bytes int
}

func newPayloadBudget() payloadBudget {
	return payloadBudget{
		nodes: PayloadNodeLimit,
		bytes: PayloadByteLimit,
	}
}

func (b *payloadBudget) takeNode() bool {
	if b.nodes <= 0 {
		return false
	}
	b.nodes--
	return true
}

func (b *payloadBudget) takeBytes(amount int) bool {
	if amount > b.bytes {
		return false
	}
	b.bytes -= amount
	return true
}

var truncatedJSONString = json.RawMessage(`"...[truncated]"`)

func normalizeValue(raw json.RawMessage, key string, budget *payloadBudget) json.RawMessage {
	if !budget.takeNode() {
		return truncatedJSONString
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage("null")
	}
	switch trimmed[0] {
	case 't', 'f':
		return cloneRaw(trimmed)
	case '"':
		s, ok := decodeJSONString(trimmed)
		if !ok {
			return json.RawMessage("null")
		}
		cleaned := stripInlineDataImages(s)
		limit := min(budget.bytes, FieldTextLimit)
		var capped string
		if preferTailKey(key) {
			capped = truncateUTF8Tail(cleaned, limit)
		} else {
			capped = truncateUTF8Head(cleaned, limit)
		}
		if len(capped) >= budget.bytes {
			budget.bytes = 0
		} else {
			budget.bytes -= len(capped)
		}
		return mustMarshalJSON(capped)
	case '[':
		items := decodeJSONArray(trimmed)
		capHint := min(budget.nodes, len(items))
		out := make([]json.RawMessage, 0, capHint)
		for _, item := range items {
			if budget.nodes == 0 || budget.bytes == 0 {
				out = append(out, truncatedJSONString)
				break
			}
			out = append(out, normalizeValue(item, "", budget))
		}
		return mustMarshalJSON(out)
	case '{':
		pairs, ok := decodeOrderedJSONObj(trimmed)
		if !ok {
			return json.RawMessage("{}")
		}
		// Canonicalize keys, keeping explicit canonical keys over aliases.
		canonical := make([]orderedKV, 0, len(pairs))
		for _, kv := range pairs {
			target := canonicalToolKey(kv.Key)
			idx := -1
			for i := range canonical {
				if canonical[i].Key == target {
					idx = i
					break
				}
			}
			if idx >= 0 {
				if kv.Key == target {
					canonical[idx].Val = kv.Val
				}
			} else {
				canonical = append(canonical, orderedKV{Key: target, Val: kv.Val})
			}
		}
		var outputVal json.RawMessage
		hasOutput := false
		for _, kv := range canonical {
			if kv.Key == "output" {
				outputVal = kv.Val
				hasOutput = true
				break
			}
		}
		out := make([]orderedKV, 0, len(canonical))
		for _, kv := range canonical {
			if kv.Key == "formatted_output" && hasOutput && jsonCanonicalEqual(kv.Val, outputVal) {
				continue
			}
			if budget.nodes == 0 || budget.bytes == 0 {
				out = append(out, orderedKV{Key: "_truncated", Val: json.RawMessage("true")})
				break
			}
			_ = budget.takeBytes(len(kv.Key) + 4)
			norm := normalizeValue(kv.Val, kv.Key, budget)
			out = append(out, orderedKV{Key: kv.Key, Val: norm})
		}
		return encodeOrderedJSONObj(out)
	default:
		// Number
		_ = budget.takeBytes(16)
		return cloneRaw(trimmed)
	}
}

func normalizeToolInput(raw json.RawMessage, kind string) json.RawMessage {
	budget := newPayloadBudget()
	normalized := normalizeValue(raw, "", &budget)
	if kind != "" {
		if isJSONNull(normalized) {
			return mustMarshalJSON(struct {
				Kind string `json:"kind"`
			}{Kind: kind})
		}
		if pairs, ok := decodeOrderedJSONObj(normalized); ok {
			hasKind := false
			for _, kv := range pairs {
				if kv.Key == "kind" {
					hasKind = true
					break
				}
			}
			if !hasKind {
				pairs = append(pairs, orderedKV{Key: "kind", Val: mustMarshalJSON(kind)})
				return encodeOrderedJSONObj(pairs)
			}
		}
	}
	return normalized
}

func normalizeToolText(text string, kind string) string {
	cleaned := stripInlineDataImages(text)
	if kind == "execute" {
		return truncateUTF8Tail(cleaned, FieldTextLimit)
	}
	return truncateUTF8Head(cleaned, FieldTextLimit)
}

func normalizeToolOutput(raw json.RawMessage, kind string) (string, bool) {
	if isJSONNull(raw) {
		return "", false
	}
	if s, ok := decodeJSONString(raw); ok {
		return normalizeToolText(s, kind), true
	}
	budget := newPayloadBudget()
	normalized := normalizeValue(raw, "", &budget)
	if out, ok := strOf(normalized, "output"); ok {
		return out, true
	}
	serialized := string(normalized)
	if len(serialized) > PayloadByteLimit {
		return truncateUTF8Head(serialized, PayloadByteLimit), true
	}
	return serialized, true
}

// ---- Background / schedule continuation tracking ----------------------------

// BackgroundTracker tracks open non-daemon execute, schedule, and async child tool calls
// so Antigravity turns stay open until detached continuation completes.
type BackgroundTracker struct {
	open map[string]struct{}
}

func isDaemonInput(rawInput json.RawMessage) bool {
	obj := decodeJSONObj(rawInput)
	if obj == nil {
		return false
	}
	for _, k := range []string{"IsDaemon", "isDaemon", "is_daemon"} {
		if b, ok := decodeJSONBool(obj[k]); ok && b {
			return true
		}
	}
	return false
}

func isScheduleTitle(title string) bool {
	lower := strings.ToLower(title)
	return lower == "schedule" || strings.HasPrefix(lower, "run schedule") || strings.HasPrefix(lower, "running schedule")
}

func isAsyncChildTool(title string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return false
	}
	afterColon := trimmed
	if _, after, ok := strings.CutLast(trimmed, ":"); ok {
		afterColon = after
	}
	bare := afterColon
	if idx := strings.LastIndexByte(afterColon, '.'); idx >= 0 {
		bare = afterColon[idx+1:]
	}
	switch strings.ToLower(strings.TrimSpace(bare)) {
	case "invoke_subagent", "start_subagent", "run_workflow", "swarm_wait":
		return true
	default:
		return false
	}
}

// OnToolUpdate absorbs one tool_call / tool_call_update status transition.
func (t *BackgroundTracker) OnToolUpdate(id, title, kind string, rawInput json.RawMessage, status string) {
	if status == "completed" || status == "failed" || status == "cancelled" {
		if t.open != nil {
			delete(t.open, id)
		}
		return
	}
	daemon := isDaemonInput(rawInput)
	trackable := (!daemon && (kind == "execute" || isScheduleTitle(title))) || isAsyncChildTool(title)
	if !trackable {
		return
	}
	if t.open == nil {
		t.open = make(map[string]struct{})
	}
	t.open[id] = struct{}{}
}

// HasOpen reports whether any background continuation tool is currently active.
func (t *BackgroundTracker) HasOpen() bool {
	return len(t.open) > 0
}

// Clear resets all tracked background tools.
func (t *BackgroundTracker) Clear() {
	clear(t.open)
}

// ---- Swarm & subagent ACP tool-call -> EventKind::Subagent* tracker ---------

type childToolKind uint8

const (
	childToolSwarm childToolKind = iota + 1
	childToolInvokeSubagent
	childToolSwarmWait
	childToolPostMessage
	childToolPassiveSignal
)

type childCallState struct {
	tool         childToolKind
	input        json.RawMessage
	emittedStart bool
	emittedEnd   bool
}

// ChildActivityTracker maps Antigravity ACP `tool_call` / `tool_call_update` frames
// for `/swarm` and `invoke_subagent` tools into structured `EventSubagent*` events.
type ChildActivityTracker struct {
	calls map[string]*childCallState
}

func classifyChildTool(title string) (childToolKind, bool) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return 0, false
	}
	afterColon := trimmed
	if _, after, ok := strings.CutLast(trimmed, ":"); ok {
		afterColon = after
	}
	bare := afterColon
	if idx := strings.LastIndexByte(afterColon, '.'); idx >= 0 {
		bare = afterColon[idx+1:]
	}
	switch strings.ToLower(strings.TrimSpace(bare)) {
	case "swarm":
		return childToolSwarm, true
	case "invoke_subagent", "start_subagent":
		return childToolInvokeSubagent, true
	case "swarm_wait":
		return childToolSwarmWait, true
	case "post_message":
		return childToolPostMessage, true
	case "read_board", "define_subagent":
		return childToolPassiveSignal, true
	default:
		return 0, false
	}
}

func firstNonEmptyStr(obj jsonObj, keys ...string) (string, bool) {
	for _, k := range keys {
		if s, ok := getObjString(obj, k); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed, true
			}
		}
	}
	return "", false
}

func childOutputSummary(update json.RawMessage) *string {
	obj := decodeJSONObj(update)
	if obj == nil {
		return nil
	}
	if arr := decodeJSONArray(obj["content"]); arr != nil {
		var texts []string
		for _, item := range arr {
			s, ok := strOf(item, "text")
			if !ok {
				if cRaw, okPtr := jsonPointer(item, "/content/text"); okPtr {
					s, ok = decodeJSONString(cRaw)
				}
			}
			if ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					texts = append(texts, trimmed)
				}
			}
		}
		if len(texts) > 0 {
			res := truncateUTF8Head(stripInlineDataImages(strings.Join(texts, "\n")), 512)
			return &res
		}
	}
	if rawOut, ok := obj["rawOutput"]; ok && !isJSONNull(rawOut) {
		if s, ok := decodeJSONString(rawOut); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				res := truncateUTF8Head(stripInlineDataImages(trimmed), 512)
				return &res
			}
		} else if mObj := decodeJSONObj(rawOut); mObj != nil {
			if s, ok := firstNonEmptyStr(mObj, "output", "message", "summary"); ok {
				res := truncateUTF8Head(stripInlineDataImages(s), 512)
				return &res
			}
		}
	}
	return nil
}

// OnToolUpdate absorbs one `tool_call` / `tool_call_update` frame and returns
// `(matchedChildTool, events)`.
func (t *ChildActivityTracker) OnToolUpdate(parentSessionID string, update json.RawMessage) (bool, []core.EventKind) {
	obj := decodeJSONObj(update)
	if obj == nil {
		return false, nil
	}
	callID, ok := getObjString(obj, "toolCallId")
	if !ok || callID == "" {
		return false, nil
	}
	title, _ := getObjString(obj, "title")
	if t.calls == nil {
		t.calls = make(map[string]*childCallState)
	}
	state, exists := t.calls[callID]
	if !exists {
		tool, okTool := classifyChildTool(title)
		if !okTool {
			return false, nil
		}
		state = &childCallState{
			tool:  tool,
			input: json.RawMessage("null"),
		}
		t.calls[callID] = state
	}
	if rawInput, has := obj["rawInput"]; has && !isEmptyInput(rawInput) {
		state.input = cloneRaw(rawInput)
	}

	status, _ := getObjString(obj, "status")
	terminal := status == "completed" || status == "failed" || status == "cancelled"
	inObj := decodeJSONObj(state.input)
	var events []core.EventKind

	switch state.tool {
	case childToolSwarm:
		events = swarmToolUpdateEvents(parentSessionID, callID, inObj, state)
	case childToolInvokeSubagent:
		hasInput := !isJSONNull(state.input)
		if !state.emittedStart && (hasInput || status == "in_progress" || terminal) {
			state.emittedStart = true
			var agentName *string
			if n, okN := firstNonEmptyStr(inObj, "agent_type", "agentType", "role", "name", "subagent_type"); okN {
				nn := n
				agentName = &nn
			}
			var task *string
			if s, okS := firstNonEmptyStr(inObj, "prompt", "task", "instructions", "description"); okS {
				tt := truncateUTF8Head(stripInlineDataImages(s), 1024)
				task = &tt
			}
			events = append(events,
				core.EventKind{
					Type:           core.EventSubagentSpawned,
					ParentThreadID: parentSessionID,
					ThreadID:       callID,
					Task:           task,
					AgentName:      agentName,
				},
				core.EventKind{
					Type:     core.EventSubagentStatusChanged,
					ThreadID: callID,
					Status:   core.SubagentRunning,
				},
			)
		}
		if terminal && !state.emittedEnd {
			state.emittedEnd = true
			finalStatus := core.SubagentErrored
			switch status {
			case "completed":
				finalStatus = core.SubagentCompleted
			case "cancelled":
				finalStatus = core.SubagentInterrupted
			}
			events = append(events, core.EventKind{
				Type:       core.EventSubagentStatusChanged,
				ThreadID:   callID,
				Status:     finalStatus,
				MessageOpt: childOutputSummary(update),
			})
		}
	case childToolSwarmWait:
		if !terminal && !state.emittedStart {
			state.emittedStart = true
			events = append(events, core.EventKind{
				Type:     core.EventSubagentWait,
				ThreadID: parentSessionID,
				CallID:   callID,
				Targets:  []string{"board"},
				Waiting:  true,
			})
		} else if terminal && !state.emittedEnd {
			state.emittedEnd = true
			events = append(events, core.EventKind{
				Type:     core.EventSubagentWait,
				ThreadID: parentSessionID,
				CallID:   callID,
				Targets:  []string{"board"},
				Waiting:  false,
			})
		}
	case childToolPostMessage:
		if !state.emittedStart {
			if text, okT := firstNonEmptyStr(inObj, "text", "message"); okT {
				state.emittedStart = true
				events = append(events, core.EventKind{
					Type:     core.EventSubagentMessage,
					ThreadID: "swarm-board",
					TurnID:   callID,
					Text:     truncateUTF8Head(stripInlineDataImages(text), 1024),
				})
			}
		}
	case childToolPassiveSignal:
		// Tracked as matched child activity without emitting synthetic events.
	}

	if terminal {
		delete(t.calls, callID)
	}
	return true, events
}

type spawnedSwarmWorker struct {
	name string
	task *string
}

func swarmToolUpdateEvents(parentSessionID, callID string, inObj map[string]json.RawMessage, state *childCallState) []core.EventKind {
	action, hasAction := firstNonEmptyStr(inObj, "action")
	if state.emittedStart || !hasAction {
		return nil
	}
	state.emittedStart = true
	switch action {
	case "add":
		return buildSwarmAddEvents(parentSessionID, callID, inObj)
	case "kill":
		if target, okT := firstNonEmptyStr(inObj, "name"); okT {
			return []core.EventKind{{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: target,
				Status:   core.SubagentShutdown,
			}}
		}
	}
	return nil
}

func buildSwarmAddEvents(parentSessionID, callID string, inObj map[string]json.RawMessage) []core.EventKind {
	baseName, okName := firstNonEmptyStr(inObj, "name")
	if !okName {
		baseName = callID
	}
	var brief *string
	if b, okB := firstNonEmptyStr(inObj, "brief"); okB {
		trunc := truncateUTF8Head(stripInlineDataImages(b), 1024)
		brief = &trunc
	}
	spawned := spawnedSwarmWorkers(baseName, brief, inObj)
	events := make([]core.EventKind, 0, len(spawned)*2)
	for _, w := range spawned {
		agentName := w.name
		events = append(events,
			core.EventKind{
				Type:           core.EventSubagentSpawned,
				ParentThreadID: parentSessionID,
				ThreadID:       w.name,
				Task:           w.task,
				AgentName:      &agentName,
			},
			core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: w.name,
				Status:   core.SubagentRunning,
			},
		)
	}
	return events
}

func spawnedSwarmWorkers(baseName string, brief *string, inObj map[string]json.RawMessage) []spawnedSwarmWorker {
	tasksArr := decodeJSONArray(inObj["tasks"])
	if len(tasksArr) > 0 {
		out := make([]spawnedSwarmWorker, 0, len(tasksArr))
		for idx, item := range tasksArr {
			sliceTask := ""
			if s, okS := decodeJSONString(item); okS {
				sliceTask = strings.TrimSpace(s)
			}
			var task *string
			switch {
			case sliceTask != "" && brief != nil:
				v := truncateUTF8Head(sliceTask+": "+*brief, 1024)
				task = &v
			case sliceTask != "":
				v := sliceTask
				task = &v
			case brief != nil:
				v := *brief
				task = &v
			}
			out = append(out, spawnedSwarmWorker{name: fmt.Sprintf("%s-%d", baseName, idx+1), task: task})
		}
		return out
	}
	count := uint64(1)
	if nVal, okN := decodeJSONUint64(inObj["n"]); okN {
		count = nVal
	}
	if count > 1 {
		limit := min(count, 16)
		out := make([]spawnedSwarmWorker, 0, limit)
		for i := uint64(1); i <= limit; i++ {
			var task *string
			if brief != nil {
				v := *brief
				task = &v
			}
			out = append(out, spawnedSwarmWorker{name: fmt.Sprintf("%s-%d", baseName, i), task: task})
		}
		return out
	}
	return []spawnedSwarmWorker{{name: baseName, task: brief}}
}
