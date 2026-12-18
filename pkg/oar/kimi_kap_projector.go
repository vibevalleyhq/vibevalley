package oar

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

type kapPendingInteraction struct {
	kind   string // "approval" or "question"
	prompt core.UserQuestionPrompt
}

// KapProjector folds Kimi Agent Protocol (KAP) WebSocket frames into OAR events and subagent subscriptions.
type KapProjector struct {
	AbortRequested bool

	agentPaths         map[string][]string
	subscribedAgents   map[string]bool
	taskAgentByID      map[string]string
	seenInitialTurns   map[string]bool
	historicalTurnIDs  map[string]bool
	systemTurnIDs      map[string]bool
	startedTurnIDs     map[string]bool
	endedTurnIDs       map[string]bool
	startedTaskIDs     map[string]bool
	endedTaskIDs       map[string]bool
	emittedTextLen     map[string]int
	itemTypes          map[string]string
	startedTools       map[string]bool
	endedTools         map[string]bool
	completeToolInputs map[string]string
	seenInteractions   map[string]bool
}

// KapProjectedResult holds the folded output of one KAP WebSocket frame.
type KapProjectedResult struct {
	FrameType             string
	AgentPath             []string
	Events                []core.EventKind
	SubscribeAgents       []string
	ContextWindow         *[2]uint64
	AutoApproveID         string
	AutoDenyID            string
	AutoDismissQuestionID string
	PendingInteractionID  string
	PendingInteraction    kapPendingInteraction
}

// NewKapProjector constructs a fresh KapProjector.
func NewKapProjector() *KapProjector {
	return &KapProjector{
		agentPaths:         make(map[string][]string),
		subscribedAgents:   map[string]bool{"main": true},
		taskAgentByID:      make(map[string]string),
		seenInitialTurns:   make(map[string]bool),
		historicalTurnIDs:  make(map[string]bool),
		systemTurnIDs:      make(map[string]bool),
		startedTurnIDs:     make(map[string]bool),
		endedTurnIDs:       make(map[string]bool),
		startedTaskIDs:     make(map[string]bool),
		endedTaskIDs:       make(map[string]bool),
		emittedTextLen:     make(map[string]int),
		itemTypes:          make(map[string]string),
		startedTools:       make(map[string]bool),
		endedTools:         make(map[string]bool),
		completeToolInputs: make(map[string]string),
		seenInteractions:   make(map[string]bool),
	}
}

// TaskAgent returns the owning agent_id for taskID (defaulting to "main").
func (p *KapProjector) TaskAgent(taskID string) string {
	if ag, ok := p.taskAgentByID[taskID]; ok && ag != "" {
		return ag
	}
	return "main"
}

func (p *KapProjector) recordChildAgent(parentPath []string, callID, childAgentID string, subs *[]string) {
	if childAgentID == "" || childAgentID == "main" {
		return
	}
	if _, ok := p.agentPaths[childAgentID]; !ok {
		path := append(append([]string(nil), parentPath...), callID)
		p.agentPaths[childAgentID] = path
	}
	if !p.subscribedAgents[childAgentID] {
		p.subscribedAgents[childAgentID] = true
		*subs = append(*subs, childAgentID)
	}
}

// Feed projects one decoded KAP WebSocket JSON object into KapProjectedResult.
func (p *KapProjector) Feed(frame map[string]json.RawMessage, mode core.PermissionMode) KapProjectedResult {
	return p.FeedWithPolicy(frame, mode, false, true)
}

// FeedWithPolicy projects one decoded KAP WebSocket JSON object under explicit permission and question policies.
func (p *KapProjector) FeedWithPolicy(frame map[string]json.RawMessage, mode core.PermissionMode, inheritPermissions, hostQuestions bool) KapProjectedResult {
	frameType, _ := kapStr(frame["type"])
	if frameType == "" {
		frameType = "unknown"
	}
	agentID, _ := kapStr(frame["agent_id"])
	if agentID == "" {
		agentID = "main"
	}
	agentPath := kapResolveAgentPath(p, agentID)
	out := KapProjectedResult{
		FrameType: frameType,
		AgentPath: agentPath,
	}

	switch frameType {
	case "context":
		projectKapContext(frame, &out)
	case "task":
		p.projectTask(agentID, agentPath, frame, &out)
	case "task.list":
		projectKapTaskList(p, agentID, agentPath, frame, &out)
	case "interaction":
		projectKapInteraction(p, frame, mode, inheritPermissions, hostQuestions, &out)
	case "turns":
		projectKapTurns(p, agentID, agentPath, frame, &out)
	case "turn.started", "turn.ended":
		projectKapTurnLifecycle(p, frameType, agentID, frame, &out)
	case "item.started", "item.ended":
		projectKapItemLifecycle(p, frameType, agentPath, frame, &out)
	case "item.updated":
		projectKapItemUpdated(p, agentPath, frame, &out)
	case "item.delta":
		projectKapItemDelta(p, frame, &out)
	}
	return out
}

func kapResolveAgentPath(p *KapProjector, agentID string) []string {
	if agentID == "main" {
		return nil
	}
	if known, ok := p.agentPaths[agentID]; ok {
		return append([]string(nil), known...)
	}
	return []string{agentID}
}

func projectKapContext(frame map[string]json.RawMessage, out *KapProjectedResult) {
	var ctxWire struct {
		ContextTokens     *uint64 `json:"context_tokens"`
		MaxContextTokens  *uint64 `json:"max_context_tokens"`
		UsedTokens        *uint64 `json:"used_tokens"`
		Tokens            *uint64 `json:"tokens"`
		ContextWindow     *uint64 `json:"context_window"`
		ContextWindowSize *uint64 `json:"context_window_size"`
	}
	_ = json.Unmarshal(mustMarshalRaw(frame), &ctxWire)
	used := ctxWire.ContextTokens
	if used == nil {
		used = ctxWire.UsedTokens
	}
	if used == nil {
		used = ctxWire.Tokens
	}
	win := ctxWire.MaxContextTokens
	if win == nil {
		win = ctxWire.ContextWindow
	}
	if win == nil {
		win = ctxWire.ContextWindowSize
	}
	if used != nil && win != nil && *win > 0 {
		pair := [2]uint64{*used, *win}
		out.ContextWindow = &pair
	}
}

func projectKapTaskList(p *KapProjector, agentID string, agentPath []string, frame map[string]json.RawMessage, out *KapProjectedResult) {
	var list struct {
		Tasks []map[string]json.RawMessage `json:"tasks"`
	}
	if json.Unmarshal(mustMarshalRaw(frame), &list) != nil {
		return
	}
	for _, t := range list.Tasks {
		taskID, _ := kapStr(t["task_id"])
		if taskID == "" {
			continue
		}
		p.taskAgentByID[taskID] = agentID
		childID, _ := kapStr(t["child_agent_id"])
		callID, _ := kapStr(t["parent_tool_call_id"])
		if callID == "" {
			callID = taskID
		}
		p.recordChildAgent(agentPath, callID, childID, &out.SubscribeAgents)
	}
}

func projectKapInteraction(p *KapProjector, frame map[string]json.RawMessage, mode core.PermissionMode, inheritPermissions, hostQuestions bool, out *KapProjectedResult) {
	interID, _ := kapStr(frame["interaction_id"])
	status, _ := kapStr(frame["status"])
	if interID == "" || status != "pending" || p.seenInteractions[interID] {
		return
	}
	p.seenInteractions[interID] = true
	kind, _ := kapStr(frame["kind"])
	switch {
	case kind == "question" && !hostQuestions:
		out.AutoDismissQuestionID = interID
	case kind == "question":
		prompt := buildKapQuestionPrompt(interID, frame)
		out.PendingInteractionID = interID
		out.PendingInteraction = kapPendingInteraction{kind: "question", prompt: prompt}
		out.Events = append(out.Events, core.NewQuestionRequestedEvent(prompt))
	case inheritPermissions:
		out.AutoDenyID = interID
	case mode.Effective() == core.PermissionBypass:
		out.AutoApproveID = interID
	default:
		projectKapApproval(interID, frame, out)
	}
}

func buildKapQuestionPrompt(interID string, frame map[string]json.RawMessage) core.UserQuestionPrompt {
	questionText, _ := kapStr(frame["question"])
	if questionText == "" {
		questionText, _ = kapStr(frame["description"])
	}
	var hdr *string
	if h, okH := kapStr(frame["header"]); okH && strings.TrimSpace(h) != "" {
		hs := strings.TrimSpace(h)
		hdr = &hs
	}
	opts := decodeKapQuestionOptions(frame["options"])
	var flags struct {
		MultiSelect bool `json:"multi_select"`
		AllowOther  bool `json:"allow_other"`
		Secret      bool `json:"secret"`
	}
	_ = json.Unmarshal(mustMarshalRaw(frame), &flags)
	return core.UserQuestionPrompt{
		RequestID: interID,
		Questions: []core.UserQuestionItem{{
			ID:          "q0",
			Question:    questionText,
			Header:      hdr,
			Options:     opts,
			MultiSelect: flags.MultiSelect,
			AllowOther:  flags.AllowOther || len(opts) == 0,
			Secret:      flags.Secret,
		}},
	}
}

func decodeKapQuestionOptions(raw json.RawMessage) []core.UserQuestionOption {
	var rawOpts []struct {
		ID          string `json:"id"`
		Label       string `json:"label"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(raw, &rawOpts)
	opts := make([]core.UserQuestionOption, 0, len(rawOpts))
	for i, ro := range rawOpts {
		oid := strings.TrimSpace(ro.ID)
		if oid == "" {
			oid = fmt.Sprintf("o%d", i)
		}
		lbl := strings.TrimSpace(ro.Label)
		if lbl == "" {
			lbl = oid
		}
		var desc *string
		if ro.Description != "" {
			d := ro.Description
			desc = &d
		}
		opts = append(opts, core.UserQuestionOption{ID: oid, Label: lbl, Description: desc})
	}
	return opts
}

func projectKapApproval(interID string, frame map[string]json.RawMessage, out *KapProjectedResult) {
	toolName, _ := kapStr(frame["tool_name"])
	if toolName == "" {
		toolName = "tool"
	}
	desc, _ := kapStr(frame["description"])
	if desc == "" {
		desc = toolName
	}
	inRaw := frame["input"]
	if len(bytes.TrimSpace(inRaw)) == 0 {
		inRaw = json.RawMessage("null")
	}
	out.PendingInteractionID = interID
	out.PendingInteraction = kapPendingInteraction{kind: "approval"}
	out.Events = append(out.Events, core.EventKind{
		Type:      core.EventPermissionRequested,
		RequestID: interID,
		Tool:      toolName,
		Input:     inRaw,
		Summary:   desc,
	})
}

func projectKapTurns(p *KapProjector, agentID string, agentPath []string, frame map[string]json.RawMessage, out *KapProjectedResult) {
	var snap struct {
		Turns []map[string]json.RawMessage `json:"turns"`
	}
	if json.Unmarshal(mustMarshalRaw(frame), &snap) != nil {
		return
	}
	first := !p.seenInitialTurns[agentID]
	p.seenInitialTurns[agentID] = true
	if agentID == "main" && first {
		markInitialHistoricalTurns(p, snap.Turns)
	}
	for _, t := range snap.Turns {
		tid, _ := kapStr(t["turn_id"])
		if tid != "" && p.historicalTurnIDs[tid] {
			continue
		}
		p.projectTurnStart(agentID, t)
		projectKapTurnItems(p, agentPath, tid, t, out)
		if st, _ := kapStr(t["status"]); st == "ended" {
			p.projectTurnEnd(agentID, t, out)
		}
	}
}

func markInitialHistoricalTurns(p *KapProjector, turns []map[string]json.RawMessage) {
	for _, t := range turns {
		tid, _ := kapStr(t["turn_id"])
		st, _ := kapStr(t["status"])
		if tid != "" && st == "ended" && !p.startedTurnIDs[tid] {
			p.historicalTurnIDs[tid] = true
			if tk, _ := kapStr(t["kind"]); tk == "system" {
				p.systemTurnIDs[tid] = true
			}
		}
	}
}

func projectKapTurnItems(p *KapProjector, agentPath []string, tid string, turn map[string]json.RawMessage, out *KapProjectedResult) {
	var itemsHolder struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if json.Unmarshal(mustMarshalRaw(turn), &itemsHolder) != nil {
		return
	}
	for _, item := range itemsHolder.Items {
		evType := "item.ended"
		if ist, _ := kapStr(item["status"]); ist == "running" {
			evType = "item.started"
		}
		p.projectItem(evType, agentPath, tid, item, out)
	}
}

func projectKapTurnLifecycle(p *KapProjector, frameType, agentID string, frame map[string]json.RawMessage, out *KapProjectedResult) {
	var holder struct {
		Turn map[string]json.RawMessage `json:"turn"`
	}
	if json.Unmarshal(mustMarshalRaw(frame), &holder) != nil || holder.Turn == nil {
		return
	}
	if frameType == "turn.started" {
		p.projectTurnStart(agentID, holder.Turn)
	} else {
		p.projectTurnEnd(agentID, holder.Turn, out)
	}
}

func projectKapItemLifecycle(p *KapProjector, frameType string, agentPath []string, frame map[string]json.RawMessage, out *KapProjectedResult) {
	turnID, _ := kapStr(frame["turn_id"])
	var holder struct {
		Item map[string]json.RawMessage `json:"item"`
	}
	if json.Unmarshal(mustMarshalRaw(frame), &holder) == nil && holder.Item != nil {
		p.projectItem(frameType, agentPath, turnID, holder.Item, out)
	}
}

func projectKapItemUpdated(p *KapProjector, agentPath []string, frame map[string]json.RawMessage, out *KapProjectedResult) {
	turnID, _ := kapStr(frame["turn_id"])
	itemID, _ := kapStr(frame["item_id"])
	if itemID == "" || p.historicalTurnIDs[turnID] {
		return
	}
	var holder struct {
		Set map[string]json.RawMessage `json:"set"`
	}
	if json.Unmarshal(mustMarshalRaw(frame), &holder) != nil || holder.Set == nil {
		return
	}
	p.registerRefs(agentPath, itemID, holder.Set["agent_refs"], &out.SubscribeAgents)
	if inRaw := holder.Set["input"]; len(bytes.TrimSpace(inRaw)) > 0 && string(inRaw) != "null" {
		p.completeToolInputs[itemID] = string(inRaw)
		out.Events = append(out.Events, core.EventKind{
			Type:  core.EventToolCallInput,
			ID:    itemID,
			Input: inRaw,
		})
	}
}

func projectKapItemDelta(p *KapProjector, frame map[string]json.RawMessage, out *KapProjectedResult) {
	turnID, _ := kapStr(frame["turn_id"])
	itemID, _ := kapStr(frame["item_id"])
	field, _ := kapStr(frame["field"])
	delta, _ := kapStr(frame["delta"])
	if itemID == "" || delta == "" || p.historicalTurnIDs[turnID] {
		return
	}
	switch field {
	case "text":
		p.emittedTextLen[itemID] += len(delta)
		if p.itemTypes[itemID] == "reasoning" {
			out.Events = append(out.Events, core.EventKind{Type: core.EventThinkingDelta, Text: delta})
		} else {
			out.Events = append(out.Events, core.EventKind{Type: core.EventTextDelta, Text: delta})
		}
	case "input_text":
		out.Events = append(out.Events, core.EventKind{Type: core.EventToolCallInputDelta, ID: itemID, Delta: delta})
	}
}

func (p *KapProjector) projectTask(agentID string, agentPath []string, frame map[string]json.RawMessage, out *KapProjectedResult) {
	taskID, _ := kapStr(frame["task_id"])
	if taskID == "" {
		return
	}
	p.taskAgentByID[taskID] = agentID
	childID, _ := kapStr(frame["child_agent_id"])
	callID, _ := kapStr(frame["parent_tool_call_id"])
	if callID == "" {
		callID = taskID
	}
	p.recordChildAgent(agentPath, callID, childID, &out.SubscribeAgents)
	status, _ := kapStr(frame["status"])
	desc, _ := kapStr(frame["description"])
	if !p.startedTaskIDs[taskID] {
		p.startedTaskIDs[taskID] = true
		var taskPtr *string
		if desc != "" {
			d := desc
			taskPtr = &d
		}
		out.Events = append(out.Events, core.EventKind{
			Type:           core.EventSubagentSpawned,
			ParentThreadID: agentID,
			ThreadID:       taskID,
			Task:           taskPtr,
		})
	}
	if status == "ended" && !p.endedTaskIDs[taskID] {
		p.endedTaskIDs[taskID] = true
		outcome, _ := kapStr(frame["outcome"])
		st := core.SubagentErrored
		switch outcome {
		case "completed":
			st = core.SubagentCompleted
		case "killed":
			st = core.SubagentInterrupted
		}
		out.Events = append(out.Events, core.EventKind{
			Type:     core.EventSubagentStatusChanged,
			ThreadID: taskID,
			Status:   st,
		})
	}
}

func (p *KapProjector) registerRefs(parentPath []string, callID string, raw json.RawMessage, subs *[]string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	var refs []struct {
		AgentID string `json:"agent_id"`
	}
	if json.Unmarshal(raw, &refs) == nil {
		for _, r := range refs {
			p.recordChildAgent(parentPath, callID, r.AgentID, subs)
		}
	}
}

func (p *KapProjector) projectTurnStart(agentID string, turn map[string]json.RawMessage) {
	turnID, _ := kapStr(turn["turn_id"])
	if turnID == "" {
		return
	}
	if tk, _ := kapStr(turn["kind"]); tk == "system" {
		p.systemTurnIDs[turnID] = true
		return
	}
	if p.historicalTurnIDs[turnID] || p.startedTurnIDs[turnID] {
		return
	}
	p.startedTurnIDs[turnID] = true
	_ = agentID
}

func (p *KapProjector) projectTurnEnd(agentID string, turn map[string]json.RawMessage, out *KapProjectedResult) {
	turnID, _ := kapStr(turn["turn_id"])
	if turnID == "" {
		return
	}
	if tk, _ := kapStr(turn["kind"]); tk == "system" || p.systemTurnIDs[turnID] {
		p.systemTurnIDs[turnID] = true
		return
	}
	if p.historicalTurnIDs[turnID] || p.endedTurnIDs[turnID] {
		return
	}
	p.endedTurnIDs[turnID] = true
	if agentID != "main" {
		return
	}
	aborted := p.AbortRequested
	p.AbortRequested = false

	rawOutcome, _ := kapStr(turn["outcome"])
	endReason, _ := kapStr(turn["end_reason"])
	var reason core.StopReason
	switch {
	case rawOutcome == "completed":
		reason = core.StopCompleted
	case aborted || rawOutcome == "interrupted" || endReason == "user_cancelled" || endReason == "aborted":
		reason = core.StopAborted
	default:
		reason = core.StopError
	}

	if reason == core.StopError {
		errText := endReason
		if rawErr := turn["error"]; len(bytes.TrimSpace(rawErr)) > 0 && string(rawErr) != "null" {
			if s, ok := kapStr(rawErr); ok && s != "" {
				errText = s
			} else {
				var errObj struct {
					Message string `json:"message"`
					Msg     string `json:"msg"`
				}
				if json.Unmarshal(rawErr, &errObj) == nil {
					if errObj.Message != "" {
						errText = errObj.Message
					} else if errObj.Msg != "" {
						errText = errObj.Msg
					}
				}
			}
		}
		if errText == "" {
			errText = "Kimi KAP turn failed"
		}
		fd := core.ParseFailure(errText)
		out.Events = append(out.Events, core.EventKind{
			Type:    core.EventError,
			Message: errText,
			Failure: &fd,
		})
	}

	u := extractKapTurnUsage(turn)
	out.Events = append(out.Events, core.EventKind{
		Type:   core.EventTurnFinished,
		Reason: reason,
		Usage:  u,
	})
}

type kapUsageWire struct {
	InputTokens        *uint64 `json:"input_tokens"`
	OutputTokens       *uint64 `json:"output_tokens"`
	CacheRead          *uint64 `json:"cache_read_tokens"`
	CacheWrite         *uint64 `json:"cache_write_tokens"`
	Reasoning          *uint64 `json:"reasoning_tokens"`
	InputOther         *uint64 `json:"input_other"`
	Output             *uint64 `json:"output"`
	InputCacheRead     *uint64 `json:"input_cache_read"`
	InputCacheCreation *uint64 `json:"input_cache_creation"`
}

func decodeKapUsageWire(uw kapUsageWire) (inTok, outTok, cacheRead, cacheWrite, reasoning uint64, ok bool) {
	if uw.InputTokens != nil || uw.OutputTokens != nil {
		if uw.InputTokens != nil {
			inTok = *uw.InputTokens
		}
		if uw.OutputTokens != nil {
			outTok = *uw.OutputTokens
		}
		if uw.CacheRead != nil {
			cacheRead = *uw.CacheRead
		}
		if uw.CacheWrite != nil {
			cacheWrite = *uw.CacheWrite
		}
		if uw.Reasoning != nil {
			reasoning = *uw.Reasoning
		}
		return inTok, outTok, cacheRead, cacheWrite, reasoning, true
	}
	if uw.InputOther != nil || uw.Output != nil || uw.InputCacheRead != nil || uw.InputCacheCreation != nil {
		var other uint64
		if uw.InputOther != nil {
			other = *uw.InputOther
		}
		if uw.InputCacheRead != nil {
			cacheRead = *uw.InputCacheRead
		}
		if uw.InputCacheCreation != nil {
			cacheWrite = *uw.InputCacheCreation
		}
		if uw.Output != nil {
			outTok = *uw.Output
		}
		if uw.Reasoning != nil {
			reasoning = *uw.Reasoning
		}
		inTok = other + cacheRead + cacheWrite
		return inTok, outTok, cacheRead, cacheWrite, reasoning, true
	}
	return 0, 0, 0, 0, 0, false
}

func extractKapTurnUsage(turn map[string]json.RawMessage) core.Usage {
	var u core.Usage
	if uRaw := turn["usage"]; len(bytes.TrimSpace(uRaw)) > 0 && string(uRaw) != "null" {
		var uw kapUsageWire
		if json.Unmarshal(uRaw, &uw) == nil {
			if inT, outT, cr, cw, reas, ok := decodeKapUsageWire(uw); ok {
				u.InputTokens = &inT
				u.OutputTokens = &outT
				if cr > 0 {
					u.CacheReadTokens = &cr
				}
				if cw > 0 {
					u.CacheWriteTokens = &cw
				}
				if reas > 0 {
					u.ReasoningTokens = &reas
				}
				return u
			}
		}
	}
	if sRaw := turn["steps"]; len(bytes.TrimSpace(sRaw)) > 0 && string(sRaw) != "null" {
		var steps []struct {
			Usage kapUsageWire `json:"usage"`
		}
		if json.Unmarshal(sRaw, &steps) == nil {
			var inSum, outSum, crSum, cwSum, reasSum uint64
			var found bool
			for _, st := range steps {
				if inT, outT, cr, cw, reas, ok := decodeKapUsageWire(st.Usage); ok {
					inSum += inT
					outSum += outT
					crSum += cr
					cwSum += cw
					reasSum += reas
					found = true
				}
			}
			if found {
				u.InputTokens = &inSum
				u.OutputTokens = &outSum
				if crSum > 0 {
					u.CacheReadTokens = &crSum
				}
				if cwSum > 0 {
					u.CacheWriteTokens = &cwSum
				}
				if reasSum > 0 {
					u.ReasoningTokens = &reasSum
				}
			}
		}
	}
	return u
}

func (p *KapProjector) projectItem(evType string, parentPath []string, turnID string, item map[string]json.RawMessage, out *KapProjectedResult) {
	itemID, _ := kapStr(item["item_id"])
	itemType, _ := kapStr(item["type"])
	if itemID == "" || itemType == "" {
		return
	}
	if turnID != "" && (p.historicalTurnIDs[turnID] || p.systemTurnIDs[turnID]) && itemType != "system" {
		return
	}
	p.itemTypes[itemID] = itemType

	switch itemType {
	case "assistant_message":
		txt, _ := kapStr(item["text"])
		prev := p.emittedTextLen[itemID]
		if len(txt) > prev {
			p.emittedTextLen[itemID] = len(txt)
			out.Events = append(out.Events, core.EventKind{
				Type: core.EventTextDelta,
				Text: txt[prev:],
			})
		}
	case "reasoning":
		txt, _ := kapStr(item["text"])
		prev := p.emittedTextLen[itemID]
		if len(txt) > prev {
			p.emittedTextLen[itemID] = len(txt)
			out.Events = append(out.Events, core.EventKind{
				Type: core.EventThinkingDelta,
				Text: txt[prev:],
			})
		}
	case "tool_call":
		toolName, _ := kapStr(item["name"])
		if toolName == "" {
			toolName = "unknown"
		}
		p.registerRefs(parentPath, itemID, item["agent_refs"], &out.SubscribeAgents)
		inRaw := item["input"]
		hasComplete := len(bytes.TrimSpace(inRaw)) > 0 && string(inRaw) != "null"
		if !hasComplete {
			inRaw = json.RawMessage("null")
		}
		wasStarted := p.startedTools[itemID]
		if !wasStarted {
			p.startedTools[itemID] = true
			if hasComplete {
				p.completeToolInputs[itemID] = string(inRaw)
			}
			out.Events = append(out.Events, core.EventKind{
				Type:  core.EventToolCallStarted,
				ID:    itemID,
				Name:  toolName,
				Input: inRaw,
			})
			if !hasComplete {
				if partial, ok := kapStr(item["input_text"]); ok && partial != "" {
					out.Events = append(out.Events, core.EventKind{
						Type:  core.EventToolCallInputDelta,
						ID:    itemID,
						Delta: partial,
					})
				}
			}
		}
		if evType == "item.started" {
			return
		}
		if p.endedTools[itemID] {
			return
		}
		p.endedTools[itemID] = true
		if wasStarted && hasComplete && p.completeToolInputs[itemID] != string(inRaw) {
			p.completeToolInputs[itemID] = string(inRaw)
			out.Events = append(out.Events, core.EventKind{
				Type:  core.EventToolCallInput,
				ID:    itemID,
				Input: inRaw,
			})
		}
		errStr, hasErr := kapStr(item["error"])
		outcome, _ := kapStr(item["outcome"])
		ok := !hasErr && errStr == "" && outcome != "failed"
		output := kapOutputString(item["output"])
		if output == "" && errStr != "" {
			output = errStr
		}
		out.Events = append(out.Events, core.EventKind{
			Type:   core.EventToolCallFinished,
			ID:     itemID,
			OK:     ok,
			Output: output,
		})
	case "system":
		if kind, _ := kapStr(item["kind"]); kind == "compaction" && evType == "item.ended" {
			trig, _ := kapStr(item["trigger"])
			if trig == "" {
				trig = "auto"
			}
			out.Events = append(out.Events, core.EventKind{
				Type:    core.EventContextCompacted,
				Trigger: trig,
			})
		}
	}
}

func kapStr(raw json.RawMessage) (string, bool) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true
	}
	return "", false
}

func kapOutputString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if s, ok := kapStr(trimmed); ok {
		return s
	}
	return string(trimmed)
}
