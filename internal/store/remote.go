package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// RemoteRepo provides dual-backend persistence for paired remote device tokens (`remote_device`).
type RemoteRepo struct {
	db *Database
}

func newRemoteRepo(d *Database) *RemoteRepo {
	return &RemoteRepo{db: d}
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

func (s *RemoteRepo) InsertDevice(ctx context.Context, device protocol.RemoteDeviceSummary, tokenHash string) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		err := sqliteQ(tx.raw).RemoteInsertDevice(ctx, sqlitegen.RemoteInsertDeviceParams{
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
		return wrapErr("remote.insert_device", err)
	})
}

func (s *RemoteRepo) FindDeviceByTokenHash(ctx context.Context, tokenHash string) (*protocol.RemoteDeviceSummary, error) {
	exec := s.db.reader()
	var (
		row remoteDeviceRow
		err error
	)
	r, e := sqliteQ(exec).RemoteFindDeviceByTokenHash(ctx, tokenHash)
	err = e
	if err == nil {
		row = remoteRowFromSQLite(r)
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

func (s *RemoteRepo) FindDeviceByID(ctx context.Context, id string) (*protocol.RemoteDeviceSummary, error) {
	return findRemoteDeviceByID(ctx, s.db.reader(), id)
}

func findRemoteDeviceByID(ctx context.Context, exec db.Executor, id string) (*protocol.RemoteDeviceSummary, error) {
	var (
		row remoteDeviceRow
		err error
	)
	r, e := sqliteQ(exec).RemoteFindDeviceByID(ctx, id)
	err = e
	if err == nil {
		row = remoteRowFromSQLite(r)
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

func (s *RemoteRepo) ListDevices(ctx context.Context) ([]protocol.RemoteDeviceSummary, error) {
	exec := s.db.reader()
	var raw []remoteDeviceRow
	rows, err := sqliteQ(exec).RemoteListDevices(ctx)
	if err != nil {
		return nil, wrapErr("remote.list_devices", err)
	}
	raw = make([]remoteDeviceRow, len(rows))
	for i, r := range rows {
		raw[i] = remoteRowFromSQLite(r)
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

func (s *RemoteRepo) TouchDeviceLastSeen(ctx context.Context, id string, at int64) error {
	ts := sql.NullInt64{Int64: at, Valid: true}
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		err := sqliteQ(tx.raw).RemoteTouchDeviceLastSeen(ctx, sqlitegen.RemoteTouchDeviceLastSeenParams{
			LastSeenAt: ts,
			ID:         id,
		})
		return wrapErr("remote.touch_last_seen", err)
	})
}

func (s *RemoteRepo) RotateDeviceToken(ctx context.Context, id, newTokenHash string, newExpiresAt, at int64) (*protocol.RemoteDeviceSummary, error) {
	var res *protocol.RemoteDeviceSummary
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		device, err := findRemoteDeviceByID(ctx, tx.raw, id)
		if err != nil || device == nil || device.RevokedAt != nil {
			return err
		}
		exp := sql.NullInt64{Int64: newExpiresAt, Valid: true}
		seen := sql.NullInt64{Int64: at, Valid: true}
		if err := sqliteQ(tx.raw).RemoteRotateDeviceToken(ctx, sqlitegen.RemoteRotateDeviceTokenParams{
			TokenHash:  newTokenHash,
			ExpiresAt:  exp,
			LastSeenAt: seen,
			ID:         id,
		}); err != nil {
			return wrapErr("remote.rotate_token", err)
		}
		updated, err := findRemoteDeviceByID(ctx, tx.raw, id)
		if err != nil {
			return err
		}
		res = updated
		return nil
	})
	return res, err
}

func (s *RemoteRepo) RevokeDevice(ctx context.Context, id string, at int64) (bool, error) {
	var found bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		device, err := findRemoteDeviceByID(ctx, tx.raw, id)
		if err != nil || device == nil {
			return err
		}
		if device.RevokedAt == nil {
			revoked := sql.NullInt64{Int64: at, Valid: true}
			if err := sqliteQ(tx.raw).RemoteRevokeDevice(ctx, sqlitegen.RemoteRevokeDeviceParams{
				RevokedAt: revoked,
				ID:        id,
			}); err != nil {
				return wrapErr("remote.revoke_device", err)
			}
		}
		found = true
		return nil
	})
	return found, err
}
