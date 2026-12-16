package store

import (
	"context"
	"database/sql"
	"math"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// SessionEventBatch pairs a session ID with events to batch-upsert atomically.
type SessionEventBatch struct {
	SessionID string
	Events    []protocol.SessionEvent
}

func applySessionTelemetry(dst *protocol.SessionTelemetry, event *protocol.SessionEvent) bool {
	touched := false
	switch event.Type {
	case protocol.SessionEventTypeLlmRetry:
		dst.LlmRetries++
		touched = true
	case protocol.SessionEventTypeRunError:
		dst.RunErrors++
		touched = true
	}
	if tok := event.Tokens; tok != nil {
		in := max(tok.Input, 0)
		cr := max(tok.CacheRead, 0)
		out := max(tok.Output, 0)
		dst.InputTokens += in
		dst.CacheReadTokens += cr
		dst.OutputTokens += out
		if tok.CacheWrite != nil && *tok.CacheWrite > 0 {
			prev := int64(0)
			if dst.CacheWriteTokens != nil {
				prev = *dst.CacheWriteTokens
			}
			v := prev + *tok.CacheWrite
			dst.CacheWriteTokens = &v
		}
		if tok.Reasoning != nil && *tok.Reasoning > 0 {
			prev := int64(0)
			if dst.ReasoningTokens != nil {
				prev = *dst.ReasoningTokens
			}
			v := prev + *tok.Reasoning
			dst.ReasoningTokens = &v
		}
		if tok.ContextUsed != nil && *tok.ContextUsed > 0 {
			v := *tok.ContextUsed
			dst.ContextUsed = &v
		} else if fb := max(in, cr); fb > 0 {
			v := fb
			dst.ContextUsed = &v
		}
		if tok.ContextWindow != nil && *tok.ContextWindow > 0 {
			v := *tok.ContextWindow
			dst.ContextWindow = &v
		}
		touched = true
	}
	return touched
}

func foldSessionTelemetry(events []protocol.SessionEvent) *protocol.SessionTelemetry {
	var dst protocol.SessionTelemetry
	any := false
	for i := range events {
		if applySessionTelemetry(&dst, &events[i]) {
			any = true
		}
	}
	if !any {
		return nil
	}
	return &dst
}

// AppendTurn checks the durable user event before allocating a sequence or
// preparing a reply. The write transaction serializes senders across clients.
// A nil session and nil error means this send was already accepted.
func (s *SessionService) AppendTurn(ctx context.Context, id, sendKey string, prepare func(*protocol.Session, int64) ([]protocol.SessionEvent, error)) (*protocol.Session, error) {
	session, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (*protocol.Session, error) {
		sess, err := s.GetInTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if sess == nil {
			return nil, errNotFound("session not found")
		}
		q := sqliteQ(tx)
		if sendKey != "" {
			seen, err := q.SessionHasSendKey(ctx, sqlitegen.SessionHasSendKeyParams{SessionID: id, SendKey: sendKey})
			if err != nil {
				return nil, wrapErr("session.has_send_key", err)
			}
			if seen {
				return nil, nil
			}
		}
		seq, err := q.SessionMaxEventSeq(ctx, id)
		if err != nil {
			return nil, wrapErr("session.max_event_seq", err)
		}
		events, err := prepare(sess, seq+1)
		if err != nil {
			return nil, err
		}
		if len(events) == 0 || (events[0].Type != protocol.SessionEventTypeUserMessage && events[0].Type != protocol.SessionEventTypeSubagentReport) {
			return nil, errCustom("session turn requires a user message or subagent report")
		}
		if sendKey != "" {
			events[0].SendKey = &sendKey
		}
		for i, ev := range events {
			ev.Seq = seq + 1 + int64(i)
			payload, err := encodeJSONString(ev)
			if err != nil {
				return nil, wrapErr("session.append_turn.encode", err)
			}
			if err := q.SessionUpsertEvent(ctx, sqlitegen.SessionUpsertEventParams{
				SessionID: id, Seq: ev.Seq, RunID: nullString(ev.Run),
				EventType: sql.NullString{String: string(ev.Type), Valid: true}, Payload: payload,
			}); err != nil {
				return nil, wrapErr("session.append_turn", err)
			}
		}
		return sess, s.PutInTx(ctx, tx, sess, false)
	})
	return session, err
}

func (s *SessionService) UpsertEventsBatch(ctx context.Context, writes []SessionEventBatch) error {
	total := 0
	for _, w := range writes {
		total += len(w.Events)
	}
	if total == 0 {
		return nil
	}

	type eventKey struct {
		sessionID string
		seq       int64
	}
	indexByKey := make(map[eventKey]int, total)
	rows := make([]sqlitegen.SessionUpsertEventParams, 0, total)
	for _, w := range writes {
		for _, ev := range w.Events {
			pStr, err := encodeJSONString(ev)
			if err != nil {
				return wrapErr("session.upsert_events.encode", err)
			}
			key := eventKey{sessionID: w.SessionID, seq: ev.Seq}
			if idx, ok := indexByKey[key]; ok {
				if ev.Run != nil {
					rows[idx].RunID = nullString(ev.Run)
				}
				rows[idx].EventType = sql.NullString{String: string(ev.Type), Valid: true}
				rows[idx].Payload = pStr
			} else {
				indexByKey[key] = len(rows)
				rows = append(rows, sqlitegen.SessionUpsertEventParams{
					SessionID: w.SessionID,
					Seq:       ev.Seq,
					RunID:     nullString(ev.Run),
					EventType: sql.NullString{String: string(ev.Type), Valid: true},
					Payload:   pStr,
				})
			}
		}
	}

	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		q := sqliteQ(tx)
		for _, r := range rows {
			if err := q.SessionUpsertEvent(ctx, r); err != nil {
				return struct{}{}, wrapErr("session.upsert_events", err)
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		return err
	}
	s.db.notifyDirty(protocol.SliceMaskSessions)
	if telDirty := telemetryDirtySessionIDs(writes); len(telDirty) > 0 {
		s.telemetryCache.invalidateMany(telDirty)
	}
	return nil
}

func (s *SessionService) DeleteEvents(ctx context.Context, sessionID string) error {
	if err := sqliteQ(s.db.writer()).SessionDeleteEvents(ctx, sessionID); err != nil {
		return wrapErr("session.delete_events", err)
	}
	s.telemetryCache.invalidate(sessionID)
	return nil
}

func (s *SessionService) MaxEventSeq(ctx context.Context, sessionID string) (int64, error) {
	maxSeq, err := sqliteQ(s.db.reader()).SessionMaxEventSeq(ctx, sessionID)
	if err != nil {
		return 0, wrapErr("session.max_event_seq", err)
	}
	return maxSeq, nil
}

func decodeSessionEventPayloads(payloads []string) ([]protocol.SessionEvent, error) {
	if len(payloads) == 0 {
		return nil, nil
	}
	out := make([]protocol.SessionEvent, 0, len(payloads))
	for _, raw := range payloads {
		ev, err := db.DecodeJSON[protocol.SessionEvent](raw)
		if err != nil {
			return nil, errCustom("corrupt session_event.payload JSON: " + err.Error())
		}
		out = append(out, ev)
	}
	return out, nil
}

func (s *SessionService) listEventsDesc(ctx context.Context, sessionID, runID string, beforeSeq *int64, limit int) ([]protocol.SessionEvent, error) {
	if limit <= 0 {
		return nil, nil
	}
	q := sqliteQ(s.db.reader())
	lim := int64(limit)
	var (
		payloads []string
		err      error
	)
	switch {
	case runID != "" && beforeSeq != nil:
		payloads, err = q.SessionListEventsBeforeByRun(ctx, sqlitegen.SessionListEventsBeforeByRunParams{
			SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Seq: *beforeSeq, Limit: lim,
		})
	case runID != "":
		payloads, err = q.SessionListEventsTailByRun(ctx, sqlitegen.SessionListEventsTailByRunParams{
			SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Limit: lim,
		})
	case beforeSeq != nil:
		payloads, err = q.SessionListEventsBefore(ctx, sqlitegen.SessionListEventsBeforeParams{
			SessionID: sessionID, Seq: *beforeSeq, Limit: lim,
		})
	default:
		payloads, err = q.SessionListEventsTail(ctx, sqlitegen.SessionListEventsTailParams{SessionID: sessionID, Limit: lim})
	}
	if err != nil {
		return nil, wrapErr("session.list_events_desc", err)
	}
	events, err := decodeSessionEventPayloads(payloads)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events, nil
}

func (s *SessionService) ListEventsTail(ctx context.Context, sessionID, runID string, limit int) ([]protocol.SessionEvent, error) {
	return s.listEventsDesc(ctx, sessionID, runID, nil, limit)
}

func (s *SessionService) ListEventsBefore(ctx context.Context, sessionID, runID string, beforeSeq int64, limit int) ([]protocol.SessionEvent, error) {
	return s.listEventsDesc(ctx, sessionID, runID, &beforeSeq, limit)
}

func (s *SessionService) ListEventsAfter(ctx context.Context, sessionID, runID string, afterSeq int64, limit int) ([]protocol.SessionEvent, error) {
	if limit <= 0 {
		return nil, nil
	}
	q := sqliteQ(s.db.reader())
	lim := int64(limit)
	var (
		payloads []string
		err      error
	)
	if runID != "" {
		payloads, err = q.SessionListEventsAfterByRun(ctx, sqlitegen.SessionListEventsAfterByRunParams{
			SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Seq: afterSeq, Limit: lim,
		})
	} else {
		payloads, err = q.SessionListEventsAfter(ctx, sqlitegen.SessionListEventsAfterParams{
			SessionID: sessionID, Seq: afterSeq, Limit: lim,
		})
	}
	if err != nil {
		return nil, wrapErr("session.list_events_after", err)
	}
	return decodeSessionEventPayloads(payloads)
}

// ListEventsRecentRuns returns all events covering the most recent recentRuns distinct non-empty turns
// (optionally strictly before beforeSeq), bounded by maxEvents, together with whether earlier events exist.
func (s *SessionService) ListEventsRecentRuns(ctx context.Context, sessionID string, beforeSeq *int64, recentRuns, maxEvents int) ([]protocol.SessionEvent, bool, error) {
	q := sqliteQ(s.db.reader())
	runCap := min(max(recentRuns, 1), 50)
	eventCap := min(max(maxEvents, 1), 2000)

	var spanMins []int64
	if beforeSeq != nil {
		rows, err := q.SessionListRecentRunSpansBefore(ctx, sqlitegen.SessionListRecentRunSpansBeforeParams{
			SessionID: sessionID, Seq: *beforeSeq, Limit: int64(runCap + 1),
		})
		if err != nil {
			return nil, false, wrapErr("session.list_events_recent_runs.runs", err)
		}
		for _, r := range rows {
			spanMins = append(spanMins, r.MinSeq)
		}
	} else {
		rows, err := q.SessionListRecentRunSpans(ctx, sqlitegen.SessionListRecentRunSpansParams{
			SessionID: sessionID, Limit: int64(runCap + 1),
		})
		if err != nil {
			return nil, false, wrapErr("session.list_events_recent_runs.runs", err)
		}
		for _, r := range rows {
			spanMins = append(spanMins, r.MinSeq)
		}
	}

	if len(spanMins) == 0 {
		fallback, err := s.listEventsDesc(ctx, sessionID, "", beforeSeq, eventCap+1)
		if err != nil {
			return nil, false, err
		}
		hasMore := len(fallback) > eventCap
		if hasMore {
			fallback = fallback[len(fallback)-eventCap:]
		}
		return fallback, hasMore, nil
	}

	hasOlderRuns := len(spanMins) > runCap
	selected := min(len(spanMins), runCap)
	minSeq := int64(math.MaxInt64)
	for i := range selected {
		if spanMins[i] < minSeq {
			minSeq = spanMins[i]
		}
	}

	var (
		payloads []string
		err      error
	)
	if beforeSeq != nil {
		payloads, err = q.SessionListEventsRangeDesc(ctx, sqlitegen.SessionListEventsRangeDescParams{
			SessionID: sessionID, Seq: minSeq, Seq_2: *beforeSeq, Limit: int64(eventCap + 1),
		})
	} else {
		payloads, err = q.SessionListEventsFromSeqDesc(ctx, sqlitegen.SessionListEventsFromSeqDescParams{
			SessionID: sessionID, Seq: minSeq, Limit: int64(eventCap + 1),
		})
	}
	if err != nil {
		return nil, false, wrapErr("session.list_events_recent_runs.events", err)
	}
	events, err := decodeSessionEventPayloads(payloads)
	if err != nil {
		return nil, false, err
	}
	hitCap := len(events) > eventCap
	if hitCap {
		events = events[:eventCap]
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}

	hasMore := hasOlderRuns || hitCap
	if !hasMore && len(events) > 0 {
		_, olderErr := q.SessionHasOlderEvent(ctx, sqlitegen.SessionHasOlderEventParams{
			SessionID: sessionID, Seq: events[0].Seq,
		})
		if olderErr == nil {
			hasMore = true
		} else if !db.IsNotFound(olderErr) {
			return nil, false, wrapErr("session.list_events_recent_runs.older", olderErr)
		}
	}
	return events, hasMore, nil
}

func (s *SessionService) TelemetryForSession(ctx context.Context, sessionID string) (*protocol.SessionTelemetry, error) {
	s.telemetryCache.mu.Lock()
	if hit, ok := s.telemetryCache.entries.Get(sessionID); ok {
		s.telemetryCache.mu.Unlock()
		if hit == nil {
			return nil, nil
		}
		cp := *hit
		return &cp, nil
	}
	readGen := s.telemetryCache.generation
	s.telemetryCache.mu.Unlock()

	payloads, err := sqliteQ(s.db.reader()).SessionListTelemetryEvents(ctx, sessionID)
	if err != nil {
		return nil, wrapErr("session.telemetry_for_session", err)
	}
	events, err := decodeSessionEventPayloads(payloads)
	if err != nil {
		return nil, err
	}
	folded := foldSessionTelemetry(events)

	s.telemetryCache.mu.Lock()
	if s.telemetryCache.generation == readGen {
		var stored *protocol.SessionTelemetry
		if folded != nil {
			cp := *folded
			stored = &cp
		}
		s.telemetryCache.entries.Insert(sessionID, stored)
	}
	s.telemetryCache.mu.Unlock()
	return folded, nil
}

func (s *SessionService) TelemetryBySessionFor(ctx context.Context, sessionIDs []string) (map[string]protocol.SessionTelemetry, error) {
	out := make(map[string]protocol.SessionTelemetry)
	if len(sessionIDs) == 0 {
		return out, nil
	}
	var missing []string
	s.telemetryCache.mu.Lock()
	for _, id := range sessionIDs {
		if hit, ok := s.telemetryCache.entries.Get(id); ok {
			if hit != nil {
				out[id] = *hit
			}
		} else {
			missing = append(missing, id)
		}
	}
	readGen := s.telemetryCache.generation
	s.telemetryCache.mu.Unlock()

	if len(missing) == 0 {
		return out, nil
	}

	q := sqliteQ(s.db.reader())
	fetched := make(map[string]*protocol.SessionTelemetry)
	for start := 0; start < len(missing); start += MaxSQLBindParams {
		chunk := missing[start:min(start+MaxSQLBindParams, len(missing))]
		rows, err := q.SessionListTelemetryEventsForSessions(ctx, chunk)
		if err != nil {
			return nil, wrapErr("session.telemetry_by_session", err)
		}
		for _, r := range rows {
			ev, err := db.DecodeJSON[protocol.SessionEvent](r.Payload)
			if err != nil {
				return nil, errCustom("corrupt session_event.payload JSON: " + err.Error())
			}
			if acc, ok := fetched[r.SessionID]; ok {
				applySessionTelemetry(acc, &ev)
			} else {
				var cand protocol.SessionTelemetry
				if applySessionTelemetry(&cand, &ev) {
					fetched[r.SessionID] = &cand
				}
			}
		}
	}

	s.telemetryCache.mu.Lock()
	if s.telemetryCache.generation == readGen {
		for _, id := range missing {
			if tel, ok := fetched[id]; ok {
				cp := *tel
				s.telemetryCache.entries.Insert(id, &cp)
			} else {
				s.telemetryCache.entries.Insert(id, nil)
			}
		}
	}
	s.telemetryCache.mu.Unlock()

	for sid, tel := range fetched {
		out[sid] = *tel
	}
	return out, nil
}

func (s *SessionService) TelemetryBySession(ctx context.Context) (map[string]protocol.SessionTelemetry, error) {
	activeIDs, err := sqliteQ(s.db.reader()).SessionListActiveIDs(ctx)
	if err != nil {
		return nil, wrapErr("session.telemetry_by_session.ids", err)
	}
	return s.TelemetryBySessionFor(ctx, activeIDs)
}

func deleteEventsBySeqsChunked(ctx context.Context, tx *db.Tx, sid string, seqs []int64, errOp string) (int64, error) {
	q := sqliteQ(tx)
	var total int64
	for start := 0; start < len(seqs); start += defaultInChunkSize {
		chunk := seqs[start:min(start+defaultInChunkSize, len(seqs))]
		n, err := q.SessionDeleteEventsBySeqs(ctx, sqlitegen.SessionDeleteEventsBySeqsParams{
			SessionID: sid, Seqs: chunk,
		})
		if err != nil {
			return total, wrapErr(errOp, err)
		}
		total += n
	}
	return total, nil
}

func (s *SessionService) PruneDepartedEventsBatch(ctx context.Context, beforeMs, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	type pruneRes struct {
		deleted  int64
		sessions []string
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (pruneRes, error) {
		q := sqliteQ(tx)
		departed, err := q.SessionListDepartedHiredAt(ctx)
		if err != nil {
			return pruneRes{}, wrapErr("session.prune_departed.select", err)
		}
		if len(departed) == 0 {
			return pruneRes{}, nil
		}
		depIDs := make([]string, len(departed))
		for i, d := range departed {
			depIDs[i] = d.ID
		}
		latestEnded, err := latestRunEndedBySession(ctx, tx, depIDs)
		if err != nil {
			return pruneRes{}, err
		}
		var expiredIDs []string
		for _, d := range departed {
			ts := d.HiredAt
			if end, ok := latestEnded[d.ID]; ok {
				ts = end
			}
			if ts < beforeMs {
				expiredIDs = append(expiredIDs, d.ID)
			}
		}
		if len(expiredIDs) == 0 {
			return pruneRes{}, nil
		}

		remaining := limit
		bySession := make(map[string][]int64)
		chunkSize := MaxSQLBindParams - 1
		for start := 0; start < len(expiredIDs) && remaining > 0; start += chunkSize {
			chunk := expiredIDs[start:min(start+chunkSize, len(expiredIDs))]
			rows, err := q.SessionListEventKeysForSessions(ctx, sqlitegen.SessionListEventKeysForSessionsParams{
				SessionIds: chunk, Limit: remaining,
			})
			if err != nil {
				return pruneRes{}, wrapErr("session.prune_departed.events", err)
			}
			for _, r := range rows {
				bySession[r.SessionID] = append(bySession[r.SessionID], r.Seq)
				remaining--
			}
		}
		if len(bySession) == 0 {
			return pruneRes{}, nil
		}
		var total int64
		var prunedSessions []string
		for sid, seqs := range bySession {
			sidDel, err := deleteEventsBySeqsChunked(ctx, tx, sid, seqs, "session.prune_departed.delete")
			if err != nil {
				return pruneRes{}, err
			}
			if sidDel > 0 {
				total += sidDel
				prunedSessions = append(prunedSessions, sid)
			}
		}
		return pruneRes{deleted: total, sessions: prunedSessions}, nil
	})
	if err != nil {
		return 0, err
	}
	s.telemetryCache.invalidateMany(res.sessions)
	return res.deleted, nil
}

func (s *SessionService) PruneExcessActiveEventsBatch(ctx context.Context, keepPerSession, limit int64) (int64, error) {
	if keepPerSession < 0 || limit <= 0 {
		return 0, nil
	}
	type pruneRes struct {
		deleted  int64
		sessions []string
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (pruneRes, error) {
		bySession := make(map[string][]int64)
		rows, err := sqliteQ(tx).SessionListExcessEventKeys(ctx, sqlitegen.SessionListExcessEventKeysParams{
			KeepPerSession: keepPerSession, BatchLimit: limit,
		})
		if err != nil {
			return pruneRes{}, wrapErr("session.prune_excess.select", err)
		}
		for _, r := range rows {
			bySession[r.SessionID] = append(bySession[r.SessionID], r.Seq)
		}
		var total int64
		var prunedSessions []string
		for sid, seqs := range bySession {
			n, err := deleteEventsBySeqsChunked(ctx, tx, sid, seqs, "session.prune_excess.delete")
			if err != nil {
				return pruneRes{}, err
			}
			total += n
			prunedSessions = append(prunedSessions, sid)
		}
		return pruneRes{deleted: total, sessions: prunedSessions}, nil
	})
	if err != nil {
		return 0, err
	}
	s.telemetryCache.invalidateMany(res.sessions)
	return res.deleted, nil
}
