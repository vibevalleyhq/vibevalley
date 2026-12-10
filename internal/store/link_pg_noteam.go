//go:build !team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgLinkClearPrimarySlot(context.Context, db.Executor, sqlitegen.LinkClearPrimarySlotParams) error {
	return wrapErr("entity_link.clear_primary_slot", db.ErrTeamNotEnabled)
}

func pgLinkUpsert(context.Context, db.Executor, sqlitegen.LinkUpsertParams) error {
	return wrapErr("entity_link.upsert", db.ErrTeamNotEnabled)
}

func pgLinkDeleteForEntity(context.Context, db.Executor, sqlitegen.LinkDeleteForEntityParams) error {
	return wrapErr("entity_link.delete_for_entity", db.ErrTeamNotEnabled)
}

func pgLinkResolveIssueNumbers(context.Context, db.Executor, []int64) ([]sqlitegen.LinkResolveIssueNumbersRow, error) {
	return nil, wrapErr("entity_link.resolve_issue_nums", db.ErrTeamNotEnabled)
}

func pgLinkDeleteParsedBySource(context.Context, db.Executor, sqlitegen.LinkDeleteParsedBySourceParams) error {
	return wrapErr("entity_link.replace_parsed.delete", db.ErrTeamNotEnabled)
}

func pgLinkInsertIgnore(context.Context, db.Executor, sqlitegen.LinkInsertIgnoreParams) error {
	return wrapErr("entity_link.replace_parsed.insert", db.ErrTeamNotEnabled)
}

func pgLinkDeleteExplicitNoteOwner(context.Context, db.Executor, sqlitegen.LinkDeleteExplicitNoteOwnerParams) error {
	return wrapErr("entity_link.set_explicit_note_owner.delete", db.ErrTeamNotEnabled)
}

func pgLinkDeleteExplicitIssueRelations(context.Context, db.Executor, string) error {
	return wrapErr("entity_link.replace_issue_relations.delete", db.ErrTeamNotEnabled)
}

func pgLinkDelete(context.Context, db.Executor, sqlitegen.LinkDeleteParams) error {
	return wrapErr("entity_link.delete", db.ErrTeamNotEnabled)
}

func pgLinkFindPrimarySource(context.Context, db.Executor, sqlitegen.LinkFindPrimarySourceParams) (string, error) {
	return "", wrapErr("entity_link.find_primary_source", db.ErrTeamNotEnabled)
}

func pgLinkListByKind(context.Context, db.Executor, string) ([]sqlitegen.LinkListByKindRow, error) {
	return nil, wrapErr("entity_link.list_by_kind", db.ErrTeamNotEnabled)
}

func pgLinkListSourceIDsBySourceKindTarget(context.Context, db.Executor, sqlitegen.LinkListSourceIDsBySourceKindTargetParams) ([]string, error) {
	return nil, wrapErr("entity_link.list_source_ids", db.ErrTeamNotEnabled)
}

func pgLinkChannelIDsByMessageIDs(context.Context, db.Executor, []string) ([]string, error) {
	return nil, wrapErr("entity_link.linked_channels.msg_ch", db.ErrTeamNotEnabled)
}

func pgLinkListForEntity(context.Context, db.Executor, protocol.EntityLinkListRequest) ([]sqlitegen.EntityLink, []sqlitegen.EntityLink, error) {
	return nil, nil, wrapErr("entity_link.list", db.ErrTeamNotEnabled)
}

func pgLinkResolveNotesByIDs(context.Context, db.Executor, []string) ([]sqlitegen.LinkResolveNotesByIDsRow, error) {
	return nil, wrapErr("entity_link.resolve_notes", db.ErrTeamNotEnabled)
}

func pgLinkResolveIssuesByIDs(context.Context, db.Executor, []string) ([]sqlitegen.LinkResolveIssuesByIDsRow, error) {
	return nil, wrapErr("entity_link.resolve_issues", db.ErrTeamNotEnabled)
}

func pgLinkResolveIssuesByNumbers(context.Context, db.Executor, []int64) ([]sqlitegen.LinkResolveIssuesByNumbersRow, error) {
	return nil, wrapErr("entity_link.resolve_issue_nums", db.ErrTeamNotEnabled)
}

func pgLinkResolveChannelsByIDs(context.Context, db.Executor, []string) ([]sqlitegen.LinkResolveChannelsByIDsRow, error) {
	return nil, wrapErr("entity_link.resolve_channels", db.ErrTeamNotEnabled)
}

func pgLinkHydrateIssues(context.Context, db.Executor, []string) ([]sqlitegen.EntityLink, []sqlitegen.EntityLink, error) {
	return nil, nil, wrapErr("entity_link.hydrate", db.ErrTeamNotEnabled)
}
