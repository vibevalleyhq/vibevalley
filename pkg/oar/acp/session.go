package acp

import (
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

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

const (
	openTimeout   = 120 * time.Second
	configTimeout = 30 * time.Second
)

type pendingPermission struct {
	responder *permissionResponder
	options   OptionSet
}

type pendingInteraction struct {
	responder   *permissionResponder
	options     []core.InteractionOption
	allowCustom bool
	prompt      core.UserQuestionPrompt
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
	sessionID       string
	model           *string
	title           *string
	imageInput      bool
	session         json.RawMessage
	probedModels    []core.ModelInfo
	hasProbed       bool
	availableModes  []string
	configOptions   []json.RawMessage
	steerSupported  *bool
	attributionTier core.AttributionTier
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

	permissionModeMu   sync.Mutex
	permissionMode     core.PermissionMode
	inheritPermissions bool
	hostQuestions      bool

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

	opencodeV2Steer atomic.Bool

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
				for _, pk := range []string{"parentSessionId", "parentID", "parentId"} {
					if p, ok := getObjString(metaObj, pk); ok && p != "" {
						parent = p
						break
					}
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
		childPath := []string{id}
		if root != "" {
			s.children[id] = childPath
			if sc := s.corePtr.Load(); sc != nil {
				sc.ChildSession(root, id, childPath)
			}
		}
		return childPath
	}
	return nil
}

func (s *acpShared) onUpdate(ctx context.Context, rawLine string, params json.RawMessage) {
	if rawLine == "" {
		rawLine = string(mustMarshalJSON(core.JSONRPCNotification{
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
	s.linkOpencodeSpawnedChild(update)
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

	// `interaction_*` questions are routed to the dedicated question channel
	// and MUST NEVER be auto-approved, even under PermissionBypass.
	if s.flavor == FlavorAntigravity && isInteractionRequest(toolCall) {
		if !s.hostQuestions {
			_ = responder.respond(cancelledPermissionResponse())
			return
		}
		question, options, allowCustom := parseInteraction(toolCall, optionsVal)
		seq := s.nextPermission.Add(1)
		requestID := fmt.Sprintf("int-%d", seq)
		qOpts := make([]core.UserQuestionOption, 0, len(options))
		for _, o := range options {
			qOpts = append(qOpts, core.UserQuestionOption{
				ID:          o.ID,
				Label:       o.Label,
				Description: o.Description,
			})
		}
		prompt := core.UserQuestionPrompt{
			RequestID: requestID,
			Questions: []core.UserQuestionItem{{
				ID:         "q0",
				Question:   question,
				Options:    qOpts,
				AllowOther: allowCustom,
			}},
		}
		s.pendingInteractions.Insert(requestID, &pendingInteraction{
			responder:   responder,
			options:     options,
			allowCustom: allowCustom,
			prompt:      core.CloneQuestionPrompt(prompt),
		})
		sc.Emit(path, core.NewQuestionRequestedEvent(prompt))
		return
	}

	options := OptionSetFromJSON(optionsVal)
	s.projectorMu.Lock()
	toolEvents := s.projector.PermissionTool(toolCall)
	s.projectorMu.Unlock()
	for _, kind := range toolEvents {
		sc.Emit(path, kind)
	}
	if s.inheritPermissions {
		if picked, err := options.Pick(core.Deny(nil)); err == nil && picked != nil {
			_ = responder.respond(selectedPermissionResponse(*picked, nil))
		} else {
			_ = responder.respond(cancelledPermissionResponse())
		}
		return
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
		for _, step := range slices.Backward(steps) {
			if step.Error != nil {
				v := *step.Error
				msg = &v
				break
			}
			if step.Content != nil {
				v := *step.Content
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

func acpError(contextStr string, err *core.JSONRPCError) string {
	return err.Format(contextStr)
}

func isAuthRequired(flavor AcpFlavor, err *core.JSONRPCError) bool {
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
	err    *core.JSONRPCError
	ioErr  error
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
		if strings.EqualFold(kv.Key, mcp.HeaderProtocolVersion) {
			if strings.TrimSpace(kv.Value) == mcp.ProtocolStateless {
				isStateless = true
			}
			// Standard ACP v1 MCP clients (e.g. @modelcontextprotocol/sdk in dsh) manage
			// MCP-Protocol-Version dynamically per request; injecting a static header causes
			// initialize version mismatches and duplicate comma-joined headers.
			if flavor != FlavorAntigravity {
				continue
			}
		}
		headerEntries = append(headerEntries, acpKVWire{Name: kv.Key, Value: kv.Value})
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

type jsonRPCConn struct {
	child        *core.LineChild
	pendingCalls *core.PendingRPCCalls[string, rpcReply]
}

func newJSONRPCConn(child *core.LineChild) *jsonRPCConn {
	return &jsonRPCConn{
		child:        child,
		pendingCalls: core.NewPendingRPCCalls[string, rpcReply](),
	}
}

func (c *jsonRPCConn) sendNotification(method string, params json.RawMessage) error {
	return c.child.WriteJSON(core.JSONRPCNotification{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
}

func (c *jsonRPCConn) sendResponse(id json.RawMessage, result json.RawMessage, errObj *core.JSONRPCError) error {
	return c.child.WriteJSON(core.JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
		Error:   errObj,
	})
}

func (c *jsonRPCConn) sendRequest(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *core.JSONRPCError, error) {
	id := c.pendingCalls.NextSeq()
	key := core.NumericJSONRPCIDKey(id)
	ch, cleanup := c.pendingCalls.Register(key)
	defer cleanup()

	if err := c.child.WriteJSON(core.JSONRPCRequest{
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
	key := core.NumericJSONRPCIDKey(id)
	cleanup := c.pendingCalls.RegisterCallback(key, onResult)

	if err := c.child.WriteJSON(core.JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (c *jsonRPCConn) dispatchLine(ctx context.Context, shared *acpShared, line string) {
	env, err := core.DecodeJSONRPCEnvelope([]byte(line))
	if err != nil {
		slog.Warn("acp: ignoring non-JSON-RPC line", "runtime_id", shared.runtimeID, "line_len", len(line))
		return
	}
	switch {
	case env.IsNotification():
		switch env.Method {
		case "session/update":
			shared.onUpdate(ctx, line, env.Params)
		case OpencodeChildUpdateMethod:
			shared.onOpencodeChildUpdate(ctx, line, env.Params)
		}
	case env.IsRequest():
		if env.Method == "session/request_permission" {
			resp := &permissionResponder{conn: c, id: cloneRaw(env.ID)}
			shared.onPermission(env.Params, resp)
			return
		}
		_ = c.sendResponse(env.ID, nil, &core.JSONRPCError{
			Code:    -32601,
			Message: fmt.Sprintf("method not found: %s", env.Method),
		})
	case env.IsResponse():
		key := core.CanonicalJSONRPCIDKey(env.ID)
		c.pendingCalls.Resolve(key, rpcReply{
			result: env.Result,
			err:    env.DecodeError(),
		})
	}
}

func (c *jsonRPCConn) failPending(err error) {
	c.pendingCalls.ResolveAllWith(func(_ string) rpcReply {
		return rpcReply{ioErr: err}
	})
}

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
	readerDone := startACPReader(connCtx, conn, shared, incoming)

	var connErr error
	opened, err := handshake(connCtx, conn, shared, &opts, probeModels)
	if err != nil {
		sendOpenResultNonBlocking(ready, openResult{err: err})
	} else {
		applyOpenedSession(shared, opened)
		select {
		case ready <- openResult{opened: opened}:
		case <-readerDone:
		}
		connErr = serveACPCommands(connCtx, conn, shared, opened.sessionID, readerDone)
	}

	finalizeACPConnection(shared, connErr, ready, readerDone)
}

func startACPReader(connCtx context.Context, conn *jsonRPCConn, shared *acpShared, incoming <-chan string) <-chan struct{} {
	readerDone := make(chan struct{})
	shared.tasks.Go("oar.acp_reader", func(_ context.Context) {
		defer close(readerDone)
		for line := range incoming {
			conn.dispatchLine(connCtx, shared, line)
		}
		conn.failPending(core.IoError(fmt.Sprintf("%s closed the connection", shared.runtimeID)))
	})
	return readerDone
}

func applyOpenedSession(shared *acpShared, opened *openedSession) {
	shared.setAcpSessionID(opened.sessionID)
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
}

func serveACPCommands(connCtx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, readerDone <-chan struct{}) error {
	for {
		select {
		case <-readerDone:
			return nil
		case cmd := <-shared.commands:
			stop, err := handleACPCommand(connCtx, conn, shared, sessionID, cmd)
			if stop || err != nil {
				return err
			}
		}
	}
}

func handleACPCommand(connCtx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, cmd command) (bool, error) {
	switch cmd.kind {
	case cmdPrompt:
		return false, dispatchPrompt(connCtx, conn, shared, sessionID, cmd.blocks)
	case cmdSteer:
		return false, dispatchACPSteer(connCtx, conn, shared, sessionID, cmd)
	case cmdSetConfig:
		cfgCtx, cfgCancel := context.WithTimeout(connCtx, configTimeout)
		outcome := applyLiveConfig(cfgCtx, conn, shared, sessionID, cmd.model, cmd.effort, cmd.permissionMode)
		cfgCancel()
		sendCommandReply(cmd.reply, outcome)
		return false, nil
	case cmdCancel:
		return false, dispatchACPCancel(conn, shared, sessionID)
	case cmdShutdown:
		return true, nil
	default:
		return false, nil
	}
}

func dispatchACPSteer(connCtx context.Context, conn *jsonRPCConn, shared *acpShared, sessionID string, cmd command) error {
	switch {
	case shared.flavor == FlavorAntigravity:
		return dispatchPrompt(connCtx, conn, shared, sessionID, cmd.blocks)
	case shared.opencodeV2Steer.Load():
		outcome := dispatchOpencodeV2Steer(connCtx, conn, sessionID, cmd.blocks)
		sendCommandReply(cmd.reply, outcome)
		return nil
	default:
		params := mustMarshalJSON(struct {
			SessionID string            `json:"sessionId"`
			Prompt    []json.RawMessage `json:"prompt"`
		}{
			SessionID: sessionID,
			Prompt:    cmd.blocks,
		})
		return conn.sendNotification("session/steer", params)
	}
}

func dispatchACPCancel(conn *jsonRPCConn, shared *acpShared, sessionID string) error {
	shared.cancelPending()
	shared.backgroundMu.Lock()
	shared.background.Clear()
	shared.backgroundMu.Unlock()
	cancelOutcome := shared.turn.OnCancel()
	cancelParams := mustMarshalJSON(struct {
		SessionID string `json:"sessionId"`
	}{SessionID: sessionID})
	if err := conn.sendNotification("session/cancel", cancelParams); err != nil {
		return err
	}
	if cancelOutcome == CancelFinishAborted {
		shared.turnFinished(core.StopAborted, nil)
	}
	return nil
}

func sendCommandReply(reply chan error, outcome error) {
	if reply == nil {
		return
	}
	select {
	case reply <- outcome:
	default:
	}
}

func sendOpenResultNonBlocking(ready chan<- openResult, res openResult) {
	select {
	case ready <- res:
	default:
	}
}

func finalizeACPConnection(shared *acpShared, connErr error, ready chan<- openResult, readerDone <-chan struct{}) {
	shared.markConnClosed()
	childErr := shared.proc.StderrText()
	message := fmt.Sprintf("%s closed the connection", shared.runtimeID)
	if connErr != nil {
		message = fmt.Sprintf("%s connection failed: %v", shared.runtimeID, connErr)
	}
	core.AppendStderr(&message, childErr)
	if authMsg := shared.getAuthNotice(); authMsg != "" {
		sendOpenResultNonBlocking(ready, openResult{err: core.NotAvailableError(authMsg)})
	} else {
		sendOpenResultNonBlocking(ready, openResult{err: core.ProtocolError(message)})
	}
	killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
	shared.proc.KillChild(killCtx)
	killCancel()
	<-readerDone
	shared.proc.FinishExit(shared.corePtr.Load(), message)
}
