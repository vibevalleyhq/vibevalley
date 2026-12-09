package domains

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/storesql"
)

// CronService manages scheduled jobs persisted via storesql.CronService and publishes OpsSlice.
type CronService struct {
	mu      sync.Mutex
	store   *Store
	onMedia func(ctx context.Context) ([]protocol.MediaJob, protocol.MediaSummary)
}

// OpenCron creates a CronService backed by storesql.CronService and publishes initial OpsSlice.
func OpenCron(ctx context.Context, store *Store) *CronService {
	c := &CronService{store: store}
	c.PublishOps(ctx)
	return c
}

// SetMediaProvider connects MediaService for combined OpsSlice publishing.
func (c *CronService) SetMediaProvider(fn func(ctx context.Context) ([]protocol.MediaJob, protocol.MediaSummary)) {
	c.mu.Lock()
	c.onMedia = fn
	c.mu.Unlock()
}

// Create validates and persists a new cron schedule via storesql.CronService.
func (c *CronService) Create(ctx context.Context, req protocol.CronRequest) (protocol.Cron, *protocol.ApiError) {
	if strings.TrimSpace(req.Name) == "" {
		return protocol.Cron{}, protocol.NewApiError(protocol.BizCodeCronRefused, "cron name is required")
	}
	if strings.TrimSpace(req.Text) == "" {
		return protocol.Cron{}, protocol.NewApiError(protocol.BizCodeCronRefused, "cron prompt text is required")
	}
	if verr := core.ValidateCron(req, c.store.NowMS()); verr != nil {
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
		Id:      NewID("cron"),
		Name:    strings.TrimSpace(req.Name),
		Text:    strings.TrimSpace(req.Text),
		Channel: ch,
		Agent:   req.Agent,
		Repo:    req.Repo,
		When:    req.When,
		Tz:      tz,
		Enabled: true,
		Created: c.store.NowMS(),
		By:      protocol.ActorKindUser,
	}
	if err := c.store.SQL.Cron.Upsert(ctx, &cron, nil); err != nil {
		return protocol.Cron{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishOps(ctx)
	return cron, nil
}

// List returns all persisted crons from storesql.CronService.
func (c *CronService) List(ctx context.Context) []protocol.Cron {
	items, err := c.store.SQL.Cron.List(ctx)
	if err != nil {
		return []protocol.Cron{}
	}
	return items
}

// Update modifies a cron's enabled state atomically via MutateCAS.
func (c *CronService) Update(ctx context.Context, req protocol.CronUpdateInput) *protocol.ApiError {
	updated, err := c.store.SQL.Cron.MutateCAS(ctx, req.Id, func(cr *protocol.Cron) {
		if req.Enabled != nil {
			cr.Enabled = *req.Enabled
		}
	})
	if err != nil {
		if storesql.IsNotFound(err) {
			return protocol.NewApiError(protocol.BizCodeCronNotFound, "cron not found")
		}
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if updated == nil {
		return protocol.NewApiError(protocol.BizCodeCronNotFound, "cron not found")
	}
	c.PublishOps(ctx)
	return nil
}

// Delete removes a cron schedule from storesql.CronService.
func (c *CronService) Delete(ctx context.Context, id string) *protocol.ApiError {
	existing, _, err := c.store.SQL.Cron.GetWithRevision(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeCronNotFound, "cron not found")
	}
	if err := c.store.SQL.Cron.Remove(ctx, id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishOps(ctx)
	return nil
}

// PreviewDelete describes what deleting a cron will do.
func (c *CronService) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	cron, _, err := c.store.SQL.Cron.GetWithRevision(ctx, id)
	if err != nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if cron == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeCronNotFound, "cron not found")
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete scheduled task %q", cron.Name)}}, nil
}

// PublishOps publishes the current OpsSlice to StateFeed.
func (c *CronService) PublishOps(ctx context.Context) {
	items := c.List(ctx)
	views := make([]protocol.CronView, 0, len(items))
	now := c.store.NowMS()
	for _, it := range items {
		views = append(views, cronView(it, now))
	}
	c.mu.Lock()
	mediaFn := c.onMedia
	c.mu.Unlock()
	var jobs *[]protocol.MediaJob
	var summary protocol.MediaSummary
	if mediaFn != nil {
		j, s := mediaFn(ctx)
		jobs = &j
		summary = s
	}
	c.store.Feed.PublishOps(protocol.OpsSlice{
		Seq:          c.store.NextSliceSeq(),
		Crons:        views,
		Media:        jobs,
		MediaSummary: summary,
	})
}

func cronView(c protocol.Cron, nowMS int64) protocol.CronView {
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
