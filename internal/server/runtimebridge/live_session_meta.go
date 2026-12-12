package runtimebridge

import (
	"context"
	"errors"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func copyOptString(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

func sameOptString(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func (m *managedLiveSession) stopTitleWatchLocked() {
	if m.titleWatchStop != nil {
		m.titleWatchStop()
		m.titleWatchStop = nil
	}
}

func (m *managedLiveSession) syncMetadata() {
	if m == nil || m.sess == nil {
		return
	}
	resumeID := copyOptString(m.sess.ResumeID())
	title := ""
	if raw := m.sess.SessionTitle(); raw != nil {
		title = strings.TrimSpace(*raw)
	}

	var (
		fireResume bool
		onResume   func(*string)
		fireTitle  bool
		onTitle    func(string)
	)
	m.mu.Lock()
	if !m.resumeSynced || !sameOptString(m.lastResumeID, resumeID) {
		m.resumeSynced = true
		m.lastResumeID = resumeID
		if m.onResumeID != nil {
			fireResume = true
			onResume = m.onResumeID
		}
	}
	if title != "" && title != m.lastTitle {
		m.lastTitle = title
		if m.onTitle != nil {
			fireTitle = true
			onTitle = m.onTitle
		}
	}
	m.mu.Unlock()

	if fireResume {
		onResume(resumeID)
	}
	if fireTitle {
		onTitle(title)
	}
}

func shouldFallbackFromResumeError(err error) bool {
	var agentErr *oarcore.AgentError
	if !errors.As(err, &agentErr) {
		return false
	}
	return agentErr.Kind == oarcore.ErrRejected || agentErr.Kind == oarcore.ErrUnsupported
}

func isUnsupportedAgentError(err error) bool {
	var agentErr *oarcore.AgentError
	return errors.As(err, &agentErr) && agentErr.Kind == oarcore.ErrUnsupported
}

func (m *managedLiveSession) hasActiveTurn() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active != nil
}

func (m *managedLiveSession) cachedResumeID() *string {
	if m == nil {
		return nil
	}
	m.syncMetadata()
	m.mu.Lock()
	defer m.mu.Unlock()
	return copyOptString(m.lastResumeID)
}

func (m *managedLiveSession) recordAppliedConfig(model, effort *string, mode *protocol.SessionPermissionMode) {
	m.mu.Lock()
	if model != nil {
		m.appliedModel = copyOptString(model)
	}
	if effort != nil {
		m.appliedEffort = copyOptString(effort)
	}
	if mode != nil && *mode != "" {
		m.appliedPerm = *mode
	}
	m.mu.Unlock()
}

// reconcileConfig ensures a reused live session matches req's model, effort, and permissionMode.
// Returns false when the session is idle and must be reopened to apply launch-only configuration.
func (m *managedLiveSession) reconcileConfig(ctx context.Context, req svcagent.LiveSessionOpen) bool {
	if m == nil || m.sess == nil {
		return false
	}
	wantModel := copyOptString(req.Model)
	wantEffort := copyOptString(req.Effort)
	wantPerm := req.PermissionMode

	m.mu.Lock()
	needModel := wantModel != nil && !sameOptString(m.appliedModel, wantModel)
	needEffort := wantEffort != nil && !sameOptString(m.appliedEffort, wantEffort)
	needPerm := wantPerm != "" && m.appliedPerm != wantPerm
	busy := m.active != nil
	m.mu.Unlock()

	if !needModel && !needEffort && !needPerm {
		return true
	}
	var (
		modelArg  *string
		effortArg *string
		permArg   *oarcore.PermissionMode
		modePtr   *protocol.SessionPermissionMode
	)
	if needModel {
		modelArg = wantModel
	}
	if needEffort {
		effortArg = wantEffort
	}
	if needPerm {
		pm := toOARPermissionMode(wantPerm)
		permArg = &pm
		modePtr = &wantPerm
	}
	if err := m.sess.SetConfig(ctx, modelArg, effortArg, permArg); err != nil {
		if isUnsupportedAgentError(err) && !busy {
			return false
		}
		return true
	}
	m.recordAppliedConfig(modelArg, effortArg, modePtr)
	return true
}

func (b *Bridge) evictIdleSession(ms *managedLiveSession) {
	if b == nil || ms == nil {
		return
	}
	ms.mu.Lock()
	if ms.active != nil {
		ms.mu.Unlock()
		return
	}
	ms.disposed = true
	ms.stopTitleWatchLocked()
	ms.mu.Unlock()

	b.liveMu.Lock()
	if b.liveSessions[ms.sessionID] == ms {
		delete(b.liveSessions, ms.sessionID)
	}
	b.liveMu.Unlock()

	if ms.sess != nil {
		b.tasks.Go("oar-session-recycle-"+ms.sessionID, func(_ context.Context) {
			closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			ms.sess.Dispose(closeCtx)
		})
	}
}

// SetConfig forwards model/effort/permissionMode updates to the live OAR session.
func (b *Bridge) SetConfig(ctx context.Context, sessionID string, model, effort *string, mode *protocol.SessionPermissionMode) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil || ms.isDead() {
		return nil
	}
	var pm *oarcore.PermissionMode
	if mode != nil {
		v := toOARPermissionMode(*mode)
		pm = &v
	}
	if err := ms.sess.SetConfig(ctx, model, effort, pm); err != nil {
		if isUnsupportedAgentError(err) && !ms.hasActiveTurn() {
			b.evictIdleSession(ms)
			return nil
		}
		return err
	}
	ms.recordAppliedConfig(model, effort, mode)
	return nil
}

func (b *Bridge) schedulePostTurnTitleWatch(ms *managedLiveSession) {
	if ms == nil || b.tasks == nil {
		return
	}
	ms.mu.Lock()
	if ms.disposed || ms.onTitle == nil || ms.lastTitle != "" {
		ms.mu.Unlock()
		return
	}
	ms.stopTitleWatchLocked()
	watchCtx, cancel := context.WithCancel(context.Background())
	ms.titleWatchStop = cancel
	ms.mu.Unlock()

	b.tasks.Go("oar-session-title-"+ms.sessionID, func(taskCtx context.Context) {
		defer cancel()
		delays := []time.Duration{
			500 * time.Millisecond,
			1500 * time.Millisecond,
			2500 * time.Millisecond,
			4000 * time.Millisecond,
		}
		for _, d := range delays {
			timer := time.NewTimer(d)
			select {
			case <-taskCtx.Done():
				timer.Stop()
				return
			case <-watchCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if ms.isDead() {
				return
			}
			ms.syncMetadata()
			ms.mu.Lock()
			gotTitle := ms.lastTitle != ""
			ms.mu.Unlock()
			if gotTitle {
				return
			}
		}
	})
}
