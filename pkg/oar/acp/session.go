package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar/core"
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

func (s *acpShared) currentPermissionMode() core.PermissionMode {
	s.permissionModeMu.Lock()
	mode := s.permissionMode
	s.permissionModeMu.Unlock()
	return mode
}

func (s *acpShared) autoAllow(toolKind string) bool {
	mode := s.currentPermissionMode()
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

func isReadOnlyVibeValleyDiscovery(toolCall json.RawMessage) bool {
	if title, ok := strOf(toolCall, "title"); ok && strings.TrimSpace(title) == "MCP Tool vv_list_tools" {
		return true
	}
	tcObj := decodeJSONObj(toolCall)
	if tcObj == nil {
		return false
	}
	riObj := decodeJSONObj(tcObj["rawInput"])
	if riObj == nil {
		return false
	}
	server, _ := getObjString(riObj, "ServerName")
	if server == "" {
		server, _ = getObjString(riObj, "serverName")
	}
	toolName, _ := getObjString(riObj, "ToolName")
	if toolName == "" {
		toolName, _ = getObjString(riObj, "toolName")
	}
	return strings.EqualFold(strings.TrimSpace(server), "vibevalley") && strings.TrimSpace(toolName) == "vv_list_tools"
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
	if s.autoAllow(toolKind) || isReadOnlyVibeValleyDiscovery(toolCall) {
		picked, err := options.Pick(core.AllowOnce())
		if err != nil && s.currentPermissionMode().Effective() == core.PermissionBypass {
			picked, err = options.Pick(core.AllowAlways())
		}
		if err == nil && picked != nil {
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
