package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// TokenTotals captures cumulative or delta token accounting with optional cost in micro-USD.
type TokenTotals struct {
	InputTokens      uint64  `json:"inputTokens"`
	OutputTokens     uint64  `json:"outputTokens"`
	CacheReadTokens  uint64  `json:"cacheReadTokens"`
	CacheWriteTokens uint64  `json:"cacheWriteTokens"`
	ReasoningTokens  uint64  `json:"reasoningTokens"`
	CostMicros       *uint64 `json:"costMicros,omitempty"`
}

func (t TokenTotals) isZero() bool {
	return t.InputTokens == 0 &&
		t.OutputTokens == 0 &&
		t.CacheReadTokens == 0 &&
		t.CacheWriteTokens == 0 &&
		t.ReasoningTokens == 0 &&
		t.CostMicros == nil
}

// Add saturatingly adds two TokenTotals.
func (t TokenTotals) Add(b TokenTotals) TokenTotals {
	out := TokenTotals{
		InputTokens:      satAdd(t.InputTokens, b.InputTokens),
		OutputTokens:     satAdd(t.OutputTokens, b.OutputTokens),
		CacheReadTokens:  satAdd(t.CacheReadTokens, b.CacheReadTokens),
		CacheWriteTokens: satAdd(t.CacheWriteTokens, b.CacheWriteTokens),
		ReasoningTokens:  satAdd(t.ReasoningTokens, b.ReasoningTokens),
	}
	switch {
	case t.CostMicros != nil && b.CostMicros != nil:
		v := satAdd(*t.CostMicros, *b.CostMicros)
		out.CostMicros = &v
	case t.CostMicros == nil && t.isZero():
		out.CostMicros = copyUint64Ptr(b.CostMicros)
	case b.CostMicros == nil && b.isZero():
		out.CostMicros = copyUint64Ptr(t.CostMicros)
	}
	return out
}

// Subtract saturatingly subtracts b from t.
func (t TokenTotals) Subtract(b TokenTotals) TokenTotals {
	out := TokenTotals{
		InputTokens:      satSub(t.InputTokens, b.InputTokens),
		OutputTokens:     satSub(t.OutputTokens, b.OutputTokens),
		CacheReadTokens:  satSub(t.CacheReadTokens, b.CacheReadTokens),
		CacheWriteTokens: satSub(t.CacheWriteTokens, b.CacheWriteTokens),
		ReasoningTokens:  satSub(t.ReasoningTokens, b.ReasoningTokens),
	}
	if t.CostMicros != nil && b.CostMicros != nil {
		v := satSub(*t.CostMicros, *b.CostMicros)
		out.CostMicros = &v
	}
	return out
}

// NativeWithContext converts TokenTotals plus an optional (used, window) context pair into Usage.
func (t TokenTotals) NativeWithContext(ctx *[2]uint64) Usage {
	in := t.InputTokens
	out := t.OutputTokens
	u := Usage{
		InputTokens:  &in,
		OutputTokens: &out,
	}
	if t.CostMicros != nil {
		c := float64(*t.CostMicros) / 1_000_000.0
		u.CostUSD = &c
	}
	if t.CacheReadTokens > 0 {
		v := t.CacheReadTokens
		u.CacheReadTokens = &v
	}
	if t.CacheWriteTokens > 0 {
		v := t.CacheWriteTokens
		u.CacheWriteTokens = &v
	}
	if t.ReasoningTokens > 0 {
		v := t.ReasoningTokens
		u.ReasoningTokens = &v
	}
	if ctx != nil {
		if ctx[0] > 0 {
			v := ctx[0]
			u.ContextUsedTokens = &v
		}
		if ctx[1] > 0 {
			v := ctx[1]
			u.ContextWindowTokens = &v
		}
	}
	return u
}

func satAdd(a, b uint64) uint64 {
	if math.MaxUint64-a < b {
		return math.MaxUint64
	}
	return a + b
}

func satSub(a, b uint64) uint64 {
	if a < b {
		return 0
	}
	return a - b
}

func copyUint64Ptr(p *uint64) *uint64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// jsonObj is a typed raw-field map avoiding map[string]any.
type jsonObj map[string]json.RawMessage

func decodeJSONObj(raw json.RawMessage) jsonObj {
	if len(raw) == 0 {
		return nil
	}
	var m jsonObj
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

func getUint64Field(obj jsonObj, keys ...string) (uint64, bool) {
	if obj == nil {
		return 0, false
	}
	for _, k := range keys {
		raw, ok := obj[k]
		if !ok || len(raw) == 0 {
			continue
		}
		var v uint64
		if err := json.Unmarshal(raw, &v); err == nil {
			return v, true
		}
	}
	return 0, false
}

func getFloat64Field(obj jsonObj, keys ...string) (float64, bool) {
	if obj == nil {
		return 0, false
	}
	for _, k := range keys {
		raw, ok := obj[k]
		if !ok || len(raw) == 0 {
			continue
		}
		var v float64
		if err := json.Unmarshal(raw, &v); err == nil {
			return v, true
		}
	}
	return 0, false
}

func getStringField(obj jsonObj, keys ...string) (string, bool) {
	if obj == nil {
		return "", false
	}
	for _, k := range keys {
		raw, ok := obj[k]
		if !ok || len(raw) == 0 {
			continue
		}
		var v string
		if err := json.Unmarshal(raw, &v); err == nil {
			return v, true
		}
	}
	return "", false
}

func parseCostMicros(obj jsonObj) *uint64 {
	if obj == nil {
		return nil
	}
	if v, ok := getUint64Field(obj, "costMicros"); ok {
		return &v
	}
	if f, ok := getFloat64Field(obj, "costUSD", "cost_usd", "total_cost_usd"); ok && f >= 0 {
		v := uint64(math.Round(f * 1_000_000.0))
		return &v
	}
	return nil
}

func extractContextPair(raw json.RawMessage) *[2]uint64 {
	from := func(obj jsonObj) *[2]uint64 {
		used, okU := getUint64Field(obj, "used", "contextUsed", "context_used", "tokens")
		window, okW := getUint64Field(obj, "size", "contextWindow", "context_window")
		if okU && okW && used > 0 && window > 0 {
			pair := [2]uint64{used, window}
			return &pair
		}
		return nil
	}
	obj := decodeJSONObj(raw)
	if pair := from(obj); pair != nil {
		return pair
	}
	if ctxRaw, ok := obj["context"]; ok {
		return from(decodeJSONObj(ctxRaw))
	}
	return nil
}

// ParseTokenTotals extracts TokenTotals from a JSON object (or its nested total/usage object).
func ParseTokenTotals(raw json.RawMessage) (TokenTotals, bool) {
	obj := decodeJSONObj(raw)
	if obj == nil {
		return TokenTotals{}, false
	}
	if sub := decodeJSONObj(obj["total"]); sub != nil {
		obj = sub
	} else if sub := decodeJSONObj(obj["usage"]); sub != nil {
		obj = sub
	}
	in, okIn := getUint64Field(obj, "inputTokens", "input_tokens")
	out, okOut := getUint64Field(obj, "outputTokens", "output_tokens")
	if !okIn || !okOut {
		return TokenTotals{}, false
	}
	cacheRead, _ := getUint64Field(obj,
		"cachedReadTokens", "cached_read_tokens", "cachedInputTokens",
		"cacheReadInputTokens", "cacheReadTokens", "cacheRead", "cache_read_input_tokens")
	cacheWrite, _ := getUint64Field(obj,
		"cachedWriteTokens", "cached_write_tokens", "cacheCreationInputTokens",
		"cacheWriteTokens", "cacheWrite", "cache_creation_input_tokens")
	reasoning, _ := getUint64Field(obj,
		"thoughtTokens", "thought_tokens", "reasoningOutputTokens",
		"reasoningTokens", "reasoning", "reasoning_output_tokens", "reasoning_tokens")
	return TokenTotals{
		InputTokens:      in,
		OutputTokens:     out,
		CacheReadTokens:  cacheRead,
		CacheWriteTokens: cacheWrite,
		ReasoningTokens:  reasoning,
		CostMicros:       parseCostMicros(obj),
	}, true
}

// ParseAntigravityTokenTotals normalizes Gemini/Antigravity exclusive counts into inclusive totals.
func ParseAntigravityTokenTotals(raw json.RawMessage) (TokenTotals, bool) {
	t, ok := ParseTokenTotals(raw)
	if !ok {
		return TokenTotals{}, false
	}
	totalIn := satAdd(t.InputTokens, t.CacheReadTokens)
	totalOut := satAdd(t.OutputTokens, t.ReasoningTokens)
	return TokenTotals{
		InputTokens:      totalIn,
		OutputTokens:     totalOut,
		CacheReadTokens:  min(t.CacheReadTokens, totalIn),
		CacheWriteTokens: min(t.CacheWriteTokens, totalIn),
		ReasoningTokens:  min(t.ReasoningTokens, totalOut),
		CostMicros:       t.CostMicros,
	}, true
}

// Meter tracks per-session token usage across stream-json, Codex, and ACP protocols.
type Meter struct {
	Totals          *TokenTotals
	TurnLocal       *TokenTotals
	LastContextPair *[2]uint64
	resumed         bool
	seenStart       bool
	base            *TokenTotals
	models          map[string]TokenTotals
	unknown         string
	lastContext     uint64
}

func byModelObj(obj jsonObj) jsonObj {
	for _, k := range []string{"modelUsage", "model_usage"} {
		if m := decodeJSONObj(obj[k]); len(m) > 0 {
			return m
		}
	}
	return nil
}

func (m *Meter) Resume(reason string) {
	m.resumed = true
	m.unknown = reason
}

func (m *Meter) Baseline(raw json.RawMessage) {
	obj := decodeJSONObj(raw)
	if obj == nil {
		return
	}
	if models := byModelObj(obj); len(models) > 0 {
		parsed := make(map[string]TokenTotals, len(models))
		allOK := true
		for k, v := range models {
			t, ok := ParseTokenTotals(v)
			if !ok {
				allOK = false
				break
			}
			parsed[k] = t
		}
		if allOK {
			m.models = parsed
		} else {
			m.models = nil
		}
	}
	target := raw
	if tu, ok := obj["tokenUsage"]; ok && len(tu) > 0 {
		target = tu
	}
	if t, ok := ParseTokenTotals(target); ok {
		m.base = &t
	}
}

type usageContextWire struct {
	Tokens        uint64  `json:"tokens"`
	ContextWindow uint64  `json:"contextWindow"`
	Percent       float64 `json:"percent"`
}

type usagePayloadWire struct {
	Tokens        *TokenTotals      `json:"tokens"`
	Context       *usageContextWire `json:"context,omitempty"`
	UnknownReason string            `json:"unknownReason,omitempty"`
}

type usageEventWire struct {
	Kind  string           `json:"kind"`
	Usage usagePayloadWire `json:"usage"`
}

func (m *Meter) report(tokens *TokenTotals, ctx *[2]uint64, reason string) json.RawMessage {
	if tokens != nil {
		cp := *tokens
		m.Totals = &cp
	} else {
		m.Totals = nil
		m.TurnLocal = nil
	}
	var validCtx *[2]uint64
	if ctx != nil && ctx[0] > 0 && ctx[1] > 0 {
		cp := *ctx
		validCtx = &cp
		m.LastContextPair = &cp
	}
	payload := usagePayloadWire{Tokens: tokens}
	if validCtx != nil {
		pct := (float64(validCtx[0]) / float64(validCtx[1])) * 100.0
		if pct > 100.0 {
			pct = 100.0
		}
		payload.Context = &usageContextWire{
			Tokens:        validCtx[0],
			ContextWindow: validCtx[1],
			Percent:       pct,
		}
	}
	if tokens == nil && reason != "" {
		payload.UnknownReason = reason
	}
	b, _ := json.Marshal(usageEventWire{Kind: "usage", Usage: payload})
	return b
}

// Stream processes a Claude/Qwen/Qoder stream-json frame.
func (m *Meter) Stream(runtime string, raw json.RawMessage) json.RawMessage {
	obj := decodeJSONObj(raw)
	if obj == nil {
		return nil
	}
	typ, _ := getStringField(obj, "type")
	if typ == "stream_event" {
		evObj := decodeJSONObj(obj["event"])
		if evType, _ := getStringField(evObj, "type"); evType == "message_start" {
			msgObj := decodeJSONObj(evObj["message"])
			if t, ok := ParseTokenTotals(msgObj["usage"]); ok {
				m.lastContext = t.InputTokens + t.CacheReadTokens + t.CacheWriteTokens
			}
		}
	}
	if typ == "assistant" {
		msgObj := decodeJSONObj(obj["message"])
		if t, ok := ParseTokenTotals(msgObj["usage"]); ok {
			m.lastContext = t.InputTokens + t.CacheReadTokens + t.OutputTokens
		}
	}
	if typ != "result" {
		return nil
	}
	models := byModelObj(obj)
	var window uint64
	var hasWindow bool
	for _, v := range models {
		if w, ok := getUint64Field(decodeJSONObj(v), "contextWindow", "context_window"); ok {
			if !hasWindow || w > window {
				window = w
				hasWindow = true
			}
		}
	}
	var ctx *[2]uint64
	if hasWindow {
		pair := [2]uint64{m.lastContext, window}
		ctx = &pair
	}
	if runtime == "claude" && m.resumed && m.base == nil && len(m.models) == 0 {
		return m.report(nil, ctx, m.unknown)
	}
	var tokens *TokenTotals
	if len(models) > 0 {
		if m.resumed && len(m.models) == 0 {
			return m.report(nil, ctx, "cumulative_usage_without_baseline")
		}
		for k, v := range models {
			cur, ok := ParseTokenTotals(v)
			if !ok {
				return m.report(nil, ctx, "usage_not_reported")
			}
			if base, exists := m.models[k]; exists {
				cur = cur.Subtract(base)
			}
			if tokens == nil {
				cp := cur
				tokens = &cp
			} else {
				sum := tokens.Add(cur)
				tokens = &sum
			}
		}
		if !m.resumed && tokens != nil && tokens.CostMicros == nil {
			tokens.CostMicros = parseCostMicros(obj)
		}
	} else if t, ok := ParseTokenTotals(obj["usage"]); ok {
		if t.CostMicros == nil {
			t.CostMicros = parseCostMicros(obj)
		}
		switch {
		case runtime == "claude" && m.resumed:
			if m.base != nil {
				diff := t.Subtract(*m.base)
				tokens = &diff
			}
		case runtime == "claude" && !m.resumed:
			cp := t
			tokens = &cp
		default:
			cp := t
			m.TurnLocal = &cp
			if m.Totals != nil {
				sum := m.Totals.Add(t)
				tokens = &sum
			} else {
				tokens = &cp
			}
		}
	}
	reason := "usage_not_reported"
	if m.resumed {
		reason = "missing_flat_resume_baseline"
	}
	return m.report(tokens, ctx, reason)
}

// Codex processes a Codex JSON-RPC notification frame.
func (m *Meter) Codex(method string, raw json.RawMessage, root bool) json.RawMessage {
	if method == "turn/started" && root {
		m.seenStart = true
	}
	if method != "thread/tokenUsage/updated" {
		return nil
	}
	obj := decodeJSONObj(raw)
	if obj == nil {
		return nil
	}
	usageRaw := obj["tokenUsage"]
	usageObj := decodeJSONObj(usageRaw)
	var totals *TokenTotals
	if t, ok := ParseTokenTotals(usageRaw); ok {
		totals = &t
	}
	lastObj := decodeJSONObj(usageObj["last"])
	inU, _ := getUint64Field(lastObj, "inputTokens")
	cachedU, _ := getUint64Field(lastObj, "cachedInputTokens")
	outU, _ := getUint64Field(lastObj, "outputTokens")
	used := inU + cachedU + outU
	var ctx *[2]uint64
	if w, ok := getUint64Field(usageObj, "modelContextWindow"); ok {
		pair := [2]uint64{used, w}
		ctx = &pair
	}
	if !root {
		var child Meter
		return child.report(totals, ctx, "")
	}
	turnID, _ := getStringField(obj, "turnId")
	if m.resumed && m.base == nil && !m.seenStart && turnID == "" {
		m.base = totals
		return nil
	}
	var result *TokenTotals
	if m.resumed {
		if m.base != nil && totals != nil {
			diff := totals.Subtract(*m.base)
			result = &diff
		}
	} else {
		result = totals
	}
	reason := ""
	if m.resumed {
		reason = "missing_codex_resume_baseline"
	}
	return m.report(result, ctx, reason)
}

// Acp processes an ACP usage_update notification.
func (m *Meter) Acp(runtimeID string, raw json.RawMessage) json.RawMessage {
	obj := decodeJSONObj(raw)
	if obj == nil {
		return nil
	}
	if su, _ := getStringField(obj, "sessionUpdate"); su != "usage_update" {
		return nil
	}
	ctx := extractContextPair(raw)
	src := raw
	if u, ok := obj["usage"]; ok && len(u) > 0 && string(u) != "null" {
		src = u
	} else if c, ok := obj["content"]; ok && len(c) > 0 && string(c) != "null" {
		src = c
	}
	perTurnAgy := runtimeID == "antigravity" || runtimeID == "acp:antigravity"
	var parsed TokenTotals
	var ok bool
	if perTurnAgy {
		parsed, ok = ParseAntigravityTokenTotals(src)
	} else {
		parsed, ok = ParseTokenTotals(src)
	}
	if !ok {
		if ctx != nil {
			return m.report(m.Totals, ctx, "")
		}
		return nil
	}
	var tokens *TokenTotals
	if m.resumed && !perTurnAgy {
		tokens = nil
	} else {
		if m.TurnLocal != nil {
			sum := m.TurnLocal.Add(parsed)
			m.TurnLocal = &sum
		} else {
			cp := parsed
			m.TurnLocal = &cp
		}
		if m.Totals != nil {
			sum := m.Totals.Add(parsed)
			tokens = &sum
		} else {
			cp := parsed
			tokens = &cp
		}
	}
	return m.report(tokens, ctx, "acp_resume_baseline_unknown")
}

// InputID returns the current active turn's input correlation ID, if set.
func (c *SessionCore) InputID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Trace.InputID
}

// ModelConfirmationError indicates that opening or reconfiguring a session could not confirm
// the requested model from native runtime readback.
type ModelConfirmationError struct {
	Message            string
	Requested          string
	Reported           *string
	CatalogSelectorIDs []string
	Cause              error
}

func (e *ModelConfirmationError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Reported != nil {
		return fmt.Sprintf("could not confirm model %q (runtime reported %q)", e.Requested, *e.Reported)
	}
	return fmt.Sprintf("could not confirm model %q (runtime reported no model)", e.Requested)
}

func (e *ModelConfirmationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// IsModelConfirmationError unwraps err into a *ModelConfirmationError when present.
func IsModelConfirmationError(err error) (*ModelConfirmationError, bool) {
	if target, ok := errors.AsType[*ModelConfirmationError](err); ok && target != nil {
		return target, true
	}
	return nil, false
}

// AgentTokenTotal records one agent path's latest cumulative token totals within a session.
type AgentTokenTotal struct {
	AgentPath []string    `json:"agentPath"`
	Tokens    TokenTotals `json:"tokens"`
}

// SessionUsage provides deduplicated session-level token usage broken down by agent path,
// plus any unattributed remainder and derived child-session rollups.
type SessionUsage struct {
	Total        *TokenTotals      `json:"total"`
	ByAgent      []AgentTokenTotal `json:"byAgent,omitempty"`
	Unattributed *TokenTotals      `json:"unattributed,omitempty"`
	WithChildren *TokenTotals      `json:"withChildren,omitempty"`
}

type sessionTokensFold struct {
	order  []string
	agents map[string]AgentTokenTotal
	total  *TokenTotals
}

func pathSliceKey(path []string) string {
	b, _ := json.Marshal(nonNilSlice(path))
	return string(b)
}

func hasPositiveTokens(t TokenTotals) bool {
	return t.InputTokens > 0 || t.OutputTokens > 0
}

func buildSessionUsage(byAgent []AgentTokenTotal, reported *TokenTotals) SessionUsage {
	if len(byAgent) == 0 && reported == nil {
		return SessionUsage{Total: nil}
	}
	var attributed TokenTotals
	for _, entry := range byAgent {
		attributed = attributed.Add(entry.Tokens)
	}
	var unattributed *TokenTotals
	if reported != nil {
		rem := reported.Subtract(attributed)
		if hasPositiveTokens(rem) {
			unattributed = &rem
		}
	}
	total := attributed
	if reported != nil {
		total = *reported
	}
	onlyRoot := len(byAgent) <= 1
	for _, entry := range byAgent {
		if len(entry.AgentPath) != 0 {
			onlyRoot = false
			break
		}
	}
	out := SessionUsage{
		Total:        &total,
		Unattributed: unattributed,
	}
	if !onlyRoot || unattributed != nil {
		out.ByAgent = byAgent
	}
	return out
}

func reachableChildSessions(graph SessionGraph, rootID string) map[string]bool {
	children := map[string]bool{}
	if rootID == "" {
		return children
	}
	queue := []string{rootID}
	visited := map[string]bool{rootID: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, edge := range graph.Edges {
			if edge.ParentSessionID == cur && edge.ChildSessionID != "" && !visited[edge.ChildSessionID] {
				visited[edge.ChildSessionID] = true
				children[edge.ChildSessionID] = true
				queue = append(queue, edge.ChildSessionID)
			}
		}
	}
	return children
}

// UsageOfRecords folds VoyageRecords into a deduplicated per-agent SessionUsage snapshot.
// When sessionID is non-empty, derived child sessions linked in graph (or GraphOfRecords) are
// kept separate from root agents and rolled up into WithChildren.
func UsageOfRecords(records []VoyageRecord, sessionID string, graph *SessionGraph) SessionUsage {
	var lineage SessionGraph
	if graph != nil {
		lineage = *graph
	} else {
		lineage = GraphOfRecords(sessionID, records)
	}
	children := reachableChildSessions(lineage, sessionID)
	perSession := map[string]*sessionTokensFold{}

	ensureFold := func(sid string) *sessionTokensFold {
		f := perSession[sid]
		if f == nil {
			f = &sessionTokensFold{agents: map[string]AgentTokenTotal{}}
			perSession[sid] = f
		}
		return f
	}

	for i := range records {
		rec := &records[i]
		if rec.Kind != VoyageFrame {
			continue
		}
		inRoot := sessionID == "" || rec.SessionID == sessionID
		inChild := sessionID != "" && children[rec.SessionID]
		if !inRoot && !inChild {
			continue
		}
		sidKey := ""
		if sessionID != "" {
			sidKey = rec.SessionID
		}
		fold := ensureFold(sidKey)
		ap := append([]string{}, rec.AgentPath...)
		apKey := pathSliceKey(ap)

		for _, rawEv := range rec.Events {
			evObj := decodeJSONObj(rawEv)
			if k, _ := getStringField(evObj, "kind"); k != "usage" {
				continue
			}
			usageObj := decodeJSONObj(evObj["usage"])
			if usageObj == nil {
				continue
			}
			if tokRaw, ok := usageObj["tokens"]; ok && !isJSONNull(tokRaw) {
				var tt TokenTotals
				if json.Unmarshal(tokRaw, &tt) == nil {
					if _, exists := fold.agents[apKey]; !exists {
						fold.order = append(fold.order, apKey)
					}
					fold.agents[apKey] = AgentTokenTotal{AgentPath: ap, Tokens: tt}
				}
			}
			if totRaw, ok := usageObj["total"]; ok && !isJSONNull(totRaw) {
				var tot TokenTotals
				if json.Unmarshal(totRaw, &tot) == nil {
					fold.total = &tot
				}
			}
		}
	}

	ofSession := func(sid string) SessionUsage {
		f := perSession[sid]
		if f == nil {
			return SessionUsage{Total: nil}
		}
		entries := make([]AgentTokenTotal, 0, len(f.order))
		for _, k := range f.order {
			entries = append(entries, f.agents[k])
		}
		return buildSessionUsage(entries, f.total)
	}

	ownKey := ""
	if sessionID != "" {
		ownKey = sessionID
	}
	own := ofSession(ownKey)
	if sessionID != "" && own.Total != nil && len(children) > 0 {
		sum := *own.Total
		hasChild := false
		childIDs := make([]string, 0, len(children))
		for cid := range children {
			childIDs = append(childIDs, cid)
		}
		slices.Sort(childIDs)
		for _, cid := range childIDs {
			cu := ofSession(cid)
			if cu.Total != nil {
				sum = sum.Add(*cu.Total)
				hasChild = true
			}
		}
		if hasChild {
			own.WithChildren = &sum
		}
	}
	return own
}

// ReadSessionUsage computes the per-agent SessionUsage breakdown for sess without widening Session.
// It prefers live SessionCore meters when available and falls back to folding sess.Records().
func ReadSessionUsage(sess Session) SessionUsage {
	if sess == nil {
		return SessionUsage{}
	}
	ins, hasIns := InspectSession(sess)
	var records []VoyageRecord
	if hasIns {
		records = ins.Records()
	}
	folded := UsageOfRecords(records, sess.ID(), nil)
	if folded.Total != nil {
		return folded
	}
	if cs, ok := sess.(*CoreSession); ok {
		cs.core.mu.Lock()
		defer cs.core.mu.Unlock()
		var entries []AgentTokenTotal
		if cs.core.state.Billing.Meter.Totals != nil {
			entries = append(entries, AgentTokenTotal{
				AgentPath: []string{},
				Tokens:    *cs.core.state.Billing.Meter.Totals,
			})
		}
		keys := make([]string, 0, len(cs.core.state.Billing.ChildMeters))
		for k := range cs.core.state.Billing.ChildMeters {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			m := cs.core.state.Billing.ChildMeters[k]
			if m != nil && m.Totals != nil {
				entries = append(entries, AgentTokenTotal{
					AgentPath: strings.Split(k, "\x00"),
					Tokens:    *m.Totals,
				})
			}
		}
		if len(entries) > 0 {
			return buildSessionUsage(entries, nil)
		}
	}
	if hasIns {
		if u := ins.Usage(); u != nil {
			cp := *u
			return SessionUsage{Total: &cp}
		}
	}
	return SessionUsage{}
}

// AttributionTier declares how sub-agent work appears in a runtime's event stream.
type AttributionTier = sessionmodel.AttributionTier

const (
	AttributionNone       = sessionmodel.AttributionNone
	AttributionOpaque     = sessionmodel.AttributionOpaque
	AttributionAttributed = sessionmodel.AttributionAttributed
	AttributionNested     = sessionmodel.AttributionNested
)

// CompositeCallKey builds an attribution-safe key `(agentPath, callID)` preventing
// cross-subagent toolCallId / turnId collisions in a flattened event stream.
func CompositeCallKey(agentPath []string, callID string) string {
	if len(agentPath) == 0 {
		return callID
	}
	return strings.Join(agentPath, "\x1f") + "\x1e" + callID
}

// SessionNode represents one root or child agent session in a SessionGraph.
type SessionNode struct {
	ID        string   `json:"id"`
	ParentID  *string  `json:"parentId,omitempty"`
	AgentName *string  `json:"agentName,omitempty"`
	AgentPath []string `json:"agentPath"`
}

// SessionEdge links a parent session (and optional originating tool call) to a child session.
type SessionEdge struct {
	ParentSessionID string   `json:"parentSessionId"`
	ChildSessionID  string   `json:"childSessionId"`
	CallID          string   `json:"callId,omitempty"`
	AgentPath       []string `json:"agentPath"`
}

// SessionGraph captures the observed parent/child session topology of a run.
type SessionGraph struct {
	RootID string        `json:"rootId"`
	Nodes  []SessionNode `json:"nodes"`
	Edges  []SessionEdge `json:"edges"`
}

// GraphOfEvents folds an Event slice into a deduplicated SessionGraph.
func GraphOfEvents(rootID string, events []Event) SessionGraph {
	g := SessionGraph{
		RootID: rootID,
		Nodes:  []SessionNode{{ID: rootID, AgentPath: []string{}}},
		Edges:  []SessionEdge{},
	}
	seenNodes := map[string]int{rootID: 0}
	seenEdges := map[string]struct{}{}

	ensureNode := func(id string, parent *string, name *string, path []string) {
		if id == "" {
			return
		}
		if idx, ok := seenNodes[id]; ok {
			if g.Nodes[idx].ParentID == nil && parent != nil {
				p := *parent
				g.Nodes[idx].ParentID = &p
			}
			if g.Nodes[idx].AgentName == nil && name != nil {
				n := *name
				g.Nodes[idx].AgentName = &n
			}
			return
		}
		var parentCopy, nameCopy *string
		if parent != nil && *parent != "" {
			p := *parent
			parentCopy = &p
		}
		if name != nil && *name != "" {
			n := *name
			nameCopy = &n
		}
		cpPath := append([]string{}, path...)
		seenNodes[id] = len(g.Nodes)
		g.Nodes = append(g.Nodes, SessionNode{
			ID:        id,
			ParentID:  parentCopy,
			AgentName: nameCopy,
			AgentPath: cpPath,
		})
	}

	addEdge := func(parent, child, callID string, path []string) {
		if parent == "" || child == "" {
			return
		}
		edgeKey := parent + "\x00" + child + "\x00" + CompositeCallKey(path, callID)
		if _, ok := seenEdges[edgeKey]; ok {
			return
		}
		seenEdges[edgeKey] = struct{}{}
		g.Edges = append(g.Edges, SessionEdge{
			ParentSessionID: parent,
			ChildSessionID:  child,
			CallID:          callID,
			AgentPath:       append([]string{}, path...),
		})
	}

	for i := range events {
		ev := &events[i]
		if ev.Kind.Type == EventSubagentSpawned && ev.Kind.ThreadID != "" {
			parent := ev.Kind.ParentThreadID
			if parent == "" {
				parent = rootID
			}
			ensureNode(parent, nil, nil, nil)
			ensureNode(ev.Kind.ThreadID, &parent, ev.Kind.AgentName, ev.AgentPath)
			callID := ""
			if len(ev.AgentPath) > 0 {
				callID = ev.AgentPath[len(ev.AgentPath)-1]
			}
			addEdge(parent, ev.Kind.ThreadID, callID, ev.AgentPath)
		}
	}
	return g
}

// GraphOfRecords folds VoyageRecords (including `child_session` markers and subagent events) into a SessionGraph.
func GraphOfRecords(rootID string, records []VoyageRecord) SessionGraph {
	var allEvents []Event
	for i := range records {
		allEvents = append(allEvents, records[i].NativeEvents...)
	}
	g := GraphOfEvents(rootID, allEvents)
	seenNodes := make(map[string]int, len(g.Nodes))
	for i, n := range g.Nodes {
		seenNodes[n.ID] = i
	}
	seenEdges := make(map[string]struct{}, len(g.Edges))
	for _, e := range g.Edges {
		seenEdges[e.ParentSessionID+"\x00"+e.ChildSessionID] = struct{}{}
	}

	for i := range records {
		rec := &records[i]
		for _, rawEv := range rec.Events {
			obj := decodeJSONObj(rawEv)
			kind, _ := getStringField(obj, "kind")
			if kind != "child_session" {
				continue
			}
			parent, _ := getStringField(obj, "parentSessionId")
			child, _ := getStringField(obj, "childSessionId")
			if parent == "" {
				parent = rootID
			}
			if child == "" {
				continue
			}
			if _, ok := seenNodes[child]; !ok {
				p := parent
				seenNodes[child] = len(g.Nodes)
				g.Nodes = append(g.Nodes, SessionNode{
					ID:        child,
					ParentID:  &p,
					AgentPath: append([]string{}, rec.AgentPath...),
				})
			}
			if _, ok := seenEdges[parent+"\x00"+child]; !ok {
				seenEdges[parent+"\x00"+child] = struct{}{}
				var callID string
				if len(rec.AgentPath) > 0 {
					callID = rec.AgentPath[len(rec.AgentPath)-1]
				}
				g.Edges = append(g.Edges, SessionEdge{
					ParentSessionID: parent,
					ChildSessionID:  child,
					CallID:          callID,
					AgentPath:       append([]string{}, rec.AgentPath...),
				})
			}
		}
	}
	return g
}

// SessionResources reports live host memory (RSS in bytes) and process count for a runtime session's process tree.
type SessionResources struct {
	RSSBytes  uint64 `json:"rss"`
	Processes int    `json:"processes"`
}

// ReadSessionResources inspects the OS process table (zero CGO) for sess.ProcessGroupID() and its descendants.
// Returns (nil, nil) when the session runs in-process, has already exited, or runs on an unsupported OS.
func ReadSessionResources(ctx context.Context, sess Session) (*SessionResources, error) {
	if sess == nil || runtime.GOOS == "windows" {
		return nil, nil
	}
	ins, ok := InspectSession(sess)
	if !ok {
		return nil, nil
	}
	pgidPtr := ins.ProcessGroupID()
	if pgidPtr == nil || *pgidPtr == 0 {
		return nil, nil
	}
	target := int(*pgidPtr)

	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,pgid=,rss=").Output()
	if err != nil {
		return nil, nil
	}
	type procRow struct {
		pid  int
		ppid int
		pgid int
		rssK uint64
	}
	var rows []procRow
	inTree := map[int]bool{}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		pgid, err3 := strconv.Atoi(fields[2])
		rssK, err4 := strconv.ParseUint(fields[3], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}
		rows = append(rows, procRow{pid: pid, ppid: ppid, pgid: pgid, rssK: rssK})
		if pid == target || pgid == target {
			inTree[pid] = true
		}
	}
	if len(inTree) == 0 {
		return nil, nil
	}
	// Propagate descendant membership across child process groups.
	for changed := true; changed; {
		changed = false
		for _, r := range rows {
			if !inTree[r.pid] && inTree[r.ppid] {
				inTree[r.pid] = true
				changed = true
			}
		}
	}
	var totalRSS uint64
	count := 0
	for _, r := range rows {
		if inTree[r.pid] {
			count++
			totalRSS = satAdd(totalRSS, r.rssK*1024)
		}
	}
	if count == 0 {
		return nil, nil
	}
	return &SessionResources{
		RSSBytes:  totalRSS,
		Processes: count,
	}, nil
}

// SuggestedVersionEntry records the recommended minimum CLI version for current flagship models.
type SuggestedVersionEntry struct {
	RuntimeID  string `json:"runtimeId"`
	MinVersion string `json:"minVersion"`
	Reason     string `json:"reason"`
}

// SuggestedVersionReport summarizes whether an installed runtime meets the recommended version floor.
type SuggestedVersionReport struct {
	RuntimeID        string  `json:"runtimeId"`
	InstalledVersion *string `json:"installedVersion,omitempty"`
	SuggestedVersion string  `json:"suggestedVersion,omitempty"`
	MeetsSuggestion  bool    `json:"meetsSuggestion"`
	UpgradeSuggested bool    `json:"upgradeSuggested"`
	Reason           string  `json:"reason,omitempty"`
}

var builtinSuggestedVersions = []SuggestedVersionEntry{
	{RuntimeID: "antigravity", MinVersion: "1.5.0", Reason: "ACP session handshake, model options, and swarm artifacts"},
	{RuntimeID: "claude", MinVersion: "2.1.280", Reason: "stream-json partial input deltas, subagent attribution, and latest flagship model catalog"},
	{RuntimeID: "codex", MinVersion: "0.149.0", Reason: "app-server child-thread attribution, priority service tier, and thread/fork"},
	{RuntimeID: "opencode", MinVersion: "2.3.0", Reason: "OpenCode v2 background child updates and ACP steering"},
	{RuntimeID: "kimi", MinVersion: "2.7.3", Reason: "KAP WebSocket multi-agent attribution, steering, and stopTask"},
	{RuntimeID: "minimax-code", MinVersion: "0.8.8", Reason: "ACP session handshake, per-model thinking effort options, and quota endpoint"},
	{RuntimeID: "pi", MinVersion: "1.9.0", Reason: "RPC thinking levels, extension command dispositions, and compaction"},
	{RuntimeID: "qwen", MinVersion: "0.27.0", Reason: "SDK stream-json channel and context usage readback"},
}

// SuggestedVersions returns a copy of the built-in per-runtime recommended minimum versions.
func SuggestedVersions() []SuggestedVersionEntry {
	return slices.Clone(builtinSuggestedVersions)
}

// ParseSuggestedVersions decodes a JSON map or array of suggested minimum versions.
func ParseSuggestedVersions(data []byte) ([]SuggestedVersionEntry, error) {
	var arr []SuggestedVersionEntry
	if err := json.Unmarshal(data, &arr); err == nil {
		return arr, nil
	}
	var m map[string]struct {
		MinVersion string `json:"minVersion"`
		Reason     string `json:"reason"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	out := make([]SuggestedVersionEntry, 0, len(m))
	for k, v := range m {
		out = append(out, SuggestedVersionEntry{RuntimeID: k, MinVersion: v.MinVersion, Reason: v.Reason})
	}
	slices.SortFunc(out, func(a, b SuggestedVersionEntry) int {
		return strings.Compare(a.RuntimeID, b.RuntimeID)
	})
	return out, nil
}

// CheckSuggestedVersion compares an Installation against the built-in suggested version floor.
// It never blocks execution: it only advises when an installed version is older than recommended.
func CheckSuggestedVersion(runtimeID string, inst Installation) SuggestedVersionReport {
	bare := strings.TrimPrefix(runtimeID, "acp:")
	var entry *SuggestedVersionEntry
	for i := range builtinSuggestedVersions {
		if builtinSuggestedVersions[i].RuntimeID == bare {
			entry = &builtinSuggestedVersions[i]
			break
		}
	}
	if entry == nil {
		return SuggestedVersionReport{
			RuntimeID:        bare,
			InstalledVersion: inst.Version,
			MeetsSuggestion:  true,
		}
	}
	rep := SuggestedVersionReport{
		RuntimeID:        bare,
		InstalledVersion: inst.Version,
		SuggestedVersion: entry.MinVersion,
	}
	if inst.Kind != InstallAvailable || inst.Version == nil {
		rep.MeetsSuggestion = false
		return rep
	}
	gotVer, okGot := parseLooseSemver(*inst.Version)
	minVer, okMin := parseLooseSemver(entry.MinVersion)
	if !okGot || !okMin {
		rep.MeetsSuggestion = true
		return rep
	}
	if compareSemverTuple(gotVer, minVer) < 0 {
		rep.MeetsSuggestion = false
		rep.UpgradeSuggested = true
		rep.Reason = entry.Reason
		return rep
	}
	rep.MeetsSuggestion = true
	return rep
}

func parseLooseSemver(raw string) ([3]uint64, bool) {
	for tok := range strings.FieldsSeq(raw) {
		tok = strings.Trim(tok, ",;()[]")
		tok = strings.TrimLeft(tok, "vV")
		if idx := strings.IndexAny(tok, "-+"); idx >= 0 {
			tok = tok[:idx]
		}
		parts := strings.Split(tok, ".")
		if len(parts) < 2 || len(parts) > 3 {
			continue
		}
		maj, err1 := strconv.ParseUint(parts[0], 10, 64)
		minV, err2 := strconv.ParseUint(parts[1], 10, 64)
		var pat uint64
		var err3 error
		if len(parts) == 3 {
			pat, err3 = strconv.ParseUint(parts[2], 10, 64)
		}
		if err1 == nil && err2 == nil && err3 == nil {
			return [3]uint64{maj, minV, pat}, true
		}
	}
	return [3]uint64{}, false
}

func compareSemverTuple(a, b [3]uint64) int {
	for i := range 3 {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}
