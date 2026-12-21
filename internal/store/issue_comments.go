package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// --- Comments ---

func decodeIssueCommentRow(c sqlitegen.IssueComment) (protocol.IssueComment, error) {
	author, err := db.DecodeJSON[protocol.ActorRef](c.Author)
	if err != nil {
		return protocol.IssueComment{}, errCustom("corrupt issue_comment.author JSON: " + err.Error())
	}
	mentions, err := db.DecodeJSON[[]protocol.ActorRef](c.Mentions)
	if err != nil {
		return protocol.IssueComment{}, errCustom("corrupt issue_comment.mentions JSON: " + err.Error())
	}
	attachments, err := db.DecodeJSON[[]protocol.Attachment](c.Attachments)
	if err != nil {
		return protocol.IssueComment{}, errCustom("corrupt issue_comment.attachments JSON: " + err.Error())
	}
	return protocol.IssueComment{
		Id:          c.ID,
		IssueId:     c.IssueID,
		Author:      author,
		Body:        c.Body,
		Mentions:    mentions,
		Attachments: attachments,
		SendKey:     optStringPtr(c.SendKey),
		CreatedAt:   c.CreatedAt,
		UpdatedAt:   optInt64Ptr(c.UpdatedAt),
	}, nil
}

func decodeIssueCommentRows[T any](rows []T, conv func(T) sqlitegen.IssueComment) ([]protocol.IssueComment, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]protocol.IssueComment, 0, len(rows))
	for _, r := range rows {
		c, err := decodeIssueCommentRow(conv(r))
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *IssueRepo) ListComments(ctx context.Context, issueID string, limit *int, before *int64) ([]protocol.IssueComment, error) {
	exec := s.db.reader()
	hasBefore := before != nil
	var beforeTs int64
	if before != nil {
		beforeTs = *before
	}
	var hasBeforeInt int64
	if hasBefore {
		hasBeforeInt = 1
	}

	var (
		items []protocol.IssueComment
		err   error
	)
	if limit != nil {
		rows, e := sqliteQ(exec).IssueListCommentsLimited(ctx, sqlitegen.IssueListCommentsLimitedParams{
			IssueID:   issueID,
			HasBefore: hasBeforeInt,
			BeforeTs:  beforeTs,
			LimitN:    int64(*limit),
		})
		if e != nil {
			return nil, wrapErr("issue.list_comments", e)
		}
		items, err = decodeIssueCommentRows(rows, func(r sqlitegen.IssueComment) sqlitegen.IssueComment { return r })
		if err != nil {
			return nil, err
		}
		for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
			items[i], items[j] = items[j], items[i]
		}
		return items, nil
	}

	rows, e := sqliteQ(exec).IssueListCommentsAll(ctx, sqlitegen.IssueListCommentsAllParams{
		IssueID:   issueID,
		HasBefore: hasBeforeInt,
		BeforeTs:  beforeTs,
	})
	if e != nil {
		return nil, wrapErr("issue.list_comments", e)
	}
	return decodeIssueCommentRows(rows, func(r sqlitegen.IssueComment) sqlitegen.IssueComment { return r })
}

func (s *IssueRepo) GetComment(ctx context.Context, issueID, commentID string) (*protocol.IssueComment, error) {
	exec := s.db.reader()
	var (
		row sqlitegen.IssueComment
		err error
	)
	row, err = sqliteQ(exec).IssueGetComment(ctx, sqlitegen.IssueGetCommentParams{
		ID:      commentID,
		IssueID: issueID,
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.get_comment", err)
	}
	c, err := decodeIssueCommentRow(row)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *IssueRepo) CreateCommentInTx(ctx context.Context, tx *db.Tx, input NewIssueComment) (protocol.IssueComment, bool, error) {
	var sendKey *string
	if input.SendKey != nil {
		t := strings.TrimSpace(*input.SendKey)
		if t != "" {
			sendKey = &t
		}
	}
	if sendKey != nil {
		var (
			row sqlitegen.IssueComment
			err error
		)
		sk := sql.NullString{String: *sendKey, Valid: true}
		row, err = sqliteQ(tx).IssueGetCommentBySendKey(ctx, sqlitegen.IssueGetCommentBySendKeyParams{
			IssueID: input.IssueID,
			SendKey: sk,
		})
		if err == nil {
			existing, decErr := decodeIssueCommentRow(row)
			if decErr != nil {
				return protocol.IssueComment{}, false, decErr
			}
			return existing, false, nil
		}
		if !db.IsNotFound(err) {
			return protocol.IssueComment{}, false, wrapErr("issue.create_comment.dedup", err)
		}
	}
	mentions := protocol.NonNilSlice(input.Mentions)
	attachments := protocol.NonNilSlice(input.Attachments)
	authorJSON, err := db.EncodeJSON(input.Author)
	if err != nil {
		return protocol.IssueComment{}, false, wrapErr("issue.create_comment.insert", err)
	}
	mentionsJSON, err := db.EncodeJSON(mentions)
	if err != nil {
		return protocol.IssueComment{}, false, wrapErr("issue.create_comment.insert", err)
	}
	attachmentsJSON, err := db.EncodeJSON(attachments)
	if err != nil {
		return protocol.IssueComment{}, false, wrapErr("issue.create_comment.insert", err)
	}
	p := sqlitegen.IssueInsertCommentParams{
		ID:          input.ID,
		IssueID:     input.IssueID,
		Author:      authorJSON,
		Body:        input.Body,
		Mentions:    mentionsJSON,
		Attachments: attachmentsJSON,
		SendKey:     nullString(sendKey),
		CreatedAt:   input.CreatedAt,
	}
	err = sqliteQ(tx).IssueInsertComment(ctx, p)
	if err != nil {
		return protocol.IssueComment{}, false, wrapErr("issue.create_comment.insert", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskBoard, protocol.StampIssues)
	return protocol.IssueComment{
		Id:          input.ID,
		IssueId:     input.IssueID,
		Author:      input.Author,
		Body:        input.Body,
		Mentions:    mentions,
		Attachments: attachments,
		SendKey:     sendKey,
		CreatedAt:   input.CreatedAt,
	}, true, nil
}

func (s *IssueRepo) CreateComment(ctx context.Context, input NewIssueComment) (protocol.IssueComment, bool, error) {
	var (
		comment  protocol.IssueComment
		inserted bool
	)
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		c, ins, err := s.CreateCommentInTx(ctx, tx, input)
		if err != nil {
			return err
		}
		comment = c
		inserted = ins
		return nil
	})
	return comment, inserted, err
}

func (s *IssueRepo) DeleteComment(ctx context.Context, issueID, commentID string) (bool, error) {
	var deleted bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).IssueDeleteComment(ctx, sqlitegen.IssueDeleteCommentParams{
			ID:      commentID,
			IssueID: issueID,
		})
		if err != nil {
			return wrapErr("issue.delete_comment", err)
		}
		if n > 0 {
			deleted = true
			s.db.markTxDirty(tx, protocol.SliceMaskBoard, protocol.StampIssues)
		}
		return nil
	})
	return deleted, err
}

func (s *IssueRepo) DeleteCommentsForIssue(ctx context.Context, issueID string) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).IssueDeleteCommentsForIssue(ctx, issueID)
		if err != nil {
			return wrapErr("issue.delete_comments_for_issue", err)
		}
		n = cnt
		if cnt > 0 {
			s.db.markTxDirty(tx, protocol.SliceMaskBoard, protocol.StampIssues)
		}
		return nil
	})
	return n, err
}

func (s *IssueRepo) CountComments(ctx context.Context, issueID string) (int64, error) {
	exec := s.db.reader()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).IssueCountComments(ctx, issueID)
	return n, wrapErr("issue.count_comments", err)
}

// --- Activities ---

type storedActivityMeta struct {
	SessionId *string `json:"sessionId,omitempty"`
}

func (s *IssueRepo) ListActivities(ctx context.Context, issueID string) ([]protocol.IssueActivityRecord, error) {
	exec := s.db.reader()
	var rows []sqlitegen.IssueListActivitiesRow
	var err error
	rows, err = sqliteQ(exec).IssueListActivities(ctx, issueID)
	if err != nil {
		return nil, wrapErr("issue.list_activities", err)
	}
	var out []protocol.IssueActivityRecord
	for _, r := range rows {
		actor, err := db.DecodeJSON[protocol.ActorRef](r.Actor)
		if err != nil {
			return nil, errCustom("corrupt issue_activity.actor JSON: " + err.Error())
		}
		payload, err := db.DecodeJSON[protocol.IssueActivityPayload](r.Payload)
		if err != nil {
			return nil, errCustom("corrupt issue_activity.payload JSON: " + err.Error())
		}
		meta, _ := db.DecodeJSON[storedActivityMeta](r.Payload)
		out = append(out, protocol.IssueActivityRecord{
			Id:        r.ID,
			IssueId:   r.IssueID,
			Actor:     actor,
			Payload:   payload,
			SessionId: meta.SessionId,
			CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

func (s *IssueRepo) AppendActivities(ctx context.Context, records []protocol.IssueActivityRecord) error {
	if len(records) == 0 {
		return nil
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		for _, rec := range records {
			actorJSON, err := db.EncodeJSON(rec.Actor)
			if err != nil {
				return wrapErr("issue.append_activities", err)
			}
			payloadJSON, err := db.EncodeJSON(rec.Payload)
			if err != nil {
				return wrapErr("issue.append_activities", err)
			}
			if rec.SessionId != nil && strings.TrimSpace(*rec.SessionId) != "" {
				sidJSON, err := json.Marshal(strings.TrimSpace(*rec.SessionId))
				if err != nil {
					return wrapErr("issue.append_activities", err)
				}
				if strings.HasSuffix(payloadJSON, "}") {
					payloadJSON = payloadJSON[:len(payloadJSON)-1] + `,"sessionId":` + string(sidJSON) + "}"
				}
			}
			p := sqlitegen.IssueInsertActivityParams{
				ID:        rec.Id,
				IssueID:   rec.IssueId,
				Kind:      string(rec.Payload.MilestoneKind()),
				Actor:     actorJSON,
				Payload:   payloadJSON,
				CreatedAt: rec.CreatedAt,
			}
			if err := sqliteQ(tx).IssueInsertActivity(ctx, p); err != nil {
				return wrapErr("issue.append_activities", err)
			}
		}
		return nil
	})
}

func (s *IssueRepo) DeleteActivitiesForIssue(ctx context.Context, issueID string) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).IssueDeleteActivitiesForIssue(ctx, issueID)
		if err != nil {
			return wrapErr("issue.delete_activities_for_issue", err)
		}
		n = cnt
		return nil
	})
	return n, err
}
