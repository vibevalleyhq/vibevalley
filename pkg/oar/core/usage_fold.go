package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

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
	var target *ModelConfirmationError
	if errors.As(err, &target) && target != nil {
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
	records := sess.Records()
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
	if u := sess.Usage(); u != nil {
		cp := *u
		return SessionUsage{Total: &cp}
	}
	return SessionUsage{}
}
