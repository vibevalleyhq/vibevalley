//go:build team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgChannelInsertDelivery(ctx context.Context, exec db.Executor, p sqlitegen.ChannelInsertDeliveryParams) (int64, error) {
	return postgresQ(exec).ChannelInsertDelivery(ctx, postgresgen.ChannelInsertDeliveryParams(p))
}

func pgChannelListPendingDeliveriesAll(ctx context.Context, exec db.Executor) ([]DeliveryRow, error) {
	rows, err := postgresQ(exec).ChannelListPendingDeliveriesAll(ctx)
	if err != nil {
		return nil, wrapErr("channel.pending_deliveries_all", err)
	}
	return decodeDeliveryRows(rows, func(r postgresgen.SessionInbox) sqlitegen.SessionInbox { return sqlitegen.SessionInbox(r) })
}

func pgChannelListPendingDeliveriesForRecipient(ctx context.Context, exec db.Executor, p sqlitegen.ChannelListPendingDeliveriesForRecipientParams) ([]DeliveryRow, error) {
	rows, err := postgresQ(exec).ChannelListPendingDeliveriesForRecipient(ctx, postgresgen.ChannelListPendingDeliveriesForRecipientParams(p))
	if err != nil {
		return nil, wrapErr("channel.pending_deliveries_for_recipient", err)
	}
	return decodeDeliveryRows(rows, func(r postgresgen.SessionInbox) sqlitegen.SessionInbox { return sqlitegen.SessionInbox(r) })
}

func pgChannelDeliveryIsPending(ctx context.Context, exec db.Executor, id int64) error {
	_, err := postgresQ(exec).ChannelDeliveryIsPending(ctx, id)
	return err
}

func pgChannelCountPendingDeliveriesForMessage(ctx context.Context, exec db.Executor, arg sql.NullString) (int64, error) {
	return postgresQ(exec).ChannelCountPendingDeliveriesForMessage(ctx, arg)
}

func pgChannelWithdrawDeliveriesForMessage(ctx context.Context, exec db.Executor, p sqlitegen.ChannelWithdrawDeliveriesForMessageParams) error {
	return postgresQ(exec).ChannelWithdrawDeliveriesForMessage(ctx, postgresgen.ChannelWithdrawDeliveriesForMessageParams(p))
}

func pgChannelWithdrawDeliveriesForRecipient(ctx context.Context, exec db.Executor, p sqlitegen.ChannelWithdrawDeliveriesForRecipientParams) error {
	return postgresQ(exec).ChannelWithdrawDeliveriesForRecipient(ctx, postgresgen.ChannelWithdrawDeliveriesForRecipientParams(p))
}

func pgChannelGetDeliveryByID(ctx context.Context, exec db.Executor, id int64) (sqlitegen.SessionInbox, error) {
	r, err := postgresQ(exec).ChannelGetDeliveryByID(ctx, id)
	return sqlitegen.SessionInbox(r), err
}

func pgChannelSettlePendingDelivery(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSettlePendingDeliveryParams) (int64, error) {
	return postgresQ(exec).ChannelSettlePendingDelivery(ctx, postgresgen.ChannelSettlePendingDeliveryParams(p))
}

func pgChannelGetMessageNumberByID(ctx context.Context, exec db.Executor, messageID string) (int64, error) {
	return postgresQ(exec).ChannelGetMessageNumberByID(ctx, messageID)
}

func pgChannelFindParticipantForDelivery(ctx context.Context, exec db.Executor, p sqlitegen.ChannelFindParticipantForDeliveryParams) (string, error) {
	return postgresQ(exec).ChannelFindParticipantForDelivery(ctx, postgresgen.ChannelFindParticipantForDeliveryParams(p))
}

func pgChannelListRecentAgentWakesSinceUser(ctx context.Context, exec db.Executor, limit int64) ([]sqlitegen.ChannelListRecentAgentWakesSinceUserRow, error) {
	pgRows, err := postgresQ(exec).ChannelListRecentAgentWakesSinceUser(ctx, int32(limit))
	if err != nil {
		return nil, wrapErr("channel.recent_agent_wakes", err)
	}
	rows := make([]sqlitegen.ChannelListRecentAgentWakesSinceUserRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.ChannelListRecentAgentWakesSinceUserRow(r)
	}
	return rows, nil
}
