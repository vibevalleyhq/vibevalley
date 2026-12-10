//go:build team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
)

func remoteRowFromPostgres(r postgresgen.RemoteDevice) remoteDeviceRow {
	return remoteDeviceRow{
		id:         r.ID,
		name:       r.Name,
		platform:   r.Platform,
		tokenHash:  r.TokenHash,
		scope:      r.Scope,
		createdAt:  r.CreatedAt,
		lastSeenAt: r.LastSeenAt,
		expiresAt:  r.ExpiresAt,
		revokedAt:  r.RevokedAt,
	}
}

func pgRemoteInsertDevice(ctx context.Context, exec db.Executor, device protocol.RemoteDeviceSummary, tokenHash string) error {
	return postgresQ(exec).RemoteInsertDevice(ctx, postgresgen.RemoteInsertDeviceParams{
		ID:         device.Id,
		Name:       device.Name,
		Platform:   string(device.Platform),
		TokenHash:  tokenHash,
		Scope:      device.Scope,
		CreatedAt:  device.CreatedAt,
		LastSeenAt: nullInt64(device.LastSeenAt),
		ExpiresAt:  nullInt64(device.ExpiresAt),
		RevokedAt:  nullInt64(device.RevokedAt),
	})
}

func pgRemoteFindDeviceByTokenHash(ctx context.Context, exec db.Executor, tokenHash string) (remoteDeviceRow, error) {
	r, err := postgresQ(exec).RemoteFindDeviceByTokenHash(ctx, tokenHash)
	if err != nil {
		return remoteDeviceRow{}, err
	}
	return remoteRowFromPostgres(r), nil
}

func pgRemoteFindDeviceByID(ctx context.Context, exec db.Executor, id string) (remoteDeviceRow, error) {
	r, err := postgresQ(exec).RemoteFindDeviceByID(ctx, id)
	if err != nil {
		return remoteDeviceRow{}, err
	}
	return remoteRowFromPostgres(r), nil
}

func pgRemoteListDevices(ctx context.Context, exec db.Executor) ([]remoteDeviceRow, error) {
	rows, err := postgresQ(exec).RemoteListDevices(ctx)
	if err != nil {
		return nil, wrapErr("remote.list_devices", err)
	}
	raw := make([]remoteDeviceRow, len(rows))
	for i, r := range rows {
		raw[i] = remoteRowFromPostgres(r)
	}
	return raw, nil
}

func pgRemoteTouchDeviceLastSeen(ctx context.Context, exec db.Executor, ts sql.NullInt64, id string) error {
	return postgresQ(exec).RemoteTouchDeviceLastSeen(ctx, postgresgen.RemoteTouchDeviceLastSeenParams{
		LastSeenAt: ts,
		ID:         id,
	})
}

func pgRemoteRotateDeviceToken(ctx context.Context, exec db.Executor, newTokenHash string, exp, seen sql.NullInt64, id string) error {
	return postgresQ(exec).RemoteRotateDeviceToken(ctx, postgresgen.RemoteRotateDeviceTokenParams{
		TokenHash:  newTokenHash,
		ExpiresAt:  exp,
		LastSeenAt: seen,
		ID:         id,
	})
}

func pgRemoteRevokeDevice(ctx context.Context, exec db.Executor, revoked sql.NullInt64, id string) error {
	return postgresQ(exec).RemoteRevokeDevice(ctx, postgresgen.RemoteRevokeDeviceParams{
		RevokedAt: revoked,
		ID:        id,
	})
}
