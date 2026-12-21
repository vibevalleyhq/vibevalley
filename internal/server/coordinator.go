package server

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// domainCoordinator is the explicit L4 cross-domain coordinator owning multi-service workflows
// between isolated L3 services (Issue <-> Note, Provider/Setting -> Agent/Connector, Media -> Channel,
// Issue -> Game). Holding *serverServices eliminates post-construction mutable setters and inline
// multi-service closures scattered across app.go and router_endpoints.go.
type domainCoordinator struct {
	svcs *serverServices
}

func newDomainCoordinator(svcs *serverServices) *domainCoordinator {
	return &domainCoordinator{svcs: svcs}
}

func (c *domainCoordinator) OnIssueDone(ctx context.Context, _ string) {
	if c.svcs.game != nil {
		c.svcs.game.AwardCoins(ctx, 25, 30, "issues_done")
	}
}

func (c *domainCoordinator) SyncIssueBodyNote(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error) {
	if c.svcs.note == nil {
		return existingBodyNoteID, nil
	}
	return c.svcs.note.SyncIssueBodyNote(ctx, issueID, title, existingBodyNoteID, markdown)
}

func (c *domainCoordinator) IssueBodyNoteID(ctx context.Context, issueRef string) (string, string, bool) {
	if c.svcs.issue == nil {
		return "", "", false
	}
	iss, apiErr := c.svcs.issue.Get(ctx, issueRef)
	if apiErr != nil {
		return "", "", false
	}
	return iss.Id, iss.BodyNoteId, true
}

func (c *domainCoordinator) CreateWrapUpIssue(ctx context.Context, title string, repo *string) (string, int64, bool) {
	if c.svcs.issue == nil {
		return "", 0, false
	}
	applied, apiErr := c.svcs.issue.Create(ctx, protocol.IssueRequest{Title: title, Repo: repo})
	if apiErr != nil {
		return "", 0, false
	}
	return applied.Issue.Id, applied.Issue.Number, true
}

func (c *domainCoordinator) SetIssueBodyNote(ctx context.Context, issueID, noteID string) {
	if c.svcs.issue != nil {
		_, _ = c.svcs.issue.SetBodyNote(ctx, issueID, noteID)
	}
}

func (c *domainCoordinator) ResolveChannelAgent(ctx context.Context, channelID string) string {
	if c.svcs.channel != nil {
		row, err := c.svcs.channel.GetChannelRow(ctx, channelID)
		if err == nil && row != nil && row.Orchestrator != nil {
			if ag := strings.TrimSpace(*row.Orchestrator); ag != "" {
				return ag
			}
		}
	}
	return protocol.DefaultOrchestrator
}

func (c *domainCoordinator) UpdateProvider(_ context.Context, req protocol.ProviderUpdate) (protocol.ProviderStatus, *protocol.ApiError) {
	res, apiErr := c.svcs.provider.Update(req)
	if apiErr == nil && c.svcs.agent != nil {
		c.svcs.agent.RefreshVivianStatus(c.svcs.setting.HasChatKey())
	}
	return res, apiErr
}

func (c *domainCoordinator) VerifyProvider(ctx context.Context, req protocol.ProviderVerifyRequest) (protocol.ProviderStatus, *protocol.ApiError) {
	res, apiErr := c.svcs.provider.Verify(ctx, req)
	if apiErr == nil && c.svcs.agent != nil {
		c.svcs.agent.RefreshVivianStatus(c.svcs.setting.HasChatKey())
	}
	return res, apiErr
}

func (c *domainCoordinator) UpdateSettings(ctx context.Context, req protocol.SettingsUpdate) (protocol.SettingsStatus, *protocol.ApiError) {
	res, apiErr := c.svcs.setting.Update(req)
	if apiErr == nil {
		if req.DeepseekApiKey != nil && c.svcs.agent != nil {
			c.svcs.agent.RefreshVivianStatus(c.svcs.setting.HasChatKey())
		}
		if req.ConnectorOutbox != nil && req.ConnectorOutbox.AutoDropExcess && c.svcs.connector != nil {
			c.svcs.connector.EnforceOutboxPolicyAll(ctx)
		}
	}
	return res, apiErr
}
