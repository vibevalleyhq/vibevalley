package storesql

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

var entityLinkPK = []string{"source_kind", "source_id", "kind", "target_kind", "target_id"}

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

func setCanonicalLink(s *db.RowSetter, link CanonicalLink) {
	s.Set("source_kind", db.TextVal(string(link.Source.Kind))).
		Set("source_id", db.TextVal(link.Source.ID)).
		Set("kind", db.TextVal(string(link.Kind))).
		Set("target_kind", db.TextVal(string(link.Target.Kind))).
		Set("target_id", db.TextVal(link.Target.ID)).
		Set("origin", db.TextVal(string(link.Origin))).
		Set("reason", db.OptTextVal(link.Reason)).
		Set("created_by", db.TextVal(link.CreatedBy)).
		Set("created_at", db.IntVal(link.CreatedAt))
}

func canonicalLinkSetter(link CanonicalLink) *db.RowSetter {
	s := db.NewSetter()
	setCanonicalLink(s, link)
	return s
}

func entityLinkUpsertSpec() *db.UpsertSpec {
	return db.NewUpsertSpec().UpdateCols("origin", "reason", "created_by", "created_at")
}

type entityLinkRow struct {
	sourceKind string
	sourceID   string
	kind       string
	targetKind string
	targetID   string
	origin     string
	reason     sql.NullString
	createdBy  string
	createdAt  int64
}

func scanEntityLinkRows(rows *sql.Rows) ([]entityLinkRow, error) {
	defer rows.Close()
	var out []entityLinkRow
	for rows.Next() {
		var r entityLinkRow
		if err := rows.Scan(
			&r.sourceKind, &r.sourceID, &r.kind, &r.targetKind, &r.targetID,
			&r.origin, &r.reason, &r.createdBy, &r.createdAt,
		); err != nil {
			return nil, wrapErr("entity_link.scan", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("entity_link.rows", rows.Err())
}

func upsertLinkExec(ctx context.Context, exec db.Executor, link CanonicalLink) (protocol.EntityLink, error) {
	if link.Kind.IsPrimarySlot() {
		_, err := db.From(tblEntityLink).
			WhereEq("source_kind", db.TextVal(string(link.Source.Kind))).
			WhereEq("source_id", db.TextVal(link.Source.ID)).
			WhereEq("kind", db.TextVal(string(link.Kind))).
			Delete(ctx, exec)
		if err != nil {
			return protocol.EntityLink{}, wrapErr("entity_link.clear_primary_slot", err)
		}
	}
	if _, err := db.ExecUpsert(ctx, exec, tblEntityLink, entityLinkPK, canonicalLinkSetter(link), entityLinkUpsertSpec()); err != nil {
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
	_, err := db.From(tblEntityLink).WhereAny(func(q *db.Query) {
		q.WhereAll(func(sub *db.Query) {
			sub.WhereEq("source_kind", db.TextVal(string(kind))).WhereEq("source_id", db.TextVal(id))
		}).WhereAll(func(sub *db.Query) {
			sub.WhereEq("target_kind", db.TextVal(string(kind))).WhereEq("target_id", db.TextVal(id))
		})
	}).Delete(ctx, exec)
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
	for start := 0; start < len(nums); start += MaxSQLBindParams {
		end := start + MaxSQLBindParams
		if end > len(nums) {
			end = len(nums)
		}
		chunk := nums[start:end]
		vals := make([]db.Val, len(chunk))
		for i, n := range chunk {
			vals[i] = db.IntVal(n)
		}
		rq := db.NewRawQuery(exec.Backend())
		rq.SQL(`SELECT "number", "id" FROM "issue" WHERE "number" IN (`).BindList(vals).SQL(`)`)
		rows, err := rq.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("entity_link.resolve_issue_nums", err)
		}
		for rows.Next() {
			var num int64
			var id string
			if err := rows.Scan(&num, &id); err != nil {
				rows.Close()
				return nil, wrapErr("entity_link.resolve_issue_nums.scan", err)
			}
			out[strconv.FormatInt(num, 10)] = id
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, wrapErr("entity_link.resolve_issue_nums.rows", err)
		}
	}
	return out, nil
}

func replaceParsedLinksConn(ctx context.Context, exec db.Executor, source protocol.EntityRef, links []protocol.NoteLinkRef, createdBy string, createdAt int64) error {
	if _, err := db.From(tblEntityLink).
		WhereEq("source_kind", db.TextVal(string(source.Kind))).
		WhereEq("source_id", db.TextVal(source.ID)).
		WhereEq("origin", db.TextVal(string(protocol.LinkOriginParsed))).
		Delete(ctx, exec); err != nil {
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
			source,
			relKind,
			protocol.EntityRef{Kind: raw.Kind, ID: targetID},
			protocol.LinkOriginParsed,
			nil,
			createdBy,
			createdAt,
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
	if len(rows) == 0 {
		return nil
	}
	_, err = db.ExecInsertAllOnConflict(ctx, exec, tblEntityLink, entityLinkPK, rows, setCanonicalLink, db.NewUpsertSpec(), true)
	return wrapErr("entity_link.replace_parsed.insert", err)
}

func setExplicitNoteOwner(ctx context.Context, exec db.Executor, ownerKind protocol.EntityKind, ownerID *string, noteID, createdBy string, at int64) error {
	if _, err := db.From(tblEntityLink).
		WhereEq("source_kind", db.TextVal(string(ownerKind))).
		WhereEq("target_kind", db.TextVal(string(protocol.EntityKindNote))).
		WhereEq("target_id", db.TextVal(noteID)).
		WhereEq("kind", db.TextVal(string(protocol.RelationKindLink))).
		WhereEq("origin", db.TextVal(string(protocol.LinkOriginExplicit))).
		Delete(ctx, exec); err != nil {
		return wrapErr("entity_link.set_explicit_note_owner.delete", err)
	}
	if ownerID != nil {
		oid := strings.TrimSpace(*ownerID)
		if oid != "" {
			if canon, err := NewCanonicalLink(
				protocol.EntityRef{Kind: ownerKind, ID: oid},
				protocol.RelationKindLink,
				protocol.EntityRef{Kind: protocol.EntityKindNote, ID: noteID},
				protocol.LinkOriginExplicit,
				nil,
				createdBy,
				at,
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
		protocol.LinkOriginExplicit,
		nil,
		"system",
		at,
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
	_, err := db.From(tblEntityLink).
		WhereEq("source_kind", db.TextVal(string(subject.Kind))).
		WhereEq("source_id", db.TextVal(subject.ID)).
		WhereEq("kind", db.TextVal(string(protocol.RelationKindPrimaryProject))).
		Delete(ctx, exec)
	return wrapErr("entity_link.sync_primary_project.delete", err)
}

func replaceIssueRelationsConn(ctx context.Context, exec db.Executor, issueID string, relations []protocol.IssueRelation, createdBy string, at int64) error {
	relKinds := []string{string(protocol.RelationKindRelated), string(protocol.RelationKindDuplicate)}
	if _, err := db.From(tblEntityLink).
		WhereEq("origin", db.TextVal(string(protocol.LinkOriginExplicit))).
		WhereAny(func(q *db.Query) {
			q.WhereAll(func(sub *db.Query) {
				sub.WhereEq("source_kind", db.TextVal(string(protocol.EntityKindIssue))).
					WhereEq("source_id", db.TextVal(issueID)).
					WhereEq("target_kind", db.TextVal(string(protocol.EntityKindIssue))).
					WhereInStrings("kind", relKinds)
			}).WhereAll(func(sub *db.Query) {
				sub.WhereEq("target_kind", db.TextVal(string(protocol.EntityKindIssue))).
					WhereEq("target_id", db.TextVal(issueID)).
					WhereEq("source_kind", db.TextVal(string(protocol.EntityKindIssue))).
					WhereInStrings("kind", relKinds)
			})
		}).Delete(ctx, exec); err != nil {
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
			protocol.LinkOriginExplicit,
			nil,
			createdBy,
			at,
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

// LinkTriple represents (SourceKind, SourceID, TargetID) from ListLinksByKind.
type LinkTriple struct {
	SourceKind string
	SourceID   string
	TargetID   string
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
	_, err := db.From(tblEntityLink).
		WhereEq("source_kind", db.TextVal(string(src.Kind))).
		WhereEq("source_id", db.TextVal(src.ID)).
		WhereEq("kind", db.TextVal(string(kind))).
		WhereEq("target_kind", db.TextVal(string(dst.Kind))).
		WhereEq("target_id", db.TextVal(dst.ID)).
		Delete(ctx, s.db.writer())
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

func (s *EntityLinkService) FindPrimarySource(ctx context.Context, targetKind protocol.EntityKind, targetID string, kind protocol.RelationKind) (*string, error) {
	rows, err := db.From(tblEntityLink).
		WhereEq("target_kind", db.TextVal(string(targetKind))).
		WhereEq("target_id", db.TextVal(targetID)).
		WhereEq("kind", db.TextVal(string(kind))).
		Limit(1).
		QueryRows(ctx, s.db.reader(), "source_id")
	if err != nil {
		return nil, wrapErr("entity_link.find_primary_source", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("entity_link.find_primary_source.rows", rows.Err())
	}
	var srcID string
	if err := rows.Scan(&srcID); err != nil {
		return nil, wrapErr("entity_link.find_primary_source.scan", err)
	}
	return &srcID, nil
}

func (s *EntityLinkService) ListLinksByKind(ctx context.Context, kind protocol.RelationKind) ([]LinkTriple, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "source_kind", "source_id", "target_id" FROM "entity_link" WHERE "kind" = `).
		Bind(db.TextVal(string(kind))).
		SQL(` ORDER BY "created_at" ASC, "target_id" ASC`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("entity_link.list_by_kind", err)
	}
	defer rows.Close()
	var out []LinkTriple
	for rows.Next() {
		var t LinkTriple
		if err := rows.Scan(&t.SourceKind, &t.SourceID, &t.TargetID); err != nil {
			return nil, wrapErr("entity_link.list_by_kind.scan", err)
		}
		if _, err := parseEnum("entity_link.source_kind", t.SourceKind, protocol.ParseEntityKind); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, wrapErr("entity_link.list_by_kind.rows", rows.Err())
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

func (s *EntityLinkService) LinkedChannelIDsForNote(ctx context.Context, noteID string) ([]string, error) {
	exec := s.db.reader()
	seen := make(map[string]struct{})

	rows, err := db.From(tblEntityLink).
		WhereEq("source_kind", db.TextVal(string(protocol.EntityKindChannel))).
		WhereEq("target_kind", db.TextVal(string(protocol.EntityKindNote))).
		WhereEq("target_id", db.TextVal(noteID)).
		QueryRows(ctx, exec, "source_id")
	if err != nil {
		return nil, wrapErr("entity_link.linked_channels.direct", err)
	}
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			rows.Close()
			return nil, wrapErr("entity_link.linked_channels.direct.scan", err)
		}
		seen[cid] = struct{}{}
	}
	rows.Close()

	var msgIDs []string
	rows, err = db.From(tblEntityLink).
		WhereEq("source_kind", db.TextVal(string(protocol.EntityKindMessage))).
		WhereEq("target_kind", db.TextVal(string(protocol.EntityKindNote))).
		WhereEq("target_id", db.TextVal(noteID)).
		QueryRows(ctx, exec, "source_id")
	if err != nil {
		return nil, wrapErr("entity_link.linked_channels.msgs", err)
	}
	for rows.Next() {
		var mid string
		if err := rows.Scan(&mid); err != nil {
			rows.Close()
			return nil, wrapErr("entity_link.linked_channels.msgs.scan", err)
		}
		msgIDs = append(msgIDs, mid)
	}
	rows.Close()

	chIDs, err := queryChunked(msgIDs, func(chunk []string) ([]string, error) {
		r, err := db.From(tblChannelMessage).
			WhereInStrings("id", chunk).
			WhereNull("deleted_at").
			QueryRows(ctx, exec, "channel_id")
		if err != nil {
			return nil, wrapErr("entity_link.linked_channels.msg_ch", err)
		}
		defer r.Close()
		var part []string
		for r.Next() {
			var cid string
			if err := r.Scan(&cid); err != nil {
				return nil, wrapErr("entity_link.linked_channels.msg_ch.scan", err)
			}
			part = append(part, cid)
		}
		return part, wrapErr("entity_link.linked_channels.msg_ch.rows", r.Err())
	})
	if err != nil {
		return nil, err
	}
	for _, cid := range chIDs {
		seen[cid] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for cid := range seen {
		out = append(out, cid)
	}
	sort.Strings(out)
	return out, nil
}

func (s *EntityLinkService) ListForEntity(ctx context.Context, req protocol.EntityLinkListRequest) (protocol.EntityLinkListResult, error) {
	exec := s.db.reader()
	outQ := db.From(tblEntityLink).
		WhereEq("source_kind", db.TextVal(string(req.EntityKind))).
		WhereEq("source_id", db.TextVal(req.EntityId))
	backQ := db.From(tblEntityLink).
		WhereEq("target_kind", db.TextVal(string(req.EntityKind))).
		WhereEq("target_id", db.TextVal(req.EntityId))
	if req.Kind != nil {
		outQ.WhereEq("kind", db.TextVal(string(*req.Kind)))
		backQ.WhereEq("kind", db.TextVal(string(*req.Kind)))
	}
	if req.Origin != nil {
		outQ.WhereEq("origin", db.TextVal(string(*req.Origin)))
		backQ.WhereEq("origin", db.TextVal(string(*req.Origin)))
	}

	oRows, err := outQ.OrderAsc("created_at").QueryRows(ctx, exec)
	if err != nil {
		return protocol.EntityLinkListResult{}, wrapErr("entity_link.list.outgoing", err)
	}
	outgoingRaw, err := scanEntityLinkRows(oRows)
	if err != nil {
		return protocol.EntityLinkListResult{}, err
	}

	bRows, err := backQ.OrderAsc("created_at").QueryRows(ctx, exec)
	if err != nil {
		return protocol.EntityLinkListResult{}, wrapErr("entity_link.list.backlinks", err)
	}
	backlinkRaw, err := scanEntityLinkRows(bRows)
	if err != nil {
		return protocol.EntityLinkListResult{}, err
	}

	neededNotes := make(map[string]struct{})
	neededIssues := make(map[string]struct{})
	neededIssueNums := make(map[int64]struct{})
	neededChannels := make(map[string]struct{})

	collect := func(kindStr, id string) {
		switch protocol.EntityKind(kindStr) {
		case protocol.EntityKindNote:
			neededNotes[id] = struct{}{}
		case protocol.EntityKindIssue:
			neededIssues[id] = struct{}{}
			if n, err := strconv.ParseInt(strings.TrimPrefix(id, "#"), 10, 64); err == nil {
				neededIssueNums[n] = struct{}{}
			}
		case protocol.EntityKindChannel:
			neededChannels[id] = struct{}{}
		}
	}
	for _, r := range outgoingRaw {
		collect(r.targetKind, r.targetID)
	}
	for _, r := range backlinkRaw {
		collect(r.sourceKind, r.sourceID)
	}

	type noteMeta struct {
		title    string
		noteType protocol.NoteType
	}
	resolvedNotes := make(map[string]noteMeta, len(neededNotes))
	if len(neededNotes) > 0 {
		ids := mapKeys(neededNotes)
		_, err := queryChunked(ids, func(chunk []string) ([]struct{}, error) {
			r, err := db.From(tblNote).WhereInStrings("id", chunk).QueryRows(ctx, exec, "id", "title", "note_type")
			if err != nil {
				return nil, wrapErr("entity_link.resolve_notes", err)
			}
			defer r.Close()
			for r.Next() {
				var id, title, ntStr string
				if err := r.Scan(&id, &title, &ntStr); err != nil {
					return nil, wrapErr("entity_link.resolve_notes.scan", err)
				}
				nt, err := parseEnum("note.note_type", ntStr, protocol.ParseNoteType)
				if err != nil {
					return nil, err
				}
				resolvedNotes[id] = noteMeta{title: title, noteType: nt}
			}
			return nil, wrapErr("entity_link.resolve_notes.rows", r.Err())
		})
		if err != nil {
			return protocol.EntityLinkListResult{}, err
		}
	}

	type issueMeta struct {
		title  string
		number int64
	}
	resolvedIssues := make(map[string]issueMeta, len(neededIssues))
	issueByNum := make(map[string]string, len(neededIssueNums))
	if len(neededIssues) > 0 {
		ids := mapKeys(neededIssues)
		_, err := queryChunked(ids, func(chunk []string) ([]struct{}, error) {
			r, err := db.From(tblIssue).WhereInStrings("id", chunk).QueryRows(ctx, exec, "id", "title", "number")
			if err != nil {
				return nil, wrapErr("entity_link.resolve_issues", err)
			}
			defer r.Close()
			for r.Next() {
				var id, title string
				var num int64
				if err := r.Scan(&id, &title, &num); err != nil {
					return nil, wrapErr("entity_link.resolve_issues.scan", err)
				}
				issueByNum[strconv.FormatInt(num, 10)] = fmt.Sprintf("#%d %s", num, title)
				resolvedIssues[id] = issueMeta{title: title, number: num}
			}
			return nil, wrapErr("entity_link.resolve_issues.rows", r.Err())
		})
		if err != nil {
			return protocol.EntityLinkListResult{}, err
		}
	}
	var missingNums []int64
	for n := range neededIssueNums {
		if _, ok := issueByNum[strconv.FormatInt(n, 10)]; !ok {
			missingNums = append(missingNums, n)
		}
	}
	if len(missingNums) > 0 {
		for start := 0; start < len(missingNums); start += defaultInChunkSize {
			end := start + defaultInChunkSize
			if end > len(missingNums) {
				end = len(missingNums)
			}
			r, err := db.From(tblIssue).WhereInInts("number", missingNums[start:end]).QueryRows(ctx, exec, "id", "title", "number")
			if err != nil {
				return protocol.EntityLinkListResult{}, wrapErr("entity_link.resolve_issue_nums", err)
			}
			for r.Next() {
				var id, title string
				var num int64
				if err := r.Scan(&id, &title, &num); err != nil {
					r.Close()
					return protocol.EntityLinkListResult{}, wrapErr("entity_link.resolve_issue_nums.scan", err)
				}
				issueByNum[strconv.FormatInt(num, 10)] = fmt.Sprintf("#%d %s", num, title)
				resolvedIssues[id] = issueMeta{title: title, number: num}
			}
			r.Close()
		}
	}

	resolvedChannels := make(map[string]string, len(neededChannels))
	if len(neededChannels) > 0 {
		ids := mapKeys(neededChannels)
		_, err := queryChunked(ids, func(chunk []string) ([]struct{}, error) {
			r, err := db.From(tblChannel).WhereInStrings("id", chunk).QueryRows(ctx, exec, "id", "name", "type")
			if err != nil {
				return nil, wrapErr("entity_link.resolve_channels", err)
			}
			defer r.Close()
			for r.Next() {
				var id, tyStr string
				var name sql.NullString
				if err := r.Scan(&id, &name, &tyStr); err != nil {
					return nil, wrapErr("entity_link.resolve_channels.scan", err)
				}
				ty, err := parseEnum("channel.type", tyStr, protocol.ParseChannelType)
				if err != nil {
					return nil, err
				}
				display := id
				if name.Valid && strings.TrimSpace(name.String) != "" {
					display = "#" + name.String
				} else if ty == protocol.ChannelTypeThread {
					display = "Thread " + id
				}
				resolvedChannels[id] = display
			}
			return nil, wrapErr("entity_link.resolve_channels.rows", r.Err())
		})
		if err != nil {
			return protocol.EntityLinkListResult{}, err
		}
	}

	resolveMeta := func(kind protocol.EntityKind, id string) (*string, *protocol.NoteType) {
		switch kind {
		case protocol.EntityKindNote:
			if m, ok := resolvedNotes[id]; ok {
				t := m.title
				nt := m.noteType
				return &t, &nt
			}
		case protocol.EntityKindIssue:
			if m, ok := resolvedIssues[id]; ok {
				s := fmt.Sprintf("#%d %s", m.number, m.title)
				return &s, nil
			}
			if s, ok := issueByNum[id]; ok {
				v := s
				return &v, nil
			}
		case protocol.EntityKindChannel:
			if s, ok := resolvedChannels[id]; ok {
				v := s
				return &v, nil
			}
		case protocol.EntityKindProject:
			v := id
			return &v, nil
		}
		return nil, nil
	}

	toWire := func(r entityLinkRow, forTarget bool) (protocol.EntityLink, error) {
		sk, err := parseEnum("entity_link.source_kind", r.sourceKind, protocol.ParseEntityKind)
		if err != nil {
			return protocol.EntityLink{}, err
		}
		tk, err := parseEnum("entity_link.target_kind", r.targetKind, protocol.ParseEntityKind)
		if err != nil {
			return protocol.EntityLink{}, err
		}
		rk, err := parseEnum("entity_link.kind", r.kind, protocol.ParseRelationKind)
		if err != nil {
			return protocol.EntityLink{}, err
		}
		org, err := parseEnum("entity_link.origin", r.origin, protocol.ParseLinkOrigin)
		if err != nil {
			return protocol.EntityLink{}, err
		}
		var title *string
		var nt *protocol.NoteType
		if forTarget {
			title, nt = resolveMeta(tk, r.targetID)
		} else {
			title, nt = resolveMeta(sk, r.sourceID)
		}
		return protocol.EntityLink{
			ID:         syntheticLinkID(string(sk), r.sourceID, string(rk), string(tk), r.targetID),
			SourceKind: sk,
			SourceId:   r.sourceID,
			Kind:       rk,
			TargetKind: tk,
			TargetId:   r.targetID,
			Origin:     org,
			Reason:     optStringPtr(r.reason),
			CreatedBy:  r.createdBy,
			Title:      title,
			NoteType:   nt,
			CreatedAt:  r.createdAt,
		}, nil
	}

	outgoing := make([]protocol.EntityLink, 0, len(outgoingRaw))
	for _, r := range outgoingRaw {
		w, err := toWire(r, true)
		if err != nil {
			return protocol.EntityLinkListResult{}, err
		}
		outgoing = append(outgoing, w)
	}
	backlinks := make([]protocol.EntityLink, 0, len(backlinkRaw))
	for _, r := range backlinkRaw {
		w, err := toWire(r, false)
		if err != nil {
			return protocol.EntityLinkListResult{}, err
		}
		backlinks = append(backlinks, w)
	}
	return protocol.EntityLinkListResult{Outgoing: outgoing, Backlinks: backlinks}, nil
}

func hydrateIssueLinks(ctx context.Context, exec db.Executor, issues []protocol.Issue) error {
	if len(issues) == 0 {
		return nil
	}
	issueIDs := make([]string, len(issues))
	for i := range issues {
		issueIDs[i] = issues[i].Id
	}

	relationsMap := make(map[string][]protocol.IssueRelation)
	projectsMap := make(map[string]map[string]struct{})
	primaryProjects := make(map[string]string)

	addRel := func(ownerID string, rel protocol.IssueRelation) {
		for _, existing := range relationsMap[ownerID] {
			if existing == rel {
				return
			}
		}
		relationsMap[ownerID] = append(relationsMap[ownerID], rel)
	}

	chunkSize := MaxSQLBindParams - 5
	outKinds := []string{
		string(protocol.RelationKindRelated),
		string(protocol.RelationKindDuplicate),
		string(protocol.RelationKindPrimaryProject),
		string(protocol.RelationKindInProject),
	}
	backKinds := []string{
		string(protocol.RelationKindRelated),
		string(protocol.RelationKindDuplicate),
	}
	for start := 0; start < len(issueIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(issueIDs) {
			end = len(issueIDs)
		}
		chunk := issueIDs[start:end]

		oRows, err := db.From(tblEntityLink).
			WhereEq("source_kind", db.TextVal(string(protocol.EntityKindIssue))).
			WhereInStrings("source_id", chunk).
			WhereInStrings("kind", outKinds).
			OrderAsc("created_at").
			QueryRows(ctx, exec)
		if err != nil {
			return wrapErr("entity_link.hydrate.out", err)
		}
		outRaw, err := scanEntityLinkRows(oRows)
		if err != nil {
			return err
		}
		for _, r := range outRaw {
			rk := protocol.RelationKind(r.kind)
			tk := protocol.EntityKind(r.targetKind)
			switch {
			case rk == protocol.RelationKindRelated && tk == protocol.EntityKindIssue:
				addRel(r.sourceID, protocol.IssueRelation{Kind: protocol.IssueRelationKindRelated, Issue: r.targetID})
			case rk == protocol.RelationKindDuplicate && tk == protocol.EntityKindIssue:
				addRel(r.sourceID, protocol.IssueRelation{Kind: protocol.IssueRelationKindDuplicate, Issue: r.targetID})
			case rk == protocol.RelationKindPrimaryProject && tk == protocol.EntityKindProject:
				primaryProjects[r.sourceID] = r.targetID
				if projectsMap[r.sourceID] == nil {
					projectsMap[r.sourceID] = make(map[string]struct{})
				}
				projectsMap[r.sourceID][r.targetID] = struct{}{}
			case rk == protocol.RelationKindInProject && tk == protocol.EntityKindProject:
				if projectsMap[r.sourceID] == nil {
					projectsMap[r.sourceID] = make(map[string]struct{})
				}
				projectsMap[r.sourceID][r.targetID] = struct{}{}
			}
		}

		bRows, err := db.From(tblEntityLink).
			WhereEq("target_kind", db.TextVal(string(protocol.EntityKindIssue))).
			WhereInStrings("target_id", chunk).
			WhereInStrings("kind", backKinds).
			OrderAsc("created_at").
			QueryRows(ctx, exec)
		if err != nil {
			return wrapErr("entity_link.hydrate.back", err)
		}
		backRaw, err := scanEntityLinkRows(bRows)
		if err != nil {
			return err
		}
		for _, r := range backRaw {
			if protocol.EntityKind(r.sourceKind) != protocol.EntityKindIssue {
				continue
			}
			k := protocol.IssueRelationKindRelated
			if protocol.RelationKind(r.kind) == protocol.RelationKindDuplicate {
				k = protocol.IssueRelationKindDuplicate
			}
			addRel(r.targetID, protocol.IssueRelation{Kind: k, Issue: r.sourceID})
		}
	}

	for i := range issues {
		iss := &issues[i]
		iss.Relations = relationsMap[iss.Id]
		set := projectsMap[iss.Id]
		sorted := mapKeys(set)
		sort.Strings(sorted)
		primary, hasPrimary := primaryProjects[iss.Id]
		projects := make([]string, 0, len(sorted)+1)
		if hasPrimary {
			if _, ok := set[primary]; ok {
				projects = append(projects, primary)
			}
		}
		for _, p := range sorted {
			if !hasPrimary || p != primary {
				projects = append(projects, p)
			}
		}
		if iss.Repo != nil {
			repo := strings.TrimSpace(*iss.Repo)
			if repo != "" {
				found := false
				for _, p := range projects {
					if p == repo {
						found = true
						break
					}
				}
				if !found {
					projects = append([]string{repo}, projects...)
				}
			}
		}
		iss.Projects = projects
	}
	return nil
}

func mapKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
