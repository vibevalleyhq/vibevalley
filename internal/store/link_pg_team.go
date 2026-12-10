//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func entityLinksFromPG(rows []postgresgen.EntityLink) []sqlitegen.EntityLink {
	out := make([]sqlitegen.EntityLink, len(rows))
	for i, r := range rows {
		out[i] = sqlitegen.EntityLink(r)
	}
	return out
}

func pgLinkClearPrimarySlot(ctx context.Context, exec db.Executor, arg sqlitegen.LinkClearPrimarySlotParams) error {
	return postgresQ(exec).LinkClearPrimarySlot(ctx, postgresgen.LinkClearPrimarySlotParams(arg))
}

func pgLinkUpsert(ctx context.Context, exec db.Executor, arg sqlitegen.LinkUpsertParams) error {
	return postgresQ(exec).LinkUpsert(ctx, postgresgen.LinkUpsertParams(arg))
}

func pgLinkDeleteForEntity(ctx context.Context, exec db.Executor, arg sqlitegen.LinkDeleteForEntityParams) error {
	return postgresQ(exec).LinkDeleteForEntity(ctx, postgresgen.LinkDeleteForEntityParams(arg))
}

func pgLinkResolveIssueNumbers(ctx context.Context, exec db.Executor, chunk []int64) ([]sqlitegen.LinkResolveIssueNumbersRow, error) {
	pgRows, err := postgresQ(exec).LinkResolveIssueNumbers(ctx, json.RawMessage(mustJSONInt64Slice(chunk)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.LinkResolveIssueNumbersRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.LinkResolveIssueNumbersRow{ID: r.ID, Number: r.Number}
	}
	return rows, nil
}

func pgLinkDeleteParsedBySource(ctx context.Context, exec db.Executor, arg sqlitegen.LinkDeleteParsedBySourceParams) error {
	return postgresQ(exec).LinkDeleteParsedBySource(ctx, postgresgen.LinkDeleteParsedBySourceParams(arg))
}

func pgLinkInsertIgnore(ctx context.Context, exec db.Executor, arg sqlitegen.LinkInsertIgnoreParams) error {
	return postgresQ(exec).LinkInsertIgnore(ctx, postgresgen.LinkInsertIgnoreParams(arg))
}

func pgLinkDeleteExplicitNoteOwner(ctx context.Context, exec db.Executor, arg sqlitegen.LinkDeleteExplicitNoteOwnerParams) error {
	return postgresQ(exec).LinkDeleteExplicitNoteOwner(ctx, postgresgen.LinkDeleteExplicitNoteOwnerParams(arg))
}

func pgLinkDeleteExplicitIssueRelations(ctx context.Context, exec db.Executor, issueID string) error {
	return postgresQ(exec).LinkDeleteExplicitIssueRelations(ctx, issueID)
}

func pgLinkDelete(ctx context.Context, exec db.Executor, arg sqlitegen.LinkDeleteParams) error {
	return postgresQ(exec).LinkDelete(ctx, postgresgen.LinkDeleteParams(arg))
}

func pgLinkFindPrimarySource(ctx context.Context, exec db.Executor, arg sqlitegen.LinkFindPrimarySourceParams) (string, error) {
	return postgresQ(exec).LinkFindPrimarySource(ctx, postgresgen.LinkFindPrimarySourceParams(arg))
}

func pgLinkListByKind(ctx context.Context, exec db.Executor, kind string) ([]sqlitegen.LinkListByKindRow, error) {
	pgRows, err := postgresQ(exec).LinkListByKind(ctx, kind)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.LinkListByKindRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.LinkListByKindRow(r)
	}
	return rows, nil
}

func pgLinkListSourceIDsBySourceKindTarget(ctx context.Context, exec db.Executor, arg sqlitegen.LinkListSourceIDsBySourceKindTargetParams) ([]string, error) {
	return postgresQ(exec).LinkListSourceIDsBySourceKindTarget(ctx, postgresgen.LinkListSourceIDsBySourceKindTargetParams(arg))
}

func pgLinkChannelIDsByMessageIDs(ctx context.Context, exec db.Executor, chunk []string) ([]string, error) {
	return postgresQ(exec).LinkChannelIDsByMessageIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
}

func pgLinkListForEntity(ctx context.Context, exec db.Executor, req protocol.EntityLinkListRequest) ([]sqlitegen.EntityLink, []sqlitegen.EntityLink, error) {
	var kindNS, originNS sql.NullString
	if req.Kind != nil {
		kindNS = sql.NullString{String: string(*req.Kind), Valid: true}
	}
	if req.Origin != nil {
		originNS = sql.NullString{String: string(*req.Origin), Valid: true}
	}
	q := postgresQ(exec)
	oPG, err := q.LinkListOutgoing(ctx, postgresgen.LinkListOutgoingParams{
		SourceKind: string(req.EntityKind), SourceID: req.EntityId, Kind: kindNS, Origin: originNS,
	})
	if err != nil {
		return nil, nil, wrapErr("entity_link.list.outgoing", err)
	}
	bPG, err := q.LinkListBacklinks(ctx, postgresgen.LinkListBacklinksParams{
		TargetKind: string(req.EntityKind), TargetID: req.EntityId, Kind: kindNS, Origin: originNS,
	})
	if err != nil {
		return nil, nil, wrapErr("entity_link.list.backlinks", err)
	}
	return entityLinksFromPG(oPG), entityLinksFromPG(bPG), nil
}

func pgLinkResolveNotesByIDs(ctx context.Context, exec db.Executor, chunk []string) ([]sqlitegen.LinkResolveNotesByIDsRow, error) {
	pgRows, err := postgresQ(exec).LinkResolveNotesByIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.LinkResolveNotesByIDsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.LinkResolveNotesByIDsRow(r)
	}
	return rows, nil
}

func pgLinkResolveIssuesByIDs(ctx context.Context, exec db.Executor, chunk []string) ([]sqlitegen.LinkResolveIssuesByIDsRow, error) {
	pgRows, err := postgresQ(exec).LinkResolveIssuesByIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.LinkResolveIssuesByIDsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.LinkResolveIssuesByIDsRow{ID: r.ID, Title: r.Title, Number: r.Number}
	}
	return rows, nil
}

func pgLinkResolveIssuesByNumbers(ctx context.Context, exec db.Executor, chunk []int64) ([]sqlitegen.LinkResolveIssuesByNumbersRow, error) {
	pgRows, err := postgresQ(exec).LinkResolveIssuesByNumbers(ctx, json.RawMessage(mustJSONInt64Slice(chunk)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.LinkResolveIssuesByNumbersRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.LinkResolveIssuesByNumbersRow{ID: r.ID, Title: r.Title, Number: r.Number}
	}
	return rows, nil
}

func pgLinkResolveChannelsByIDs(ctx context.Context, exec db.Executor, chunk []string) ([]sqlitegen.LinkResolveChannelsByIDsRow, error) {
	pgRows, err := postgresQ(exec).LinkResolveChannelsByIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.LinkResolveChannelsByIDsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.LinkResolveChannelsByIDsRow(r)
	}
	return rows, nil
}

func pgLinkHydrateIssues(ctx context.Context, exec db.Executor, chunk []string) ([]sqlitegen.EntityLink, []sqlitegen.EntityLink, error) {
	q := postgresQ(exec)
	chunkJSON := json.RawMessage(mustJSONStringSlice(chunk))
	oPG, err := q.LinkListIssueHydrateOutgoing(ctx, chunkJSON)
	if err != nil {
		return nil, nil, wrapErr("entity_link.hydrate.out", err)
	}
	bPG, err := q.LinkListIssueHydrateBacklinks(ctx, chunkJSON)
	if err != nil {
		return nil, nil, wrapErr("entity_link.hydrate.back", err)
	}
	return entityLinksFromPG(oPG), entityLinksFromPG(bPG), nil
}
