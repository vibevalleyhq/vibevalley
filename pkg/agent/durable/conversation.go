package durable

import (
	"encoding/json"
	"fmt"
	"slices"
)

// Conversation & submission read methods

func (r *Read) Conversation(id string) (Conversation, error) {
	conv, err := r.getConversationOpt(id)
	if err != nil {
		return Conversation{}, err
	}
	if conv == nil {
		return Conversation{}, NewError(ErrMissing, id)
	}
	return *conv, nil
}

func (r *Read) Conversations() ([]Conversation, error) {
	p, err := r.QueryConversations(specConversations())
	return p.Items, err
}

func (r *Read) ConversationsByOwnerTask(id string) ([]Conversation, error) {
	p, err := r.QueryConversations(specConversationsByOwnerTask(id))
	return p.Items, err
}

func (r *Read) Entries(id string, fromSeq int64) ([]Entry, error) {
	if fromSeq < 1 {
		fromSeq = 1
	}
	p, err := r.QueryEntries(specEntriesFrom(id, fromSeq))
	return p.Items, err
}

// VisibleEntries resolves fork lineage, compaction cuts, and resets to return the effective entry list.
func (r *Read) VisibleEntries(id string) ([]Entry, error) {
	current, err := r.Conversation(id)
	if err != nil {
		return nil, err
	}
	limit := current.NextSeq - 1
	head := current.HeadSeq
	var chain [][]Entry
	seen := make(map[string]struct{})
	for {
		if _, dup := seen[current.ID]; dup {
			return nil, NewError(ErrInvalid, "conversation fork cycle")
		}
		seen[current.ID] = struct{}{}
		segment, err := r.entriesWithin(current.ID, head, limit)
		if err != nil {
			return nil, err
		}
		chain = append(chain, segment)
		if current.ParentID == "" {
			break
		}
		if current.ForkEntrySeq < limit {
			limit = current.ForkEntrySeq
		}
		current, err = r.Conversation(current.ParentID)
		if err != nil {
			return nil, err
		}
	}
	return finalizeVisibleEntries(chain)
}

type compactionCutPayload struct {
	CutSeq *int64 `json:"cutSeq"`
}

func finalizeVisibleEntries(chain [][]Entry) ([]Entry, error) {
	var entries []Entry
	for _, c := range slices.Backward(chain) {
		entries = append(entries, c...)
	}
	for i, entrie := range slices.Backward(entries) {
		if entrie.Kind == "pi.reset" {
			entries = entries[i+1:]
			break
		}
	}
	lastCompaction := -1
	for i, entrie := range slices.Backward(entries) {
		if entrie.Kind == "pi.compaction" {
			lastCompaction = i
			break
		}
	}
	if lastCompaction >= 0 {
		summary := entries[lastCompaction]
		entries = slices.Delete(entries, lastCompaction, lastCompaction+1)
		var cp compactionCutPayload
		if err := json.Unmarshal(summary.Payload, &cp); err != nil || cp.CutSeq == nil {
			return nil, NewError(ErrInvalid, "invalid compaction cut")
		}
		cut := *cp.CutSeq
		filtered := make([]Entry, 0, len(entries)+1)
		filtered = append(filtered, summary)
		for _, e := range entries {
			if e.Kind != "pi.compaction" && e.Seq > cut {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	if entries == nil {
		entries = []Entry{}
	}
	return entries, nil
}

func (r *Read) Submission(id string) (Submission, error) {
	sub, err := r.getSubmissionOpt(id)
	if err != nil {
		return Submission{}, err
	}
	if sub == nil {
		return Submission{}, NewError(ErrMissing, id)
	}
	return *sub, nil
}

func (r *Read) SubmissionByRequest(conv, requestID string) (*Submission, error) {
	return queryOptRow(r.ctx, r.exec, sqlGetSubmissionByRequest, scanSubmission, conv, requestID)
}

func (r *Read) Submissions(conv string) ([]Submission, error) {
	p, err := r.QuerySubmissions(specSubmissions(conv))
	return p.Items, err
}

// Conversation & submission write methods

func (tx *Tx) CreateConversation(conv, provider string) (Conversation, error) {
	return tx.CreateOwnedConversation(conv, provider, "")
}

func (tx *Tx) CreateOwnedConversation(conv, provider, ownerTaskID string) (Conversation, error) {
	id := conv
	if id == "" {
		id = NewID()
	}
	record := Conversation{
		ID:               id,
		OwnerTaskID:      ownerTaskID,
		ParentID:         "",
		ForkEntrySeq:     0,
		HeadSeq:          1,
		NextSeq:          1,
		ProviderAffinity: provider,
		Metadata:         json.RawMessage("{}"),
		CreatedAtMS:      tx.NowMS,
		UpdatedAtMS:      tx.NowMS,
	}
	if err := tx.insertConversationSQL(record); err != nil {
		return Conversation{}, err
	}
	return tx.Conversation(id)
}

func (tx *Tx) ForkConversation(parent, child, owner, provider string, seq int64) (Conversation, error) {
	p, err := tx.Conversation(parent)
	if err != nil {
		return Conversation{}, err
	}
	if seq < 0 || seq >= p.NextSeq {
		return Conversation{}, NewError(ErrInvalid, fmt.Sprintf("fork sequence %d outside conversation %s", seq, parent))
	}
	var head int64 = 1
	if seq >= p.HeadSeq-1 {
		head = p.HeadSeq
	}
	childID := child
	if childID == "" {
		childID = NewID()
	}
	prov := provider
	if prov == "" {
		prov = p.ProviderAffinity
	}
	record := Conversation{
		ID:               childID,
		OwnerTaskID:      owner,
		ParentID:         parent,
		ForkEntrySeq:     seq,
		HeadSeq:          head,
		NextSeq:          seq + 1,
		ProviderAffinity: prov,
		Metadata:         json.RawMessage("{}"),
		CreatedAtMS:      tx.NowMS,
		UpdatedAtMS:      tx.NowMS,
	}
	if err := tx.insertConversationSQL(record); err != nil {
		return Conversation{}, err
	}
	return tx.Conversation(childID)
}

func (tx *Tx) AppendEntry(conv, kind string, payload json.RawMessage) (Entry, error) {
	if kind == "" {
		return Entry{}, NewError(ErrInvalid, "empty entry kind")
	}
	norm, err := normalizeJSON(payload, "null")
	if err != nil {
		return Entry{}, err
	}
	nextSeq, found, err := tx.advanceSequenceSQL(conv, tx.NowMS)
	if err != nil {
		return Entry{}, err
	}
	if !found {
		return Entry{}, NewError(ErrMissing, conv)
	}
	seq := nextSeq - 1
	entry := Entry{
		ConversationID: conv,
		Seq:            seq,
		Kind:           kind,
		Payload:        norm,
		CreatedAtMS:    tx.NowMS,
	}
	if err := tx.insertEntrySQL(entry); err != nil {
		return Entry{}, err
	}
	tx.recordTelemetry(NewEntryTelemetry(conv, seq, kind, tx.NowMS))
	return entry, nil
}

type compactionEntryPayload struct {
	Level       string `json:"level"`
	BaseHeadSeq int64  `json:"baseHeadSeq"`
	FromSeq     int64  `json:"fromSeq"`
	CutSeq      int64  `json:"cutSeq"`
	Summary     string `json:"summary"`
	TokenCount  int64  `json:"tokenCount"`
}

func (tx *Tx) Compact(conv string, req Compaction) (*Entry, error) {
	c, err := tx.Conversation(conv)
	if err != nil {
		return nil, err
	}
	if req.Cut < 1 || req.Cut >= c.NextSeq {
		return nil, NewError(ErrInvalid, fmt.Sprintf("compaction cut %d outside conversation %s", req.Cut, conv))
	}
	if (req.BaseHead > 0 && c.HeadSeq > req.BaseHead) || req.Cut < c.HeadSeq {
		return nil, nil
	}
	payloadBytes, err := json.Marshal(compactionEntryPayload{
		Level:       req.Level,
		BaseHeadSeq: req.BaseHead,
		FromSeq:     req.From,
		CutSeq:      req.Cut,
		Summary:     req.Summary,
		TokenCount:  req.TokenCount,
	})
	if err != nil {
		return nil, WrapError(ErrJSON, "marshal compaction payload", err)
	}
	entry, err := tx.AppendEntry(conv, "pi.compaction", payloadBytes)
	if err != nil {
		return nil, err
	}
	if err := tx.execSP(sqlSetConversationHead, req.Cut+1, conv); err != nil {
		return nil, err
	}
	return &entry, nil
}

func (tx *Tx) Reset(conv string, payload json.RawMessage) (Entry, error) {
	entry, err := tx.AppendEntry(conv, "pi.reset", payload)
	if err != nil {
		return Entry{}, err
	}
	if err := tx.execSP(sqlResetConversationHead, conv); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

func (tx *Tx) Submit(conv, requestID, kind string, payload json.RawMessage, notifyTaskID string) (Submission, bool, error) {
	if conv == "" || requestID == "" {
		return Submission{}, false, NewError(ErrInvalid, "submission needs a conversation and request ID")
	}
	prev, err := tx.SubmissionByRequest(conv, requestID)
	if err != nil {
		return Submission{}, false, err
	}
	if prev != nil {
		return *prev, true, nil
	}
	norm, err := normalizeJSON(payload, "null")
	if err != nil {
		return Submission{}, false, err
	}
	if kind == "" {
		kind = "prompt"
	}
	id := NewID()
	sub := Submission{
		ID:             id,
		ConversationID: conv,
		RequestID:      requestID,
		Kind:           kind,
		Status:         SubmissionQueued,
		Payload:        norm,
		NotifyTaskID:   notifyTaskID,
		Result:         json.RawMessage("{}"),
		CreatedAtMS:    tx.NowMS,
		UpdatedAtMS:    tx.NowMS,
	}
	if err := tx.insertSubmissionSQL(sub); err != nil {
		return Submission{}, false, err
	}
	saved, err := tx.Submission(id)
	if err != nil {
		return Submission{}, false, err
	}
	tx.recordTelemetry(NewSubmissionTelemetry(conv, saved.ID, string(saved.Status), tx.NowMS))
	return saved, false, nil
}

func (tx *Tx) SetSubmissionStatus(id string, status SubmissionStatus) (Submission, error) {
	if err := tx.execSP(sqlSetSubmissionStatus, string(status), tx.NowMS, id); err != nil {
		return Submission{}, err
	}
	return tx.Submission(id)
}

type submissionSettledSignalPayload struct {
	SubmissionID   string           `json:"submissionId"`
	ConversationID string           `json:"conversationId"`
	RequestID      string           `json:"requestId"`
	Status         SubmissionStatus `json:"status"`
	Result         json.RawMessage  `json:"result"`
}

func (tx *Tx) Settle(id string, status SubmissionStatus, result json.RawMessage) (Submission, error) {
	if status != SubmissionDone && status != SubmissionUnanswered {
		return Submission{}, NewError(ErrInvalid, "settlement requires done or unanswered")
	}
	prior, err := tx.Submission(id)
	if err != nil {
		return Submission{}, err
	}
	if prior.Status == SubmissionDone || prior.Status == SubmissionUnanswered {
		return prior, nil
	}
	normResult, err := normalizeJSON(result, "{}")
	if err != nil {
		return Submission{}, err
	}
	if err := tx.execSP(sqlSettleSubmission, string(status), string(normResult), tx.NowMS, id); err != nil {
		return Submission{}, err
	}
	sub, err := tx.Submission(id)
	if err != nil {
		return Submission{}, err
	}
	tx.recordTelemetry(NewSubmissionTelemetry(sub.ConversationID, sub.ID, string(sub.Status), tx.NowMS))
	if sub.NotifyTaskID != "" {
		sigPayload, err := json.Marshal(submissionSettledSignalPayload{
			SubmissionID:   id,
			ConversationID: sub.ConversationID,
			RequestID:      sub.RequestID,
			Status:         status,
			Result:         normResult,
		})
		if err != nil {
			return Submission{}, WrapError(ErrJSON, "marshal settlement signal", err)
		}
		if _, _, err := tx.SendSignal(sub.NotifyTaskID, "pi.submission_settled", id, sigPayload); err != nil {
			return Submission{}, err
		}
	}
	return sub, nil
}
