//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func pgRemoteInsertDevice(_ context.Context, _ db.Executor, _ protocol.RemoteDeviceSummary, _ string) error {
	return wrapErr("remote.insert_device", db.ErrTeamNotEnabled)
}

func pgRemoteFindDeviceByTokenHash(_ context.Context, _ db.Executor, _ string) (remoteDeviceRow, error) {
	return remoteDeviceRow{}, wrapErr("remote.find_by_token_hash", db.ErrTeamNotEnabled)
}

func pgRemoteFindDeviceByID(_ context.Context, _ db.Executor, _ string) (remoteDeviceRow, error) {
	return remoteDeviceRow{}, wrapErr("remote.find_by_id", db.ErrTeamNotEnabled)
}

func pgRemoteListDevices(_ context.Context, _ db.Executor) ([]remoteDeviceRow, error) {
	return nil, wrapErr("remote.list_devices", db.ErrTeamNotEnabled)
}

func pgRemoteTouchDeviceLastSeen(_ context.Context, _ db.Executor, _ sql.NullInt64, _ string) error {
	return wrapErr("remote.touch_last_seen", db.ErrTeamNotEnabled)
}

func pgRemoteRotateDeviceToken(_ context.Context, _ db.Executor, _ string, _, _ sql.NullInt64, _ string) error {
	return wrapErr("remote.rotate_token", db.ErrTeamNotEnabled)
}

func pgRemoteRevokeDevice(_ context.Context, _ db.Executor, _ sql.NullInt64, _ string) error {
	return wrapErr("remote.revoke_device", db.ErrTeamNotEnabled)
}
