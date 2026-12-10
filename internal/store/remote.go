package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

// RemoteService provides dual-backend persistence for paired remote device tokens (`remote_device`).
type RemoteService struct {
	db *Database
}

func newRemoteService(d *Database) *RemoteService {
	return &RemoteService{db: d}
}

type remoteDeviceRow struct {
	id         string
	name       string
	platform   string
	tokenHash  string
	scope      string
	createdAt  int64
	lastSeenAt sql.NullInt64
	expiresAt  sql.NullInt64
	revokedAt  sql.NullInt64
}

func remoteRowFromSQLite(r sqlitegen.RemoteDevice) remoteDeviceRow {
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

func (r remoteDeviceRow) toSummary() (protocol.RemoteDeviceSummary, error) {
	platform, err := parseEnum("remote_device.platform", r.platform, protocol.ParseRemotePlatform)
	if err != nil {
		return protocol.RemoteDeviceSummary{}, err
	}
	return protocol.RemoteDeviceSummary{
		Id:         r.id,
		Name:       r.name,
		Platform:   platform,
		Scope:      r.scope,
		CreatedAt:  r.createdAt,
		LastSeenAt: optInt64Ptr(r.lastSeenAt),
		ExpiresAt:  optInt64Ptr(r.expiresAt),
		RevokedAt:  optInt64Ptr(r.revokedAt),
	}, nil
}

func (s *RemoteService) InsertDevice(ctx context.Context, device protocol.RemoteDeviceSummary, tokenHash string) error {
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgRemoteInsertDevice(ctx, exec, device, tokenHash)
	} else {
		err = sqliteQ(exec).RemoteInsertDevice(ctx, sqlitegen.RemoteInsertDeviceParams{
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
	return wrapErr("remote.insert_device", err)
}

func (s *RemoteService) FindDeviceByTokenHash(ctx context.Context, tokenHash string) (*protocol.RemoteDeviceSummary, error) {
	exec := s.db.reader()
	var (
		row remoteDeviceRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgRemoteFindDeviceByTokenHash(ctx, exec, tokenHash)
	} else {
		r, e := sqliteQ(exec).RemoteFindDeviceByTokenHash(ctx, tokenHash)
		err = e
		if err == nil {
			row = remoteRowFromSQLite(r)
		}
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("remote.find_by_token_hash", err)
	}
	summary, err := row.toSummary()
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

func (s *RemoteService) FindDeviceByID(ctx context.Context, id string) (*protocol.RemoteDeviceSummary, error) {
	return findRemoteDeviceByID(ctx, s.db.reader(), id)
}

func findRemoteDeviceByID(ctx context.Context, exec db.Executor, id string) (*protocol.RemoteDeviceSummary, error) {
	var (
		row remoteDeviceRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgRemoteFindDeviceByID(ctx, exec, id)
	} else {
		r, e := sqliteQ(exec).RemoteFindDeviceByID(ctx, id)
		err = e
		if err == nil {
			row = remoteRowFromSQLite(r)
		}
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("remote.find_by_id", err)
	}
	summary, err := row.toSummary()
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

func (s *RemoteService) ListDevices(ctx context.Context) ([]protocol.RemoteDeviceSummary, error) {
	exec := s.db.reader()
	var raw []remoteDeviceRow
	if isPostgres(exec) {
		var err error
		raw, err = pgRemoteListDevices(ctx, exec)
		if err != nil {
			return nil, err
		}
	} else {
		rows, err := sqliteQ(exec).RemoteListDevices(ctx)
		if err != nil {
			return nil, wrapErr("remote.list_devices", err)
		}
		raw = make([]remoteDeviceRow, len(rows))
		for i, r := range rows {
			raw[i] = remoteRowFromSQLite(r)
		}
	}
	var out []protocol.RemoteDeviceSummary
	for _, r := range raw {
		summary, err := r.toSummary()
		if err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	return out, nil
}

func (s *RemoteService) TouchDeviceLastSeen(ctx context.Context, id string, at int64) error {
	exec := s.db.writer()
	ts := sql.NullInt64{Int64: at, Valid: true}
	var err error
	if isPostgres(exec) {
		err = pgRemoteTouchDeviceLastSeen(ctx, exec, ts, id)
	} else {
		err = sqliteQ(exec).RemoteTouchDeviceLastSeen(ctx, sqlitegen.RemoteTouchDeviceLastSeenParams{
			LastSeenAt: ts,
			ID:         id,
		})
	}
	return wrapErr("remote.touch_last_seen", err)
}

func (s *RemoteService) RotateDeviceToken(ctx context.Context, id, newTokenHash string, newExpiresAt, at int64) (*protocol.RemoteDeviceSummary, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (*protocol.RemoteDeviceSummary, error) {
		device, err := findRemoteDeviceByID(ctx, tx, id)
		if err != nil || device == nil || device.RevokedAt != nil {
			return nil, err
		}
		exp := sql.NullInt64{Int64: newExpiresAt, Valid: true}
		seen := sql.NullInt64{Int64: at, Valid: true}
		if isPostgres(tx) {
			err = pgRemoteRotateDeviceToken(ctx, tx, newTokenHash, exp, seen, id)
		} else {
			err = sqliteQ(tx).RemoteRotateDeviceToken(ctx, sqlitegen.RemoteRotateDeviceTokenParams{
				TokenHash:  newTokenHash,
				ExpiresAt:  exp,
				LastSeenAt: seen,
				ID:         id,
			})
		}
		if err != nil {
			return nil, wrapErr("remote.rotate_token", err)
		}
		return findRemoteDeviceByID(ctx, tx, id)
	})
	return res, err
}

func (s *RemoteService) RevokeDevice(ctx context.Context, id string, at int64) (bool, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (bool, error) {
		device, err := findRemoteDeviceByID(ctx, tx, id)
		if err != nil || device == nil {
			return false, err
		}
		if device.RevokedAt == nil {
			revoked := sql.NullInt64{Int64: at, Valid: true}
			if isPostgres(tx) {
				err = pgRemoteRevokeDevice(ctx, tx, revoked, id)
			} else {
				err = sqliteQ(tx).RemoteRevokeDevice(ctx, sqlitegen.RemoteRevokeDeviceParams{
					RevokedAt: revoked,
					ID:        id,
				})
			}
			if err != nil {
				return false, wrapErr("remote.revoke_device", err)
			}
		}
		return true, nil
	})
	return res, err
}
