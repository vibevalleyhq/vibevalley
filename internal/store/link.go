package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// CanonicalLink enforces subject-object direction locks, symmetric ordering, and agent governance
// for `entity_link` rows.
type CanonicalLink struct {
	Source    protocol.EntityRef
	Kind      protocol.RelationKind
	Target    protocol.EntityRef
	Origin    protocol.LinkOrigin
	Reason    *string
	CreatedBy string
	CreatedAt int64
}

// NormalizeEntityPair returns (min(a, b), max(a, b)) lexicographically by (kind, id).
func NormalizeEntityPair(a, b protocol.EntityRef) (protocol.EntityRef, protocol.EntityRef) {
	if string(a.Kind) < string(b.Kind) || (a.Kind == b.Kind && a.ID <= b.ID) {
		return a, b
	}
	return b, a
}

func validateLinkDirection(source protocol.EntityKind, kind protocol.RelationKind, target protocol.EntityKind) error {
	var ok bool
	switch kind {
	case protocol.RelationKindPrimaryThread:
		ok = source == protocol.EntityKindIssue && target == protocol.EntityKindChannel
	case protocol.RelationKindDiscusses:
		ok = source == protocol.EntityKindChannel && target == protocol.EntityKindIssue
	case protocol.RelationKindMentions:
		ok = source == protocol.EntityKindMessage
	case protocol.RelationKindPrimaryProject, protocol.RelationKindInProject:
		ok = (source == protocol.EntityKindIssue || source == protocol.EntityKindChannel || source == protocol.EntityKindNote) &&
			target == protocol.EntityKindProject
	case protocol.RelationKindDuplicate:
		ok = source == protocol.EntityKindIssue && target == protocol.EntityKindIssue
	case protocol.RelationKindRelated:
		ok = true
	case protocol.RelationKindLink, protocol.RelationKindEmbed:
		ok = source == protocol.EntityKindNote || source == protocol.EntityKindIssue ||
			source == protocol.EntityKindChannel || source == protocol.EntityKindMessage
	}
	if !ok {
		return errRefused(fmt.Sprintf("invalid relation direction %s --[%s]--> %s", source, kind, target))
	}
	return nil
}

// NewCanonicalLink validates direction, self-links, agent governance, and symmetric canonicalization.
func NewCanonicalLink(source protocol.EntityRef, kind protocol.RelationKind, target protocol.EntityRef, origin protocol.LinkOrigin, reason *string, createdBy string, createdAt int64) (CanonicalLink, error) {
	srcID := strings.TrimSpace(source.ID)
	if srcID == "" {
		return CanonicalLink{}, errRefused(fmt.Sprintf("source %s id must not be empty", source.Kind))
	}
	dstID := strings.TrimSpace(target.ID)
	if dstID == "" {
		return CanonicalLink{}, errRefused(fmt.Sprintf("target %s id must not be empty", target.Kind))
	}
	src := protocol.EntityRef{Kind: source.Kind, ID: srcID}
	dst := protocol.EntityRef{Kind: target.Kind, ID: dstID}
	if src.Kind == dst.Kind && src.ID == dst.ID {
		return CanonicalLink{}, errRefused(fmt.Sprintf("entity cannot link to itself (%s:%s)", src.Kind, src.ID))
	}
	if err := validateLinkDirection(src.Kind, kind, dst.Kind); err != nil {
		return CanonicalLink{}, err
	}
	if kind.IsSymmetric() {
		src, dst = NormalizeEntityPair(src, dst)
	}
	var cleanedReason *string
	if reason != nil {
		t := strings.TrimSpace(*reason)
		if t != "" {
			cleanedReason = &t
		}
	}
	if origin == protocol.LinkOriginAgent {
		if kind.IsSystemSlot() {
			return CanonicalLink{}, errRefused(fmt.Sprintf("agent discovery cannot bind internal slot relation %s", kind))
		}
		if cleanedReason == nil {
			return CanonicalLink{}, errRefused(fmt.Sprintf("agent-discovered %s link requires a non-empty reason", kind))
		}
	}
	return CanonicalLink{
		Source:    src,
		Kind:      kind,
		Target:    dst,
		Origin:    origin,
		Reason:    cleanedReason,
		CreatedBy: createdBy,
		CreatedAt: createdAt,
	}, nil
}

func syntheticLinkID(sourceKind, sourceID, kind, targetKind, targetID string) string {
	return sourceKind + ":" + sourceID + ":" + kind + ":" + targetKind + ":" + targetID
}

func clearPrimarySlotExec(ctx context.Context, exec db.Executor, sourceKind, sourceID, kind string) error {
	return sqliteQ(exec).LinkClearPrimarySlot(ctx, sqlitegen.LinkClearPrimarySlotParams{
		SourceKind: sourceKind, SourceID: sourceID, Kind: kind,
	})
}

func upsertLinkExec(ctx context.Context, exec db.Executor, link CanonicalLink) (protocol.EntityLink, error) {
	if link.Kind.IsPrimarySlot() {
		if err := clearPrimarySlotExec(ctx, exec, string(link.Source.Kind), link.Source.ID, string(link.Kind)); err != nil {
			return protocol.EntityLink{}, wrapErr("entity_link.clear_primary_slot", err)
		}
	}
	err := sqliteQ(exec).LinkUpsert(ctx, sqlitegen.LinkUpsertParams{
		SourceKind: string(link.Source.Kind), SourceID: link.Source.ID,
		Kind: string(link.Kind), TargetKind: string(link.Target.Kind), TargetID: link.Target.ID,
		Origin: string(link.Origin), Reason: nullString(link.Reason),
		CreatedBy: link.CreatedBy, CreatedAt: link.CreatedAt,
	})
	if err != nil {
		return protocol.EntityLink{}, wrapErr("entity_link.upsert", err)
	}
	return protocol.EntityLink{
		ID:         syntheticLinkID(string(link.Source.Kind), link.Source.ID, string(link.Kind), string(link.Target.Kind), link.Target.ID),
		SourceKind: link.Source.Kind,
		SourceId:   link.Source.ID,
		Kind:       link.Kind,
		TargetKind: link.Target.Kind,
		TargetId:   link.Target.ID,
		Origin:     link.Origin,
		Reason:     link.Reason,
		CreatedBy:  link.CreatedBy,
		CreatedAt:  link.CreatedAt,
	}, nil
}

func deleteForEntityExec(ctx context.Context, exec db.Executor, kind protocol.EntityKind, id string) error {
	err := sqliteQ(exec).LinkDeleteForEntity(ctx, sqlitegen.LinkDeleteForEntityParams{
		EntityKind: string(kind), EntityID: id,
	})
	return wrapErr("entity_link.delete_for_entity", err)
}

func resolveIssueNumbersMap(ctx context.Context, exec db.Executor, ids []string) (map[string]string, error) {
	var nums []int64
	for _, raw := range ids {
		trimmed := strings.TrimPrefix(strings.TrimSpace(raw), "#")
		if trimmed == "" {
			continue
		}
		if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			nums = append(nums, n)
		}
	}
	out := make(map[string]string, len(nums))
	if len(nums) == 0 {
		return out, nil
	}
	q := sqliteQ(exec)
	for start := 0; start < len(nums); start += MaxSQLBindParams {
		chunk := nums[start:min(start+MaxSQLBindParams, len(nums))]
		rows, err := q.LinkResolveIssueNumbers(ctx, chunk)
		if err != nil {
			return nil, wrapErr("entity_link.resolve_issue_nums", err)
		}
		for _, r := range rows {
			out[strconv.FormatInt(r.Number, 10)] = r.ID
		}
	}
	return out, nil
}

func replaceParsedLinksConn(ctx context.Context, exec db.Executor, source protocol.EntityRef, links []protocol.NoteLinkRef, createdBy string, createdAt int64) error {
	q := sqliteQ(exec)
	if err := q.LinkDeleteParsedBySource(ctx, sqlitegen.LinkDeleteParsedBySourceParams{
		SourceKind: string(source.Kind), SourceID: source.ID,
	}); err != nil {
		return wrapErr("entity_link.replace_parsed.delete", err)
	}
	if len(links) == 0 {
		return nil
	}
	var issueCandidates []string
	for _, l := range links {
		if l.Kind == protocol.EntityKindIssue {
			issueCandidates = append(issueCandidates, l.ID)
		}
	}
	issueNumMap, err := resolveIssueNumbersMap(ctx, exec, issueCandidates)
	if err != nil {
		return err
	}

	type dedupKey struct {
		kind, targetKind, targetID string
	}
	seen := make(map[dedupKey]struct{}, len(links))
	var rows []CanonicalLink
	for _, raw := range links {
		trimmed := strings.TrimSpace(raw.ID)
		if trimmed == "" {
			continue
		}
		targetID := trimmed
		if raw.Kind == protocol.EntityKindIssue {
			numKey := strings.TrimPrefix(trimmed, "#")
			if resolved, ok := issueNumMap[numKey]; ok {
				targetID = resolved
			}
		}
		relKind := raw.Relation
		if source.Kind == protocol.EntityKindMessage && relKind == protocol.RelationKindLink {
			relKind = protocol.RelationKindMentions
		}
		canon, err := NewCanonicalLink(
			source, relKind, protocol.EntityRef{Kind: raw.Kind, ID: targetID},
			protocol.LinkOriginParsed, nil, createdBy, createdAt,
		)
		if err != nil {
			continue
		}
		k := dedupKey{kind: string(canon.Kind), targetKind: string(canon.Target.Kind), targetID: canon.Target.ID}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		rows = append(rows, canon)
	}
	for _, link := range rows {
		if err := q.LinkInsertIgnore(ctx, sqlitegen.LinkInsertIgnoreParams{
			SourceKind: string(link.Source.Kind), SourceID: link.Source.ID,
			Kind: string(link.Kind), TargetKind: string(link.Target.Kind), TargetID: link.Target.ID,
			Origin: string(link.Origin), Reason: nullString(link.Reason),
			CreatedBy: link.CreatedBy, CreatedAt: link.CreatedAt,
		}); err != nil {
			return wrapErr("entity_link.replace_parsed.insert", err)
		}
	}
	return nil
}

func setExplicitNoteOwner(ctx context.Context, exec db.Executor, ownerKind protocol.EntityKind, ownerID *string, noteID, createdBy string, at int64) error {
	if err := sqliteQ(exec).LinkDeleteExplicitNoteOwner(ctx, sqlitegen.LinkDeleteExplicitNoteOwnerParams{
		SourceKind: string(ownerKind), TargetID: noteID,
	}); err != nil {
		return wrapErr("entity_link.set_explicit_note_owner.delete", err)
	}
	if ownerID != nil {
		oid := strings.TrimSpace(*ownerID)
		if oid != "" {
			if canon, err := NewCanonicalLink(
				protocol.EntityRef{Kind: ownerKind, ID: oid},
				protocol.RelationKindLink,
				protocol.EntityRef{Kind: protocol.EntityKindNote, ID: noteID},
				protocol.LinkOriginExplicit, nil, createdBy, at,
			); err == nil {
				if _, err := upsertLinkExec(ctx, exec, canon); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func setPrimaryThreadConn(ctx context.Context, exec db.Executor, issueID, channelID string, at int64) error {
	canon, err := NewCanonicalLink(
		protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: issueID},
		protocol.RelationKindPrimaryThread,
		protocol.EntityRef{Kind: protocol.EntityKindChannel, ID: channelID},
		protocol.LinkOriginExplicit, nil, "system", at,
	)
	if err != nil {
		return err
	}
	_, err = upsertLinkExec(ctx, exec, canon)
	return err
}

func syncPrimaryProjectConn(ctx context.Context, exec db.Executor, subject protocol.EntityRef, project *string, createdBy string, at int64) error {
	trimmed := ""
	if project != nil {
		trimmed = strings.TrimSpace(*project)
	}
	if trimmed != "" {
		if primary, err := NewCanonicalLink(
			subject, protocol.RelationKindPrimaryProject,
			protocol.EntityRef{Kind: protocol.EntityKindProject, ID: trimmed},
			protocol.LinkOriginExplicit, nil, createdBy, at,
		); err == nil {
			if _, err := upsertLinkExec(ctx, exec, primary); err != nil {
				return err
			}
		}
		if member, err := NewCanonicalLink(
			subject, protocol.RelationKindInProject,
			protocol.EntityRef{Kind: protocol.EntityKindProject, ID: trimmed},
			protocol.LinkOriginExplicit, nil, createdBy, at,
		); err == nil {
			if _, err := upsertLinkExec(ctx, exec, member); err != nil {
				return err
			}
		}
		return nil
	}
	return wrapErr("entity_link.sync_primary_project.delete",
		clearPrimarySlotExec(ctx, exec, string(subject.Kind), subject.ID, string(protocol.RelationKindPrimaryProject)))
}

func replaceIssueRelationsConn(ctx context.Context, exec db.Executor, issueID string, relations []protocol.IssueRelation, createdBy string, at int64) error {
	if err := sqliteQ(exec).LinkDeleteExplicitIssueRelations(ctx, issueID); err != nil {
		return wrapErr("entity_link.replace_issue_relations.delete", err)
	}
	for _, rel := range relations {
		rk := protocol.RelationKindRelated
		if rel.Kind == protocol.IssueRelationKindDuplicate {
			rk = protocol.RelationKindDuplicate
		}
		canon, err := NewCanonicalLink(
			protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: issueID},
			rk,
			protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: rel.Issue},
			protocol.LinkOriginExplicit, nil, createdBy, at,
		)
		if err != nil {
			return err
		}
		if _, err := upsertLinkExec(ctx, exec, canon); err != nil {
			return err
		}
	}
	return nil
}

// EntityLinkService provides unified single-direction cross-system association persistence (`entity_link`).
type EntityLinkService struct {
	db *Database
}

func newEntityLinkService(d *Database) *EntityLinkService {
	return &EntityLinkService{db: d}
}

func (s *EntityLinkService) Upsert(ctx context.Context, link CanonicalLink) (protocol.EntityLink, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (protocol.EntityLink, error) {
		return upsertLinkExec(ctx, tx, link)
	})
	return res, err
}

func (s *EntityLinkService) Delete(ctx context.Context, source protocol.EntityRef, kind protocol.RelationKind, target protocol.EntityRef) error {
	src, dst := source, target
	if kind.IsSymmetric() {
		src, dst = NormalizeEntityPair(src, dst)
	}
	err := sqliteQ(s.db.writer()).LinkDelete(ctx, sqlitegen.LinkDeleteParams{
		SourceKind: string(src.Kind), SourceID: src.ID,
		Kind: string(kind), TargetKind: string(dst.Kind), TargetID: dst.ID,
	})
	return wrapErr("entity_link.delete", err)
}

func (s *EntityLinkService) DeleteForEntity(ctx context.Context, kind protocol.EntityKind, id string) error {
	return deleteForEntityExec(ctx, s.db.writer(), kind, id)
}

func (s *EntityLinkService) DeleteForEntityInTx(ctx context.Context, tx *db.Tx, kind protocol.EntityKind, id string) error {
	return deleteForEntityExec(ctx, tx, kind, id)
}

func (s *EntityLinkService) SetPrimaryThreadInTx(ctx context.Context, tx *db.Tx, issueID, channelID string, at int64) error {
	return setPrimaryThreadConn(ctx, tx, issueID, channelID, at)
}

func (s *EntityLinkService) ReplaceParsedLinks(ctx context.Context, source protocol.EntityRef, links []protocol.NoteLinkRef, createdBy string, createdAt int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		return struct{}{}, replaceParsedLinksConn(ctx, tx, source, links, createdBy, createdAt)
	})
	return err
}

func (s *EntityLinkService) ReplaceParsedLinksInTx(ctx context.Context, tx *db.Tx, source protocol.EntityRef, links []protocol.NoteLinkRef, createdBy string, createdAt int64) error {
	return replaceParsedLinksConn(ctx, tx, source, links, createdBy, createdAt)
}

func (s *EntityLinkService) SyncPrimaryProjectInTx(ctx context.Context, tx *db.Tx, subject protocol.EntityRef, project *string, createdBy string, at int64) error {
	return syncPrimaryProjectConn(ctx, tx, subject, project, createdBy, at)
}

func (s *EntityLinkService) ReplaceIssueRelations(ctx context.Context, issueID string, relations []protocol.IssueRelation, createdBy string, at int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		return struct{}{}, replaceIssueRelationsConn(ctx, tx, issueID, relations, createdBy, at)
	})
	return err
}

func (s *EntityLinkService) ReplaceIssueRelationsInTx(ctx context.Context, tx *db.Tx, issueID string, relations []protocol.IssueRelation, createdBy string, at int64) error {
	return replaceIssueRelationsConn(ctx, tx, issueID, relations, createdBy, at)
}
