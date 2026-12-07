package orchestrator

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"

	"vibevalley.dev/vibevalley/kit/agent/durable"
)

// InboxDocKind is the durable document kind for runtime inbox alerts.
const InboxDocKind = "pi.inbox"

type runtimeInboxDoc struct {
	Items []runtimeInboxAlertRaw `json:"items"`
}

type runtimeInboxAlertRaw struct {
	Kind           string `json:"kind"`
	TaskID         string `json:"taskId"`
	ConversationID string `json:"conversationId"`
	CreatedAtMS    int64  `json:"createdAtMs"`
	Title          string `json:"title"`
	Message        string `json:"message"`
}

// InboxAlertKind is the normalized alert category decoded from a pi.inbox document.
type InboxAlertKind uint8

const (
	InboxAlertBudgetReached InboxAlertKind = iota + 1
	InboxAlertMention
)

// InboxAlert is a decoded runtime inbox alert ready for host-side projection.
type InboxAlert struct {
	ID          string
	Kind        InboxAlertKind
	RawKind     string
	TaskID      string
	SessionID   *string
	CreatedAtMS int64
	Title       string
	Message     string
}

type scopeKey struct {
	scopeKind string
	scopeID   string
}

type revKey struct {
	scopeKind string
	scopeID   string
	docKind   string
}

// InboxProjection is a stateful revision-deduplicated projection of pi.inbox durable documents.
type InboxProjection struct {
	alerts    map[scopeKey][]InboxAlert
	revisions map[revKey]int64
}

// NewInboxProjection creates an empty InboxProjection.
func NewInboxProjection() *InboxProjection {
	return &InboxProjection{
		alerts:    make(map[scopeKey][]InboxAlert),
		revisions: make(map[revKey]int64),
	}
}

// Alerts returns all currently projected runtime inbox alerts across all scopes in deterministic order.
func (p *InboxProjection) Alerts() []InboxAlert {
	if p == nil || len(p.alerts) == 0 {
		return nil
	}
	keys := make([]scopeKey, 0, len(p.alerts))
	for k := range p.alerts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].scopeKind != keys[j].scopeKind {
			return keys[i].scopeKind < keys[j].scopeKind
		}
		return keys[i].scopeID < keys[j].scopeID
	})
	var out []InboxAlert
	for _, k := range keys {
		out = append(out, p.alerts[k]...)
	}
	return out
}

// ApplyDoc applies a durable pi.inbox document update or retirement.
// Returns true when the projection changed.
func (p *InboxProjection) ApplyDoc(doc *durable.Document, retired bool) bool {
	if p == nil || doc == nil || doc.DocKind != InboxDocKind {
		return false
	}
	if p.alerts == nil {
		p.alerts = make(map[scopeKey][]InboxAlert)
	}
	if p.revisions == nil {
		p.revisions = make(map[revKey]int64)
	}
	rk := revKey{scopeKind: doc.ScopeKind, scopeID: doc.ScopeID, docKind: doc.DocKind}
	if retired {
		if _, ok := p.revisions[rk]; !ok {
			return false
		}
		delete(p.revisions, rk)
	} else {
		if prev, ok := p.revisions[rk]; ok && prev >= doc.Rev {
			return false
		}
		p.revisions[rk] = doc.Rev
	}

	sk := scopeKey{scopeKind: doc.ScopeKind, scopeID: doc.ScopeID}
	if retired {
		delete(p.alerts, sk)
		return true
	}

	var parsed runtimeInboxDoc
	if len(doc.State) > 0 {
		if err := json.Unmarshal(doc.State, &parsed); err != nil {
			slog.Error("failed to decode RuntimeInboxDoc",
				"scope_kind", doc.ScopeKind,
				"scope_id", doc.ScopeID,
				"error", err,
			)
		}
	}

	items := make([]InboxAlert, 0, len(parsed.Items))
	for n, alert := range parsed.Items {
		if alert.Kind == "permission_park" {
			continue
		}
		kind := InboxAlertMention
		if alert.Kind == "budget_reached" {
			kind = InboxAlertBudgetReached
		}
		id := fmt.Sprintf("durable:%s:%s:%d:%d", alert.Kind, alert.TaskID, alert.CreatedAtMS, n)
		var sessionID *string
		if alert.ConversationID != "" {
			s := alert.ConversationID
			sessionID = &s
		}
		items = append(items, InboxAlert{
			ID:          id,
			Kind:        kind,
			RawKind:     alert.Kind,
			TaskID:      alert.TaskID,
			SessionID:   sessionID,
			CreatedAtMS: alert.CreatedAtMS,
			Title:       alert.Title,
			Message:     alert.Message,
		})
	}
	p.alerts[sk] = items
	return true
}
