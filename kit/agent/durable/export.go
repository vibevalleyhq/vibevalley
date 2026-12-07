package durable

import (
	"context"
	"fmt"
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
			if err := tx.write.InsertConversation(tx.ctx, conv); err != nil {
				return err
			}
		}
		for _, entry := range bundle.entries {
			if err := tx.write.InsertEntry(tx.ctx, entry); err != nil {
				return err
			}
		}
		for _, doc := range bundle.documents {
			if _, err := tx.write.PutDocument(tx.ctx, doc.ScopeKind, doc.ScopeID, doc.DocKind, doc.State, doc.UpdatedAtMS); err != nil {
				return err
			}
		}
		for _, sub := range bundle.submissions {
			if err := tx.write.InsertSubmission(tx.ctx, sub); err != nil {
				return err
			}
			switch sub.Status {
			case SubmissionQueued:
			case SubmissionPlaced:
				if err := tx.write.SetSubmissionStatus(tx.ctx, sub.ID, SubmissionPlaced, sub.UpdatedAtMS); err != nil {
					return err
				}
			case SubmissionDone, SubmissionUnanswered:
				if err := tx.write.SettleSubmission(tx.ctx, sub.ID, sub.Status, sub.Result, sub.UpdatedAtMS); err != nil {
					return err
				}
			}
		}
		for _, task := range bundle.tasks {
			if err := tx.write.InsertTask(tx.ctx, task); err != nil {
				return err
			}
		}
		for _, sig := range bundle.signals {
			if _, err := tx.write.InsertSignal(tx.ctx, sig); err != nil {
				return err
			}
			if sig.Consumed {
				if _, err := tx.write.ConsumeFirstSignal(tx.ctx, sig.TaskID, sig.SignalName, sig.ConsumedAtMS); err != nil {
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

// ExportConversationJSONLFiltered exports a conversation directly into a JSONL directory.
func (s *Store) ExportConversationJSONLFiltered(
	ctx context.Context,
	convID string,
	destDir string,
	opts ExportOptions,
	transformDoc DocumentTransformFn,
) (ExportManifest, error) {
	dest, err := OpenJSONLStore(destDir, JsonlOptions{Fsync: opts.Fsync, ReadOnly: false})
	if err != nil {
		return ExportManifest{}, err
	}
	manifest, err := s.ExportConversationFiltered(ctx, convID, dest, opts, transformDoc)
	closeErr := dest.Close(ctx)
	if err != nil {
		return ExportManifest{}, err
	}
	if closeErr != nil {
		return ExportManifest{}, closeErr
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

	convMap := make(map[string]Conversation)
	entryKeys := make(map[entryKey]struct{})
	var entries []Entry
	docKeys := make(map[docKey]struct{})
	var documents []Document
	subMap := make(map[string]Submission)
	taskMap := make(map[string]Task)
	var signals []Signal
	signalIDs := make(map[string]struct{})

	// 1. Collect ancestor lineage first so VisibleEntries works identically in destination.
	type ancestorItem struct {
		conv   Conversation
		maxSeq int64
	}
	var ancestorChain []ancestorItem
	seenAncestors := map[string]struct{}{root.ID: {}}
	cur := root
	limit := root.NextSeq - 1
	if opts.AtSeq != nil {
		limit = *opts.AtSeq
	}
	for cur.ParentID != "" {
		if _, dup := seenAncestors[cur.ParentID]; dup {
			return collectedBundle{}, NewError(ErrInvalid, "conversation fork cycle")
		}
		seenAncestors[cur.ParentID] = struct{}{}
		if cur.ForkEntrySeq < limit {
			limit = cur.ForkEntrySeq
		}
		parent, err := r.Conversation(cur.ParentID)
		if err != nil {
			return collectedBundle{}, err
		}
		cappedMax := parent.NextSeq - 1
		if limit < cappedMax {
			cappedMax = limit
		}
		if cappedMax < 0 {
			cappedMax = 0
		}
		ancestorChain = append(ancestorChain, ancestorItem{conv: parent, maxSeq: cappedMax})
		cur = parent
	}
	sliced := opts.AtSeq != nil
	for i := len(ancestorChain) - 1; i >= 0; i-- {
		anc := ancestorChain[i].conv
		maxSeq := ancestorChain[i].maxSeq
		var ancEntries []Entry
		if maxSeq >= 1 {
			ancEntries, err = r.ops.EntriesWithin(r.ctx, anc.ID, 1, maxSeq)
			if err != nil {
				return collectedBundle{}, err
			}
		}
		if sliced {
			anc.NextSeq = maxSeq + 1
			if maxSeq == 0 {
				anc.HeadSeq = 1
			} else if maxSeq < anc.HeadSeq {
				anc.HeadSeq = maxSeq
			}
		}
		if _, exists := convMap[anc.ID]; !exists {
			convMap[anc.ID] = anc
		}
		for _, e := range ancEntries {
			ek := entryKey{convID: e.ConversationID, seq: e.Seq}
			if _, seen := entryKeys[ek]; !seen {
				entryKeys[ek] = struct{}{}
				entries = append(entries, e)
			}
		}
		ancDocs, err := r.DocumentsByScope(ConversationScope, anc.ID)
		if err != nil {
			return collectedBundle{}, err
		}
		for _, doc := range ancDocs {
			outDoc, err := transformDoc(doc, sliced)
			if err != nil {
				return collectedBundle{}, err
			}
			if outDoc == nil {
				continue
			}
			dk := docKey{scopeKind: outDoc.ScopeKind, scopeID: outDoc.ScopeID, docKind: outDoc.DocKind}
			if _, seen := docKeys[dk]; !seen {
				docKeys[dk] = struct{}{}
				documents = append(documents, *outDoc)
			}
		}
	}

	// 2. Sliced export vs full closure export.
	if opts.AtSeq != nil {
		cut := *opts.AtSeq
		slicedRoot := root.clone()
		slicedRoot.NextSeq = cut + 1
		if cut == 0 {
			slicedRoot.HeadSeq = 1
		} else if cut < root.HeadSeq {
			slicedRoot.HeadSeq = cut
		}
		convMap[slicedRoot.ID] = slicedRoot
		if cut >= 1 {
			rootEntries, err := r.ops.EntriesWithin(r.ctx, root.ID, 1, cut)
			if err != nil {
				return collectedBundle{}, err
			}
			for _, e := range rootEntries {
				ek := entryKey{convID: e.ConversationID, seq: e.Seq}
				if _, seen := entryKeys[ek]; !seen {
					entryKeys[ek] = struct{}{}
					entries = append(entries, e)
				}
			}
		}
		rootDocs, err := r.DocumentsByScope(ConversationScope, root.ID)
		if err != nil {
			return collectedBundle{}, err
		}
		for _, doc := range rootDocs {
			outDoc, err := transformDoc(doc, true)
			if err != nil {
				return collectedBundle{}, err
			}
			if outDoc == nil {
				continue
			}
			dk := docKey{scopeKind: outDoc.ScopeKind, scopeID: outDoc.ScopeID, docKind: outDoc.DocKind}
			if _, seen := docKeys[dk]; !seen {
				docKeys[dk] = struct{}{}
				documents = append(documents, *outDoc)
			}
		}
	} else {
		convQueue := []Conversation{root}
		for len(convQueue) > 0 {
			c := convQueue[0]
			convQueue = convQueue[1:]
			if _, exists := convMap[c.ID]; exists {
				continue
			}
			convMap[c.ID] = c

			convEntries, err := r.Entries(c.ID, 1)
			if err != nil {
				return collectedBundle{}, err
			}
			for _, e := range convEntries {
				ek := entryKey{convID: e.ConversationID, seq: e.Seq}
				if _, seen := entryKeys[ek]; !seen {
					entryKeys[ek] = struct{}{}
					entries = append(entries, e)
				}
			}

			convDocs, err := r.DocumentsByScope(ConversationScope, c.ID)
			if err != nil {
				return collectedBundle{}, err
			}
			for _, doc := range convDocs {
				outDoc, err := transformDoc(doc, false)
				if err != nil {
					return collectedBundle{}, err
				}
				if outDoc == nil {
					continue
				}
				dk := docKey{scopeKind: outDoc.ScopeKind, scopeID: outDoc.ScopeID, docKind: outDoc.DocKind}
				if _, seen := docKeys[dk]; !seen {
					docKeys[dk] = struct{}{}
					documents = append(documents, *outDoc)
				}
			}

			subs, err := r.Submissions(c.ID)
			if err != nil {
				return collectedBundle{}, err
			}
			for _, sub := range subs {
				subMap[sub.ID] = sub
			}

			convTasks, err := r.TasksByConversation(c.ID)
			if err != nil {
				return collectedBundle{}, err
			}
			var taskQueue []Task
			for _, t := range convTasks {
				if _, exists := taskMap[t.ID]; !exists {
					taskQueue = append(taskQueue, t)
				}
			}
			for len(taskQueue) > 0 {
				t := taskQueue[0]
				taskQueue = taskQueue[1:]
				if _, exists := taskMap[t.ID]; exists {
					continue
				}
				children, err := r.Children(t.ID)
				if err != nil {
					return collectedBundle{}, err
				}
				for _, child := range children {
					if _, exists := taskMap[child.ID]; !exists {
						taskQueue = append(taskQueue, child)
					}
				}
				if opts.IncludeChildren {
					ownedConvs, err := r.ConversationsByOwnerTask(t.ID)
					if err != nil {
						return collectedBundle{}, err
					}
					for _, oc := range ownedConvs {
						if _, exists := convMap[oc.ID]; !exists {
							convQueue = append(convQueue, oc)
						}
					}
				}
				taskDocs, err := r.DocumentsByScope(TaskScope, t.ID)
				if err != nil {
					return collectedBundle{}, err
				}
				for _, doc := range taskDocs {
					outDoc, err := transformDoc(doc, false)
					if err != nil {
						return collectedBundle{}, err
					}
					if outDoc == nil {
						continue
					}
					dk := docKey{scopeKind: outDoc.ScopeKind, scopeID: outDoc.ScopeID, docKind: outDoc.DocKind}
					if _, seen := docKeys[dk]; !seen {
						docKeys[dk] = struct{}{}
						documents = append(documents, *outDoc)
					}
				}
				sigs, err := r.Signals(t.ID, true)
				if err != nil {
					return collectedBundle{}, err
				}
				for _, sig := range sigs {
					if _, seen := signalIDs[sig.ID]; !seen {
						signalIDs[sig.ID] = struct{}{}
						signals = append(signals, sig)
					}
				}
				taskMap[t.ID] = t
			}
		}
	}

	conversations := make([]Conversation, 0, len(convMap))
	for _, c := range convMap {
		conversations = append(conversations, c)
	}
	sort.Slice(conversations, func(i, j int) bool {
		if conversations[i].CreatedAtMS != conversations[j].CreatedAtMS {
			return conversations[i].CreatedAtMS < conversations[j].CreatedAtMS
		}
		return conversations[i].ID < conversations[j].ID
	})

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].ConversationID != entries[j].ConversationID {
			return entries[i].ConversationID < entries[j].ConversationID
		}
		return entries[i].Seq < entries[j].Seq
	})

	sort.Slice(documents, func(i, j int) bool {
		if documents[i].ScopeKind != documents[j].ScopeKind {
			return documents[i].ScopeKind < documents[j].ScopeKind
		}
		if documents[i].ScopeID != documents[j].ScopeID {
			return documents[i].ScopeID < documents[j].ScopeID
		}
		return documents[i].DocKind < documents[j].DocKind
	})

	submissions := make([]Submission, 0, len(subMap))
	for _, sub := range subMap {
		submissions = append(submissions, sub)
	}
	sort.Slice(submissions, func(i, j int) bool {
		if submissions[i].CreatedAtMS != submissions[j].CreatedAtMS {
			return submissions[i].CreatedAtMS < submissions[j].CreatedAtMS
		}
		return submissions[i].ID < submissions[j].ID
	})

	tasks := make([]Task, 0, len(taskMap))
	for _, t := range taskMap {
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
		entries:       entries,
		documents:     documents,
		submissions:   submissions,
		tasks:         tasks,
		signals:       signals,
	}, nil
}
