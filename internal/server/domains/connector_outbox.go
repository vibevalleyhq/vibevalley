package domains

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// SetOutboxSettingsProvider wires a live reader for persisted connector outbox cleanup settings.
func (c *ConnectorService) SetOutboxSettingsProvider(fn func() protocol.ConnectorOutboxSettings) {
	c.mu.Lock()
	c.outboxSettings = fn
	c.mu.Unlock()
}

func (c *ConnectorService) currentOutboxSettings() protocol.ConnectorOutboxSettings {
	c.mu.Lock()
	fn := c.outboxSettings
	c.mu.Unlock()
	if fn == nil {
		return protocol.ConnectorOutboxSettings{
			AutoDropExcess: false,
			MaxPending:     50,
			MaxAgeHours:    24,
		}
	}
	in := fn()
	if in.MaxPending <= 0 {
		in.MaxPending = 50
	} else if in.MaxPending > 5000 {
		in.MaxPending = 5000
	}
	if in.MaxAgeHours < 0 {
		in.MaxAgeHours = 0
	} else if in.MaxAgeHours > 720 {
		in.MaxAgeHours = 720
	}
	return in
}

// ClearOutbox drops pending/processing undelivered outbound messages for one connector or all connectors.
func (c *ConnectorService) ClearOutbox(ctx context.Context, req protocol.ConnectorOutboxClearInput) (protocol.ConnectorOutboxClearResult, *protocol.ApiError) {
	if c.store == nil || c.store.SQL == nil || c.store.SQL.Connector == nil {
		return protocol.ConnectorOutboxClearResult{}, protocol.NewApiError(protocol.BizCodeInternalError, "connector store unavailable")
	}
	keepLatest := int64(0)
	if req.KeepLatest != nil && *req.KeepLatest > 0 {
		keepLatest = *req.KeepLatest
	}
	rawID := strings.TrimSpace(req.Id)
	if rawID == "" || strings.EqualFold(rawID, "all") {
		var totalDropped, totalPending int64
		for _, id := range protocol.AllConnectorIDs {
			n, err := c.store.SQL.Connector.DropPendingOutgoing(ctx, id, keepLatest, "cleared by user")
			if err != nil {
				return protocol.ConnectorOutboxClearResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
			}
			totalDropped += n
			if rem, err := c.store.SQL.Connector.CountPending(ctx, id); err == nil {
				totalPending += rem
			}
		}
		if totalDropped > 0 {
			c.notifyChange(ctx)
		}
		return protocol.ConnectorOutboxClearResult{
			Id:      "all",
			Dropped: totalDropped,
			Pending: totalPending,
		}, nil
	}
	id, ok := protocol.ParseConnectorID(rawID)
	if !ok {
		return protocol.ConnectorOutboxClearResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown connector: "+rawID)
	}
	dropped, err := c.store.SQL.Connector.DropPendingOutgoing(ctx, id, keepLatest, "cleared by user")
	if err != nil {
		return protocol.ConnectorOutboxClearResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	pending, _ := c.store.SQL.Connector.CountPending(ctx, id)
	if dropped > 0 {
		c.notifyChange(ctx)
	}
	return protocol.ConnectorOutboxClearResult{
		Id:      string(id),
		Dropped: dropped,
		Pending: pending,
	}, nil
}

// EnforceOutboxPolicy trims expired or excess pending outbox messages when AutoDropExcess is enabled.
func (c *ConnectorService) EnforceOutboxPolicy(ctx context.Context, id protocol.ConnectorID) int64 {
	if c.store == nil || c.store.SQL == nil || c.store.SQL.Connector == nil {
		return 0
	}
	policy := c.currentOutboxSettings()
	if !policy.AutoDropExcess {
		return 0
	}
	var total int64
	if policy.MaxAgeHours > 0 {
		cutoff := c.store.NowMS() - policy.MaxAgeHours*3600*1000
		if n, err := c.store.SQL.Connector.DropStalePendingOutgoing(ctx, id, cutoff, "auto-dropped: expired"); err == nil {
			total += n
		}
	}
	if policy.MaxPending > 0 {
		if n, err := c.store.SQL.Connector.DropPendingOutgoing(ctx, id, policy.MaxPending, "auto-dropped: excess"); err == nil {
			total += n
		}
	}
	if total > 0 {
		c.notifyChange(ctx)
	}
	return total
}

// EnforceOutboxPolicyAll enforces the configured auto-drop policy across every connector.
func (c *ConnectorService) EnforceOutboxPolicyAll(ctx context.Context) int64 {
	var total int64
	for _, id := range protocol.AllConnectorIDs {
		total += c.EnforceOutboxPolicy(ctx, id)
	}
	return total
}

// PruneHistory removes delivered connector history older than the retention window
// and enforces any configured undelivered outbox auto-drop policy.
func (c *ConnectorService) PruneHistory(ctx context.Context) {
	if c.store == nil || c.store.SQL == nil || c.store.SQL.Connector == nil {
		return
	}
	const keptMS = 30 * 24 * 60 * 60 * 1000
	cutoff := c.store.NowMS() - keptMS
	_ = c.store.SQL.Connector.Prune(ctx, cutoff)
	c.EnforceOutboxPolicyAll(ctx)
}
