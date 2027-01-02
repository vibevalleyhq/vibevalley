package agent

import (
	"context"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func (b *Bridge) seedSessionAllowedRules(sessionID string, rules []string) {
	if b == nil || sessionID == "" || len(rules) == 0 {
		return
	}
	b.alwaysAllowedMu.Lock()
	if b.sessionAllowAlways == nil {
		b.sessionAllowAlways = make(map[string]map[string]bool)
	}
	set := b.sessionAllowAlways[sessionID]
	if set == nil {
		set = make(map[string]bool, len(rules))
		b.sessionAllowAlways[sessionID] = set
	}
	for _, r := range rules {
		if trimmed := strings.TrimSpace(r); trimmed != "" {
			set[trimmed] = true
		}
	}
	b.alwaysAllowedMu.Unlock()
}

func (b *Bridge) isSessionToolAlwaysAllowed(sessionID, ruleKey string) bool {
	if b == nil || sessionID == "" || ruleKey == "" {
		return false
	}
	b.alwaysAllowedMu.Lock()
	defer b.alwaysAllowedMu.Unlock()
	rules := b.sessionAllowAlways[sessionID]
	return rules[ruleKey]
}

func (b *Bridge) recordSessionToolAlwaysAllowed(sessionID, ruleKey string) {
	if b == nil || sessionID == "" || ruleKey == "" {
		return
	}
	b.alwaysAllowedMu.Lock()
	if b.sessionAllowAlways == nil {
		b.sessionAllowAlways = make(map[string]map[string]bool)
	}
	rules := b.sessionAllowAlways[sessionID]
	if rules == nil {
		rules = make(map[string]bool)
		b.sessionAllowAlways[sessionID] = rules
	}
	rules[ruleKey] = true
	b.alwaysAllowedMu.Unlock()
}

func (b *Bridge) persistSessionAllowedRule(sessionID, ruleKey string) {
	trimmed := strings.TrimSpace(ruleKey)
	if b == nil || sessionID == "" || trimmed == "" {
		return
	}
	b.recordSessionToolAlwaysAllowed(sessionID, trimmed)
	if b.Store == nil || b.Store.Session == nil {
		return
	}
	ctx := context.Background()
	s, err := b.Store.Session.Get(ctx, sessionID)
	if err != nil || s == nil || slices.Contains(s.Policy.AllowedRules, trimmed) {
		return
	}
	s.Policy.AllowedRules = append(s.Policy.AllowedRules, trimmed)
	_ = b.Store.Session.Put(ctx, s, false)
}

func (b *Bridge) clearSessionToolAlwaysAllowed(sessionID string) {
	if b == nil || sessionID == "" {
		return
	}
	b.alwaysAllowedMu.Lock()
	delete(b.sessionAllowAlways, sessionID)
	b.alwaysAllowedMu.Unlock()
}

func (m *managedLiveSession) setPendingPermRule(reqID, ruleKey string) {
	if m == nil || reqID == "" {
		return
	}
	m.mu.Lock()
	if m.pendingPermRules == nil {
		m.pendingPermRules = make(map[string]string)
	}
	m.pendingPermRules[reqID] = ruleKey
	m.mu.Unlock()
}

func (m *managedLiveSession) getPendingPermRule(reqID string) string {
	if m == nil || reqID == "" {
		return ""
	}
	m.mu.Lock()
	ruleKey := m.pendingPermRules[reqID]
	m.mu.Unlock()
	return ruleKey
}

func (m *managedLiveSession) deletePendingPermRule(reqID string) {
	if m == nil || reqID == "" {
		return
	}
	m.mu.Lock()
	delete(m.pendingPermRules, reqID)
	m.mu.Unlock()
}

func (m *managedLiveSession) takeMatchingPendingPermReqs(ruleKey, excludeReqID string) []string {
	if m == nil || ruleKey == "" {
		return nil
	}
	m.mu.Lock()
	var matched []string
	for id, rk := range m.pendingPermRules {
		if id != excludeReqID && rk == ruleKey {
			matched = append(matched, id)
			delete(m.pendingPermRules, id)
		}
	}
	m.mu.Unlock()
	return matched
}

func (b *Bridge) handleLivePermissionRequested(ms *managedLiveSession, sessionID string, k oarcore.EventKind, sink LiveTurnSink) {
	ruleKey := oarcore.PermissionRuleKey(k.Tool, k.Summary, k.Input)
	if ruleKey != "" && (oarcore.IsReadOnlyDiscoveryRule(ruleKey) || b.isSessionToolAlwaysAllowed(sessionID, ruleKey)) {
		if err := oarcore.RespondPermissionWithFallback(context.Background(), ms.sess.RespondPermission, k.RequestID, oarcore.AllowAlways()); err == nil {
			return
		}
	}
	ms.setPendingPermRule(k.RequestID, ruleKey)
	if sink.OnPermissionRequest != nil {
		var inStr *string
		if len(k.Input) > 0 {
			s := string(k.Input)
			inStr = &s
		}
		sink.OnPermissionRequest(protocol.SessionPermissionRequest{
			RequestId: k.RequestID,
			Tool:      k.Tool,
			Summary:   k.Summary,
			Input:     inStr,
		})
	}
}

func dispatchLivePermissionResolved(k oarcore.EventKind, sink LiveTurnSink) {
	if sink.OnPermissionResolved == nil {
		return
	}
	dec := protocol.SessionPermissionDecisionDeny
	var msg *string
	if k.PermissionDecision != nil {
		switch k.PermissionDecision.Kind {
		case oarcore.DecisionAllowAlways:
			dec = protocol.SessionPermissionDecisionAllowAlways
		case oarcore.DecisionAllowOnce:
			dec = protocol.SessionPermissionDecisionAllowOnce
		case oarcore.DecisionDeny:
			dec = protocol.SessionPermissionDecisionDeny
			msg = k.PermissionDecision.Message
		}
	}
	sink.OnPermissionResolved(k.RequestID, dec, msg)
}

func dispatchLiveInteractionResolved(k oarcore.EventKind, sink LiveTurnSink) {
	if sink.OnInteractionResolved == nil {
		return
	}
	accepted := k.InteractionDecision == nil || k.InteractionDecision.Kind != oarcore.InteractionCancel
	sink.OnInteractionResolved(k.RequestID, accepted, nil)
}
