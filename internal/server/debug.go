package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/domains"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

const maxTimelineEvents = 512

var secretRedactRe = regexp.MustCompile(`(?i)(sk-[A-Za-z0-9_-]{8,}|vv_(?:loc|dev)_[A-Za-z0-9_-]{8,}|ghp_[A-Za-z0-9]{16,}|Bearer\s+[A-Za-z0-9._-]{10,})`)

// DebugSources supplies live server counts & runtime summaries for debug snapshots.
type DebugSources struct {
	Counts   func(ctx context.Context) protocol.DebugStateCounts
	Runtimes func() []protocol.DebugRuntimeSummary
	Sessions func() []protocol.DebugGraphSession
}

// DebugService implements VIBEVALLEY_DEBUG=1 gated diagnostics, fault injection,
// invoke observation, trajectory inspection, and redacted debug-bundle-*.zip export.
type DebugService struct {
	mu          sync.RWMutex
	store       *domains.Store
	enabled     bool
	channel     string
	dbPath      string
	bootMS      int64
	overrides   protocol.DebugOverrideConfig
	events      []protocol.DebugTimelineEvent
	dropped     int64
	nextEventID atomic.Int64
	sources     DebugSources
}

// NewDebugService creates a DebugService gated by enabled with immutable live collectors.
func NewDebugService(store *domains.Store, enabled bool, channel, dbPath string, bootMS int64, sources DebugSources) *DebugService {
	return &DebugService{
		store:   store,
		enabled: enabled,
		channel: channel,
		dbPath:  dbPath,
		bootMS:  bootMS,
		events:  make([]protocol.DebugTimelineEvent, 0, 64),
		sources: sources,
	}
}

// Enabled reports whether DevTools diagnostics are enabled.
func (d *DebugService) Enabled() bool {
	return d.enabled
}

func (d *DebugService) requireEnabled() *protocol.ApiError {
	if !d.enabled {
		return protocol.NewApiError(protocol.BizCodeForbidden, "debug endpoints require VIBEVALLEY_DEBUG=1")
	}
	return nil
}

// DelayMS implements gateway.FaultGate for non-debug RPC latency injection.
func (d *DebugService) DelayMS(op string) int64 {
	if !d.enabled {
		return 0
	}
	d.mu.RLock()
	cfg := d.overrides
	d.mu.RUnlock()
	if cfg.RpcDelayMs == 0 {
		return 0
	}
	if cfg.TargetFilter != nil && strings.TrimSpace(*cfg.TargetFilter) != "" {
		if !strings.Contains(op, strings.TrimSpace(*cfg.TargetFilter)) {
			return 0
		}
	}
	return int64(cfg.RpcDelayMs)
}

// OnCallStart implements gateway.InvokeObserver.
func (d *DebugService) OnCallStart(_ gateway.CallerContext, _ string, _ json.RawMessage) {}

// OnCallEnd implements gateway.InvokeObserver, appending a ring-buffered timeline event.
func (d *DebugService) OnCallEnd(caller gateway.CallerContext, op string, bizCode uint32, durationUS uint64) {
	if !d.enabled {
		return
	}
	dur := int64(durationUS)
	slow := durationUS > 100_000
	ev := protocol.DebugTimelineEvent{
		Id:         d.nextEventID.Add(1),
		Time:       d.store.NowMS(),
		Lane:       protocol.DebugTimelineLaneBridgeRpc,
		Kind:       op,
		TraceId:    optionalStr(caller.TraceID),
		DurationUs: &dur,
		Summary:    fmt.Sprintf("%s -> bizCode=%d (%dus)", op, bizCode, durationUS),
		Slow:       &slow,
	}
	d.mu.Lock()
	if len(d.events) >= maxTimelineEvents {
		d.events = append(d.events[1:], ev)
		d.dropped++
	} else {
		d.events = append(d.events, ev)
	}
	d.mu.Unlock()
}

// Snapshot returns a full DebugSnapshot (debug.snapshot).
func (d *DebugService) Snapshot(ctx context.Context) (protocol.DebugSnapshot, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return protocol.DebugSnapshot{}, err
	}
	d.mu.RLock()
	overrides := d.overrides
	src := d.sources
	recent := make([]protocol.DebugTimelineEvent, len(d.events))
	copy(recent, d.events)
	d.mu.RUnlock()

	var counts protocol.DebugStateCounts
	if src.Counts != nil {
		counts = src.Counts(ctx)
	}
	var runtimes []protocol.DebugRuntimeSummary
	if src.Runtimes != nil {
		runtimes = src.Runtimes()
	}
	var sessions []protocol.DebugGraphSession
	if src.Sessions != nil {
		sessions = src.Sessions()
	}
	bundle := d.store.Feed.Bundle()
	sliceSeqs := map[string]int64{
		string(protocol.SliceKindBoard):    bundle.Board.Seq,
		string(protocol.SliceKindSessions): bundle.Sessions.Seq,
		string(protocol.SliceKindCollab):   bundle.Collab.Seq,
		string(protocol.SliceKindInbox):    bundle.Inbox.Seq,
		string(protocol.SliceKindOps):      bundle.Ops.Seq,
		string(protocol.SliceKindFarm):     bundle.Farm.Seq,
	}
	boot := d.bootMS
	return protocol.DebugSnapshot{
		Overview: protocol.DebugOverview{
			Channel:        d.channel,
			Version:        d.store.Version,
			HomePath:       d.store.Home,
			WorkRoot:       d.store.WorkRoot,
			DbPath:         d.dbPath,
			BootMs:         &boot,
			ActiveSessions: counts.Sessions,
			LatestSeq:      d.store.CurrentSeq(),
			Runtimes:       runtimes,
		},
		Overrides: overrides,
		Graph: protocol.DebugGraph{
			Sessions: sessions,
		},
		StateCache: protocol.DebugStateCache{
			Seq:       d.store.CurrentSeq(),
			SliceSeqs: sliceSeqs,
			Counts:    counts,
		},
		RecentTimeline: recent,
		Responsiveness: &protocol.DebugResponsiveness{
			Status: protocol.DebugResponsivenessStatusHealthy,
		},
	}, nil
}

// TimelineList queries timeline events (debug.timeline.list).
func (d *DebugService) TimelineList(q protocol.DebugTimelineQuery) (protocol.DebugTimelinePage, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return protocol.DebugTimelinePage{}, err
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]protocol.DebugTimelineEvent, 0, len(d.events))
	var latest int64
	search := ""
	if q.Search != nil {
		search = strings.ToLower(strings.TrimSpace(*q.Search))
	}
	for _, ev := range d.events {
		if ev.Id > latest {
			latest = ev.Id
		}
		if q.AfterId != nil && ev.Id <= *q.AfterId {
			continue
		}
		if q.Lane != nil && ev.Lane != *q.Lane {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(ev.Summary), search) && !strings.Contains(strings.ToLower(ev.Kind), search) {
			continue
		}
		out = append(out, ev)
	}
	if q.Limit != nil && int(*q.Limit) < len(out) {
		out = out[len(out)-int(*q.Limit):]
	}
	return protocol.DebugTimelinePage{
		Events:   out,
		LatestId: latest,
		Dropped:  d.dropped,
	}, nil
}

// TimelineClear clears the timeline buffer (debug.timeline.clear).
func (d *DebugService) TimelineClear() *protocol.ApiError {
	if err := d.requireEnabled(); err != nil {
		return err
	}
	d.mu.Lock()
	d.events = d.events[:0]
	d.dropped = 0
	d.mu.Unlock()
	return nil
}

// OverrideSet updates fault injection settings (debug.override.set).
func (d *DebugService) OverrideSet(cfg protocol.DebugOverrideConfig) (protocol.DebugOverrideConfig, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return protocol.DebugOverrideConfig{}, err
	}
	d.mu.Lock()
	d.overrides = cfg
	d.mu.Unlock()
	return cfg, nil
}

// TrajectoryList lists recorded trajectories (debug.trajectory.list).
func (d *DebugService) TrajectoryList(ctx context.Context) ([]protocol.DebugTrajectorySummary, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return nil, err
	}
	sessions, _ := d.store.SQL.Session.All(ctx)
	out := make([]protocol.DebugTrajectorySummary, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, protocol.DebugTrajectorySummary{
			Id:        s.Id,
			Kind:      protocol.DebugTrajectoryKindIssueSession,
			Title:     s.Name,
			Runtime:   s.Runtime,
			Status:    string(s.Phase.Tag),
			UpdatedAt: s.HiredAt,
		})
	}
	return out, nil
}

// TrajectoryGet fetches a trajectory detail (debug.trajectory.get).
func (d *DebugService) TrajectoryGet(ctx context.Context, req protocol.DebugTrajectoryGetRequest) (protocol.DebugTrajectoryDetail, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return protocol.DebugTrajectoryDetail{}, err
	}
	s, err := d.store.SQL.Session.Get(ctx, req.Id)
	if err != nil || s == nil {
		return protocol.DebugTrajectoryDetail{}, protocol.NewApiError(protocol.BizCodeNotFound, "trajectory not found")
	}
	return protocol.DebugTrajectoryDetail{
		Summary: protocol.DebugTrajectorySummary{
			Id:        s.Id,
			Kind:      protocol.DebugTrajectoryKindIssueSession,
			Title:     s.Name,
			Runtime:   s.Runtime,
			Status:    string(s.Phase.Tag),
			UpdatedAt: s.HiredAt,
		},
	}, nil
}

// TrajectoryExport writes a trajectory replay directory (debug.trajectory.export).
func (d *DebugService) TrajectoryExport(ctx context.Context, req protocol.DebugTrajectoryExportRequest) (protocol.DebugTrajectoryExportResult, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return protocol.DebugTrajectoryExportResult{}, err
	}
	detail, apiErr := d.TrajectoryGet(ctx, protocol.DebugTrajectoryGetRequest{Id: req.Id, Kind: req.Kind})
	if apiErr != nil {
		return protocol.DebugTrajectoryExportResult{}, apiErr
	}
	outDir := filepath.Join(env.DebugBundlesPath(d.store.Home), "trajectory-"+req.Id)
	if req.OutDir != nil && strings.TrimSpace(*req.OutDir) != "" {
		outDir = strings.TrimSpace(*req.OutDir)
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return protocol.DebugTrajectoryExportResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	specPath := filepath.Join(outDir, "replay.json")
	raw, _ := json.MarshalIndent(detail, "", "  ")
	if err := os.WriteFile(specPath, raw, 0o600); err != nil {
		return protocol.DebugTrajectoryExportResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.DebugTrajectoryExportResult{
		Dir:                   outDir,
		ReplaySpecPath:        specPath,
		ConversationId:        req.Id,
		SourceKind:            string(detail.Summary.Kind),
		ConversationsExported: 1,
		InspectCmd:            fmt.Sprintf("vibevalley debug trajectory get %s", req.Id),
		ReplayCmd:             fmt.Sprintf("vibevalley debug replay %s", specPath),
	}, nil
}

// BundleExport writes a redacted debug-bundle-<ts>.zip archive (debug.bundle.export).
func (d *DebugService) BundleExport(ctx context.Context) (protocol.DebugBundleResult, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return protocol.DebugBundleResult{}, err
	}
	snap, apiErr := d.Snapshot(ctx)
	if apiErr != nil {
		return protocol.DebugBundleResult{}, apiErr
	}
	dir := env.DebugBundlesPath(d.store.Home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return protocol.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	name := fmt.Sprintf("debug-bundle-%d.zip", d.store.NowMS())
	zipPath := filepath.Join(dir, name)
	f, err := os.OpenFile(zipPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return protocol.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	zw := zip.NewWriter(f)
	var files []string
	var redacted uint32

	addJSON := func(entryName string, v any) error {
		raw, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		clean, n := RedactText(string(raw))
		redacted += n
		w, err := zw.Create(entryName)
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(clean)); err != nil {
			return err
		}
		files = append(files, entryName)
		return nil
	}

	_ = addJSON("snapshot.json", snap)
	_ = addJSON("slices.json", d.store.Feed.Bundle())

	if err := zw.Close(); err != nil {
		_ = f.Close()
		return protocol.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := f.Close(); err != nil {
		return protocol.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	info, err := os.Stat(zipPath)
	if err != nil {
		return protocol.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.DebugBundleResult{
		Path:          zipPath,
		SizeBytes:     info.Size(),
		Files:         files,
		RedactedCount: redacted,
	}, nil
}

// RedactText scrubs secrets from diagnostic strings and returns the count of replacements.
func RedactText(in string) (string, uint32) {
	var count uint32
	out := secretRedactRe.ReplaceAllStringFunc(in, func(_ string) string {
		count++
		return "[REDACTED]"
	})
	return out, count
}

func optionalStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
