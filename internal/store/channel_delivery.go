package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func decodeDeliveryRow(r sqlitegen.SessionInbox) (DeliveryRow, error) {
	participant, ok := protocol.ParticipantFromParts(r.RecipientKind, r.RecipientID)
	if !ok {
		return DeliveryRow{}, errCustom(fmt.Sprintf("corrupt session_inbox recipient %q:%q", r.RecipientKind, r.RecipientID))
	}
	var dStatus DeliveryStatus
	switch r.Status {
	case "pending", "claimed":
		dStatus = DeliveryStatusPending
	case "done":
		dStatus = DeliveryStatusDelivered
	case "withdrawn":
		dStatus = DeliveryStatusWithdrawn
	case "failed":
		dStatus = DeliveryStatusFailed
	default:
		return DeliveryRow{}, errCustom(fmt.Sprintf("corrupt session_inbox.status %q", r.Status))
	}
	var settledAt *int64
	if r.Status != "pending" && r.Status != "claimed" {
		u := r.UpdatedAt
		settledAt = &u
	}
	return DeliveryRow{
		ID:        r.ID,
		MessageID: r.SourceMessageID.String,
		ChannelID: r.ChannelID.String,
		Recipient: participant,
		Reason:    r.Reason.String,
		Wakes:     r.Wakes,
		HeldBy:    optStringPtr(r.HeldBy),
		Status:    dStatus,
		CreatedAt: r.CreatedAt,
		SettledAt: settledAt,
	}, nil
}

func decodeDeliveryRows[T any](rows []T, conv func(T) sqlitegen.SessionInbox) ([]DeliveryRow, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]DeliveryRow, 0, len(rows))
	for _, r := range rows {
		d, err := decodeDeliveryRow(conv(r))
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *ChannelService) InsertDeliveryInTx(ctx context.Context, tx *db.Tx, d NewDelivery) (int64, error) {
	key := fmt.Sprintf("ch:%s:%s:%s", d.MessageID, d.Recipient.KindStr(), d.Recipient.RawId())
	p := sqlitegen.ChannelInsertDeliveryParams{
		RecipientKind:   d.Recipient.KindStr(),
		RecipientID:     d.Recipient.RawId(),
		IdempotencyKey:  key,
		ChannelID:       sql.NullString{String: d.ChannelID, Valid: true},
		SourceMessageID: sql.NullString{String: d.MessageID, Valid: true},
		Reason:          sql.NullString{String: d.Reason, Valid: true},
		Wakes:           d.Wakes,
		HeldBy:          nullString(d.HeldBy),
		CreatedAt:       d.At,
		UpdatedAt:       d.At,
	}
	var (
		id  int64
		err error
	)
	if isPostgres(tx) {
		id, err = pgChannelInsertDelivery(ctx, tx, p)
	} else {
		id, err = sqliteQ(tx).ChannelInsertDelivery(ctx, p)
	}
	if err != nil {
		return 0, wrapErr("channel.insert_delivery", err)
	}
	return id, nil
}

func (s *ChannelService) PendingDeliveriesAll(ctx context.Context) ([]DeliveryRow, error) {
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListPendingDeliveriesAll(ctx, exec)
	}
	rows, err := sqliteQ(exec).ChannelListPendingDeliveriesAll(ctx)
	if err != nil {
		return nil, wrapErr("channel.pending_deliveries_all", err)
	}
	return decodeDeliveryRows(rows, func(r sqlitegen.SessionInbox) sqlitegen.SessionInbox { return r })
}

func (s *ChannelService) PendingDeliveriesForRecipient(ctx context.Context, recipient protocol.ParticipantId, maxID int64) ([]DeliveryRow, error) {
	exec := s.db.reader()
	p := sqlitegen.ChannelListPendingDeliveriesForRecipientParams{
		RecipientKind: recipient.KindStr(),
		RecipientID:   recipient.RawId(),
		ID:            maxID,
	}
	if isPostgres(exec) {
		return pgChannelListPendingDeliveriesForRecipient(ctx, exec, p)
	}
	rows, err := sqliteQ(exec).ChannelListPendingDeliveriesForRecipient(ctx, p)
	if err != nil {
		return nil, wrapErr("channel.pending_deliveries_for_recipient", err)
	}
	return decodeDeliveryRows(rows, func(r sqlitegen.SessionInbox) sqlitegen.SessionInbox { return r })
}

func (s *ChannelService) DeliveryIsPending(ctx context.Context, id int64) (bool, error) {
	exec := s.db.reader()
	var err error
	if isPostgres(exec) {
		err = pgChannelDeliveryIsPending(ctx, exec, id)
	} else {
		_, err = sqliteQ(exec).ChannelDeliveryIsPending(ctx, id)
	}
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("channel.delivery_is_pending", err)
	}
	return true, nil
}

func (s *ChannelService) PendingDeliveriesForMessage(ctx context.Context, messageID string) (int64, error) {
	exec := s.db.reader()
	arg := sql.NullString{String: messageID, Valid: true}
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgChannelCountPendingDeliveriesForMessage(ctx, exec, arg)
	} else {
		n, err = sqliteQ(exec).ChannelCountPendingDeliveriesForMessage(ctx, arg)
	}
	return n, wrapErr("channel.pending_deliveries_for_message", err)
}

func (s *ChannelService) WithdrawDeliveriesForMessageInTx(ctx context.Context, tx *db.Tx, messageID string, at int64) error {
	p := sqlitegen.ChannelWithdrawDeliveriesForMessageParams{
		UpdatedAt:       at,
		SourceMessageID: sql.NullString{String: messageID, Valid: true},
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelWithdrawDeliveriesForMessage(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelWithdrawDeliveriesForMessage(ctx, p)
	}
	return wrapErr("channel.withdraw_deliveries_for_message", err)
}

func (s *ChannelService) WithdrawDeliveriesForRecipientInTx(ctx context.Context, tx *db.Tx, recipient protocol.ParticipantId, at int64) error {
	p := sqlitegen.ChannelWithdrawDeliveriesForRecipientParams{
		UpdatedAt:     at,
		RecipientKind: recipient.KindStr(),
		RecipientID:   recipient.RawId(),
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelWithdrawDeliveriesForRecipient(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelWithdrawDeliveriesForRecipient(ctx, p)
	}
	return wrapErr("channel.withdraw_deliveries_for_recipient", err)
}

// SettleDelivery atomically settles a pending delivery and advances the monotonic read_number cursor
// for non-human deliveries (skipping synthetic pre-hire session:issue:<id> pool slots).
func (s *ChannelService) SettleDelivery(ctx context.Context, id int64, status DeliveryStatus, at int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		var (
			raw sqlitegen.SessionInbox
			err error
		)
		if isPostgres(tx) {
			raw, err = pgChannelGetDeliveryByID(ctx, tx, id)
		} else {
			raw, err = sqliteQ(tx).ChannelGetDeliveryByID(ctx, id)
		}
		if db.IsNotFound(err) {
			return struct{}{}, nil
		}
		if err != nil {
			return struct{}{}, wrapErr("channel.settle_delivery.select", err)
		}
		deliv, err := decodeDeliveryRow(raw)
		if err != nil {
			return struct{}{}, err
		}
		dbStatus := string(status)
		if status == DeliveryStatusDelivered {
			dbStatus = "done"
		}
		settleParams := sqlitegen.ChannelSettlePendingDeliveryParams{
			Status:    dbStatus,
			UpdatedAt: at,
			ID:        id,
		}
		var affected int64
		if isPostgres(tx) {
			affected, err = pgChannelSettlePendingDelivery(ctx, tx, settleParams)
		} else {
			affected, err = sqliteQ(tx).ChannelSettlePendingDelivery(ctx, settleParams)
		}
		if err != nil {
			return struct{}{}, wrapErr("channel.settle_delivery.update", err)
		}
		if affected > 0 &&
			status == DeliveryStatusDelivered &&
			deliv.Recipient.Kind != protocol.ParticipantKindUser &&
			!(deliv.Recipient.Kind == protocol.ParticipantKindSession && strings.HasPrefix(deliv.Recipient.ID, "issue:")) &&
			deliv.ChannelID != "" &&
			deliv.MessageID != "" {
			var (
				msgNum int64
				hasNum bool
			)
			if isPostgres(tx) {
				msgNum, err = pgChannelGetMessageNumberByID(ctx, tx, deliv.MessageID)
			} else {
				msgNum, err = sqliteQ(tx).ChannelGetMessageNumberByID(ctx, deliv.MessageID)
			}
			if err == nil {
				hasNum = true
			} else if !db.IsNotFound(err) {
				return struct{}{}, wrapErr("channel.settle_delivery.msg_num", err)
			}
			if hasNum {
				target := deliv.Recipient.ID
				if deliv.Recipient.Kind != protocol.ParticipantKindSession {
					agentPrefixed := "agent:" + deliv.Recipient.ID
					findParams := sqlitegen.ChannelFindParticipantForDeliveryParams{
						ChannelID:     deliv.ChannelID,
						RecipientID:   deliv.Recipient.ID,
						AgentPrefixed: agentPrefixed,
					}
					var found string
					if isPostgres(tx) {
						found, err = pgChannelFindParticipantForDelivery(ctx, tx, findParams)
					} else {
						found, err = sqliteQ(tx).ChannelFindParticipantForDelivery(ctx, findParams)
					}
					if err == nil {
						target = found
					} else if db.IsNotFound(err) {
						target = agentPrefixed
					} else {
						return struct{}{}, wrapErr("channel.settle_delivery.find_part", err)
					}
				}
				if err := setReadCursorOn(ctx, tx, target, deliv.ChannelID, msgNum, at); err != nil {
					return struct{}{}, err
				}
			}
		}
		return struct{}{}, nil
	})
	return err
}

func (s *ChannelService) RecentAgentWakesSinceUser(ctx context.Context, limit int64) ([]AgentWakeRecord, error) {
	if limit <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	var rows []sqlitegen.ChannelListRecentAgentWakesSinceUserRow
	if isPostgres(exec) {
		var err error
		rows, err = pgChannelListRecentAgentWakesSinceUser(ctx, exec, limit)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		rows, err = sqliteQ(exec).ChannelListRecentAgentWakesSinceUser(ctx, limit)
		if err != nil {
			return nil, wrapErr("channel.recent_agent_wakes", err)
		}
	}
	var out []AgentWakeRecord
	for _, r := range rows {
		part, ok := protocol.ParticipantFromParts(r.RecipientKind, r.RecipientID)
		if !ok {
			return nil, errCustom(fmt.Sprintf("corrupt session_inbox recipient %q:%q", r.RecipientKind, r.RecipientID))
		}
		out = append(out, AgentWakeRecord{
			ChannelID: r.ChannelID.String,
			Recipient: part,
			CreatedAt: r.CreatedAt,
		})
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
