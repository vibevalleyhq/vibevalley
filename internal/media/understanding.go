package media

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

// UnderstandingApprovalMillis is the 15-minute authorization window for orchestrator understanding jobs.
const UnderstandingApprovalMillis int64 = 15 * 60_000

func understandingStatusPhase(s protocol.MediaUnderstandingStatus) Phase {
	if s == protocol.MediaUnderstandingStatusIncomplete {
		return PhaseIncomplete
	}
	return PhaseReady
}

func shownUnderstanding(r *Record) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	if r.Ask.Kind != "understanding" || r.Ask.Understanding == nil {
		return protocol.MediaUnderstandingJob{}, missingErr()
	}
	return r.understandingView(), nil
}

// Understanding starts a direct user-initiated image/video understanding job.
func (m *Media) Understanding(ctx context.Context, req protocol.MediaUnderstandingRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	return m.understandingFor(ctx, req, nil)
}

// AuthorizeUnderstanding pre-authorizes an understanding job for an orchestrator channel (15-min TTL).
func (m *Media) AuthorizeUnderstanding(ctx context.Context, req protocol.MediaUnderstandingAuthorizationRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	if strings.TrimSpace(req.Channel) == "" {
		return protocol.MediaUnderstandingJob{}, refusedErr("inputInvalid")
	}
	ch := req.Channel
	base := protocol.MediaUnderstandingRequest{
		Id:              req.Id,
		Prompt:          req.Prompt,
		Inputs:          req.Inputs,
		Connection:      req.Connection,
		Revision:        req.Revision,
		AllowUpload:     req.AllowUpload,
		MaxOutputTokens: req.MaxOutputTokens,
	}
	return m.understandingFor(ctx, base, &ch)
}

func (m *Media) understandingFor(ctx context.Context, req protocol.MediaUnderstandingRequest, channel *string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	if err := m.openForKind("understanding"); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	if !idOK(req.Id) {
		return protocol.MediaUnderstandingJob{}, refusedErr("inputInvalid")
	}
	cp := req
	ask := Ask{Kind: "understanding", Understanding: &cp}
	if old, err := m.known(ctx, ask, func(o *Record) bool {
		if o.Authorization == nil && channel == nil {
			return true
		}
		return o.Authorization != nil && channel != nil && o.Authorization.Channel == *channel
	}); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	} else if old != nil {
		return shownUnderstanding(old)
	}

	account, err := m.bound(protocol.ProviderSceneUnderstanding)
	if err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	if req.Connection != account.Connection || req.Revision != account.Revision {
		return protocol.MediaUnderstandingJob{}, refusedErr("consentChanged")
	}

	seen := make(map[string]struct{}, len(req.Inputs))
	inputs := make([]protocol.MediaInputReference, 0, len(req.Inputs))
	uInputs := make([]UnderstandingInput, 0, len(req.Inputs))
	for _, id := range req.Inputs {
		if _, dup := seen[id]; dup {
			return protocol.MediaUnderstandingJob{}, refusedErr("inputInvalid")
		}
		seen[id] = struct{}{}
		in, gerr := m.host.GetInput(ctx, id)
		if gerr != nil || in.Phase != protocol.MediaInputPhaseReady || in.Hash == nil {
			return protocol.MediaUnderstandingJob{}, refusedErr("inputInvalid")
		}
		ref := protocol.MediaInputReference{
			Id:   in.Id,
			Kind: in.Kind,
			Name: in.Name,
			Mime: in.Mime,
			Size: in.Size,
			Hash: *in.Hash,
		}
		inputs = append(inputs, ref)
		uInputs = append(uInputs, UnderstandingInput{Kind: in.Kind, FileID: in.Id})
	}
	if _, verr := PrepareUnderstanding(account.Model, req.Prompt, uInputs, req.MaxOutputTokens); verr != nil {
		return protocol.MediaUnderstandingJob{}, refusedErr("inputInvalid")
	}

	rec := newRecord(ask, protocol.MediaSourceUser(), account.Connection, account.Revision, account.Model, account.Fingerprint, m.host.Now())
	rec.Inputs = inputs
	pending := protocol.MediaCleanupPending
	rec.Cleanup = &pending
	var held *heldWork
	if channel != nil {
		rec.Phase = PhaseAuthorized
		rec.Authorization = &protocol.MediaUnderstandingAuthorization{
			Channel:   *channel,
			ExpiresAt: m.host.Now() + UnderstandingApprovalMillis,
		}
	} else {
		held = &heldWork{account: account}
	}
	out, aerr := m.admit(ctx, rec, held, false)
	if aerr != nil {
		return protocol.MediaUnderstandingJob{}, aerr
	}
	return shownUnderstanding(&out)
}

// StartUnderstanding transitions an Authorized understanding job to Queued if approval has not expired
// and the provider account/fingerprint has not changed.
func (m *Media) StartUnderstanding(ctx context.Context, id, agent, channel string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	if err := m.openForKind("understanding"); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	if r.Ask.Kind != "understanding" || r.Authorization == nil || r.Authorization.Channel != channel {
		return protocol.MediaUnderstandingJob{}, refusedErr("authorizationRequired")
	}
	source := protocol.MediaSourceOrchestrator(agent, channel)
	if r.Phase != PhaseAuthorized {
		if r.Source.Kind == protocol.MediaSourceKindOrchestrator && r.Source != source {
			return protocol.MediaUnderstandingJob{}, refusedErr("authorizationRequired")
		}
		return shownUnderstanding(&r)
	}
	account, err := m.bound(protocol.ProviderSceneUnderstanding)
	if err != nil ||
		r.Authorization.ExpiresAt <= m.host.Now() ||
		account.Connection != r.Connection ||
		account.Revision != r.Revision ||
		account.Model != r.Model ||
		account.Fingerprint != r.Fingerprint {
		return protocol.MediaUnderstandingJob{}, refusedErr("consentChanged")
	}
	moved, err := m.change(ctx, id, []Phase{PhaseAuthorized}, func(rec *Record) {
		rec.Source = source
		rec.Phase = PhaseQueued
	})
	if err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	if moved {
		m.held.put(id, heldWork{account: account})
		m.schedule(ctx)
	}
	updated, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	return shownUnderstanding(&updated)
}

// StartUnderstandingWithAgent resolves the agent for the authorized channel and starts the job.
func (m *Media) StartUnderstandingWithAgent(ctx context.Context, id string, resolveAgent func(channel string) string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	if r.Authorization == nil {
		return protocol.MediaUnderstandingJob{}, refusedErr("authorizationRequired")
	}
	ch := r.Authorization.Channel
	agent := protocol.DefaultOrchestrator
	if resolveAgent != nil {
		if resolved := strings.TrimSpace(resolveAgent(ch)); resolved != "" {
			agent = resolved
		}
	}
	return m.StartUnderstanding(ctx, id, agent, ch)
}

func (m *Media) understand(ctx context.Context, r *Record, req *protocol.MediaUnderstandingRequest, account Account, stop *Stop) {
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
		running := protocol.MediaCleanupRunning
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
		var ferr *protocol.ApiError
		rec, ferr = m.found(ctx, id)
		if ferr != nil {
			cleanErr = ferr
		}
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
				done := protocol.MediaCleanupDone
				r.Cleanup = &done
			} else {
				unk := protocol.MediaCleanupUnknown
				r.Cleanup = &unk
				r.Problem = fmt.Sprintf("unresolved remote files: %s", strings.Join(unresolved, ", "))
			}
		})
	} else {
		slog.Warn("media cleanup is blocked", "media_id", id, "error", cleanErr)
		_, _ = m.change(ctx, id, EndedPhases, func(r *Record) {
			blocked := protocol.MediaCleanupBlocked
			r.Cleanup = &blocked
		})
	}
}

// UnderstandingCleanup retries remote file cleanup on a settled understanding job.
func (m *Media) UnderstandingCleanup(ctx context.Context, id string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	if r.Ask.Kind != "understanding" {
		return protocol.MediaUnderstandingJob{}, refusedErr("inputInvalid")
	}
	if IsActive(r.Phase) || (r.Cleanup != nil && *r.Cleanup == protocol.MediaCleanupRunning) {
		return protocol.MediaUnderstandingJob{}, refusedErr("busy")
	}
	left := r.Cleanup == nil || (*r.Cleanup != protocol.MediaCleanupDone && *r.Cleanup != protocol.MediaCleanupUnknown)
	if left {
		moved, err := m.change(ctx, id, []Phase{r.Phase}, func(rec *Record) {
			running := protocol.MediaCleanupRunning
			rec.Cleanup = &running
		})
		if err != nil {
			return protocol.MediaUnderstandingJob{}, err
		}
		if moved {
			m.tidyUnderstanding(ctx, id)
		}
	}
	updated, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	return shownUnderstanding(&updated)
}

// ExpireApprovals cancels any Authorized understanding jobs whose 15-minute window has elapsed
// and releases their pinned inputs atomically.
func (m *Media) ExpireApprovals(ctx context.Context) {
	if !m.handlesKind("understanding") {
		return
	}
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
		_, _ = m.changeWithEffects(ctx, r.id(), []Phase{PhaseAuthorized}, true, func(rec *Record) {
			rec.Phase = PhaseCanceled
			rec.Problem = mediaMessage("authorizationExpired")
			done := protocol.MediaCleanupDone
			rec.Cleanup = &done
		})
	}
}
