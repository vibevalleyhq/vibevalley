// Package cron implements the isolated single-domain scheduled job service.
// It explicitly depends only on store.CronService, kit/core.Clock, and an optional
// slice-invalidation hook — zero cross-service references, zero filesystem/network I/O.
package cron

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// Deps declares the explicit, immutable dependencies of the Cron service.
type Deps struct {
	Repo       *store.CronService
	Clock      kitcore.Clock
	SyncSlices feed.SyncFunc
}

// Service manages scheduled jobs persisted via store.CronService.
type Service struct {
	repo       *store.CronService
	clock      kitcore.Clock
	syncSlices feed.SyncFunc
}

// New creates a Cron Service with explicit narrow dependencies.
func New(deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	return &Service{
		repo:       deps.Repo,
		clock:      clk,
		syncSlices: deps.SyncSlices,
	}
}

func (s *Service) nowMS() int64 {
	return s.clock.Now().UnixMilli()
}

func (s *Service) notifyOps(ctx context.Context) {
	s.syncSlices.Sync(ctx, protocol.SliceMaskOps)
}

// Create validates and persists a new cron schedule via store.CronService.
func (s *Service) Create(ctx context.Context, req protocol.CronRequest) (protocol.Cron, *protocol.ApiError) {
	if strings.TrimSpace(req.Name) == "" {
		return protocol.Cron{}, protocol.NewApiError(protocol.BizCodeCronRefused, "cron name is required")
	}
	if strings.TrimSpace(req.Text) == "" {
		return protocol.Cron{}, protocol.NewApiError(protocol.BizCodeCronRefused, "cron prompt text is required")
	}
	if verr := core.ValidateCron(req, s.nowMS()); verr != nil {
		return protocol.Cron{}, protocol.NewApiError(protocol.BizCodeCronRefused, verr.Error())
	}
	ch := "general"
	if req.Channel != nil && strings.TrimSpace(*req.Channel) != "" {
		ch = strings.TrimSpace(*req.Channel)
	}
	tz := "UTC"
	if req.Tz != nil && strings.TrimSpace(*req.Tz) != "" {
		tz = strings.TrimSpace(*req.Tz)
	}
	cron := protocol.Cron{
		Id:      kitcore.PrefixedID("cron"),
		Name:    strings.TrimSpace(req.Name),
		Text:    strings.TrimSpace(req.Text),
		Channel: ch,
		Agent:   req.Agent,
		Repo:    req.Repo,
		When:    req.When,
		Tz:      tz,
		Enabled: true,
		Created: s.nowMS(),
		By:      protocol.ActorKindUser,
	}
	if err := s.repo.Upsert(ctx, &cron, nil); err != nil {
		return protocol.Cron{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.notifyOps(ctx)
	return cron, nil
}

// List returns all persisted crons from store.CronService.
func (s *Service) List(ctx context.Context) []protocol.Cron {
	items, err := s.repo.List(ctx)
	if err != nil {
		return []protocol.Cron{}
	}
	return items
}

// Update modifies a cron's enabled state atomically via MutateCAS.
func (s *Service) Update(ctx context.Context, req protocol.CronUpdateInput) *protocol.ApiError {
	updated, err := s.repo.MutateCAS(ctx, req.Id, func(cr *protocol.Cron) {
		if req.Enabled != nil {
			cr.Enabled = *req.Enabled
		}
	})
	if err != nil {
		if store.IsNotFound(err) {
			return protocol.NewApiError(protocol.BizCodeCronNotFound, "cron not found")
		}
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if updated == nil {
		return protocol.NewApiError(protocol.BizCodeCronNotFound, "cron not found")
	}
	s.notifyOps(ctx)
	return nil
}

// MarkRan atomically marks a due cron as having run at now (disabling one-off crons).
// Returns (updated, true, nil) only if the cron was enabled and due at or before now.
func (s *Service) MarkRan(ctx context.Context, id string, now int64) (protocol.Cron, bool, error) {
	ran := false
	updated, err := s.repo.MutateCAS(ctx, id, func(cr *protocol.Cron) {
		if !cr.Enabled {
			return
		}
		if next, ok := core.NextRun(*cr); ok && next <= now {
			*cr = core.AfterCronRun(*cr, now)
			ran = true
		}
	})
	if err != nil || updated == nil || !ran {
		return protocol.Cron{}, false, err
	}
	s.notifyOps(ctx)
	return *updated, true, nil
}

// Delete removes a cron schedule from store.CronService.
func (s *Service) Delete(ctx context.Context, id string) *protocol.ApiError {
	existing, _, err := s.repo.GetWithRevision(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeCronNotFound, "cron not found")
	}
	if err := s.repo.Remove(ctx, id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.notifyOps(ctx)
	return nil
}

// PreviewDelete describes what deleting a cron will do.
func (s *Service) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	cron, _, err := s.repo.GetWithRevision(ctx, id)
	if err != nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if cron == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeCronNotFound, "cron not found")
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete scheduled task %q", cron.Name)}}, nil
}

// View projects a protocol.Cron into an OpsSlice CronView.
func View(c protocol.Cron, nowMS int64) protocol.CronView {
	return protocol.CronView{
		Id:       c.Id,
		Name:     c.Name,
		Text:     c.Text,
		Channel:  c.Channel,
		Agent:    c.Agent,
		Repo:     c.Repo,
		When:     c.When,
		Tz:       c.Tz,
		Enabled:  c.Enabled,
		Created:  c.Created,
		LastRun:  c.LastRun,
		By:       c.By,
		Pending:  c.Pending,
		WhenText: core.CronWhenText(c.When),
		NextText: core.CronNextText(c, nowMS),
	}
}
