package store

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

var projectDirtyStamps = []protocol.DomainStampKind{protocol.StampProjects}

const projectDirtyMask = protocol.SliceMaskSessions | protocol.SliceMaskOps

// ProjectRepo provides SQLite persistence for logical Projects (`project`).
type ProjectRepo struct {
	db *Database
}

func newProjectRepo(d *Database) *ProjectRepo {
	return &ProjectRepo{db: d}
}

func decodeProjectRow(r sqlitegen.Project) (protocol.Project, error) {
	repos, err := db.DecodeJSON[[]string](r.RepositoriesJson)
	if err != nil {
		return protocol.Project{}, errCustom("corrupt project.repositories_json: " + err.Error())
	}
	return protocol.Project{
		Id:                r.ID,
		Name:              r.Name,
		Description:       r.Description,
		Repositories:      protocol.NonNilSlice(repos),
		DefaultRepository: optStringPtr(r.DefaultRepository),
		Archived:          r.Archived,
		CreatedAt:         r.CreatedAt,
		UpdatedAt:         r.UpdatedAt,
	}, nil
}

func projectUpsertOn(ctx context.Context, exec db.Executor, proj protocol.Project) error {
	reposJSON, err := db.EncodeJSON(protocol.NonNilSlice(proj.Repositories))
	if err != nil {
		return wrapErr("project.upsert.encode_repos", err)
	}
	err = sqliteQ(exec).ProjectUpsert(ctx, sqlitegen.ProjectUpsertParams{
		ID:                proj.Id,
		Name:              proj.Name,
		Description:       proj.Description,
		RepositoriesJson:  reposJSON,
		DefaultRepository: nullString(proj.DefaultRepository),
		Archived:          proj.Archived,
		CreatedAt:         proj.CreatedAt,
		UpdatedAt:         proj.UpdatedAt,
	})
	return wrapErr("project.upsert", err)
}

// List returns all logical Projects ordered deterministically by created_at ASC, name ASC, id ASC.
func (r *ProjectRepo) List(ctx context.Context) ([]protocol.Project, error) {
	rows, err := sqliteQ(r.db.reader()).ProjectList(ctx)
	if err != nil {
		return nil, wrapErr("project.list", err)
	}
	out := make([]protocol.Project, 0, len(rows))
	for _, row := range rows {
		p, err := decodeProjectRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// Get loads one logical Project by ID (returns nil, nil when absent).
func (r *ProjectRepo) Get(ctx context.Context, id protocol.ProjectId) (*protocol.Project, error) {
	row, err := sqliteQ(r.db.reader()).ProjectGet(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("project.get", err)
	}
	p, err := decodeProjectRow(row)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Upsert inserts or updates a logical Project and emits (SliceMaskSessions|SliceMaskOps, StampProjects) on commit.
func (r *ProjectRepo) Upsert(ctx context.Context, proj protocol.Project) error {
	return r.db.WriteTx(ctx, projectDirtyMask, projectDirtyStamps, func(tx *db.Tx) error {
		return projectUpsertOn(ctx, tx, proj)
	})
}

// UpsertInTx inserts or updates a logical Project inside tx and marks post-commit dirty stamps.
func (r *ProjectRepo) UpsertInTx(ctx context.Context, tx *db.Tx, proj protocol.Project) error {
	if err := projectUpsertOn(ctx, tx, proj); err != nil {
		return err
	}
	r.db.markTxDirty(tx, projectDirtyMask, projectDirtyStamps...)
	return nil
}

// UpsertBatch atomically upserts multiple logical Projects in one WriteTx.
func (r *ProjectRepo) UpsertBatch(ctx context.Context, projects []protocol.Project) error {
	if len(projects) == 0 {
		return nil
	}
	return r.db.WriteTx(ctx, projectDirtyMask, projectDirtyStamps, func(tx *db.Tx) error {
		for _, proj := range projects {
			if err := projectUpsertOn(ctx, tx, proj); err != nil {
				return err
			}
		}
		return nil
	})
}

// Delete removes a logical Project by ID and returns whether a row was deleted.
func (r *ProjectRepo) Delete(ctx context.Context, id protocol.ProjectId) (bool, error) {
	var deleted bool
	err := r.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).ProjectDelete(ctx, id)
		if err != nil {
			return wrapErr("project.delete", err)
		}
		if n > 0 {
			deleted = true
			r.db.markTxDirty(tx, projectDirtyMask, projectDirtyStamps...)
		}
		return nil
	})
	return deleted, err
}
