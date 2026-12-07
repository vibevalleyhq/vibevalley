package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/oar/core"
	"vibevalley.dev/vibevalley/kit/oar/mcp"
)

const (
	openTimeout   = 120 * time.Second
	configTimeout = 30 * time.Second
)

// rpcError represents a JSON-RPC 2.0 error object.
type rpcError struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string {
	return acpError("rpc", e)
}

func acpError(contextStr string, err *rpcError) string {
	if err == nil {
		return contextStr
	}
	if !isJSONNull(err.Data) {
		return fmt.Sprintf("%s: %s (%d): %s", contextStr, err.Message, err.Code, string(bytes.TrimSpace(err.Data)))
	}
	return fmt.Sprintf("%s: %s (%d)", contextStr, err.Message, err.Code)
}

func isAuthRequired(flavor AcpFlavor, err *rpcError) bool {
	if err == nil {
		return false
	}
	code := err.Code
	switch flavor {
	case FlavorAntigravity:
		return isAntigravityAuthError(&code, err.Message, err.Data)
	default:
		return code == -32000
	}
}

// rpcReply holds the outcome of a JSON-RPC 2.0 request.
type rpcReply struct {
	result json.RawMessage
	err    *rpcError
	ioErr  error
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcOutboundRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcOutboundNotification struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcOutboundResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// permissionOutcomeWire models ACP `RequestPermissionOutcome`.
type permissionOutcomeWire struct {
	Outcome  string  `json:"outcome"`
	OptionID string  `json:"optionId,omitempty"`
	Meta     jsonObj `json:"_meta,omitempty"`
}

// permissionResponseWire models ACP `RequestPermissionResponse`.
type permissionResponseWire struct {
	Outcome permissionOutcomeWire `json:"outcome"`
	Meta    jsonObj               `json:"_meta,omitempty"`
}

func cancelledPermissionResponse() permissionResponseWire {
	return permissionResponseWire{
		Outcome: permissionOutcomeWire{Outcome: "cancelled"},
	}
}

func selectedPermissionResponse(optionID string, meta jsonObj) permissionResponseWire {
	return permissionResponseWire{
		Outcome: permissionOutcomeWire{
			Outcome:  "selected",
			OptionID: optionID,
			Meta:     meta,
		},
		Meta: meta,
	}
}

// permissionResponder sends exactly one JSON-RPC response for a `session/request_permission`.
type permissionResponder struct {
	conn      *jsonRPCConn
	id        json.RawMessage
	responded atomic.Bool
}

func (r *permissionResponder) respond(resp permissionResponseWire) error {
	if r == nil || r.conn == nil {
		return nil
	}
	if !r.responded.CompareAndSwap(false, true) {
		return nil
	}
	return r.conn.sendResponse(r.id, mustMarshalJSON(resp), nil)
}

type pendingPermission struct {
	responder *permissionResponder
	options   OptionSet
}

type pendingInteraction struct {
	responder   *permissionResponder
	options     []core.InteractionOption
	allowCustom bool
}

type commandKind uint8

const (
	cmdSteer commandKind = iota + 1
	cmdPrompt
	cmdSetConfig
	cmdCancel
	cmdShutdown
)

type command struct {
	kind           commandKind
	blocks         []json.RawMessage
	model          *string
	effort         *string
	permissionMode *core.PermissionMode
	reply          chan error
}

type openedSession struct {
	sessionID      string
	model          *string
	title          *string
	imageInput     bool
	session        json.RawMessage
	probedModels   []core.ModelInfo
	hasProbed      bool
	availableModes []string
	configOptions  []json.RawMessage
}

type openResult struct {
	opened *openedSession
	err    error
}

// acpShared holds all shared state between AcpDriver, connection loop, and JSON-RPC callbacks.
type acpShared struct {
	runtimeID string
	flavor    AcpFlavor
	proc      *core.ChildProcess
	tasks     *kitcore.TaskGroup
	cwd       string

	corePtr atomic.Pointer[core.SessionCore]

	acpSessionMu sync.Mutex
	acpSessionID string

	sessionTitleMu sync.Mutex
	sessionTitle   *string

	baseDirMu sync.Mutex
	baseDir   string

	dbPathMu sync.Mutex
	dbPath   string

	authNoticeMu sync.Mutex
	authNotice   string

	projectorMu sync.Mutex
	projector   *Projector

	pending             *core.PendingTable[*pendingPermission]
	pendingInteractions *core.PendingTable[*pendingInteraction]
	nextPermission      atomic.Uint64

	permissionModeMu sync.Mutex
	permissionMode   core.PermissionMode

	availableModesMu sync.Mutex
	availableModes   []string

	configOptionsMu sync.Mutex
	configOptions   []json.RawMessage

	turn       *TurnMachine
	imageInput atomic.Bool

	backgroundMu sync.Mutex
	background   BackgroundTracker

	hasChildActivity atomic.Bool
	childActivityMu  sync.Mutex
	childActivity    ChildActivityTracker

	swarmReaderMu sync.Mutex
	swarmReader   *SwarmReader

	turnStartStepMu  sync.Mutex
	turnStartStepIdx *int64

	childrenMu sync.Mutex
	children   map[string][]string

	commands   chan command
	connDone   chan struct{}
	connClosed atomic.Bool
	closeOnce  sync.Once
}

func (s *acpShared) markConnClosed() {
	s.closeOnce.Do(func() {
		s.connClosed.Store(true)
		close(s.connDone)
	})
}

func (s *acpShared) setAcpSessionID(id string) {
	s.acpSessionMu.Lock()
	if s.acpSessionID == "" {
		s.acpSessionID = id
	}
	s.acpSessionMu.Unlock()
}

func (s *acpShared) getAcpSessionID() string {
	s.acpSessionMu.Lock()
	defer s.acpSessionMu.Unlock()
	return s.acpSessionID
}

func (s *acpShared) getSessionTitle() *string {
	s.sessionTitleMu.Lock()
	defer s.sessionTitleMu.Unlock()
	if s.sessionTitle == nil {
		return nil
	}
	v := *s.sessionTitle
	return &v
}

func (s *acpShared) setSessionTitle(title string, onlyIfEmpty bool) {
	s.sessionTitleMu.Lock()
	if !onlyIfEmpty || s.sessionTitle == nil {
		v := title
		s.sessionTitle = &v
	}
	s.sessionTitleMu.Unlock()
}

func (s *acpShared) setAuthNotice(msg string) {
	s.authNoticeMu.Lock()
	if s.authNotice == "" {
		s.authNotice = msg
	}
	s.authNoticeMu.Unlock()
}

func (s *acpShared) getAuthNotice() string {
	s.authNoticeMu.Lock()
	defer s.authNoticeMu.Unlock()
	return s.authNotice
}

func (s *acpShared) setBaseDir(dir string) {
	s.baseDirMu.Lock()
	if s.baseDir == "" {
		s.baseDir = dir
	}
	s.baseDirMu.Unlock()
}

func (s *acpShared) getBaseDir() string {
	s.baseDirMu.Lock()
	defer s.baseDirMu.Unlock()
	return s.baseDir
}

func (s *acpShared) setDBPath(path string) {
	s.dbPathMu.Lock()
	if s.dbPath == "" {
		s.dbPath = path
	}
	s.dbPathMu.Unlock()
}

func (s *acpShared) getDBPath() string {
	s.dbPathMu.Lock()
	defer s.dbPathMu.Unlock()
	return s.dbPath
}

func (s *acpShared) agentPath(params json.RawMessage) []string {
	root := s.getAcpSessionID()
	meta, hasMeta := jsonPointer(params, "/_meta/opencode~1child-session")
	if !hasMeta {
		meta, hasMeta = jsonPointer(params, "/update/_meta/opencode~1child-session")
	}
	id, okID := strOf(params, "sessionId")
	if !okID {
		id = root
	}
	s.childrenMu.Lock()
	defer s.childrenMu.Unlock()
	if hasMeta && !isJSONNull(meta) {
		child := ""
		if str, ok := decodeJSONString(meta); ok {
			child = str
		} else if metaObj := decodeJSONObj(meta); metaObj != nil {
			for _, k := range []string{"childSessionId", "sessionId", "id"} {
				if v, ok := getObjString(metaObj, k); ok {
					child = v
					break
				}
			}
		}
		if child != "" && child != root {
			parent := id
			if metaObj := decodeJSONObj(meta); metaObj != nil {
				if p, ok := getObjString(metaObj, "parentSessionId"); ok {
					parent = p
				} else if p, ok := getObjString(metaObj, "parentId"); ok {
					parent = p
				}
			}
			var parentPath []string
			if existing, ok := s.children[parent]; ok {
				parentPath = append([]string(nil), existing...)
			} else if parent != root {
				parentPath = []string{parent}
			}
			parentPath = append(parentPath, child)
			if _, exists := s.children[child]; !exists {
				if sc := s.corePtr.Load(); sc != nil {
					sc.ChildSession(parent, child, parentPath)
				}
				s.children[child] = parentPath
			}
			id = child
		}
	}
	if known, ok := s.children[id]; ok {
		return append([]string(nil), known...)
	}
	if id != root && id != "" {
		return []string{id}
	}
	return nil
}

func (s *acpShared) onUpdate(ctx context.Context, rawLine string, params json.RawMessage) {
	if rawLine == "" {
		rawLine = string(mustMarshalJSON(rpcOutboundNotification{
			JSONRPC: "2.0",
			Method:  "session/update",
			Params:  params,
		}))
	}
	pObj := decodeJSONObj(params)
	var update json.RawMessage
	if pObj != nil {
		update = pObj["update"]
	}
	if !isJSONNull(update) {
		if su, ok := strOf(update, "sessionUpdate"); ok && su == "session_info_update" {
			paramSID, hasParamSID := strOf(params, "sessionId")
			rootSID := s.getAcpSessionID()
			if !hasParamSID || rootSID == "" || rootSID == paramSID {
				if title, okT := strOf(update, "title"); okT {
					if trimmed := strings.TrimSpace(title); trimmed != "" {
						s.setSessionTitle(trimmed, false)
					}
				}
			}
		}
	}
	if s.turn.IsReplaying() {
		return
	}
	sc := s.corePtr.Load()
	if sc == nil || isJSONNull(update) {
		return
	}
	path := s.agentPath(params)
	updateKind, _ := strOf(update, "sessionUpdate")
	var childEvents []core.EventKind
	if s.flavor == FlavorAntigravity && len(path) == 0 && (updateKind == "tool_call" || updateKind == "tool_call_update") {
		if toolID, ok := strOf(update, "toolCallId"); ok {
			title, _ := strOf(update, "title")
			kind, _ := strOf(update, "kind")
			status, _ := strOf(update, "status")
			uObj := decodeJSONObj(update)
			var rawInput json.RawMessage
			if uObj != nil {
				rawInput = uObj["rawInput"]
			}
			s.backgroundMu.Lock()
			s.background.OnToolUpdate(toolID, title, kind, rawInput, status)
			s.backgroundMu.Unlock()

			parentID := s.getAcpSessionID()
			s.childActivityMu.Lock()
			matched, mapped := s.childActivity.OnToolUpdate(parentID, update)
			s.childActivityMu.Unlock()
			if matched {
				s.hasChildActivity.Store(true)
				childEvents = mapped
			}
		}
	}

	frameType := "session/update/" + updateKind
	frame := sc.RecordRaw(frameType, path, rawLine, params)
	s.projectorMu.Lock()
	events := s.projector.Update(update)
	s.projectorMu.Unlock()
	for _, kind := range events {
		frame.Emit(path, kind)
	}
	for _, kind := range childEvents {
		frame.Emit(path, kind)
	}
	frame.Close()

	var detachedAbort *bool
	if s.flavor == FlavorAntigravity && len(path) == 0 && updateKind == "usage_update" {
		s.backgroundMu.Lock()
		hasOpen := s.background.HasOpen()
		s.backgroundMu.Unlock()
		if !hasOpen {
			outcome := s.turn.OnUsageUpdate()
			if outcome.Kind == UsageFinishDetached {
				aw := outcome.AbortWanted
				detachedAbort = &aw
			}
		}
	}
	if detachedAbort != nil {
		s.backgroundMu.Lock()
		s.background.Clear()
		s.backgroundMu.Unlock()
		var reason core.StopReason
		var errMsg *string
		if *detachedAbort {
			s.turnStartStepMu.Lock()
			s.turnStartStepIdx = nil
			s.turnStartStepMu.Unlock()
			reason = core.StopAborted
		} else {
			reason, errMsg = s.checkSilentError(ctx, core.StopCompleted, nil, true)
		}
		s.turnFinished(reason, errMsg)
	}
}

func (s *acpShared) autoAllow(toolKind string) bool {
	s.permissionModeMu.Lock()
	mode := s.permissionMode
	s.permissionModeMu.Unlock()
	switch s.flavor {
	case FlavorAntigravity:
		return clientAutoAllow(mode, toolKind)
	default:
		switch mode.Effective() {
		case core.PermissionBypass:
			return true
		case core.PermissionAcceptEdits:
			return toolKind == "edit" || toolKind == "delete" || toolKind == "move"
		default:
			return false
		}
	}
}

func (s *acpShared) onPermission(request json.RawMessage, responder *permissionResponder) {
	sc := s.corePtr.Load()
	if sc == nil {
		_ = responder.respond(cancelledPermissionResponse())
		return
	}
	reqObj := decodeJSONObj(request)
	toolCall := json.RawMessage("null")
	optionsVal := json.RawMessage("null")
	if reqObj != nil {
		if tc, ok := reqObj["toolCall"]; ok {
			toolCall = tc
		}
		if o, ok := reqObj["options"]; ok {
			optionsVal = o
		}
	}
	path := s.agentPath(request)

	// `interaction_*` questions are routed to the dedicated interaction channel
	// and MUST NEVER be auto-approved, even under PermissionBypass.
	if s.flavor == FlavorAntigravity && isInteractionRequest(toolCall) {
		question, options, allowCustom := parseInteraction(toolCall, optionsVal)
		seq := s.nextPermission.Add(1)
		requestID := fmt.Sprintf("int-%d", seq)
		s.pendingInteractions.Insert(requestID, &pendingInteraction{
			responder:   responder,
			options:     options,
			allowCustom: allowCustom,
		})
		sc.Emit(path, core.EventKind{
			Type:         core.EventInteractionRequested,
			RequestID:    requestID,
			QuestionText: question,
			Options:      options,
			AllowCustom:  allowCustom,
			MultiSelect:  false,
		})
		return
	}

	options := OptionSetFromJSON(optionsVal)
	s.projectorMu.Lock()
	toolEvents := s.projector.PermissionTool(toolCall)
	s.projectorMu.Unlock()
	for _, kind := range toolEvents {
		sc.Emit(path, kind)
	}
	toolKind, _ := strOf(toolCall, "kind")
	if s.autoAllow(toolKind) {
		if picked, err := options.Pick(core.AllowOnce()); err == nil && picked != nil {
			_ = responder.respond(selectedPermissionResponse(*picked, nil))
			return
		}
	}

	seq := s.nextPermission.Add(1)
	requestID := fmt.Sprintf("perm-%d", seq)
	summary, okTitle := strOf(toolCall, "title")
	if !okTitle || summary == "" {
		summary = "tool"
	}
	tcObj := decodeJSONObj(toolCall)
	var input json.RawMessage
	if tcObj != nil && !isEmptyInput(tcObj["rawInput"]) {
		switch s.flavor {
		case FlavorAntigravity:
			input = normalizeToolInput(tcObj["rawInput"], toolKind)
		default:
			input = cloneRaw(tcObj["rawInput"])
		}
	} else {
		switch s.flavor {
		case FlavorAntigravity:
			input = normalizeToolInput(toolCall, toolKind)
		default:
			input = cloneRaw(toolCall)
		}
	}

	if s.flavor == FlavorAntigravity {
		warnings := extractSecurityWarnings(optionsVal)
		if len(warnings) > 0 {
			if pairs, ok := decodeOrderedJSONObj(input); ok {
				pairs = append(pairs, orderedKV{Key: "_securityWarnings", Val: mustMarshalJSON(warnings)})
				input = encodeOrderedJSONObj(pairs)
			}
			summary = fmt.Sprintf("%s [warning: %s]", summary, strings.Join(warnings, "; "))
		}
	}

	s.pending.Insert(requestID, &pendingPermission{
		responder: responder,
		options:   options,
	})
	toolLabel := toolKind
	if toolLabel == "" {
		toolLabel = "tool"
	}
	sc.Emit(path, core.EventKind{
		Type:      core.EventPermissionRequested,
		RequestID: requestID,
		Tool:      toolLabel,
		Input:     input,
		Summary:   summary,
	})
}

func (s *acpShared) cancelPending() {
	sc := s.corePtr.Load()
	for requestID, entry := range s.pending.DrainAll() {
		_ = entry.responder.respond(cancelledPermissionResponse())
		if sc != nil {
			msg := "cancelled"
			dec := core.Deny(&msg)
			sc.EmitRoot(core.EventKind{
				Type:               core.EventPermissionResolved,
				RequestID:          requestID,
				PermissionDecision: &dec,
			})
		}
	}
	for requestID, entry := range s.pendingInteractions.DrainAll() {
		_ = entry.responder.respond(cancelledPermissionResponse())
		if sc != nil {
			dec := core.InteractionDecision{Kind: core.InteractionCancel}
			sc.EmitRoot(core.EventKind{
				Type:                core.EventInteractionResolved,
				RequestID:           requestID,
				InteractionDecision: &dec,
			})
		}
	}
}

func (s *acpShared) checkSilentError(ctx context.Context, reason core.StopReason, errMsg *string, consume bool) (core.StopReason, *string) {
	if s.flavor != FlavorAntigravity {
		return reason, errMsg
	}
	s.turnStartStepMu.Lock()
	var startIdx *int64
	if consume {
		startIdx = s.turnStartStepIdx
		s.turnStartStepIdx = nil
	} else if s.turnStartStepIdx != nil {
		v := *s.turnStartStepIdx
		startIdx = &v
	}
	s.turnStartStepMu.Unlock()

	dbPath := s.getDBPath()
	if dbPath == "" || startIdx == nil {
		return reason, errMsg
	}
	silent := DetectSilentError(ctx, dbPath, *startIdx)
	if silent != nil {
		if !consume {
			s.turnStartStepMu.Lock()
			s.turnStartStepIdx = nil
			s.turnStartStepMu.Unlock()
		}
		if silent.InvalidThinkingSignature {
			if sc := s.corePtr.Load(); sc != nil {
				sc.MarkUnresumable()
			}
		}
		msg := silent.Message
		return core.StopError, &msg
	}
	return reason, errMsg
}

func (s *acpShared) swarmSnapshot() *core.SwarmSnapshot {
	if s.flavor != FlavorAntigravity {
		return nil
	}
	s.swarmReaderMu.Lock()
	defer s.swarmReaderMu.Unlock()
	if s.swarmReader == nil {
		return nil
	}
	if !s.hasChildActivity.Load() {
		if !s.swarmReader.HasSwarmFile() {
			return nil
		}
		s.hasChildActivity.Store(true)
	}
	return s.swarmReader.PollSnapshot()
}

func (s *acpShared) readChildTranscript(conversationID string, limit int) []core.ChildTranscriptStep {
	if s.flavor != FlavorAntigravity {
		return nil
	}
	base := s.getBaseDir()
	if base == "" {
		return nil
	}
	return ReadChildTranscript(base, conversationID, limit)
}

func (s *acpShared) readSubagent(ctx context.Context, threadID string, _ *string) (core.SubagentSnapshot, error) {
	if s.flavor != FlavorAntigravity {
		return core.SubagentSnapshot{}, core.SubagentSnapshotUnsupported()
	}
	var parentThreadID *string
	if sid := s.getAcpSessionID(); sid != "" {
		parentThreadID = &sid
	}
	lastMessage := func(convID string) (*string, *core.SubagentStatus) {
		steps := s.readChildTranscript(convID, 5)
		var msg *string
		for i := len(steps) - 1; i >= 0; i-- {
			if steps[i].Error != nil {
				v := *steps[i].Error
				msg = &v
				break
			}
			if steps[i].Content != nil {
				v := *steps[i].Content
				msg = &v
				break
			}
		}
		var derived *core.SubagentStatus
		if len(steps) > 0 {
			last := steps[len(steps)-1]
			var st core.SubagentStatus
			if last.Error != nil || last.Kind == "ERROR_MESSAGE" {
				st = core.SubagentErrored
			} else if last.Status != nil && strings.EqualFold(*last.Status, "RUNNING") {
				st = core.SubagentRunning
			} else {
				st = core.SubagentCompleted
			}
			derived = &st
		}
		return msg, derived
	}

	if swarm := s.swarmSnapshot(); swarm != nil {
		for _, m := range swarm.Members {
			if m.Name == threadID || m.ConversationID == threadID {
				var st core.SubagentStatus
				switch m.State {
				case core.SwarmWorking, core.SwarmWaiting:
					st = core.SubagentRunning
				case core.SwarmStopped:
					st = core.SubagentInterrupted
				case core.SwarmKilled:
					st = core.SubagentShutdown
				}
				msg, _ := lastMessage(m.ConversationID)
				name := m.Name
				return core.SubagentSnapshot{
					ParentThreadID: parentThreadID,
					AgentName:      &name,
					Status:         &st,
					Message:        msg,
				}, nil
			}
		}
	}

	if dbPath := s.getDBPath(); dbPath != "" {
		children := ListInvokedSubagents(ctx, dbPath, MaxInvokedChildren)
		for _, child := range children {
			matchConv := child.ConversationID != nil && *child.ConversationID == threadID
			matchRole := child.Role != nil && *child.Role == threadID
			if matchConv || matchRole {
				var msg *string
				var st *core.SubagentStatus
				if child.ConversationID != nil {
					msg, st = lastMessage(*child.ConversationID)
				}
				if st == nil {
					running := core.SubagentRunning
					st = &running
				}
				return core.SubagentSnapshot{
					ParentThreadID: parentThreadID,
					AgentName:      child.Role,
					Status:         st,
					Message:        msg,
				}, nil
			}
		}
	}

	notFound := core.SubagentNotFound
	return core.SubagentSnapshot{
		ParentThreadID: parentThreadID,
		Status:         &notFound,
	}, nil
}

func (s *acpShared) turnFinished(reason core.StopReason, errMsg *string) {
	s.turnStartStepMu.Lock()
	s.turnStartStepIdx = nil
	s.turnStartStepMu.Unlock()
	s.cancelPending()
	s.proc.OnTurnFinished()
	sc := s.corePtr.Load()
	if sc == nil {
		return
	}
	if errMsg != nil {
		sc.EmitRoot(core.EventKind{
			Type:    core.EventError,
			Message: *errMsg,
		})
	}
	sc.EmitRoot(core.EventKind{
		Type:   core.EventTurnFinished,
		Reason: reason,
	})
}

// ---- MCP capability detection & encoding ------------------------------------

// AgentSupportsHttpMcp reports whether an ACP `initialize` result or `agentCapabilities`
// object advertises HTTP MCP support (ACP v2 `session.mcp.http` or ACP v1 `mcpCapabilities.http`).
func AgentSupportsHttpMcp(caps json.RawMessage) bool {
	if isJSONNull(caps) {
		return false
	}
	target := caps
	if obj := decodeJSONObj(caps); obj != nil {
		if nested, ok := obj["agentCapabilities"]; ok && !isJSONNull(nested) {
			target = nested
		}
	}
	if v, ok := jsonPointer(target, "/session/mcp/http"); ok && !isJSONNull(v) {
		if b, isBool := decodeJSONBool(v); !isBool || b {
			return true
		}
	}
	if v, ok := jsonPointer(target, "/mcpCapabilities/http"); ok {
		if b, isBool := decodeJSONBool(v); isBool && b {
			return true
		}
	}
	return false
}

type acpKVWire struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type acpStdioV1Wire struct {
	Name    string      `json:"name"`
	Command string      `json:"command"`
	Args    []string    `json:"args"`
	Env     []acpKVWire `json:"env"`
}

type acpStdioV2Wire struct {
	Type    string      `json:"type"`
	Name    string      `json:"name"`
	Command string      `json:"command"`
	Args    []string    `json:"args"`
	Env     []acpKVWire `json:"env"`
}

type acpSkillsMetaWire struct {
	Scheme string `json:"scheme"`
}

type acpHTTPWire struct {
	Type    string      `json:"type"`
	Name    string      `json:"name"`
	URL     string      `json:"url"`
	Headers []acpKVWire `json:"headers"`
	Meta    jsonObj     `json:"_meta,omitempty"`
}

func encodeOneAcpMcpServer(flavor AcpFlavor, srv core.McpServer) (json.RawMessage, error) {
	isHTTP := srv.Kind == core.McpServerHttp || (srv.Kind == 0 && srv.URL != "")
	if !isHTTP {
		if strings.TrimSpace(srv.Name) == "" || strings.TrimSpace(srv.Command) == "" {
			return nil, core.ProtocolError("ACP stdio MCP server requires non-empty name and command")
		}
		args := srv.Args
		if args == nil {
			args = []string{}
		}
		envEntries := make([]acpKVWire, 0, len(srv.Env))
		for _, kv := range srv.Env {
			envEntries = append(envEntries, acpKVWire{Name: kv.Key, Value: kv.Value})
		}
		if flavor == FlavorAntigravity {
			return mustMarshalJSON(acpStdioV2Wire{
				Type:    "stdio",
				Name:    srv.Name,
				Command: srv.Command,
				Args:    args,
				Env:     envEntries,
			}), nil
		}
		return mustMarshalJSON(acpStdioV1Wire{
			Name:    srv.Name,
			Command: srv.Command,
			Args:    args,
			Env:     envEntries,
		}), nil
	}

	if strings.TrimSpace(srv.Name) == "" || strings.TrimSpace(srv.URL) == "" {
		return nil, core.ProtocolError("ACP HTTP MCP server requires non-empty name and url")
	}
	headerEntries := make([]acpKVWire, 0, len(srv.Headers))
	isStateless := false
	for _, kv := range srv.Headers {
		headerEntries = append(headerEntries, acpKVWire{Name: kv.Key, Value: kv.Value})
		if strings.EqualFold(kv.Key, mcp.HeaderProtocolVersion) && strings.TrimSpace(kv.Value) == mcp.ProtocolStateless {
			isStateless = true
		}
	}
	var meta jsonObj
	if isStateless {
		meta = jsonObj{
			mcp.MetaProtocolVersion: mustMarshalJSON(mcp.ProtocolStateless),
			mcp.ExtSkills: mustMarshalJSON(acpSkillsMetaWire{
				Scheme: mcp.SkillURIScheme,
			}),
		}
	}
	return mustMarshalJSON(acpHTTPWire{
		Type:    "http",
		Name:    srv.Name,
		URL:     srv.URL,
		Headers: headerEntries,
		Meta:    meta,
	}), nil
}

// EncodeAcpMcpServers encodes OAR McpServer specs into ACP `mcpServers` entries for the given flavor.
func EncodeAcpMcpServers(flavor AcpFlavor, servers []core.McpServer) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(servers))
	for _, srv := range servers {
		encoded, err := encodeOneAcpMcpServer(flavor, srv)
		if err != nil {
			return nil, err
		}
		out = append(out, encoded)
	}
	return out, nil
}

// EncodeAcpMcpServerConfigs encodes OAR McpServer specs into ACP `mcpServers` entries,
// omitting HTTP servers when supportsHttp is false.
func EncodeAcpMcpServerConfigs(servers []core.McpServer, supportsHttp bool) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(servers))
	for _, srv := range servers {
		isHTTP := srv.Kind == core.McpServerHttp || (srv.Kind == 0 && srv.URL != "")
		if isHTTP && !supportsHttp {
			continue
		}
		encoded, err := encodeOneAcpMcpServer(FlavorGeneric, srv)
		if err != nil {
			continue
		}
		out = append(out, encoded)
	}
	return out
}

// ---- JSON-RPC 2.0 connection over LineChild ---------------------------------

func canonicalIDKey(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	if s, ok := decodeJSONString(trimmed); ok {
		return "s:" + s
	}
	return "n:" + string(trimmed)
}

type jsonRPCConn struct {
	child        *core.LineChild
	pendingCalls *core.PendingRPCCalls[string, rpcReply]

	cbMu           sync.Mutex
	asyncCallbacks map[string]func(rpcReply)
}

func newJSONRPCConn(child *core.LineChild) *jsonRPCConn {
	return &jsonRPCConn{
		child:          child,
		pendingCalls:   core.NewPendingRPCCalls[string, rpcReply](),
		asyncCallbacks: make(map[string]func(rpcReply)),
	}
}

func (c *jsonRPCConn) sendNotification(method string, params json.RawMessage) error {
	return c.child.WriteJSON(rpcOutboundNotification{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
}

func (c *jsonRPCConn) sendResponse(id json.RawMessage, result json.RawMessage, errObj *rpcError) error {
	return c.child.WriteJSON(rpcOutboundResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
		Error:   errObj,
	})
}

func (c *jsonRPCConn) sendRequest(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *rpcError, error) {
	id := c.pendingCalls.NextSeq()
	key := "n:" + strconv.FormatUint(id, 10)
	ch, cleanup := c.pendingCalls.Register(key)
	defer cleanup()

	if err := c.child.WriteJSON(rpcOutboundRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}); err != nil {
		return nil, nil, err
	}

	select {
	case rep := <-ch:
		if rep.ioErr != nil {
			return nil, nil, rep.ioErr
		}
		if rep.err != nil {
			return nil, rep.err, nil
		}
		return rep.result, nil, nil
	case <-ctx.Done():
		return nil, nil, core.IoError(ctx.Err().Error())
	}
}

func (c *jsonRPCConn) sendRequestAsync(method string, params json.RawMessage, onResult func(rpcReply)) error {
	id := c.pendingCalls.NextSeq()
	key := "n:" + strconv.FormatUint(id, 10)
	c.cbMu.Lock()
	c.asyncCallbacks[key] = onResult
	c.cbMu.Unlock()

	if err := c.child.WriteJSON(rpcOutboundRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}); err != nil {
		c.cbMu.Lock()
		delete(c.asyncCallbacks, key)
		c.cbMu.Unlock()
		return err
	}
	return nil
}

func (c *jsonRPCConn) dispatchLine(ctx context.Context, shared *acpShared, line string) {
	var env rpcEnvelope
	if err := json.Unmarshal([]byte(line), &env); err != nil {
		slog.Warn("acp: ignoring non-JSON-RPC line", "runtime_id", shared.runtimeID, "line_len", len(line))
		return
	}
	hasID := !isJSONNull(env.ID)
	if env.Method != "" {
		if !hasID {
			if env.Method == "session/update" {
				shared.onUpdate(ctx, line, env.Params)
			}
			return
		}
		// Server-to-client request.
		if env.Method == "session/request_permission" {
			resp := &permissionResponder{conn: c, id: cloneRaw(env.ID)}
			shared.onPermission(env.Params, resp)
			return
		}
		_ = c.sendResponse(env.ID, nil, &rpcError{
			Code:    -32601,
			Message: fmt.Sprintf("method not found: %s", env.Method),
		})
		return
	}
	if !hasID {
		return
	}
	key := canonicalIDKey(env.ID)
	rep := rpcReply{
		result: env.Result,
		err:    env.Error,
	}
	c.cbMu.Lock()
	cb, ok := c.asyncCallbacks[key]
	if ok {
		delete(c.asyncCallbacks, key)
	}
	c.cbMu.Unlock()
	if ok {
		cb(rep)
		return
	}
	c.pendingCalls.Resolve(key, rep)
}

func (c *jsonRPCConn) failPending(err error) {
	c.pendingCalls.ResolveAllWith(func(_ string) rpcReply {
		return rpcReply{ioErr: err}
	})
	c.cbMu.Lock()
	clear(c.asyncCallbacks)
	c.cbMu.Unlock()
}

// ---- ACP handshake, config, and prompt dispatch -----------------------------

type acpSystemPromptBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type acpSystemPromptWire struct {
	Mode    string                 `json:"mode"`
	Content []acpSystemPromptBlock `json:"content"`
}

type acpNewSessionParams struct {
	Cwd          string               `json:"cwd"`
	McpServers   []json.RawMessage    `json:"mcpServers"`
	SystemPrompt *acpSystemPromptWire `json:"systemPrompt,omitempty"`
	Meta         jsonObj              `json:"_meta,omitempty"`
}

type acpResumeOrLoadParams struct {
	SessionID    string               `json:"sessionId"`
	Cwd          string               `json:"cwd"`
	McpServers   []json.RawMessage    `json:"mcpServers"`
	SystemPrompt *acpSystemPromptWire `json:"systemPrompt,omitempty"`
	Meta         jsonObj              `json:"_meta,omitempty"`
}

type acpGenericInitParams struct {
	ProtocolVersion    int               `json:"protocolVersion"`
	ClientCapabilities agyInitClientCaps `json:"clientCapabilities"`
	ClientInfo         acpClientInfo     `json:"clientInfo"`
}

func sendSetConfigOption(ctx context.Context, conn *jsonRPCConn, sessionID, configID, value string) (json.RawMessage, *rpcError, error) {
	params := mustMarshalJSON(struct {
		SessionID string `json:"sessionId"`
		ConfigID  string `json:"configId"`
		Value     string `json:"value"`
	}{
		SessionID: sessionID,
		ConfigID:  configID,
		Value:     value,
	})
	return conn.sendRequest(ctx, "session/set_config_option", params)
}

func sendSetMode(ctx context.Context, conn *jsonRPCConn, sessionID, modeID string) (*rpcError, error) {
	params := mustMarshalJSON(struct {
		SessionID string `json:"sessionId"`
		ModeID    string `json:"modeId"`
	}{
		SessionID: sessionID,
		ModeID:    modeID,
	})
	_, rErr, ioErr := conn.sendRequest(ctx, "session/set_mode", params)
	return rErr, ioErr
}

func sendSetModel(ctx context.Context, conn *jsonRPCConn, sessionID, modelID string) (*rpcError, error) {
	params := mustMarshalJSON(struct {
		SessionID string `json:"sessionId"`
		ModelID   string `json:"modelId"`
	}{
		SessionID: sessionID,
		ModelID:   modelID,
	})
	_, rErr, ioErr := conn.sendRequest(ctx, "session/set_model", params)
	return rErr, ioErr
}

func applyWireMode(ctx context.Context, conn *jsonRPCConn, sessionID string, modes []string, modeOption json.RawMessage, hasModeOption bool, wireMode string) error {
	if slices.Contains(modes, wireMode) {
		rErr, ioErr := sendSetMode(ctx, conn, sessionID, wireMode)
		if ioErr != nil {
			return core.UnsupportedError("permission_mode", ioErr.Error())
		}
		if rErr != nil {
			return core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
		}
		return nil
	}
	if hasModeOption {
		if configID, ok := strOf(modeOption, "id"); ok {
			_, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, wireMode)
			if ioErr != nil {
				return core.UnsupportedError("permission_mode", ioErr.Error())
			}
			if rErr != nil {
				return core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
			}
			return nil
		}
	}
	rErr, ioErr := sendSetMode(ctx, conn, sessionID, wireMode)
	if ioErr != nil {
		return core.UnsupportedError("permission_mode", ioErr.Error())
	}
	if rErr != nil {
		return core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
	}
	return nil
}

func handshake(ctx context.Context, conn *jsonRPCConn, shared *acpShared, opts *core.SessionOptions, probeModels bool) (*openedSession, error) {
	name := shared.runtimeID
	var initReply json.RawMessage
	switch shared.flavor {
	case FlavorAntigravity:
		res, rErr, ioErr := conn.sendRequest(ctx, "initialize", antigravityInitializeParams())
		if ioErr != nil {
			return nil, core.ProtocolError(fmt.Sprintf("initialize: %v", ioErr))
		}
		if rErr != nil {
			return nil, core.ProtocolError(acpError("initialize", rErr))
		}
		initReply = res
	default:
		params := mustMarshalJSON(acpGenericInitParams{
			ProtocolVersion: 1,
			ClientCapabilities: agyInitClientCaps{
				FS: agyInitFS{
					ReadTextFile:  false,
					WriteTextFile: false,
				},
				Terminal: false,
			},
			ClientInfo: acpClientInfo{
				Name:    "vibevalley",
				Title:   "VibeValley",
				Version: clientVersionStr,
			},
		})
		res, rErr, ioErr := conn.sendRequest(ctx, "initialize", params)
		if ioErr != nil {
			return nil, core.ProtocolError(fmt.Sprintf("initialize: %v", ioErr))
		}
		if rErr != nil {
			return nil, core.ProtocolError(acpError("initialize", rErr))
		}
		initReply = res
	}

	authError := func(contextStr string, rErr *rpcError) error {
		var methods []string
		if obj := decodeJSONObj(initReply); obj != nil {
			for _, m := range decodeJSONArray(obj["authMethods"]) {
				if n, ok := strOf(m, "name"); ok {
					methods = append(methods, n)
				} else if id, ok := strOf(m, "id"); ok {
					methods = append(methods, id)
				}
			}
		}
		hint := "Log in with the agent's own CLI first."
		if shared.flavor == FlavorAntigravity {
			hint = "Run `agy acp --login` first."
		}
		return core.NotAvailableError(fmt.Sprintf(
			"%s needs a login before it can open a session (%s): %s (methods: %s). %s",
			name, contextStr, rErr.Message, strings.Join(methods, ", "), hint,
		))
	}

	if shared.flavor == FlavorAntigravity {
		if methodID, ok := pickAntigravityAuthMethod(initReply, opts.Env, opts.BaseEnv, opts.HasBaseEnv); ok {
			authParams := mustMarshalJSON(struct {
				MethodID string `json:"methodId"`
			}{MethodID: methodID})
			_, rErr, ioErr := conn.sendRequest(ctx, "authenticate", authParams)
			if ioErr != nil {
				return nil, core.NotAvailableError(fmt.Sprintf("authenticate: %v", ioErr))
			}
			if rErr != nil {
				if isAuthRequired(shared.flavor, rErr) {
					return nil, authError("authenticate", rErr)
				}
				return nil, core.NotAvailableError(acpError("authenticate", rErr))
			}
		}
	}

	capabilities := json.RawMessage("null")
	if initObj := decodeJSONObj(initReply); initObj != nil {
		if c, ok := initObj["agentCapabilities"]; ok {
			capabilities = c
		}
	}
	sessionCapability := func(key string) bool {
		v, ok := jsonPointer(capabilities, "/sessionCapabilities/"+key)
		return ok && !isJSONNull(v)
	}
	imageInput := false
	if imgRaw, ok := jsonPointer(capabilities, "/promptCapabilities/image"); ok {
		if b, isBool := decodeJSONBool(imgRaw); isBool && b {
			imageInput = true
		}
	}

	var meta jsonObj
	var systemPrompt *acpSystemPromptWire
	switch shared.flavor {
	case FlavorAntigravity:
		if opts.AppendSystemPrompt != nil && *opts.AppendSystemPrompt != "" {
			extra := *opts.AppendSystemPrompt
			if agyMeta, ok := buildAntigravitySessionMeta(initReply, &extra); ok {
				meta = agyMeta
			} else if sessionCapability("systemPrompt") {
				systemPrompt = &acpSystemPromptWire{
					Mode:    "append",
					Content: []acpSystemPromptBlock{{Type: "text", Text: extra}},
				}
			} else {
				return nil, core.UnsupportedError("append_system_prompt", fmt.Sprintf("%s does not advertise `_meta.antigravity.systemPrompt.append`", name))
			}
		}
	default:
		var mode string
		var text string
		hasText := false
		switch {
		case opts.SystemPrompt != nil && opts.AppendSystemPrompt != nil:
			mode = "override"
			text = *opts.SystemPrompt + "\n\n" + *opts.AppendSystemPrompt
			hasText = true
		case opts.SystemPrompt != nil:
			mode = "override"
			text = *opts.SystemPrompt
			hasText = true
		case opts.AppendSystemPrompt != nil:
			mode = "append"
			text = *opts.AppendSystemPrompt
			hasText = true
		}
		if hasText {
			if sessionCapability("systemPrompt") {
				systemPrompt = &acpSystemPromptWire{
					Mode:    mode,
					Content: []acpSystemPromptBlock{{Type: "text", Text: text}},
				}
			} else if name != "grok" && name != "acp:opencode" && name != "opencode" {
				optName := "append_system_prompt"
				if opts.SystemPrompt != nil {
					optName = "system_prompt"
				}
				return nil, core.UnsupportedError(optName, fmt.Sprintf("%s does not accept a system prompt over ACP", name))
			}
		}
		if systemPrompt == nil {
			if opts.SystemPrompt != nil {
				if meta == nil {
					meta = make(jsonObj)
				}
				meta["systemPrompt"] = mustMarshalJSON(*opts.SystemPrompt)
			}
			if opts.AppendSystemPrompt != nil {
				if meta == nil {
					meta = make(jsonObj)
				}
				meta["appendSystemPrompt"] = mustMarshalJSON(*opts.AppendSystemPrompt)
			}
		}
	}

	mcpServers, err := EncodeAcpMcpServers(shared.flavor, opts.McpServers)
	if err != nil {
		return nil, err
	}

	openError := func(contextStr string, rErr *rpcError, ioErr error) error {
		if ioErr != nil {
			return core.ProtocolError(fmt.Sprintf("%s: %v", contextStr, ioErr))
		}
		if isAuthRequired(shared.flavor, rErr) {
			return authError(contextStr, rErr)
		}
		if opts.Resume != nil {
			return core.RejectedError("session_not_found: " + acpError(contextStr, rErr))
		}
		return core.ProtocolError(acpError(contextStr, rErr))
	}

	var sessionID string
	var sessionReply json.RawMessage
	switch {
	case opts.Resume == nil:
		params := mustMarshalJSON(acpNewSessionParams{
			Cwd:          opts.Cwd,
			McpServers:   mcpServers,
			SystemPrompt: systemPrompt,
			Meta:         meta,
		})
		res, rErr, ioErr := conn.sendRequest(ctx, "session/new", params)
		if ioErr != nil || rErr != nil {
			return nil, openError("session/new", rErr, ioErr)
		}
		sid, ok := strOf(res, "sessionId")
		if !ok || sid == "" {
			return nil, core.ProtocolError("session/new returned no sessionId")
		}
		sessionID = sid
		sessionReply = res

	case sessionCapability("resume"):
		resumeID := *opts.Resume
		params := mustMarshalJSON(acpResumeOrLoadParams{
			SessionID:    resumeID,
			Cwd:          opts.Cwd,
			McpServers:   mcpServers,
			SystemPrompt: systemPrompt,
			Meta:         meta,
		})
		res, rErr, ioErr := conn.sendRequest(ctx, "session/resume", params)
		if ioErr != nil || rErr != nil {
			return nil, openError("session/resume", rErr, ioErr)
		}
		sessionID = resumeID
		sessionReply = res

	default:
		loadCap := false
		if cObj := decodeJSONObj(capabilities); cObj != nil {
			if b, ok := decodeJSONBool(cObj["loadSession"]); ok && b {
				loadCap = true
			}
		}
		if !loadCap && !sessionCapability("load") {
			return nil, core.UnsupportedError("resume", fmt.Sprintf("%s can neither resume nor load a session", name))
		}
		resumeID := *opts.Resume
		params := mustMarshalJSON(acpResumeOrLoadParams{
			SessionID:    resumeID,
			Cwd:          opts.Cwd,
			McpServers:   mcpServers,
			SystemPrompt: systemPrompt,
			Meta:         meta,
		})
		replayGuard := shared.turn.EnterReplay()
		res, rErr, ioErr := conn.sendRequest(ctx, "session/load", params)
		replayGuard.Close()
		if ioErr != nil || rErr != nil {
			return nil, openError("session/load", rErr, ioErr)
		}
		sessionID = resumeID
		sessionReply = res
	}

	configOptions, _ := sessionConfigOptions(sessionReply)

	// `ListModels()` on Antigravity probes each advertised model once in the
	// throwaway session so each ModelInfo carries its `thought_level` options.
	var probedModels []core.ModelInfo
	hasProbed := false
	if probeModels && shared.flavor == FlavorAntigravity {
		models := ModelsOf(sessionReply)
		modelConfigID := ""
		if opt, ok := configOptionIn(configOptions, "model"); ok {
			modelConfigID, _ = strOf(opt, "id")
		}
		initialModel, hasInitial := currentModel(sessionReply)
		if modelConfigID != "" {
			for i := range models {
				if hasInitial && initialModel == models[i].ID {
					levels, defEffort := ExtractEffortConfig(configOptions)
					models[i].EffortLevels = levels
					models[i].DefaultEffort = defEffort
					continue
				}
				res, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, modelConfigID, models[i].ID)
				if ioErr == nil && rErr == nil {
					if updated, ok := sessionConfigOptions(res); ok {
						levels, defEffort := ExtractEffortConfig(updated)
						models[i].EffortLevels = levels
						models[i].DefaultEffort = defEffort
						configOptions = updated
					}
				}
			}
		}
		probedModels = models
		hasProbed = true
	}

	var modelPtr *string
	if cur, ok := currentModel(sessionReply); ok {
		modelPtr = &cur
	}
	if opts.Model != nil {
		wanted := *opts.Model
		listed := ModelsOf(sessionReply)
		if len(listed) > 0 {
			found := false
			for _, m := range listed {
				if m.ID == wanted {
					found = true
					break
				}
			}
			if !found {
				return nil, core.UnsupportedError("model", fmt.Sprintf("%s does not list model `%s` (see list_models)", name, wanted))
			}
		}
		if opt, ok := configOptionIn(configOptions, "model"); ok {
			if configID, okID := strOf(opt, "id"); okID {
				res, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, wanted)
				if ioErr != nil {
					return nil, core.UnsupportedError("model", ioErr.Error())
				}
				if rErr != nil {
					return nil, core.UnsupportedError("model", acpError("the agent refused the model", rErr))
				}
				if updated, okU := sessionConfigOptions(res); okU {
					configOptions = updated
				}
			}
		} else {
			rErr, ioErr := sendSetModel(ctx, conn, sessionID, wanted)
			if ioErr != nil {
				return nil, core.UnsupportedError("model", ioErr.Error())
			}
			if rErr != nil {
				return nil, core.UnsupportedError("model", acpError("the agent refused the model", rErr))
			}
		}
		w := wanted
		modelPtr = &w
	}

	if opts.Effort != nil {
		wantedEffort := *opts.Effort
		configID := ""
		if opt, ok := configOptionIn(configOptions, "thought_level"); ok {
			configID, _ = strOf(opt, "id")
		} else if opt, ok := configOptionIn(configOptions, "reasoning_effort"); ok {
			configID, _ = strOf(opt, "id")
		}
		if configID == "" {
			if shared.flavor == FlavorAntigravity {
				configID = "thought_level"
			} else {
				configID = "reasoning_effort"
			}
		}
		res, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, wantedEffort)
		if ioErr != nil {
			return nil, core.UnsupportedError("effort", ioErr.Error())
		}
		if rErr != nil {
			return nil, core.UnsupportedError("effort", acpError("the agent refused the reasoning effort", rErr))
		}
		if updated, okU := sessionConfigOptions(res); okU {
			configOptions = updated
		}
	}

	var modes []string
	if availRaw, ok := jsonPointer(sessionReply, "/modes/availableModes"); ok {
		for _, m := range decodeJSONArray(availRaw) {
			if id, okID := strOf(m, "id"); okID {
				modes = append(modes, id)
			}
		}
	}
	modeOption, hasModeOption := configOptionIn(configOptions, "mode")
	var optionModes []string
	if hasModeOption {
		for _, vn := range selectValues(modeOption) {
			optionModes = append(optionModes, vn.value)
		}
	}
	availableModes := modes
	if len(availableModes) == 0 {
		availableModes = optionModes
	}

	effMode := opts.PermissionMode.Effective()
	switch shared.flavor {
	case FlavorAntigravity:
		wireMode, err := wireModeForAntigravity(effMode, availableModes, false)
		if err != nil {
			return nil, core.UnsupportedError("permission_mode", err.Error())
		}
		if wireMode != nil {
			if err := applyWireMode(ctx, conn, sessionID, modes, modeOption, hasModeOption, *wireMode); err != nil {
				return nil, err
			}
		}
	default:
		if effMode != core.PermissionAsk {
			var setErr error
			attempted := false
			if matched, ok := MatchingMode(effMode, modes); ok {
				attempted = true
				rErr, ioErr := sendSetMode(ctx, conn, sessionID, matched)
				if ioErr != nil {
					setErr = core.UnsupportedError("permission_mode", ioErr.Error())
				} else if rErr != nil {
					setErr = core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
				}
			} else if matched, ok := MatchingMode(effMode, optionModes); ok && hasModeOption {
				if configID, okID := strOf(modeOption, "id"); okID {
					attempted = true
					_, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, matched)
					if ioErr != nil {
						setErr = core.UnsupportedError("permission_mode", ioErr.Error())
					} else if rErr != nil {
						setErr = core.UnsupportedError("permission_mode", acpError("the agent refused the mode", rErr))
					}
				}
			}
			if attempted {
				if setErr != nil {
					return nil, setErr
				}
			} else if effMode != core.PermissionAcceptEdits && effMode != core.PermissionBypass {
				known := append(append([]string(nil), modes...), optionModes...)
				return nil, core.UnsupportedError("permission_mode", fmt.Sprintf("%s has no plan mode (its modes: %q)", name, known))
			}
		}
	}

	var title *string
	if t, ok := strOf(sessionReply, "title"); ok {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			title = &trimmed
		}
	}

	return &openedSession{
		sessionID:      sessionID,
		model:          modelPtr,
		title:          title,
		imageInput:     imageInput,
		session:        sessionReply,
		probedModels:   probedModels,
		hasProbed:      hasProbed,
		availableModes: availableModes,
		configOptions:  configOptions,
	}, nil
}

func dispatchPrompt(ctx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, blocks []json.RawMessage) error {
	params := mustMarshalJSON(struct {
		SessionID string            `json:"sessionId"`
		Prompt    []json.RawMessage `json:"prompt"`
	}{
		SessionID: sessionID,
		Prompt:    blocks,
	})
	start := shared.turn.BeginPrompt()
	if shared.flavor == FlavorAntigravity && start.IsFirst {
		var startIdx *int64
		if dbPath := shared.getDBPath(); dbPath != "" {
			if idx, ok := LatestStepIndex(ctx, dbPath); ok {
				startIdx = &idx
			} else if _, err := os.Stat(dbPath); os.IsNotExist(err) {
				negOne := int64(-1)
				startIdx = &negOne
			}
		}
		shared.turnStartStepMu.Lock()
		shared.turnStartStepIdx = startIdx
		shared.turnStartStepMu.Unlock()
	}

	err := conn.sendRequestAsync("session/prompt", params, func(rep rpcReply) {
		if rep.ioErr != nil || rep.err != nil {
			outcome := shared.turn.OnPromptErr()
			if outcome.Kind == PromptErrFinish {
				reason := core.StopError
				var msg *string
				if outcome.AbortWanted {
					reason = core.StopAborted
				} else if rep.err != nil {
					m := acpError("session/prompt", rep.err)
					msg = &m
				} else if rep.ioErr != nil {
					m := fmt.Sprintf("session/prompt: %v", rep.ioErr)
					msg = &m
				}
				shared.turnFinished(reason, msg)
			}
			return
		}
		reply := rep.result
		rawStop, _ := strOf(reply, "stopReason")
		if sc := shared.corePtr.Load(); sc != nil {
			frame := sc.RecordRaw("session/prompt_result", nil, string(reply), reply)
			frame.Close()
		}
		switch shared.flavor {
		case FlavorGeneric:
			outcome := shared.turn.OnPromptOk(false)
			if outcome.Kind == PromptOkFinish {
				reason, errMsg := StopReasonFromReply(reply)
				shared.turnFinished(reason, errMsg)
			}
		case FlavorAntigravity:
			if shared.turn.TryFinishSteeredPrompt() {
				return
			}
			reason, errMsg := StopReasonFromReply(reply)
			shared.backgroundMu.Lock()
			hasOpenBg := shared.background.HasOpen()
			shared.backgroundMu.Unlock()
			checkSilent := rawStop == "end_turn" || rawStop == "refusal"
			if checkSilent {
				reason, errMsg = shared.checkSilentError(ctx, reason, errMsg, !hasOpenBg)
			} else if !hasOpenBg {
				shared.turnStartStepMu.Lock()
				shared.turnStartStepIdx = nil
				shared.turnStartStepMu.Unlock()
			}
			shared.backgroundMu.Lock()
			stillOpenBg := shared.background.HasOpen()
			shared.backgroundMu.Unlock()
			mayDetach := reason == core.StopCompleted && stillOpenBg
			outcome := shared.turn.OnPromptOk(mayDetach)
			if outcome.Kind == PromptOkFinish {
				shared.turnStartStepMu.Lock()
				shared.turnStartStepIdx = nil
				shared.turnStartStepMu.Unlock()
				shared.turnFinished(reason, errMsg)
			}
		}
	})
	if err != nil {
		shared.turn.RollbackPrompt()
		return err
	}
	return nil
}

func applyLiveConfig(ctx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, model, effort *string, permissionMode *core.PermissionMode) error {
	shared.configOptionsMu.Lock()
	configOptions := append([]json.RawMessage(nil), shared.configOptions...)
	shared.configOptionsMu.Unlock()

	if model != nil {
		wanted := *model
		if opt, ok := configOptionIn(configOptions, "model"); ok {
			if configID, okID := strOf(opt, "id"); okID {
				res, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, wanted)
				if ioErr != nil {
					return core.UnsupportedError("model", ioErr.Error())
				}
				if rErr != nil {
					return core.UnsupportedError("model", acpError("the agent refused the model", rErr))
				}
				if updated, okU := sessionConfigOptions(res); okU {
					configOptions = updated
				}
			}
		} else {
			rErr, ioErr := sendSetModel(ctx, conn, sessionID, wanted)
			if ioErr != nil {
				return core.UnsupportedError("model", ioErr.Error())
			}
			if rErr != nil {
				return core.UnsupportedError("model", acpError("the agent refused the model", rErr))
			}
		}
	}

	if effort != nil {
		wantedEffort := *effort
		configID := ""
		if opt, ok := configOptionIn(configOptions, "thought_level"); ok {
			configID, _ = strOf(opt, "id")
		} else if opt, ok := configOptionIn(configOptions, "reasoning_effort"); ok {
			configID, _ = strOf(opt, "id")
		}
		if configID == "" {
			if shared.flavor == FlavorAntigravity {
				configID = "thought_level"
			} else {
				configID = "reasoning_effort"
			}
		}
		res, rErr, ioErr := sendSetConfigOption(ctx, conn, sessionID, configID, wantedEffort)
		if ioErr != nil {
			return core.UnsupportedError("effort", ioErr.Error())
		}
		if rErr != nil {
			return core.UnsupportedError("effort", acpError("the agent refused the reasoning effort", rErr))
		}
		if updated, okU := sessionConfigOptions(res); okU {
			configOptions = updated
		}
	}

	shared.configOptionsMu.Lock()
	shared.configOptions = append([]json.RawMessage(nil), configOptions...)
	shared.configOptionsMu.Unlock()

	if permissionMode != nil {
		wantedMode := permissionMode.Effective()
		shared.permissionModeMu.Lock()
		prevMode := shared.permissionMode
		shared.permissionModeMu.Unlock()

		shared.availableModesMu.Lock()
		available := append([]string(nil), shared.availableModes...)
		shared.availableModesMu.Unlock()

		modeOption, hasModeOption := configOptionIn(configOptions, "mode")
		switch shared.flavor {
		case FlavorAntigravity:
			wireMode, err := wireModeForAntigravity(wantedMode, available, prevMode == core.PermissionPlan)
			if err != nil {
				return core.UnsupportedError("permission_mode", err.Error())
			}
			if wireMode != nil {
				if err := applyWireMode(ctx, conn, sessionID, available, modeOption, hasModeOption, *wireMode); err != nil {
					return err
				}
			}
		default:
			if wantedMode != core.PermissionAsk {
				if matched, ok := MatchingMode(wantedMode, available); ok {
					if err := applyWireMode(ctx, conn, sessionID, available, modeOption, hasModeOption, matched); err != nil {
						return err
					}
				} else if wantedMode == core.PermissionPlan {
					return core.UnsupportedError("permission_mode", fmt.Sprintf("%s has no plan mode (its modes: %q)", shared.runtimeID, available))
				}
			}
		}

		shared.permissionModeMu.Lock()
		shared.permissionMode = wantedMode
		shared.permissionModeMu.Unlock()
	}
	return nil
}

func runConnection(
	shared *acpShared,
	child *core.LineChild,
	incoming <-chan string,
	opts core.SessionOptions,
	probeModels bool,
	ready chan<- openResult,
) {
	connCtx, connCancel := context.WithCancel(context.Background())
	defer connCancel()

	conn := newJSONRPCConn(child)
	readerDone := make(chan struct{})
	shared.tasks.Go("oar.acp_reader", func(_ context.Context) {
		defer close(readerDone)
		for line := range incoming {
			conn.dispatchLine(connCtx, shared, line)
		}
		conn.failPending(core.IoError(fmt.Sprintf("%s closed the connection", shared.runtimeID)))
	})

	var connErr error
	opened, err := handshake(connCtx, conn, shared, &opts, probeModels)
	if err != nil {
		select {
		case ready <- openResult{err: err}:
		default:
		}
	} else {
		sessionID := opened.sessionID
		shared.setAcpSessionID(sessionID)
		if opened.title != nil {
			shared.setSessionTitle(*opened.title, true)
		}
		shared.availableModesMu.Lock()
		shared.availableModes = append([]string(nil), opened.availableModes...)
		shared.availableModesMu.Unlock()
		shared.configOptionsMu.Lock()
		shared.configOptions = append([]json.RawMessage(nil), opened.configOptions...)
		shared.configOptionsMu.Unlock()
		shared.imageInput.Store(opened.imageInput)

		select {
		case ready <- openResult{opened: opened}:
		case <-readerDone:
		}

	serveLoop:
		for {
			select {
			case <-readerDone:
				break serveLoop
			case cmd := <-shared.commands:
				switch cmd.kind {
				case cmdPrompt:
					if err := dispatchPrompt(connCtx, conn, shared, sessionID, cmd.blocks); err != nil {
						connErr = err
						break serveLoop
					}
				case cmdSteer:
					switch shared.flavor {
					case FlavorAntigravity:
						if err := dispatchPrompt(connCtx, conn, shared, sessionID, cmd.blocks); err != nil {
							connErr = err
							break serveLoop
						}
					default:
						params := mustMarshalJSON(struct {
							SessionID string            `json:"sessionId"`
							Prompt    []json.RawMessage `json:"prompt"`
						}{
							SessionID: sessionID,
							Prompt:    cmd.blocks,
						})
						if err := conn.sendNotification("session/steer", params); err != nil {
							connErr = err
							break serveLoop
						}
					}
				case cmdSetConfig:
					cfgCtx, cfgCancel := context.WithTimeout(connCtx, configTimeout)
					outcome := applyLiveConfig(cfgCtx, conn, shared, sessionID, cmd.model, cmd.effort, cmd.permissionMode)
					cfgCancel()
					if cmd.reply != nil {
						select {
						case cmd.reply <- outcome:
						default:
						}
					}
				case cmdCancel:
					shared.cancelPending()
					shared.backgroundMu.Lock()
					shared.background.Clear()
					shared.backgroundMu.Unlock()
					cancelOutcome := shared.turn.OnCancel()
					cancelParams := mustMarshalJSON(struct {
						SessionID string `json:"sessionId"`
					}{SessionID: sessionID})
					if err := conn.sendNotification("session/cancel", cancelParams); err != nil {
						connErr = err
						break serveLoop
					}
					if cancelOutcome == CancelFinishAborted {
						shared.turnFinished(core.StopAborted, nil)
					}
				case cmdShutdown:
					break serveLoop
				}
			}
		}
	}

	shared.markConnClosed()
	childErr := shared.proc.StderrText()
	message := fmt.Sprintf("%s closed the connection", shared.runtimeID)
	if connErr != nil {
		message = fmt.Sprintf("%s connection failed: %v", shared.runtimeID, connErr)
	}
	core.AppendStderr(&message, childErr)
	if authMsg := shared.getAuthNotice(); authMsg != "" {
		select {
		case ready <- openResult{err: core.NotAvailableError(authMsg)}:
		default:
		}
	} else {
		select {
		case ready <- openResult{err: core.ProtocolError(message)}:
		default:
		}
	}
	killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
	shared.proc.KillChild(killCtx)
	killCancel()
	<-readerDone
	shared.proc.FinishExit(shared.corePtr.Load(), message)
}
