//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgChannelInsertDelivery(_ context.Context, _ db.Executor, _ sqlitegen.ChannelInsertDeliveryParams) (int64, error) {
	return 0, wrapErr("channel.insert_delivery", db.ErrTeamNotEnabled)
}

func pgChannelListPendingDeliveriesAll(_ context.Context, _ db.Executor) ([]DeliveryRow, error) {
	return nil, wrapErr("channel.pending_deliveries_all", db.ErrTeamNotEnabled)
}

func pgChannelListPendingDeliveriesForRecipient(_ context.Context, _ db.Executor, _ sqlitegen.ChannelListPendingDeliveriesForRecipientParams) ([]DeliveryRow, error) {
	return nil, wrapErr("channel.pending_deliveries_for_recipient", db.ErrTeamNotEnabled)
}

func pgChannelDeliveryIsPending(_ context.Context, _ db.Executor, _ int64) error {
	return wrapErr("channel.delivery_is_pending", db.ErrTeamNotEnabled)
}

func pgChannelCountPendingDeliveriesForMessage(_ context.Context, _ db.Executor, _ sql.NullString) (int64, error) {
	return 0, wrapErr("channel.pending_deliveries_for_message", db.ErrTeamNotEnabled)
}

func pgChannelWithdrawDeliveriesForMessage(_ context.Context, _ db.Executor, _ sqlitegen.ChannelWithdrawDeliveriesForMessageParams) error {
	return wrapErr("channel.withdraw_deliveries_for_message", db.ErrTeamNotEnabled)
}

func pgChannelWithdrawDeliveriesForRecipient(_ context.Context, _ db.Executor, _ sqlitegen.ChannelWithdrawDeliveriesForRecipientParams) error {
	return wrapErr("channel.withdraw_deliveries_for_recipient", db.ErrTeamNotEnabled)
}

func pgChannelGetDeliveryByID(_ context.Context, _ db.Executor, _ int64) (sqlitegen.SessionInbox, error) {
	return sqlitegen.SessionInbox{}, wrapErr("channel.settle_delivery.select", db.ErrTeamNotEnabled)
}

func pgChannelSettlePendingDelivery(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSettlePendingDeliveryParams) (int64, error) {
	return 0, wrapErr("channel.settle_delivery.update", db.ErrTeamNotEnabled)
}

func pgChannelGetMessageNumberByID(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("channel.settle_delivery.msg_num", db.ErrTeamNotEnabled)
}

func pgChannelFindParticipantForDelivery(_ context.Context, _ db.Executor, _ sqlitegen.ChannelFindParticipantForDeliveryParams) (string, error) {
	return "", wrapErr("channel.settle_delivery.find_part", db.ErrTeamNotEnabled)
}

func pgChannelListRecentAgentWakesSinceUser(_ context.Context, _ db.Executor, _ int64) ([]sqlitegen.ChannelListRecentAgentWakesSinceUserRow, error) {
	return nil, wrapErr("channel.recent_agent_wakes", db.ErrTeamNotEnabled)
}
