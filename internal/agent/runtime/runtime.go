// Package runtime implements the agent execution runtime: session engine,
// boot-time orphan process reaping and recovery, event trajectories, and
// durable delivery mailboxes.
package runtime

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"vibevalley.dev/vibevalley/internal/agent/runtime/session"
	"vibevalley.dev/vibevalley/internal/agent/storetypes"
	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

const builtinAgentRuntimeID = "vibevalley"

// Re-export core runtime & session types at package runtime level.
type (
	RuntimeHost               = session.RuntimeHost
	SessionTx                 = session.SessionTx
	AtomicTxHook              = session.AtomicTxHook
	FinishTurnCommit          = session.FinishTurnCommit
	SessionsSliceSubscription = session.SessionsSliceSubscription
	DurableSubmissionCheck    = session.DurableSubmissionCheck
	ActivePGID                = session.ActivePGID
	SessionEventWrite         = session.SessionEventWrite
	WorkspaceRepoResolver     = session.WorkspaceRepoResolver
	RuntimeError              = session.RuntimeError
	RuntimeErrorKind          = session.RuntimeErrorKind
	RuntimeConfig             = session.RuntimeConfig
	Step                      = session.Step
	StepKind                  = session.StepKind
	Opened                    = session.Opened
	LiveSessionSnapshot       = session.LiveSessionSnapshot
	LiveSessionOverlay        = session.LiveSessionOverlay
	OutboxSessionReported     = session.OutboxSessionReported
	SessionEngine             = session.SessionEngine
	SessionDriver             = session.SessionDriver
	RuntimeDriver             = session.RuntimeDriver
	Drive                     = session.Drive
	Persona                   = session.Persona
	HelperPlace               = session.HelperPlace
	AgentProfileInfo          = session.AgentProfileInfo
	RunMode                   = session.RunMode
	Report                    = session.Report
	ReportStatus              = session.ReportStatus
	ReportQuestion            = session.ReportQuestion
	ReportSettlement          = session.ReportSettlement
	RoundEnd                  = session.RoundEnd
	Rounds                    = session.Rounds
	ActiveRunSnapshot         = session.ActiveRunSnapshot
	SessionLifecycleEvent     = session.SessionLifecycleEvent
	PermissionEvent           = session.PermissionEvent
	WorkspaceSnapshot         = session.WorkspaceSnapshot
	Journal                   = session.Journal
	Trajectory                = session.Trajectory
	News                      = session.News
)

const (
	OutboxSessionReportedTopic = session.OutboxSessionReportedTopic
	AnswerOnly                 = session.AnswerOnly
)

func RuntimeConfigUnder(homeDir string) RuntimeConfig {
	return session.RuntimeConfigUnder(homeDir)
}

func reapOrphanRunsOnBoot(ctx context.Context, host RuntimeHost) error {
	active, err := host.SessionRunActivePGIDs(ctx)
	if err != nil {
		return session.StoreError(err)
	}
	for _, entry := range active {
		reaped := oarcore.ReapOrphanProcessGroup(ctx, entry.PGID, 2*time.Second)
		if reaped {
			slog.Warn("reaped orphan oar process group on startup",
				slog.String("run_id", entry.RunID),
				slog.Uint64("pgid", uint64(entry.PGID)),
			)
		}
		if err := host.SessionRunSetPGID(ctx, entry.RunID, nil); err != nil {
			slog.Warn("failed to clear reaped run pgid",
				slog.String("run_id", entry.RunID),
				slog.Uint64("pgid", uint64(entry.PGID)),
				slog.String("error", err.Error()),
			)
		}
	}
	return nil
}

func issueIDFromSession(s *protocol.Session) (string, bool) {
	if s != nil && s.Subject != nil && s.Subject.Kind == protocol.SessionSubjectKindIssue && s.Subject.Id != "" {
		return s.Subject.Id, true
	}
	return "", false
}

// ReopenSessions reaps surviving orphan process groups on boot, marks recoverable
// durable sessions, and interrupts non-recoverable active sessions.
func ReopenSessions(ctx context.Context, host RuntimeHost, pausedIssues map[string]struct{}) (Opened, error) {
	if err := reapOrphanRunsOnBoot(ctx, host); err != nil {
		return Opened{}, err
	}
	checker, err := host.DurableChecker(ctx)
	if err != nil {
		return Opened{}, session.DurableRuntimeError(err)
	}
	stored, err := host.SessionAll(ctx)
	if err != nil {
		return Opened{}, session.StoreError(err)
	}
	allExtras, err := host.SessionExtras(ctx)
	if err != nil {
		return Opened{}, session.StoreError(err)
	}

	recoverable := make(map[string]struct{})
	for i := range stored {
		s := &stored[i]
		drafting := s.Mode != nil && *s.Mode == protocol.SessionModeDraft
		issuePaused := false
		if iid, ok := issueIDFromSession(s); ok {
			_, issuePaused = pausedIssues[iid]
		}
		if s.Phase.IsWorking() && !drafting && !issuePaused && s.Runtime == builtinAgentRuntimeID && checker != nil {
			if extra, ok := allExtras[string(s.Id)]; ok && extra.Run != nil && extra.AgentSession != nil {
				conv := "worker:" + *extra.AgentSession
				req := "work:" + *extra.Run
				if has, hErr := checker.HasSubmission(ctx, conv, req); hErr == nil && has {
					recoverable[string(s.Id)] = struct{}{}
				}
			}
		}
	}

	var opened Opened
	for _, s := range stored {
		sid := string(s.Id)
		drafting := s.Mode != nil && *s.Mode == protocol.SessionModeDraft
		if drafting {
			opened.Drafts = append(opened.Drafts, sid)
		}
		if s.Phase.IsWorking() && !drafting {
			if _, ok := recoverable[sid]; ok {
				opened.Recoverable = append(opened.Recoverable, sid)
				continue
			}
		}
		if s.Phase.IsWorking() {
			at := host.Now()
			summary := "Interrupted: VibeValley was closed while it worked"
			runID, rErr := host.ReopenInterruptSession(ctx, s, drafting, at, summary)
			if rErr != nil {
				return Opened{}, session.StoreError(rErr)
			}
			if runID != nil {
				opened.Interrupted = append(opened.Interrupted, [2]string{sid, *runID})
			}
		}
	}
	host.MarkDirty(protocol.SliceMaskBoard | protocol.SliceMaskSessions | protocol.SliceMaskInbox | protocol.SliceMaskFarm)
	return opened, nil
}

// Runtime is the top-level execution facade grouping SessionEngine and Trajectory.
type Runtime struct {
	host       RuntimeHost
	engine     *SessionEngine
	trajectory *Trajectory
}

// Open initializes the execution runtime, prepares report/record directories,
// reopens stored sessions, and returns (Runtime, Opened).
func Open(ctx context.Context, host RuntimeHost, drivers SessionDriver, cfg RuntimeConfig) (*Runtime, Opened, error) {
	return OpenWithPaused(ctx, host, drivers, cfg, nil)
}

// OpenWithPaused opens the execution runtime while skipping auto-recovery for pausedIssues.
func OpenWithPaused(ctx context.Context, host RuntimeHost, drivers SessionDriver, cfg RuntimeConfig, pausedIssues map[string]struct{}) (*Runtime, Opened, error) {
	if cfg.DataDir != "" {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, "reports"), 0o755); err != nil {
			return nil, Opened{}, session.OtherRuntimeError(err.Error())
		}
	}
	if cfg.RecordsDir != "" {
		if err := os.MkdirAll(cfg.RecordsDir, 0o755); err != nil {
			return nil, Opened{}, session.OtherRuntimeError(err.Error())
		}
	}
	opened, err := ReopenSessions(ctx, host, pausedIssues)
	if err != nil {
		return nil, Opened{}, err
	}
	trajectory := session.OpenTrajectory(host)
	engine, err := session.NewSessionEngine(ctx, host, drivers, cfg, trajectory)
	if err != nil {
		return nil, Opened{}, err
	}
	engine.RecoverOnConnect(opened.Recoverable)
	engine.RecordInterrupted(ctx, opened.Interrupted)
	return &Runtime{host: host, engine: engine, trajectory: trajectory}, opened, nil
}

func (r *Runtime) Host() RuntimeHost               { return r.host }
func (r *Runtime) SessionEngine() *SessionEngine   { return r.engine }
func (r *Runtime) Trajectory() *Trajectory         { return r.trajectory }
func (r *Runtime) Driver() SessionDriver           { return r.engine.Driver() }
func (r *Runtime) Config() RuntimeConfig           { return r.engine.Config() }
func (r *Runtime) SetMCPURL(url string)            { r.engine.SetMCPURL(url) }
func (r *Runtime) Who(token string) (string, bool) { return r.engine.Who(token) }
func (r *Runtime) OpeningSession(id string) *protocol.Session {
	return r.engine.OpeningSession(id)
}
func (r *Runtime) HasPendingPermission(sessionID, requestID string) bool {
	return r.engine.HasPendingPermission(sessionID, requestID)
}

func (r *Runtime) Close(ctx context.Context) {
	r.engine.Close()
	r.trajectory.Close(ctx)
}

func (r *Runtime) Session(ctx context.Context, id string) (*protocol.Session, error) {
	return r.engine.Session(ctx, id)
}

func (r *Runtime) Sessions(ctx context.Context) ([]protocol.Session, error) {
	return r.engine.Sessions(ctx)
}

func (r *Runtime) Stop(ctx context.Context, id string) (*protocol.Session, *protocol.ApiError) {
	return r.engine.Stop(ctx, id)
}

func (r *Runtime) EnqueueMailbox(ctx context.Context, sessionID, idempotencyKey string, source storetypes.MailboxSource, sourceMessageID *string, payload string) (storetypes.MailboxEntry, error) {
	return r.engine.EnqueueMailbox(ctx, sessionID, idempotencyKey, source, sourceMessageID, payload)
}

func (r *Runtime) WithdrawMailbox(ctx context.Context, idempotencyKey string) (bool, error) {
	return r.engine.WithdrawMailbox(ctx, idempotencyKey)
}

func (r *Runtime) WithdrawMailboxByMessage(ctx context.Context, messageID string) (uint64, error) {
	return r.engine.WithdrawMailboxByMessage(ctx, messageID)
}

func (r *Runtime) ClaimMailboxByKey(ctx context.Context, idempotencyKey string) (bool, error) {
	return r.engine.ClaimMailboxByKey(ctx, idempotencyKey)
}

func (r *Runtime) SettleMailbox(ctx context.Context, id int64, ok bool, result *string) error {
	return r.engine.SettleMailbox(ctx, id, ok, result)
}

func (r *Runtime) MailboxEntries(ctx context.Context, sessionID string) ([]storetypes.MailboxEntry, error) {
	return r.engine.MailboxEntries(ctx, sessionID)
}

func (r *Runtime) DrainPassiveContext(ctx context.Context, sessionID string) ([]storetypes.MailboxEntry, error) {
	return r.engine.DrainPassiveContext(ctx, sessionID)
}
