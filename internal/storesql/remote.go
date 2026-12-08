package storesql

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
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

func scanRemoteDeviceRows(rows *sql.Rows) ([]protocol.RemoteDeviceSummary, error) {
	defer rows.Close()
	var out []protocol.RemoteDeviceSummary
	for rows.Next() {
		var r remoteDeviceRow
		if err := rows.Scan(
			&r.id, &r.name, &r.platform, &r.tokenHash, &r.scope,
			&r.createdAt, &r.lastSeenAt, &r.expiresAt, &r.revokedAt,
		); err != nil {
			return nil, wrapErr("remote.scan", err)
		}
		summary, err := r.toSummary()
		if err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("remote.rows", err)
	}
	return out, nil
}

func (s *RemoteService) InsertDevice(ctx context.Context, device protocol.RemoteDeviceSummary, tokenHash string) error {
	setter := db.NewSetter().
		Set("id", db.TextVal(device.Id)).
		Set("name", db.TextVal(device.Name)).
		Set("platform", db.TextVal(string(device.Platform))).
		Set("token_hash", db.TextVal(tokenHash)).
		Set("scope", db.TextVal(device.Scope)).
		Set("created_at", db.IntVal(device.CreatedAt)).
		Set("last_seen_at", db.OptIntVal(device.LastSeenAt)).
		Set("expires_at", db.OptIntVal(device.ExpiresAt)).
		Set("revoked_at", db.OptIntVal(device.RevokedAt))
	_, err := db.ExecInsert(ctx, s.db.writer(), tblRemoteDevice, setter)
	return wrapErr("remote.insert_device", err)
}

func (s *RemoteService) FindDeviceByTokenHash(ctx context.Context, tokenHash string) (*protocol.RemoteDeviceSummary, error) {
	rows, err := db.From(tblRemoteDevice).WhereEq("token_hash", db.TextVal(tokenHash)).Limit(1).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("remote.find_by_token_hash", err)
	}
	items, err := scanRemoteDeviceRows(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return &items[0], nil
}

func (s *RemoteService) FindDeviceByID(ctx context.Context, id string) (*protocol.RemoteDeviceSummary, error) {
	return findRemoteDeviceByID(ctx, s.db.reader(), id)
}

func findRemoteDeviceByID(ctx context.Context, exec db.Executor, id string) (*protocol.RemoteDeviceSummary, error) {
	rows, err := db.From(tblRemoteDevice).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("remote.find_by_id", err)
	}
	items, err := scanRemoteDeviceRows(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return &items[0], nil
}

func (s *RemoteService) ListDevices(ctx context.Context) ([]protocol.RemoteDeviceSummary, error) {
	rows, err := db.From(tblRemoteDevice).
		OrderDesc("created_at").
		OrderDesc("id").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("remote.list_devices", err)
	}
	return scanRemoteDeviceRows(rows)
}

func (s *RemoteService) TouchDeviceLastSeen(ctx context.Context, id string, at int64) error {
	setter := db.NewSetter().Set("last_seen_at", db.IntVal(at))
	_, err := db.ExecUpdate(ctx, s.db.writer(), db.From(tblRemoteDevice).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("remote.touch_last_seen", err)
}

func (s *RemoteService) RotateDeviceToken(ctx context.Context, id, newTokenHash string, newExpiresAt, at int64) (*protocol.RemoteDeviceSummary, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (*protocol.RemoteDeviceSummary, error) {
		device, err := findRemoteDeviceByID(ctx, tx, id)
		if err != nil || device == nil || device.RevokedAt != nil {
			return nil, err
		}
		setter := db.NewSetter().
			Set("token_hash", db.TextVal(newTokenHash)).
			Set("expires_at", db.IntVal(newExpiresAt)).
			Set("last_seen_at", db.IntVal(at))
		_, err = db.ExecUpdate(ctx, tx, db.From(tblRemoteDevice).WhereEq("id", db.TextVal(id)).WhereNull("revoked_at"), setter)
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
			setter := db.NewSetter().Set("revoked_at", db.IntVal(at))
			_, err = db.ExecUpdate(ctx, tx, db.From(tblRemoteDevice).WhereEq("id", db.TextVal(id)).WhereNull("revoked_at"), setter)
			if err != nil {
				return false, wrapErr("remote.revoke_device", err)
			}
		}
		return true, nil
	})
	return res, err
}
