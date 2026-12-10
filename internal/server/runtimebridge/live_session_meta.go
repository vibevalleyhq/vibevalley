package runtimebridge

import (
	"context"
	"errors"
	"strings"
	"time"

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
