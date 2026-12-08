package media

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/kit/core"
)

// UnderstandingApprovalMillis is the 15-minute authorization window for orchestrator understanding jobs.
const UnderstandingApprovalMillis int64 = 15 * 60_000

func understandingStatusPhase(s MediaUnderstandingStatus) Phase {
	if s == MediaUnderstandingStatusIncomplete {
		return PhaseIncomplete
	}
	return PhaseReady
}

func shownUnderstanding(r *Record) (MediaUnderstandingJob, error) {
	if r.Ask.Kind != "understanding" || r.Ask.Understanding == nil {
		return MediaUnderstandingJob{}, refusedErr("missing")
	}
	return r.understandingView(), nil
}

// Understanding starts a direct user-initiated image/video understanding job.
func (m *Media) Understanding(ctx context.Context, req MediaUnderstandingRequest) (MediaUnderstandingJob, error) {
	return m.understandingFor(ctx, req, nil)
}

// AuthorizeUnderstanding pre-authorizes an understanding job for an orchestrator channel (15-min TTL).
func (m *Media) AuthorizeUnderstanding(ctx context.Context, req MediaUnderstandingAuthorizationRequest) (MediaUnderstandingJob, error) {
	if strings.TrimSpace(req.Channel) == "" {
		return MediaUnderstandingJob{}, refusedErr("inputInvalid")
	}
	ch := req.Channel
	base := MediaUnderstandingRequest{
		ID:              req.ID,
		Prompt:          req.Prompt,
		Inputs:          req.Inputs,
		Connection:      req.Connection,
		Revision:        req.Revision,
		AllowUpload:     req.AllowUpload,
		MaxOutputTokens: req.MaxOutputTokens,
	}
	return m.understandingFor(ctx, base, &ch)
}

func (m *Media) understandingFor(ctx context.Context, req MediaUnderstandingRequest, channel *string) (MediaUnderstandingJob, error) {
	if err := m.openForWork(); err != nil {
		return MediaUnderstandingJob{}, err
	}
	if !idOK(req.ID) {
		return MediaUnderstandingJob{}, refusedErr("inputInvalid")
	}
	cp := req
	ask := Ask{Kind: "understanding", Understanding: &cp}
	if old, err := m.known(ctx, ask, func(o *Record) bool {
		if o.Authorization == nil && channel == nil {
			return true
		}
		return o.Authorization != nil && channel != nil && o.Authorization.Channel == *channel
	}); err != nil {
		return MediaUnderstandingJob{}, err
	} else if old != nil {
		return shownUnderstanding(old)
	}

	account, err := m.bound(ProviderSceneUnderstanding)
	if err != nil {
		return MediaUnderstandingJob{}, err
	}
	if req.Connection != account.Connection || req.Revision != account.Revision {
		return MediaUnderstandingJob{}, refusedErr("consentChanged")
	}

	seen := make(map[string]struct{}, len(req.Inputs))
	inputs := make([]MediaInputReference, 0, len(req.Inputs))
	uInputs := make([]UnderstandingInput, 0, len(req.Inputs))
	for _, id := range req.Inputs {
		if _, dup := seen[id]; dup {
			return MediaUnderstandingJob{}, refusedErr("inputInvalid")
		}
		seen[id] = struct{}{}
		in, err := m.host.GetInput(ctx, id)
		if err != nil || in.Phase != MediaInputPhaseReady || in.Hash == nil {
			return MediaUnderstandingJob{}, refusedErr("inputInvalid")
		}
		ref := MediaInputReference{
			ID:   in.ID,
			Kind: in.Kind,
			Name: in.Name,
			Mime: in.Mime,
			Size: in.Size,
			Hash: *in.Hash,
		}
		inputs = append(inputs, ref)
		uInputs = append(uInputs, UnderstandingInput{Kind: in.Kind, FileID: in.ID})
	}
	if _, verr := PrepareUnderstanding(account.Model, req.Prompt, uInputs, req.MaxOutputTokens); verr != nil {
		return MediaUnderstandingJob{}, refusedErr("inputInvalid")
	}

	rec := newRecord(ask, UserSource(), account.Connection, account.Revision, account.Model, account.Fingerprint, m.host.Now())
	rec.Inputs = inputs
	pending := MediaCleanupPending
	rec.Cleanup = &pending
	var held *heldWork
	if channel != nil {
		rec.Phase = PhaseAuthorized
		rec.Authorization = &Authorization{
			Channel:   *channel,
			ExpiresAt: m.host.Now() + UnderstandingApprovalMillis,
		}
	} else {
		held = &heldWork{account: account}
	}
	out, err := m.admit(ctx, rec, held)
	if err != nil {
		return MediaUnderstandingJob{}, err
	}
	return shownUnderstanding(&out)
}

// StartUnderstanding transitions an Authorized understanding job to Queued if approval has not expired
// and the provider account/fingerprint has not changed.
func (m *Media) StartUnderstanding(ctx context.Context, id, agent, channel string) (MediaUnderstandingJob, error) {
	if err := m.openForWork(); err != nil {
		return MediaUnderstandingJob{}, err
	}
	r, err := m.found(ctx, id)
	if err != nil {
		return MediaUnderstandingJob{}, err
	}
	if r.Ask.Kind != "understanding" || r.Authorization == nil || r.Authorization.Channel != channel {
		return MediaUnderstandingJob{}, refusedErr("authorizationRequired")
	}
	source := OrchestratorSource(agent, channel)
	if r.Phase != PhaseAuthorized {
		if r.Source.Kind == "orchestrator" && r.Source != source {
			return MediaUnderstandingJob{}, refusedErr("authorizationRequired")
		}
		return shownUnderstanding(&r)
	}
	account, err := m.bound(ProviderSceneUnderstanding)
	if err != nil ||
		r.Authorization.ExpiresAt <= m.host.Now() ||
		account.Connection != r.Connection ||
		account.Revision != r.Revision ||
		account.Model != r.Model ||
		account.Fingerprint != r.Fingerprint {
		return MediaUnderstandingJob{}, refusedErr("consentChanged")
	}
	moved, err := m.change(ctx, id, []Phase{PhaseAuthorized}, func(rec *Record) {
		rec.Source = source
		rec.Phase = PhaseQueued
	})
	if err != nil {
		return MediaUnderstandingJob{}, err
	}
	if moved {
		m.held.put(id, heldWork{account: account})
		m.schedule(ctx)
	}
	updated, err := m.found(ctx, id)
	if err != nil {
		return MediaUnderstandingJob{}, err
	}
	return shownUnderstanding(&updated)
}

// StartUnderstandingWithAgent resolves the agent for the authorized channel and starts the job.
func (m *Media) StartUnderstandingWithAgent(ctx context.Context, id string, resolveAgent func(channel string) string) (MediaUnderstandingJob, error) {
	r, err := m.found(ctx, id)
	if err != nil {
		return MediaUnderstandingJob{}, err
	}
	if r.Authorization == nil {
		return MediaUnderstandingJob{}, refusedErr("authorizationRequired")
	}
	ch := r.Authorization.Channel
	agent := resolveAgent(ch)
	return m.StartUnderstanding(ctx, id, agent, ch)
}

func (m *Media) understand(ctx context.Context, r *Record, req *MediaUnderstandingRequest, account Account, stop *Stop) {
	const uploadConcurrency = 3
	id := r.id()

	type uploadRes struct {
		fileID  string
		outcome Outcome
	}
	results := make([]uploadRes, len(r.Inputs))
	if len(r.Inputs) <= 1 {
		for i, in := range r.Inputs {
			fid, out := m.upload(ctx, id, in, account, stop)
			results[i] = uploadRes{fileID: fid, outcome: out}
		}
	} else {
		sem := make(chan struct{}, uploadConcurrency)
		ug := core.NewTaskGroup(ctx)
		var wg sync.WaitGroup
		for i, in := range r.Inputs {
			wg.Add(1)
			sem <- struct{}{}
			idx := i
			ref := in
			ug.Go("media.understanding.upload", func(uctx context.Context) {
				defer wg.Done()
				defer func() { <-sem }()
				fid, out := m.upload(uctx, id, ref, account, stop)
				results[idx] = uploadRes{fileID: fid, outcome: out}
			})
		}
		wg.Wait()
	}

	sent := make([]UnderstandingInput, 0, len(results))
	for i, res := range results {
		if res.outcome != "" {
			phase := PhaseFailed
			key := "remoteUploadRejected"
			if res.outcome == OutcomeUnknown {
				phase = PhaseUnknown
				key = "remoteUploadUnknown"
			}
			_, _ = m.change(ctx, id, []Phase{PhaseUploading}, func(rec *Record) {
				rec.Phase = phase
				rec.Problem = mediaMessage(key)
			})
			return
		}
		sent = append(sent, UnderstandingInput{Kind: r.Inputs[i].Kind, FileID: res.fileID})
	}

	moved, err := m.change(ctx, id, []Phase{PhaseUploading}, func(rec *Record) {
		rec.Phase = PhaseGenerating
	})
	if err != nil || !moved {
		return
	}

	body, verr := PrepareUnderstanding(account.Model, req.Prompt, sent, req.MaxOutputTokens)
	if verr != nil {
		m.failed(ctx, id, verr.Outcome)
		return
	}
	result, verr := m.moss.Understand(ctx, account.Key, body, stop)
	if stop.Aborted() {
		return
	}
	if verr != nil {
		m.failed(ctx, id, verr.Outcome)
		return
	}
	answered, err := m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
		res := result
		rec.Phase = understandingStatusPhase(res.Status)
		rec.Understood = &res
		running := MediaCleanupRunning
		rec.Cleanup = &running
		rec.Problem = ""
	})
	if err == nil && answered {
		m.tidyUnderstanding(ctx, id)
	}
}

func (m *Media) tidyUnderstanding(ctx context.Context, id string) {
	m.cleaningMu.Lock()
	defer m.cleaningMu.Unlock()
	cleanErr := m.removeRemote(ctx, id)
	if cleanErr == nil {
		cleanErr = m.host.ReleaseInputPins(ctx, id)
	}
	var rec Record
	if cleanErr == nil {
		rec, cleanErr = m.found(ctx, id)
	}
	if cleanErr == nil {
		var unresolved []string
		for _, f := range rec.Remote {
			if f.unresolved() {
				unresolved = append(unresolved, f.Filename)
			}
		}
		_, _ = m.change(ctx, id, EndedPhases, func(r *Record) {
			if len(unresolved) == 0 {
				done := MediaCleanupDone
				r.Cleanup = &done
			} else {
				unk := MediaCleanupUnknown
				r.Cleanup = &unk
				r.Problem = fmt.Sprintf("unresolved remote files: %s", strings.Join(unresolved, ", "))
			}
		})
	} else {
		slog.Warn("media cleanup is blocked", "media_id", id, "error", cleanErr)
		_, _ = m.change(ctx, id, EndedPhases, func(r *Record) {
			blocked := MediaCleanupBlocked
			r.Cleanup = &blocked
		})
	}
}

// UnderstandingCleanup retries remote file cleanup on a settled understanding job.
func (m *Media) UnderstandingCleanup(ctx context.Context, id string) (MediaUnderstandingJob, error) {
	r, err := m.found(ctx, id)
	if err != nil || r.Ask.Kind != "understanding" {
		return MediaUnderstandingJob{}, refusedErr("missing")
	}
	if IsActive(r.Phase) || (r.Cleanup != nil && *r.Cleanup == MediaCleanupRunning) {
		return MediaUnderstandingJob{}, refusedErr("busy")
	}
	left := r.Cleanup == nil || (*r.Cleanup != MediaCleanupDone && *r.Cleanup != MediaCleanupUnknown)
	if left {
		moved, err := m.change(ctx, id, []Phase{r.Phase}, func(rec *Record) {
			running := MediaCleanupRunning
			rec.Cleanup = &running
		})
		if err != nil {
			return MediaUnderstandingJob{}, err
		}
		if moved {
			m.tidyUnderstanding(ctx, id)
		}
	}
	updated, err := m.found(ctx, id)
	if err != nil {
		return MediaUnderstandingJob{}, err
	}
	return shownUnderstanding(&updated)
}

// ExpireApprovals cancels any Authorized understanding jobs whose 15-minute window has elapsed
// and releases their pinned inputs.
func (m *Media) ExpireApprovals(ctx context.Context) {
	waiting, err := m.authorizedJobs(ctx)
	if err != nil {
		slog.Warn("media expire approvals query failed", "error", err)
		return
	}
	now := m.host.Now()
	for i := range waiting {
		r := &waiting[i]
		if r.Authorization == nil || r.Authorization.ExpiresAt > now {
			continue
		}
		expired, err := m.change(ctx, r.id(), []Phase{PhaseAuthorized}, func(rec *Record) {
			rec.Phase = PhaseCanceled
			done := MediaCleanupDone
			rec.Cleanup = &done
			rec.Problem = mediaMessage("authorizationExpired")
		})
		if err == nil && expired {
			_ = m.host.ReleaseInputPins(ctx, r.id())
		}
	}
}
