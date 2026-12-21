package core

import (
	"encoding/json"
	"math"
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
