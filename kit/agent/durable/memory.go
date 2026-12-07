package durable

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"sync"

	"vibevalley.dev/vibevalley/kit/db"
)

type reqKey struct {
	conversationID string
	requestID      string
}

type dedupKey struct {
	ownerTaskID string
	key         string
}

type signalKey struct {
	taskID     string
	signalName string
	key        string
}

type pendingSigKey struct {
	taskID     string
	signalName string
}

type pendingSigRef struct {
	insertSeq uint64
	idx       int
}

// journalOp represents an atomic mutation applied to memoryState and persisted by JSONLStorage.
// Field tags match v/agent/src/durable/storage/memory.rs JournalOp for cross-runtime compatibility.
type journalOp struct {
	Op string `json:"op"`

	ScopeKind   string          `json:"scope_kind,omitempty"`
	ScopeID     string          `json:"scope_id,omitempty"`
	DocKind     string          `json:"doc_kind,omitempty"`
	Rev         int64           `json:"rev,omitempty"`
	State       json.RawMessage `json:"state,omitempty"`
	UpdatedAtMS int64           `json:"updated_at_ms,omitempty"`

	Conversation   *Conversation `json:"conversation,omitempty"`
	ConversationID string        `json:"conversation_id,omitempty"`
	NextSeq        int64         `json:"next_seq,omitempty"`
	HeadSeq        int64         `json:"head_seq,omitempty"`
	Entry          *Entry        `json:"entry,omitempty"`

	Submission *Submission      `json:"submission,omitempty"`
	ID         string           `json:"id,omitempty"`
	Status     SubmissionStatus `json:"status,omitempty"`
	Result     json.RawMessage  `json:"result,omitempty"`

	Task *Task `json:"task,omitempty"`

	InsertSeq    uint64  `json:"insert_seq,omitempty"`
	Signal       *Signal `json:"signal,omitempty"`
	ConsumedAtMS int64   `json:"consumed_at_ms,omitempty"`
}

type undoOpKind uint8

const (
	undoRestoreDocument undoOpKind = iota
	undoRemoveConversation
	undoRestoreConversationSeq
	undoRemoveEntry
	undoRestoreHead
	undoRemoveSubmission
	undoRestoreSubmissionStatus
	undoRestoreSubmission
	undoRemoveTask
	undoRestoreTask
	undoPopSignal
	undoUnconsumeSignal
)

type undoOp struct {
	kind undoOpKind

	docKey  docKey
	prevDoc *Document

	id          string
	convID      string
	seq         int64
	nextSeq     int64
	headSeq     int64
	updatedAtMS int64

	reqKey    reqKey
	subStatus SubmissionStatus
	subResult json.RawMessage

	hasDedupKey bool
	dedupKey    dedupKey
	prevTask    *Task

	sigIdx            int
	insertSeq         uint64
	prevNextSignalSeq uint64
	taskID            string
	signalName        string
	hasSignalKey      bool
	signalKey         signalKey
	prevConsumed      bool
	prevConsumedAtMS  int64
}

type memoryState struct {
	conversations   map[string]Conversation
	entries         map[string]map[int64]Entry
	documents       map[docKey]Document
	submissions     map[string]Submission
	submissionByReq map[reqKey]string
	tasks           map[string]Task
	taskByDedup     map[dedupKey]string
	signals         []sequencedSignal
	signalByID      map[string]int
	signalByKey     map[signalKey]int
	pendingSignals  map[pendingSigKey][]pendingSigRef
	nextSignalSeq   uint64
}

func newMemoryState() *memoryState {
	return &memoryState{
		conversations:   make(map[string]Conversation),
		entries:         make(map[string]map[int64]Entry),
		documents:       make(map[docKey]Document),
		submissions:     make(map[string]Submission),
		submissionByReq: make(map[reqKey]string),
		tasks:           make(map[string]Task),
		taskByDedup:     make(map[dedupKey]string),
		signalByID:      make(map[string]int),
		signalByKey:     make(map[signalKey]int),
		pendingSignals:  make(map[pendingSigKey][]pendingSigRef),
	}
}

func insertPendingSorted(list []pendingSigRef, ref pendingSigRef) []pendingSigRef {
	pos := sort.Search(len(list), func(i int) bool {
		if list[i].insertSeq != ref.insertSeq {
			return list[i].insertSeq > ref.insertSeq
		}
		return list[i].idx >= ref.idx
	})
	if pos < len(list) && list[pos] == ref {
		return list
	}
	list = append(list, pendingSigRef{})
	copy(list[pos+1:], list[pos:])
	list[pos] = ref
	return list
}

func removePendingSorted(list []pendingSigRef, ref pendingSigRef) []pendingSigRef {
	pos := sort.Search(len(list), func(i int) bool {
		if list[i].insertSeq != ref.insertSeq {
			return list[i].insertSeq > ref.insertSeq
		}
		return list[i].idx >= ref.idx
	})
	if pos < len(list) && list[pos] == ref {
		return append(list[:pos], list[pos+1:]...)
	}
	return list
}

func (s *memoryState) applyOp(op journalOp) error {
	return s.applyOpInner(op, nil)
}

func (s *memoryState) applyOpWithUndo(op journalOp, undo *[]undoOp) error {
	return s.applyOpInner(op, undo)
}

func (s *memoryState) rollback(undo []undoOp) {
	for i := len(undo) - 1; i >= 0; i-- {
		u := undo[i]
		switch u.kind {
		case undoRestoreDocument:
			if u.prevDoc != nil {
				s.documents[u.docKey] = u.prevDoc.clone()
			} else {
				delete(s.documents, u.docKey)
			}
		case undoRemoveConversation:
			delete(s.conversations, u.id)
		case undoRestoreConversationSeq:
			if conv, ok := s.conversations[u.id]; ok {
				conv.NextSeq = u.nextSeq
				conv.UpdatedAtMS = u.updatedAtMS
				s.conversations[u.id] = conv
			}
		case undoRemoveEntry:
			if m, ok := s.entries[u.convID]; ok {
				delete(m, u.seq)
				if len(m) == 0 {
					delete(s.entries, u.convID)
				}
			}
		case undoRestoreHead:
			if conv, ok := s.conversations[u.convID]; ok {
				conv.HeadSeq = u.headSeq
				s.conversations[u.convID] = conv
			}
		case undoRemoveSubmission:
			delete(s.submissions, u.id)
			delete(s.submissionByReq, u.reqKey)
		case undoRestoreSubmissionStatus:
			if sub, ok := s.submissions[u.id]; ok {
				sub.Status = u.subStatus
				sub.UpdatedAtMS = u.updatedAtMS
				s.submissions[u.id] = sub
			}
		case undoRestoreSubmission:
			if sub, ok := s.submissions[u.id]; ok {
				sub.Status = u.subStatus
				sub.Result = u.subResult
				sub.UpdatedAtMS = u.updatedAtMS
				s.submissions[u.id] = sub
			}
		case undoRemoveTask:
			delete(s.tasks, u.id)
			if u.hasDedupKey {
				delete(s.taskByDedup, u.dedupKey)
			}
		case undoRestoreTask:
			if u.prevTask != nil {
				s.tasks[u.id] = u.prevTask.clone()
			}
		case undoPopSignal:
			expectedIdx := len(s.signals) - 1
			if expectedIdx >= 0 {
				s.signals = s.signals[:expectedIdx]
			}
			delete(s.signalByID, u.id)
			if u.hasSignalKey {
				delete(s.signalByKey, u.signalKey)
			}
			pk := pendingSigKey{taskID: u.taskID, signalName: u.signalName}
			if list, ok := s.pendingSignals[pk]; ok {
				list = removePendingSorted(list, pendingSigRef{insertSeq: u.insertSeq, idx: expectedIdx})
				if len(list) == 0 {
					delete(s.pendingSignals, pk)
				} else {
					s.pendingSignals[pk] = list
				}
			}
			s.nextSignalSeq = u.prevNextSignalSeq
		case undoUnconsumeSignal:
			if u.sigIdx >= 0 && u.sigIdx < len(s.signals) {
				s.signals[u.sigIdx].signal.Consumed = u.prevConsumed
				s.signals[u.sigIdx].signal.ConsumedAtMS = u.prevConsumedAtMS
				if !u.prevConsumed {
					pk := pendingSigKey{taskID: u.taskID, signalName: u.signalName}
					s.pendingSignals[pk] = insertPendingSorted(s.pendingSignals[pk], pendingSigRef{
						insertSeq: u.insertSeq,
						idx:       u.sigIdx,
					})
				}
			}
		}
	}
}

func (s *memoryState) applyOpInner(op journalOp, undo *[]undoOp) error {
	switch op.Op {
	case "putDocument":
		k := docKey{scopeKind: op.ScopeKind, scopeID: op.ScopeID, docKind: op.DocKind}
		var prevPtr *Document
		if prev, ok := s.documents[k]; ok {
			cp := prev.clone()
			prevPtr = &cp
		}
		s.documents[k] = Document{
			ScopeKind:   op.ScopeKind,
			ScopeID:     op.ScopeID,
			DocKind:     op.DocKind,
			Rev:         op.Rev,
			State:       cloneJSON(op.State),
			UpdatedAtMS: op.UpdatedAtMS,
		}
		if undo != nil {
			*undo = append(*undo, undoOp{kind: undoRestoreDocument, docKey: k, prevDoc: prevPtr})
		}

	case "deleteDocument":
		k := docKey{scopeKind: op.ScopeKind, scopeID: op.ScopeID, docKind: op.DocKind}
		if prev, ok := s.documents[k]; ok {
			delete(s.documents, k)
			if undo != nil {
				cp := prev.clone()
				*undo = append(*undo, undoOp{kind: undoRestoreDocument, docKey: k, prevDoc: &cp})
			}
		}

	case "insertConversation":
		if op.Conversation == nil {
			return NewError(ErrInvalid, "missing conversation in journal op")
		}
		conv := op.Conversation.clone()
		if _, exists := s.conversations[conv.ID]; exists {
			return NewError(ErrCommit, fmt.Sprintf("duplicate conversation %s", conv.ID))
		}
		s.conversations[conv.ID] = conv
		if undo != nil {
			*undo = append(*undo, undoOp{kind: undoRemoveConversation, id: conv.ID})
		}

	case "advanceSequence":
		conv, ok := s.conversations[op.ConversationID]
		if !ok {
			return NewError(ErrMissing, op.ConversationID)
		}
		if undo != nil {
			*undo = append(*undo, undoOp{
				kind:        undoRestoreConversationSeq,
				id:          op.ConversationID,
				nextSeq:     conv.NextSeq,
				updatedAtMS: conv.UpdatedAtMS,
			})
		}
		conv.NextSeq = op.NextSeq
		conv.UpdatedAtMS = op.UpdatedAtMS
		s.conversations[op.ConversationID] = conv

	case "insertEntry":
		if op.Entry == nil {
			return NewError(ErrInvalid, "missing entry in journal op")
		}
		entry := op.Entry.clone()
		m, ok := s.entries[entry.ConversationID]
		if !ok {
			m = make(map[int64]Entry)
			s.entries[entry.ConversationID] = m
		}
		if _, exists := m[entry.Seq]; exists {
			return NewError(ErrCommit, fmt.Sprintf("duplicate entry %s:%d", entry.ConversationID, entry.Seq))
		}
		m[entry.Seq] = entry
		if undo != nil {
			*undo = append(*undo, undoOp{kind: undoRemoveEntry, convID: entry.ConversationID, seq: entry.Seq})
		}

	case "setHead", "resetHead":
		if conv, ok := s.conversations[op.ConversationID]; ok {
			if undo != nil {
				*undo = append(*undo, undoOp{
					kind:    undoRestoreHead,
					convID:  op.ConversationID,
					headSeq: conv.HeadSeq,
				})
			}
			conv.HeadSeq = op.HeadSeq
			s.conversations[op.ConversationID] = conv
		}

	case "insertSubmission":
		if op.Submission == nil {
			return NewError(ErrInvalid, "missing submission in journal op")
		}
		sub := op.Submission.clone()
		if _, exists := s.submissions[sub.ID]; exists {
			return NewError(ErrCommit, fmt.Sprintf("duplicate submission %s", sub.ID))
		}
		rk := reqKey{conversationID: sub.ConversationID, requestID: sub.RequestID}
		if _, exists := s.submissionByReq[rk]; exists {
			return NewError(ErrCommit, fmt.Sprintf("duplicate submission request %s:%s", sub.ConversationID, sub.RequestID))
		}
		s.submissionByReq[rk] = sub.ID
		s.submissions[sub.ID] = sub
		if undo != nil {
			*undo = append(*undo, undoOp{kind: undoRemoveSubmission, id: sub.ID, reqKey: rk})
		}

	case "setSubmissionStatus":
		if sub, ok := s.submissions[op.ID]; ok {
			if undo != nil {
				*undo = append(*undo, undoOp{
					kind:        undoRestoreSubmissionStatus,
					id:          op.ID,
					subStatus:   sub.Status,
					updatedAtMS: sub.UpdatedAtMS,
				})
			}
			sub.Status = op.Status
			sub.UpdatedAtMS = op.UpdatedAtMS
			s.submissions[op.ID] = sub
		}

	case "settleSubmission":
		if sub, ok := s.submissions[op.ID]; ok {
			if undo != nil {
				*undo = append(*undo, undoOp{
					kind:        undoRestoreSubmission,
					id:          op.ID,
					subStatus:   sub.Status,
					subResult:   cloneJSON(sub.Result),
					updatedAtMS: sub.UpdatedAtMS,
				})
			}
			sub.Status = op.Status
			sub.Result = cloneJSON(op.Result)
			sub.UpdatedAtMS = op.UpdatedAtMS
			s.submissions[op.ID] = sub
		}

	case "insertTask":
		if op.Task == nil {
			return NewError(ErrInvalid, "missing task in journal op")
		}
		task := op.Task.clone()
		if _, exists := s.tasks[task.ID]; exists {
			return NewError(ErrCommit, fmt.Sprintf("duplicate task %s", task.ID))
		}
		var dk dedupKey
		hasDK := false
		if task.DedupKey != "" {
			dk = dedupKey{ownerTaskID: task.OwnerTaskID, key: task.DedupKey}
			if _, exists := s.taskByDedup[dk]; exists {
				return NewError(ErrCommit, fmt.Sprintf("duplicate task dedup %s:%s", task.OwnerTaskID, task.DedupKey))
			}
			s.taskByDedup[dk] = task.ID
			hasDK = true
		}
		s.tasks[task.ID] = task
		if undo != nil {
			*undo = append(*undo, undoOp{kind: undoRemoveTask, id: task.ID, hasDedupKey: hasDK, dedupKey: dk})
		}

	case "updateTask":
		if op.Task == nil {
			return NewError(ErrInvalid, "missing task in journal op")
		}
		if existing, ok := s.tasks[op.Task.ID]; ok {
			if undo != nil {
				cp := existing.clone()
				*undo = append(*undo, undoOp{kind: undoRestoreTask, id: op.Task.ID, prevTask: &cp})
			}
			updated := existing
			src := op.Task.clone()
			updated.Status = src.Status
			updated.TerminalReason = src.TerminalReason
			updated.RestartCount = src.RestartCount
			updated.RestartLimit = src.RestartLimit
			updated.PhaseName = src.PhaseName
			updated.Checkpoint = src.Checkpoint
			updated.WakeUntilMS = src.WakeUntilMS
			updated.WaitMode = src.WaitMode
			updated.WaitTaskIDs = src.WaitTaskIDs
			updated.WaitSignalName = src.WaitSignalName
			updated.Memo = src.Memo
			updated.Result = src.Result
			updated.ErrorText = src.ErrorText
			updated.UpdatedAtMS = src.UpdatedAtMS
			s.tasks[op.Task.ID] = updated
		}

	case "insertSignal":
		if op.Signal == nil {
			return NewError(ErrInvalid, "missing signal in journal op")
		}
		sig := op.Signal.clone()
		if _, exists := s.signalByID[sig.ID]; exists {
			return NewError(ErrCommit, fmt.Sprintf("duplicate signal %s", sig.ID))
		}
		var sk signalKey
		hasSK := false
		if sig.SignalKey != "" {
			sk = signalKey{taskID: sig.TaskID, signalName: sig.SignalName, key: sig.SignalKey}
			if _, exists := s.signalByKey[sk]; exists {
				return NewError(ErrCommit, fmt.Sprintf("duplicate signal key %s:%s:%s", sig.TaskID, sig.SignalName, sig.SignalKey))
			}
			hasSK = true
		}
		prevNext := s.nextSignalSeq
		if op.InsertSeq > s.nextSignalSeq {
			s.nextSignalSeq = op.InsertSeq
		}
		idx := len(s.signals)
		if hasSK {
			s.signalByKey[sk] = idx
		}
		s.signalByID[sig.ID] = idx
		if !sig.Consumed {
			pk := pendingSigKey{taskID: sig.TaskID, signalName: sig.SignalName}
			s.pendingSignals[pk] = insertPendingSorted(s.pendingSignals[pk], pendingSigRef{
				insertSeq: op.InsertSeq,
				idx:       idx,
			})
		}
		s.signals = append(s.signals, sequencedSignal{insertSeq: op.InsertSeq, signal: sig})
		if undo != nil {
			*undo = append(*undo, undoOp{
				kind:              undoPopSignal,
				id:                sig.ID,
				insertSeq:         op.InsertSeq,
				prevNextSignalSeq: prevNext,
				taskID:            sig.TaskID,
				signalName:        sig.SignalName,
				hasSignalKey:      hasSK,
				signalKey:         sk,
			})
		}

	case "consumeSignal":
		if idx, ok := s.signalByID[op.ID]; ok && idx >= 0 && idx < len(s.signals) {
			seq := s.signals[idx].insertSeq
			prevConsumed := s.signals[idx].signal.Consumed
			prevConsumedAt := s.signals[idx].signal.ConsumedAtMS
			taskID := s.signals[idx].signal.TaskID
			sigName := s.signals[idx].signal.SignalName
			s.signals[idx].signal.Consumed = true
			s.signals[idx].signal.ConsumedAtMS = op.ConsumedAtMS
			if !prevConsumed {
				pk := pendingSigKey{taskID: taskID, signalName: sigName}
				if list, exists := s.pendingSignals[pk]; exists {
					list = removePendingSorted(list, pendingSigRef{insertSeq: seq, idx: idx})
					if len(list) == 0 {
						delete(s.pendingSignals, pk)
					} else {
						s.pendingSignals[pk] = list
					}
				}
			}
			if undo != nil {
				*undo = append(*undo, undoOp{
					kind:             undoUnconsumeSignal,
					sigIdx:           idx,
					insertSeq:        seq,
					taskID:           taskID,
					signalName:       sigName,
					prevConsumed:     prevConsumed,
					prevConsumedAtMS: prevConsumedAt,
				})
			}
		}

	default:
		return NewError(ErrInvalid, fmt.Sprintf("unknown journal op %q", op.Op))
	}
	return nil
}

// pruneExpiredBatch removes expired rows from memoryState with the exact same retention rules as SQL.
func (s *memoryState) pruneExpiredBatch(beforeMS int64, limit uint64) PruneReport {
	if limit == 0 {
		return PruneReport{}
	}
	lim := int(limit)
	if uint64(lim) != limit || lim < 0 {
		lim = int(^uint(0) >> 1)
	}
	var report PruneReport

	// 1. Consumed signals older than beforeMS.
	expiredSignalIDs := make(map[string]struct{})
	for _, entry := range s.signals {
		if len(expiredSignalIDs) >= lim {
			break
		}
		sig := entry.signal
		if !sig.Consumed {
			continue
		}
		if (sig.ConsumedAtMS > 0 && sig.ConsumedAtMS < beforeMS) || (sig.ConsumedAtMS == 0 && sig.CreatedAtMS < beforeMS) {
			expiredSignalIDs[sig.ID] = struct{}{}
		}
	}
	if len(expiredSignalIDs) > 0 {
		report.Signals = uint64(len(expiredSignalIDs))
		kept := make([]sequencedSignal, 0, len(s.signals)-len(expiredSignalIDs))
		for _, entry := range s.signals {
			if _, drop := expiredSignalIDs[entry.signal.ID]; !drop {
				kept = append(kept, entry)
			}
		}
		s.signals = kept
		s.rebuildSignalIndexes()
	}

	// 2. Settled submissions older than beforeMS.
	var expiredSubs []Submission
	for _, sub := range s.submissions {
		if (sub.Status == SubmissionDone || sub.Status == SubmissionUnanswered) && sub.UpdatedAtMS < beforeMS {
			expiredSubs = append(expiredSubs, sub)
		}
	}
	sort.Slice(expiredSubs, func(i, j int) bool {
		if expiredSubs[i].UpdatedAtMS != expiredSubs[j].UpdatedAtMS {
			return expiredSubs[i].UpdatedAtMS < expiredSubs[j].UpdatedAtMS
		}
		return expiredSubs[i].ID < expiredSubs[j].ID
	})
	if len(expiredSubs) > lim {
		expiredSubs = expiredSubs[:lim]
	}
	for _, sub := range expiredSubs {
		delete(s.submissions, sub.ID)
		delete(s.submissionByReq, reqKey{conversationID: sub.ConversationID, requestID: sub.RequestID})
		report.Submissions++
	}

	// 3. Terminal tasks older than beforeMS not owning any still-active task.
	activeOwners := make(map[string]struct{})
	for _, t := range s.tasks {
		if t.Status != TaskTerminal && t.OwnerTaskID != "" {
			activeOwners[t.OwnerTaskID] = struct{}{}
		}
	}
	var candidateTasks []Task
	for _, t := range s.tasks {
		if t.Status == TaskTerminal && t.UpdatedAtMS < beforeMS {
			if _, protected := activeOwners[t.ID]; !protected {
				candidateTasks = append(candidateTasks, t)
			}
		}
	}
	sort.Slice(candidateTasks, func(i, j int) bool {
		if candidateTasks[i].UpdatedAtMS != candidateTasks[j].UpdatedAtMS {
			return candidateTasks[i].UpdatedAtMS < candidateTasks[j].UpdatedAtMS
		}
		return candidateTasks[i].ID < candidateTasks[j].ID
	})
	if len(candidateTasks) > lim {
		candidateTasks = candidateTasks[:lim]
	}
	for _, t := range candidateTasks {
		delete(s.tasks, t.ID)
		if t.DedupKey != "" {
			delete(s.taskByDedup, dedupKey{ownerTaskID: t.OwnerTaskID, key: t.DedupKey})
		}
		report.Tasks++
	}

	// 4. Compacted entries (seq < head_seq) older than beforeMS not referenced by any child fork.
	minChildFork := make(map[string]int64)
	parentHasChildren := make(map[string]struct{})
	for _, conv := range s.conversations {
		if conv.ParentID != "" {
			parentHasChildren[conv.ParentID] = struct{}{}
			if prev, ok := minChildFork[conv.ParentID]; !ok || conv.ForkEntrySeq < prev {
				minChildFork[conv.ParentID] = conv.ForkEntrySeq
			}
		}
	}
	entriesRemaining := lim
	for _, conv := range s.conversations {
		if entriesRemaining == 0 {
			break
		}
		safeBefore := conv.HeadSeq
		if forkSeq, ok := minChildFork[conv.ID]; ok && forkSeq < safeBefore {
			safeBefore = forkSeq
		}
		if safeBefore <= 1 {
			continue
		}
		entryMap := s.entries[conv.ID]
		if len(entryMap) == 0 {
			continue
		}
		var seqs []int64
		for seq, e := range entryMap {
			if seq < safeBefore && e.CreatedAtMS < beforeMS {
				seqs = append(seqs, seq)
			}
		}
		slices.Sort(seqs)
		if len(seqs) > entriesRemaining {
			seqs = seqs[:entriesRemaining]
		}
		for _, seq := range seqs {
			delete(entryMap, seq)
			report.Entries++
			entriesRemaining--
		}
		if len(entryMap) == 0 {
			delete(s.entries, conv.ID)
		}
	}

	// 5. Stale, unreferenced conversations.
	taskConvs := make(map[string]struct{})
	for _, t := range s.tasks {
		taskConvs[t.ConversationID] = struct{}{}
	}
	subConvs := make(map[string]struct{})
	for _, sub := range s.submissions {
		subConvs[sub.ConversationID] = struct{}{}
	}
	activeDocConvs := make(map[string]struct{})
	for _, doc := range s.documents {
		if doc.ScopeKind == ConversationScope && doc.UpdatedAtMS >= beforeMS {
			activeDocConvs[doc.ScopeID] = struct{}{}
		}
	}
	var prunableConvs []string
	for _, conv := range s.conversations {
		if conv.UpdatedAtMS >= beforeMS {
			continue
		}
		if _, hasChild := parentHasChildren[conv.ID]; hasChild {
			continue
		}
		if _, hasTask := taskConvs[conv.ID]; hasTask {
			continue
		}
		if _, hasSub := subConvs[conv.ID]; hasSub {
			continue
		}
		if _, hasActiveDoc := activeDocConvs[conv.ID]; hasActiveDoc {
			continue
		}
		prunableConvs = append(prunableConvs, conv.ID)
	}
	sort.Strings(prunableConvs)
	if len(prunableConvs) > lim {
		prunableConvs = prunableConvs[:lim]
	}
	for _, cid := range prunableConvs {
		for dk := range s.documents {
			if dk.scopeKind == ConversationScope && dk.scopeID == cid {
				delete(s.documents, dk)
				report.Documents++
			}
		}
		if em, ok := s.entries[cid]; ok {
			report.Entries += uint64(len(em))
			delete(s.entries, cid)
		}
		delete(s.conversations, cid)
		report.Conversations++
	}

	return report
}

func (s *memoryState) rebuildSignalIndexes() {
	s.signalByID = make(map[string]int, len(s.signals))
	s.signalByKey = make(map[signalKey]int)
	s.pendingSignals = make(map[pendingSigKey][]pendingSigRef)
	for idx, entry := range s.signals {
		sig := entry.signal
		s.signalByID[sig.ID] = idx
		if sig.SignalKey != "" {
			s.signalByKey[signalKey{taskID: sig.TaskID, signalName: sig.SignalName, key: sig.SignalKey}] = idx
		}
		if !sig.Consumed {
			pk := pendingSigKey{taskID: sig.TaskID, signalName: sig.SignalName}
			s.pendingSignals[pk] = insertPendingSorted(s.pendingSignals[pk], pendingSigRef{
				insertSeq: entry.insertSeq,
				idx:       idx,
			})
		}
	}
}

// memoryRead implements StorageRead over a locked memoryState.
type memoryRead struct {
	state *memoryState
}

func (r *memoryRead) Document(_ context.Context, scope, id, kind string) (*Document, error) {
	if doc, ok := r.state.documents[docKey{scopeKind: scope, scopeID: id, docKind: kind}]; ok {
		cp := doc.clone()
		return &cp, nil
	}
	return nil, nil
}

func (r *memoryRead) DocumentsByKind(ctx context.Context, scope, kind string) ([]Document, error) {
	page, err := r.QueryDocuments(ctx, specDocumentsByKind(scope, kind))
	return page.Items, err
}

func (r *memoryRead) DocumentsByScope(ctx context.Context, scope, id string) ([]Document, error) {
	page, err := r.QueryDocuments(ctx, specDocumentsByScope(scope, id))
	return page.Items, err
}

func (r *memoryRead) Conversation(_ context.Context, id string) (*Conversation, error) {
	if conv, ok := r.state.conversations[id]; ok {
		cp := conv.clone()
		return &cp, nil
	}
	return nil, nil
}

func (r *memoryRead) Conversations(ctx context.Context) ([]Conversation, error) {
	page, err := r.QueryConversations(ctx, specConversations())
	return page.Items, err
}

func (r *memoryRead) ConversationsByOwnerTask(ctx context.Context, ownerTaskID string) ([]Conversation, error) {
	page, err := r.QueryConversations(ctx, specConversationsByOwnerTask(ownerTaskID))
	return page.Items, err
}

func (r *memoryRead) EntriesFrom(ctx context.Context, conv string, fromSeq int64) ([]Entry, error) {
	page, err := r.QueryEntries(ctx, specEntriesFrom(conv, fromSeq))
	return page.Items, err
}

func (r *memoryRead) EntriesWithin(ctx context.Context, conv string, firstSeq, lastSeq int64) ([]Entry, error) {
	if lastSeq < firstSeq {
		return []Entry{}, nil
	}
	page, err := r.QueryEntries(ctx, specEntriesWithin(conv, firstSeq, lastSeq))
	return page.Items, err
}

func (r *memoryRead) Submission(_ context.Context, id string) (*Submission, error) {
	if sub, ok := r.state.submissions[id]; ok {
		cp := sub.clone()
		return &cp, nil
	}
	return nil, nil
}

func (r *memoryRead) SubmissionByRequest(_ context.Context, conv, requestID string) (*Submission, error) {
	id, ok := r.state.submissionByReq[reqKey{conversationID: conv, requestID: requestID}]
	if !ok {
		return nil, nil
	}
	if sub, ok := r.state.submissions[id]; ok {
		cp := sub.clone()
		return &cp, nil
	}
	return nil, nil
}

func (r *memoryRead) Submissions(ctx context.Context, conv string) ([]Submission, error) {
	page, err := r.QuerySubmissions(ctx, specSubmissions(conv))
	return page.Items, err
}

func (r *memoryRead) Task(_ context.Context, id string) (*Task, error) {
	if t, ok := r.state.tasks[id]; ok {
		cp := t.clone()
		return &cp, nil
	}
	return nil, nil
}

func (r *memoryRead) TaskByDedup(_ context.Context, owner, key string) (*Task, error) {
	if key == "" {
		return nil, nil
	}
	id, ok := r.state.taskByDedup[dedupKey{ownerTaskID: owner, key: key}]
	if !ok {
		return nil, nil
	}
	if t, ok := r.state.tasks[id]; ok {
		cp := t.clone()
		return &cp, nil
	}
	return nil, nil
}

func (r *memoryRead) TasksByConversation(ctx context.Context, conv string) ([]Task, error) {
	page, err := r.QueryTasks(ctx, specTasksByConversation(conv))
	return page.Items, err
}

func (r *memoryRead) Children(ctx context.Context, owner string) ([]Task, error) {
	page, err := r.QueryTasks(ctx, specChildren(owner))
	return page.Items, err
}

func (r *memoryRead) TasksByStatus(ctx context.Context, status TaskStatus) ([]Task, error) {
	page, err := r.QueryTasks(ctx, specTasksByStatus(status))
	return page.Items, err
}

func (r *memoryRead) ActiveTasks(ctx context.Context) ([]Task, error) {
	page, err := r.QueryTasks(ctx, specActiveTasks())
	return page.Items, err
}

func (r *memoryRead) Signals(ctx context.Context, taskID string, includeConsumed bool) ([]Signal, error) {
	page, err := r.QuerySignals(ctx, specSignals(taskID, includeConsumed))
	return page.Items, err
}

func (r *memoryRead) SignalByKey(_ context.Context, taskID, name, key string) (*Signal, error) {
	if key == "" {
		return nil, nil
	}
	idx, ok := r.state.signalByKey[signalKey{taskID: taskID, signalName: name, key: key}]
	if !ok || idx < 0 || idx >= len(r.state.signals) {
		return nil, nil
	}
	cp := r.state.signals[idx].signal.clone()
	return &cp, nil
}

func (r *memoryRead) QueryDocuments(_ context.Context, spec QuerySpec) (CursorPage[Document], error) {
	rows := make([]Document, 0, len(r.state.documents))
	for _, d := range r.state.documents {
		rows = append(rows, d.clone())
	}
	return evalMemoryQuery(rows, &documentSchema, spec, documentField)
}

func (r *memoryRead) QueryConversations(_ context.Context, spec QuerySpec) (CursorPage[Conversation], error) {
	rows := make([]Conversation, 0, len(r.state.conversations))
	for _, c := range r.state.conversations {
		rows = append(rows, c.clone())
	}
	return evalMemoryQuery(rows, &conversationSchema, spec, conversationField)
}

func (r *memoryRead) QueryEntries(_ context.Context, spec QuerySpec) (CursorPage[Entry], error) {
	var rows []Entry
	for _, m := range r.state.entries {
		for _, e := range m {
			rows = append(rows, e.clone())
		}
	}
	return evalMemoryQuery(rows, &entrySchema, spec, entryField)
}

func (r *memoryRead) QuerySubmissions(_ context.Context, spec QuerySpec) (CursorPage[Submission], error) {
	rows := make([]Submission, 0, len(r.state.submissions))
	for _, s := range r.state.submissions {
		rows = append(rows, s.clone())
	}
	return evalMemoryQuery(rows, &submissionSchema, spec, submissionField)
}

func (r *memoryRead) QueryTasks(_ context.Context, spec QuerySpec) (CursorPage[Task], error) {
	rows := make([]Task, 0, len(r.state.tasks))
	for _, t := range r.state.tasks {
		rows = append(rows, t.clone())
	}
	return evalMemoryQuery(rows, &taskSchema, spec, taskField)
}

func (r *memoryRead) QuerySignals(_ context.Context, spec QuerySpec) (CursorPage[Signal], error) {
	rows := make([]sequencedSignal, len(r.state.signals))
	for i, ss := range r.state.signals {
		rows[i] = sequencedSignal{insertSeq: ss.insertSeq, signal: ss.signal.clone()}
	}
	page, err := evalMemoryQuery(rows, &signalSchema, spec, signalField)
	if err != nil {
		return CursorPage[Signal]{}, err
	}
	return mapCursorPage(page, func(ss sequencedSignal) Signal { return ss.signal }), nil
}

// memoryTx implements StorageWrite with undo-log rollback and optional journal op recording.
type memoryTx struct {
	memoryRead
	undo      []undoOp
	ops       []journalOp
	recordOps bool
}

func newMemoryTx(state *memoryState, recordOps bool) *memoryTx {
	return &memoryTx{
		memoryRead: memoryRead{state: state},
		recordOps:  recordOps,
	}
}

func (t *memoryTx) record(op journalOp) error {
	if err := t.state.applyOpWithUndo(op, &t.undo); err != nil {
		return err
	}
	if t.recordOps {
		t.ops = append(t.ops, op)
	}
	return nil
}

func (t *memoryTx) rollback() {
	t.state.rollback(t.undo)
	t.undo = nil
	t.ops = nil
}

func (t *memoryTx) PutDocument(_ context.Context, scope, id, kind string, state json.RawMessage, nowMS int64) (int64, error) {
	norm, err := normalizeJSON(state, "null")
	if err != nil {
		return 0, err
	}
	var rev int64 = 1
	if existing, ok := t.state.documents[docKey{scopeKind: scope, scopeID: id, docKind: kind}]; ok {
		rev = existing.Rev + 1
	}
	if err := t.record(journalOp{
		Op:          "putDocument",
		ScopeKind:   scope,
		ScopeID:     id,
		DocKind:     kind,
		Rev:         rev,
		State:       norm,
		UpdatedAtMS: nowMS,
	}); err != nil {
		return 0, err
	}
	return rev, nil
}

func (t *memoryTx) DeleteDocument(_ context.Context, scope, id, kind string) error {
	if _, ok := t.state.documents[docKey{scopeKind: scope, scopeID: id, docKind: kind}]; ok {
		return t.record(journalOp{
			Op:        "deleteDocument",
			ScopeKind: scope,
			ScopeID:   id,
			DocKind:   kind,
		})
	}
	return nil
}

func (t *memoryTx) InsertConversation(_ context.Context, conv Conversation) error {
	norm, err := normalizeJSON(conv.Metadata, "{}")
	if err != nil {
		return err
	}
	conv.Metadata = norm
	return t.record(journalOp{Op: "insertConversation", Conversation: &conv})
}

func (t *memoryTx) AdvanceSequence(_ context.Context, conv string, nowMS int64) (int64, bool, error) {
	existing, ok := t.state.conversations[conv]
	if !ok {
		return 0, false, nil
	}
	nextSeq := existing.NextSeq + 1
	if err := t.record(journalOp{
		Op:             "advanceSequence",
		ConversationID: conv,
		NextSeq:        nextSeq,
		UpdatedAtMS:    nowMS,
	}); err != nil {
		return 0, false, err
	}
	return nextSeq, true, nil
}

func (t *memoryTx) InsertEntry(_ context.Context, entry Entry) error {
	norm, err := normalizeJSON(entry.Payload, "null")
	if err != nil {
		return err
	}
	entry.Payload = norm
	return t.record(journalOp{Op: "insertEntry", Entry: &entry})
}

func (t *memoryTx) SetHead(_ context.Context, conv string, headSeq int64) error {
	if _, ok := t.state.conversations[conv]; ok {
		return t.record(journalOp{Op: "setHead", ConversationID: conv, HeadSeq: headSeq})
	}
	return nil
}

func (t *memoryTx) ResetHead(_ context.Context, conv string) error {
	existing, ok := t.state.conversations[conv]
	if !ok {
		return nil
	}
	return t.record(journalOp{Op: "resetHead", ConversationID: conv, HeadSeq: existing.NextSeq})
}

func (t *memoryTx) InsertSubmission(_ context.Context, sub Submission) error {
	payload, err := normalizeJSON(sub.Payload, "null")
	if err != nil {
		return err
	}
	result, err := normalizeJSON(sub.Result, "{}")
	if err != nil {
		return err
	}
	sub.Payload = payload
	sub.Result = result
	return t.record(journalOp{Op: "insertSubmission", Submission: &sub})
}

func (t *memoryTx) SetSubmissionStatus(_ context.Context, id string, status SubmissionStatus, nowMS int64) error {
	if _, ok := t.state.submissions[id]; ok {
		return t.record(journalOp{Op: "setSubmissionStatus", ID: id, Status: status, UpdatedAtMS: nowMS})
	}
	return nil
}

func (t *memoryTx) SettleSubmission(_ context.Context, id string, status SubmissionStatus, result json.RawMessage, nowMS int64) error {
	norm, err := normalizeJSON(result, "{}")
	if err != nil {
		return err
	}
	if _, ok := t.state.submissions[id]; ok {
		return t.record(journalOp{Op: "settleSubmission", ID: id, Status: status, Result: norm, UpdatedAtMS: nowMS})
	}
	return nil
}

func (t *memoryTx) InsertTask(_ context.Context, task Task) error {
	cp, err := normalizeJSON(task.Checkpoint, "{}")
	if err != nil {
		return err
	}
	memo, err := normalizeJSON(task.Memo, "{}")
	if err != nil {
		return err
	}
	res, err := normalizeJSON(task.Result, "{}")
	if err != nil {
		return err
	}
	task.Checkpoint = cp
	task.Memo = memo
	task.Result = res
	if task.WaitTaskIDs == nil {
		task.WaitTaskIDs = []string{}
	}
	return t.record(journalOp{Op: "insertTask", Task: &task})
}

func (t *memoryTx) UpdateTask(_ context.Context, task Task, nowMS int64) (bool, error) {
	if _, ok := t.state.tasks[task.ID]; !ok {
		return false, nil
	}
	cp, err := normalizeJSON(task.Checkpoint, "{}")
	if err != nil {
		return false, err
	}
	memo, err := normalizeJSON(task.Memo, "{}")
	if err != nil {
		return false, err
	}
	res, err := normalizeJSON(task.Result, "{}")
	if err != nil {
		return false, err
	}
	updated := task.clone()
	updated.Checkpoint = cp
	updated.Memo = memo
	updated.Result = res
	updated.UpdatedAtMS = nowMS
	if err := t.record(journalOp{Op: "updateTask", Task: &updated}); err != nil {
		return false, err
	}
	return true, nil
}

func (t *memoryTx) InsertSignal(_ context.Context, signal Signal) (Signal, error) {
	payload, err := normalizeJSON(signal.Payload, "{}")
	if err != nil {
		return Signal{}, err
	}
	signal.Payload = payload
	insertSeq := t.state.nextSignalSeq + 1
	cp := signal.clone()
	if err := t.record(journalOp{Op: "insertSignal", InsertSeq: insertSeq, Signal: &cp}); err != nil {
		return Signal{}, err
	}
	return signal.clone(), nil
}

func (t *memoryTx) ConsumeFirstSignal(_ context.Context, taskID, name string, nowMS int64) (*Signal, error) {
	pk := pendingSigKey{taskID: taskID, signalName: name}
	list := t.state.pendingSignals[pk]
	if len(list) == 0 {
		return nil, nil
	}
	first := list[0]
	if first.idx < 0 || first.idx >= len(t.state.signals) {
		return nil, nil
	}
	sigID := t.state.signals[first.idx].signal.ID
	if err := t.record(journalOp{Op: "consumeSignal", ID: sigID, ConsumedAtMS: nowMS}); err != nil {
		return nil, err
	}
	if idx, ok := t.state.signalByID[sigID]; ok && idx >= 0 && idx < len(t.state.signals) {
		cp := t.state.signals[idx].signal.clone()
		return &cp, nil
	}
	return nil, nil
}

// MemoryStorage is a pure in-memory ACID StorageBackend with full undo-log rollback,
// dedup indexes, FIFO signal ordering, live subscriptions, query/cursor pagination, and pruning.
type MemoryStorage struct {
	mu    sync.Mutex
	state *memoryState
	hub   *LiveHub
}

// NewMemoryStorage creates a MemoryStorage using the default system clock.
func NewMemoryStorage() *MemoryStorage {
	return NewMemoryStorageWithClock(NowMS)
}

// NewMemoryStorageWithClock creates a MemoryStorage using a custom clock function.
func NewMemoryStorageWithClock(clock func() int64) *MemoryStorage {
	return &MemoryStorage{
		state: newMemoryState(),
		hub:   NewLiveHub(clock),
	}
}

func (m *MemoryStorage) Kind() string     { return "memory" }
func (m *MemoryStorage) IsReadOnly() bool { return false }
func (m *MemoryStorage) NowMS() int64     { return m.hub.NowMS() }

func (m *MemoryStorage) ReadTx(ctx context.Context, fn func(r StorageRead) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub.IsClosed() {
		return NewError(ErrClosed, "")
	}
	return fn(&memoryRead{state: m.state})
}

func (m *MemoryStorage) WriteTx(ctx context.Context, fn func(r StorageRead, w StorageWrite, dbTx *db.Tx, nowMS int64) (WriteOutcome, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub.IsClosed() {
		return NewError(ErrClosed, "")
	}
	m.hub.RecordRequest()
	now := m.hub.NowMS()
	tx := newMemoryTx(m.state, false)

	var (
		outcome WriteOutcome
		err     error
	)
	panicked := true
	func() {
		defer func() {
			if panicked {
				tx.rollback()
				m.hub.RecordFailure()
			}
		}()
		outcome, err = fn(tx, tx, nil, now)
		panicked = false
	}()
	if err != nil {
		tx.rollback()
		m.hub.RecordFailure()
		return err
	}
	m.hub.RecordCommitAndPublish(outcome.Events, outcome.TasksChanged)
	return nil
}

func (m *MemoryStorage) Stats() CommitStats { return m.hub.Stats() }

func (m *MemoryStorage) SubscribeDocuments() (<-chan DocumentEvent, func(), error) {
	return m.hub.SubscribeDocuments()
}

func (m *MemoryStorage) SubscribeTasks() (<-chan struct{}, func(), error) {
	return m.hub.SubscribeTasks()
}

func (m *MemoryStorage) PruneExpiredBatch(ctx context.Context, beforeMS int64, limit uint64) (PruneReport, error) {
	if err := ctx.Err(); err != nil {
		return PruneReport{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub.IsClosed() {
		return PruneReport{}, NewError(ErrClosed, "")
	}
	return m.state.pruneExpiredBatch(beforeMS, limit), nil
}

func (m *MemoryStorage) Close(_ context.Context) error {
	m.hub.MarkClosed()
	return nil
}
