package durable

import (
	"context"
	"fmt"
	"slices"
	"sort"
)

// ExportOptions configures conversation extraction across StorageBackends.
type ExportOptions struct {
	AtSeq           *int64
	IncludeChildren bool
	Fsync           bool
}

// DefaultExportOptions returns default full-closure export options.
func DefaultExportOptions() ExportOptions {
	return ExportOptions{
		AtSeq:           nil,
		IncludeChildren: true,
		Fsync:           true,
	}
}

// ExportManifest reports counts of durable records written during a conversation export.
type ExportManifest struct {
	RootConversationID    string `json:"rootConversationId"`
	AtSeq                 *int64 `json:"atSeq"`
	ConversationsExported int    `json:"conversationsExported"`
	EntriesExported       int    `json:"entriesExported"`
	DocumentsExported     int    `json:"documentsExported"`
	TasksExported         int    `json:"tasksExported"`
	SignalsExported       int    `json:"signalsExported"`
	SubmissionsExported   int    `json:"submissionsExported"`
}

// DocumentTransformFn optionally transforms or filters each exported Document.
// Returning (nil, nil) omits the document from the export.
type DocumentTransformFn func(doc Document, sliced bool) (*Document, error)

type collectedBundle struct {
	conversations []Conversation
	entries       []Entry
	documents     []Document
	submissions   []Submission
	tasks         []Task
	signals       []Signal
}

// ExportConversation extracts a conversation (full closure or AtSeq slice) into dest without filtering documents.
func (s *Store) ExportConversation(ctx context.Context, convID string, dest *Store, opts ExportOptions) (ExportManifest, error) {
	return s.ExportConversationFiltered(ctx, convID, dest, opts, nil)
}

// ExportConversationFiltered extracts a conversation into dest with optional document transformation/filtering.
func (s *Store) ExportConversationFiltered(
	ctx context.Context,
	convID string,
	dest *Store,
	opts ExportOptions,
	transformDoc DocumentTransformFn,
) (ExportManifest, error) {
	if transformDoc == nil {
		transformDoc = func(doc Document, _ bool) (*Document, error) {
			cp := doc.clone()
			return &cp, nil
		}
	}
	var bundle collectedBundle
	if err := s.Read(ctx, func(r *Read) error {
		b, err := collectBundle(r, convID, opts, transformDoc)
		if err != nil {
			return err
		}
		bundle = b
		return nil
	}); err != nil {
		return ExportManifest{}, err
	}

	var atSeqCopy *int64
	if opts.AtSeq != nil {
		v := *opts.AtSeq
		atSeqCopy = &v
	}
	manifest := ExportManifest{
		RootConversationID:    convID,
		AtSeq:                 atSeqCopy,
		ConversationsExported: len(bundle.conversations),
		EntriesExported:       len(bundle.entries),
		DocumentsExported:     len(bundle.documents),
		TasksExported:         len(bundle.tasks),
		SignalsExported:       len(bundle.signals),
		SubmissionsExported:   len(bundle.submissions),
	}

	if err := dest.Write(ctx, func(tx *Tx) error {
		for _, conv := range bundle.conversations {
			if err := tx.insertConversationSQL(conv); err != nil {
				return err
			}
		}
		for _, entry := range bundle.entries {
			if err := tx.insertEntrySQL(entry); err != nil {
				return err
			}
		}
		for _, doc := range bundle.documents {
			norm, err := normalizeJSON(doc.State, "null")
			if err != nil {
				return err
			}
			if _, err := tx.putDocumentSQL(doc.ScopeKind, doc.ScopeID, doc.DocKind, norm, doc.UpdatedAtMS); err != nil {
				return err
			}
		}
		for _, sub := range bundle.submissions {
			if err := tx.insertSubmissionSQL(sub); err != nil {
				return err
			}
			switch sub.Status {
			case SubmissionPlaced:
				if err := tx.execSP(sqlSetSubmissionStatus, string(SubmissionPlaced), sub.UpdatedAtMS, sub.ID); err != nil {
					return err
				}
			case SubmissionDone, SubmissionUnanswered:
				norm, err := normalizeJSON(sub.Result, "{}")
				if err != nil {
					return err
				}
				if err := tx.execSP(sqlSettleSubmission, string(sub.Status), string(norm), sub.UpdatedAtMS, sub.ID); err != nil {
					return err
				}
			}
		}
		for _, task := range bundle.tasks {
			if err := tx.insertTaskSQL(task); err != nil {
				return err
			}
		}
		for _, sig := range bundle.signals {
			if _, err := tx.insertSignalSQL(sig); err != nil {
				return err
			}
			if sig.Consumed {
				if _, err := tx.consumeFirstSignalSQL(sig.TaskID, sig.SignalName, sig.ConsumedAtMS); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return ExportManifest{}, err
	}
	return manifest, nil
}

type entryKey struct {
	convID string
	seq    int64
}

func collectBundle(r *Read, convID string, opts ExportOptions, transformDoc DocumentTransformFn) (collectedBundle, error) {
	root, err := r.Conversation(convID)
	if err != nil {
		return collectedBundle{}, err
	}
	if opts.AtSeq != nil {
		cut := *opts.AtSeq
		if cut < 0 || cut >= root.NextSeq {
			return collectedBundle{}, NewError(ErrInvalid, fmt.Sprintf("slice sequence %d outside conversation %s (next_seq=%d)", cut, convID, root.NextSeq))
		}
	}

	bc := &bundleCollector{
		r:            r,
		opts:         opts,
		transformDoc: transformDoc,
		convMap:      make(map[string]Conversation),
		entryKeys:    make(map[entryKey]struct{}),
		docKeys:      make(map[docKey]struct{}),
		subMap:       make(map[string]Submission),
		taskMap:      make(map[string]Task),
		signalIDs:    make(map[string]struct{}),
	}
	if err := bc.collectAncestors(root); err != nil {
		return collectedBundle{}, err
	}
	if opts.AtSeq != nil {
		if err := bc.collectSlicedRoot(root, *opts.AtSeq); err != nil {
			return collectedBundle{}, err
		}
	} else {
		if err := bc.collectFullClosure(root); err != nil {
			return collectedBundle{}, err
		}
	}
	return bc.finalize(), nil
}

type bundleCollector struct {
	r            *Read
	opts         ExportOptions
	transformDoc DocumentTransformFn
	convMap      map[string]Conversation
	entryKeys    map[entryKey]struct{}
	entries      []Entry
	docKeys      map[docKey]struct{}
	documents    []Document
	subMap       map[string]Submission
	taskMap      map[string]Task
	signals      []Signal
	signalIDs    map[string]struct{}
}

func (bc *bundleCollector) addEntries(list []Entry) {
	for _, e := range list {
		ek := entryKey{convID: e.ConversationID, seq: e.Seq}
		if _, seen := bc.entryKeys[ek]; !seen {
			bc.entryKeys[ek] = struct{}{}
			bc.entries = append(bc.entries, e)
		}
	}
}

func (bc *bundleCollector) collectScopeDocuments(scope, scopeID string, sliced bool) error {
	docs, err := bc.r.DocumentsByScope(scope, scopeID)
	if err != nil {
		return err
	}
	for _, doc := range docs {
		outDoc, err := bc.transformDoc(doc, sliced)
		if err != nil {
			return err
		}
		if outDoc == nil {
			continue
		}
		dk := docKey{scopeKind: outDoc.ScopeKind, scopeID: outDoc.ScopeID, docKind: outDoc.DocKind}
		if _, seen := bc.docKeys[dk]; !seen {
			bc.docKeys[dk] = struct{}{}
			bc.documents = append(bc.documents, *outDoc)
		}
	}
	return nil
}

func (bc *bundleCollector) collectAncestors(root Conversation) error {
	type ancestorItem struct {
		conv   Conversation
		maxSeq int64
	}
	var chain []ancestorItem
	seen := map[string]struct{}{root.ID: {}}
	cur := root
	limit := root.NextSeq - 1
	if bc.opts.AtSeq != nil {
		limit = *bc.opts.AtSeq
	}
	for cur.ParentID != "" {
		if _, dup := seen[cur.ParentID]; dup {
			return NewError(ErrInvalid, "conversation fork cycle")
		}
		seen[cur.ParentID] = struct{}{}
		if cur.ForkEntrySeq < limit {
			limit = cur.ForkEntrySeq
		}
		parent, err := bc.r.Conversation(cur.ParentID)
		if err != nil {
			return err
		}
		chain = append(chain, ancestorItem{conv: parent, maxSeq: max(min(limit, parent.NextSeq-1), 0)})
		cur = parent
	}

	sliced := bc.opts.AtSeq != nil
	for _, a := range slices.Backward(chain) {
		anc := a.conv
		if a.maxSeq >= 1 {
			ancEntries, err := bc.r.entriesWithin(anc.ID, 1, a.maxSeq)
			if err != nil {
				return err
			}
			bc.addEntries(ancEntries)
		}
		if sliced {
			anc.NextSeq = a.maxSeq + 1
			if a.maxSeq == 0 {
				anc.HeadSeq = 1
			} else if a.maxSeq < anc.HeadSeq {
				anc.HeadSeq = a.maxSeq
			}
		}
		if _, exists := bc.convMap[anc.ID]; !exists {
			bc.convMap[anc.ID] = anc
		}
		if err := bc.collectScopeDocuments(ConversationScope, anc.ID, sliced); err != nil {
			return err
		}
	}
	return nil
}

func (bc *bundleCollector) collectSlicedRoot(root Conversation, cut int64) error {
	slicedRoot := root.clone()
	slicedRoot.NextSeq = cut + 1
	if cut == 0 {
		slicedRoot.HeadSeq = 1
	} else if cut < root.HeadSeq {
		slicedRoot.HeadSeq = cut
	}
	bc.convMap[slicedRoot.ID] = slicedRoot
	if cut >= 1 {
		rootEntries, err := bc.r.entriesWithin(root.ID, 1, cut)
		if err != nil {
			return err
		}
		bc.addEntries(rootEntries)
	}
	return bc.collectScopeDocuments(ConversationScope, root.ID, true)
}

func (bc *bundleCollector) collectFullClosure(root Conversation) error {
	convQueue := []Conversation{root}
	for len(convQueue) > 0 {
		c := convQueue[0]
		convQueue = convQueue[1:]
		if _, exists := bc.convMap[c.ID]; exists {
			continue
		}
		bc.convMap[c.ID] = c

		convEntries, err := bc.r.Entries(c.ID, 1)
		if err != nil {
			return err
		}
		bc.addEntries(convEntries)
		if err := bc.collectScopeDocuments(ConversationScope, c.ID, false); err != nil {
			return err
		}

		subs, err := bc.r.Submissions(c.ID)
		if err != nil {
			return err
		}
		for _, sub := range subs {
			bc.subMap[sub.ID] = sub
		}

		if err := bc.collectConversationTasks(c.ID, &convQueue); err != nil {
			return err
		}
	}
	return nil
}

func (bc *bundleCollector) collectConversationTasks(convID string, convQueue *[]Conversation) error {
	convTasks, err := bc.r.TasksByConversation(convID)
	if err != nil {
		return err
	}
	var taskQueue []Task
	for _, t := range convTasks {
		if _, exists := bc.taskMap[t.ID]; !exists {
			taskQueue = append(taskQueue, t)
		}
	}
	for len(taskQueue) > 0 {
		t := taskQueue[0]
		taskQueue = taskQueue[1:]
		if _, exists := bc.taskMap[t.ID]; exists {
			continue
		}
		children, err := bc.r.Children(t.ID)
		if err != nil {
			return err
		}
		for _, child := range children {
			if _, exists := bc.taskMap[child.ID]; !exists {
				taskQueue = append(taskQueue, child)
			}
		}
		if bc.opts.IncludeChildren {
			ownedConvs, err := bc.r.ConversationsByOwnerTask(t.ID)
			if err != nil {
				return err
			}
			for _, oc := range ownedConvs {
				if _, exists := bc.convMap[oc.ID]; !exists {
					*convQueue = append(*convQueue, oc)
				}
			}
		}
		if err := bc.collectScopeDocuments(TaskScope, t.ID, false); err != nil {
			return err
		}
		sigs, err := bc.r.Signals(t.ID, true)
		if err != nil {
			return err
		}
		for _, sig := range sigs {
			if _, seen := bc.signalIDs[sig.ID]; !seen {
				bc.signalIDs[sig.ID] = struct{}{}
				bc.signals = append(bc.signals, sig)
			}
		}
		bc.taskMap[t.ID] = t
	}
	return nil
}

func (bc *bundleCollector) finalize() collectedBundle {
	conversations := make([]Conversation, 0, len(bc.convMap))
	for _, c := range bc.convMap {
		conversations = append(conversations, c)
	}
	sort.Slice(conversations, func(i, j int) bool {
		if conversations[i].CreatedAtMS != conversations[j].CreatedAtMS {
			return conversations[i].CreatedAtMS < conversations[j].CreatedAtMS
		}
		return conversations[i].ID < conversations[j].ID
	})
	sort.Slice(bc.entries, func(i, j int) bool {
		if bc.entries[i].ConversationID != bc.entries[j].ConversationID {
			return bc.entries[i].ConversationID < bc.entries[j].ConversationID
		}
		return bc.entries[i].Seq < bc.entries[j].Seq
	})
	sort.Slice(bc.documents, func(i, j int) bool {
		if bc.documents[i].ScopeKind != bc.documents[j].ScopeKind {
			return bc.documents[i].ScopeKind < bc.documents[j].ScopeKind
		}
		if bc.documents[i].ScopeID != bc.documents[j].ScopeID {
			return bc.documents[i].ScopeID < bc.documents[j].ScopeID
		}
		return bc.documents[i].DocKind < bc.documents[j].DocKind
	})
	submissions := make([]Submission, 0, len(bc.subMap))
	for _, sub := range bc.subMap {
		submissions = append(submissions, sub)
	}
	sort.Slice(submissions, func(i, j int) bool {
		if submissions[i].CreatedAtMS != submissions[j].CreatedAtMS {
			return submissions[i].CreatedAtMS < submissions[j].CreatedAtMS
		}
		return submissions[i].ID < submissions[j].ID
	})
	tasks := make([]Task, 0, len(bc.taskMap))
	for _, t := range bc.taskMap {
		tasks = append(tasks, t)
	}
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].CreatedAtMS != tasks[j].CreatedAtMS {
			return tasks[i].CreatedAtMS < tasks[j].CreatedAtMS
		}
		return tasks[i].ID < tasks[j].ID
	})
	return collectedBundle{
		conversations: conversations,
		entries:       bc.entries,
		documents:     bc.documents,
		submissions:   submissions,
		tasks:         tasks,
		signals:       bc.signals,
	}
}
