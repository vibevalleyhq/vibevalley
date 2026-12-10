package store

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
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
	arg := sqlitegen.LinkClearPrimarySlotParams{SourceKind: sourceKind, SourceID: sourceID, Kind: kind}
	if isPostgres(exec) {
		return pgLinkClearPrimarySlot(ctx, exec, arg)
	}
	return sqliteQ(exec).LinkClearPrimarySlot(ctx, arg)
}

func upsertLinkExec(ctx context.Context, exec db.Executor, link CanonicalLink) (protocol.EntityLink, error) {
	if link.Kind.IsPrimarySlot() {
		if err := clearPrimarySlotExec(ctx, exec, string(link.Source.Kind), link.Source.ID, string(link.Kind)); err != nil {
			return protocol.EntityLink{}, wrapErr("entity_link.clear_primary_slot", err)
		}
	}
	arg := sqlitegen.LinkUpsertParams{
		SourceKind: string(link.Source.Kind), SourceID: link.Source.ID,
		Kind: string(link.Kind), TargetKind: string(link.Target.Kind), TargetID: link.Target.ID,
		Origin: string(link.Origin), Reason: nullString(link.Reason),
		CreatedBy: link.CreatedBy, CreatedAt: link.CreatedAt,
	}
	var err error
	if isPostgres(exec) {
		err = pgLinkUpsert(ctx, exec, arg)
	} else {
		err = sqliteQ(exec).LinkUpsert(ctx, arg)
	}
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
	arg := sqlitegen.LinkDeleteForEntityParams{EntityKind: string(kind), EntityID: id}
	var err error
	if isPostgres(exec) {
		err = pgLinkDeleteForEntity(ctx, exec, arg)
	} else {
		err = sqliteQ(exec).LinkDeleteForEntity(ctx, arg)
	}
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
		end := min(start+MaxSQLBindParams, len(nums))
		chunk := nums[start:end]
		var (
			rows []sqlitegen.LinkResolveIssueNumbersRow
			err  error
		)
		if isPostgres(exec) {
			rows, err = pgLinkResolveIssueNumbers(ctx, exec, chunk)
		} else {
			rows, err = sqliteQ(exec).LinkResolveIssueNumbers(ctx, chunk)
		}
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
	delArg := sqlitegen.LinkDeleteParsedBySourceParams{SourceKind: string(source.Kind), SourceID: source.ID}
	var delErr error
	if isPostgres(exec) {
		delErr = pgLinkDeleteParsedBySource(ctx, exec, delArg)
	} else {
		delErr = sqliteQ(exec).LinkDeleteParsedBySource(ctx, delArg)
	}
	if delErr != nil {
		return wrapErr("entity_link.replace_parsed.delete", delErr)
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
		arg := sqlitegen.LinkInsertIgnoreParams{
			SourceKind: string(link.Source.Kind), SourceID: link.Source.ID,
			Kind: string(link.Kind), TargetKind: string(link.Target.Kind), TargetID: link.Target.ID,
			Origin: string(link.Origin), Reason: nullString(link.Reason),
			CreatedBy: link.CreatedBy, CreatedAt: link.CreatedAt,
		}
		if isPostgres(exec) {
			err = pgLinkInsertIgnore(ctx, exec, arg)
		} else {
			err = sqliteQ(exec).LinkInsertIgnore(ctx, arg)
		}
		if err != nil {
			return wrapErr("entity_link.replace_parsed.insert", err)
		}
	}
	return nil
}

func setExplicitNoteOwner(ctx context.Context, exec db.Executor, ownerKind protocol.EntityKind, ownerID *string, noteID, createdBy string, at int64) error {
	delArg := sqlitegen.LinkDeleteExplicitNoteOwnerParams{SourceKind: string(ownerKind), TargetID: noteID}
	var delErr error
	if isPostgres(exec) {
		delErr = pgLinkDeleteExplicitNoteOwner(ctx, exec, delArg)
	} else {
		delErr = sqliteQ(exec).LinkDeleteExplicitNoteOwner(ctx, delArg)
	}
	if delErr != nil {
		return wrapErr("entity_link.set_explicit_note_owner.delete", delErr)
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
	var delErr error
	if isPostgres(exec) {
		delErr = pgLinkDeleteExplicitIssueRelations(ctx, exec, issueID)
	} else {
		delErr = sqliteQ(exec).LinkDeleteExplicitIssueRelations(ctx, issueID)
	}
	if delErr != nil {
		return wrapErr("entity_link.replace_issue_relations.delete", delErr)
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
	exec := s.db.writer()
	arg := sqlitegen.LinkDeleteParams{
		SourceKind: string(src.Kind), SourceID: src.ID,
		Kind: string(kind), TargetKind: string(dst.Kind), TargetID: dst.ID,
	}
	var err error
	if isPostgres(exec) {
		err = pgLinkDelete(ctx, exec, arg)
	} else {
		err = sqliteQ(exec).LinkDelete(ctx, arg)
	}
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
	exec := s.db.reader()
	arg := sqlitegen.LinkFindPrimarySourceParams{
		TargetKind: string(targetKind), TargetID: targetID, Kind: string(kind),
	}
	var (
		srcID string
		err   error
	)
	if isPostgres(exec) {
		srcID, err = pgLinkFindPrimarySource(ctx, exec, arg)
	} else {
		srcID, err = sqliteQ(exec).LinkFindPrimarySource(ctx, arg)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("entity_link.find_primary_source", err)
	}
	return &srcID, nil
}

func (s *EntityLinkService) ListLinksByKind(ctx context.Context, kind protocol.RelationKind) ([]LinkTriple, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.LinkListByKindRow
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgLinkListByKind(ctx, exec, string(kind))
	} else {
		rows, err = sqliteQ(exec).LinkListByKind(ctx, string(kind))
	}
	if err != nil {
		return nil, wrapErr("entity_link.list_by_kind", err)
	}
	var out []LinkTriple
	for _, r := range rows {
		if _, err := parseEnum("entity_link.source_kind", r.SourceKind, protocol.ParseEntityKind); err != nil {
			return nil, err
		}
		out = append(out, LinkTriple{SourceKind: r.SourceKind, SourceID: r.SourceID, TargetID: r.TargetID})
	}
	return out, nil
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

func listLinkSourceIDsExec(ctx context.Context, exec db.Executor, sourceKind, targetKind, targetID string) ([]string, error) {
	arg := sqlitegen.LinkListSourceIDsBySourceKindTargetParams{
		SourceKind: sourceKind, TargetKind: targetKind, TargetID: targetID,
	}
	if isPostgres(exec) {
		return pgLinkListSourceIDsBySourceKindTarget(ctx, exec, arg)
	}
	return sqliteQ(exec).LinkListSourceIDsBySourceKindTarget(ctx, arg)
}

func (s *EntityLinkService) LinkedChannelIDsForNote(ctx context.Context, noteID string) ([]string, error) {
	exec := s.db.reader()
	seen := make(map[string]struct{})

	directIDs, err := listLinkSourceIDsExec(ctx, exec, string(protocol.EntityKindChannel), string(protocol.EntityKindNote), noteID)
	if err != nil {
		return nil, wrapErr("entity_link.linked_channels.direct", err)
	}
	for _, cid := range directIDs {
		seen[cid] = struct{}{}
	}
	msgIDs, err := listLinkSourceIDsExec(ctx, exec, string(protocol.EntityKindMessage), string(protocol.EntityKindNote), noteID)
	if err != nil {
		return nil, wrapErr("entity_link.linked_channels.msgs", err)
	}

	chIDs, err := queryChunked(msgIDs, func(chunk []string) ([]string, error) {
		if isPostgres(exec) {
			part, err := pgLinkChannelIDsByMessageIDs(ctx, exec, chunk)
			return part, wrapErr("entity_link.linked_channels.msg_ch", err)
		}
		part, err := sqliteQ(exec).LinkChannelIDsByMessageIDs(ctx, chunk)
		return part, wrapErr("entity_link.linked_channels.msg_ch", err)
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
	var (
		outgoingRaw []sqlitegen.EntityLink
		backlinkRaw []sqlitegen.EntityLink
		err         error
	)
	if isPostgres(exec) {
		outgoingRaw, backlinkRaw, err = pgLinkListForEntity(ctx, exec, req)
		if err != nil {
			return protocol.EntityLinkListResult{}, err
		}
	} else {
		var kindAny, originAny any
		if req.Kind != nil {
			kindAny = string(*req.Kind)
		}
		if req.Origin != nil {
			originAny = string(*req.Origin)
		}
		q := sqliteQ(exec)
		outgoingRaw, err = q.LinkListOutgoing(ctx, sqlitegen.LinkListOutgoingParams{
			SourceKind: string(req.EntityKind), SourceID: req.EntityId, Kind: kindAny, Origin: originAny,
		})
		if err != nil {
			return protocol.EntityLinkListResult{}, wrapErr("entity_link.list.outgoing", err)
		}
		backlinkRaw, err = q.LinkListBacklinks(ctx, sqlitegen.LinkListBacklinksParams{
			TargetKind: string(req.EntityKind), TargetID: req.EntityId, Kind: kindAny, Origin: originAny,
		})
		if err != nil {
			return protocol.EntityLinkListResult{}, wrapErr("entity_link.list.backlinks", err)
		}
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
		collect(r.TargetKind, r.TargetID)
	}
	for _, r := range backlinkRaw {
		collect(r.SourceKind, r.SourceID)
	}

	type noteMeta struct {
		title    string
		noteType protocol.NoteType
	}
	resolvedNotes := make(map[string]noteMeta, len(neededNotes))
	if len(neededNotes) > 0 {
		_, err := queryChunked(mapKeys(neededNotes), func(chunk []string) ([]struct{}, error) {
			var (
				rows []sqlitegen.LinkResolveNotesByIDsRow
				err  error
			)
			if isPostgres(exec) {
				rows, err = pgLinkResolveNotesByIDs(ctx, exec, chunk)
			} else {
				rows, err = sqliteQ(exec).LinkResolveNotesByIDs(ctx, chunk)
			}
			if err != nil {
				return nil, wrapErr("entity_link.resolve_notes", err)
			}
			for _, r := range rows {
				nt, err := parseEnum("note.note_type", r.NoteType, protocol.ParseNoteType)
				if err != nil {
					return nil, err
				}
				resolvedNotes[r.ID] = noteMeta{title: r.Title, noteType: nt}
			}
			return nil, nil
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
	recordIssue := func(id, title string, num int64) {
		issueByNum[strconv.FormatInt(num, 10)] = fmt.Sprintf("#%d %s", num, title)
		resolvedIssues[id] = issueMeta{title: title, number: num}
	}
	if len(neededIssues) > 0 {
		_, err := queryChunked(mapKeys(neededIssues), func(chunk []string) ([]struct{}, error) {
			var (
				rows []sqlitegen.LinkResolveIssuesByIDsRow
				err  error
			)
			if isPostgres(exec) {
				rows, err = pgLinkResolveIssuesByIDs(ctx, exec, chunk)
			} else {
				rows, err = sqliteQ(exec).LinkResolveIssuesByIDs(ctx, chunk)
			}
			if err != nil {
				return nil, wrapErr("entity_link.resolve_issues", err)
			}
			for _, r := range rows {
				recordIssue(r.ID, r.Title, r.Number)
			}
			return nil, nil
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
	for start := 0; start < len(missingNums); start += defaultInChunkSize {
		end := min(start+defaultInChunkSize, len(missingNums))
		chunk := missingNums[start:end]
		var (
			rows []sqlitegen.LinkResolveIssuesByNumbersRow
			err  error
		)
		if isPostgres(exec) {
			rows, err = pgLinkResolveIssuesByNumbers(ctx, exec, chunk)
		} else {
			rows, err = sqliteQ(exec).LinkResolveIssuesByNumbers(ctx, chunk)
		}
		if err != nil {
			return protocol.EntityLinkListResult{}, wrapErr("entity_link.resolve_issue_nums", err)
		}
		for _, r := range rows {
			recordIssue(r.ID, r.Title, r.Number)
		}
	}

	resolvedChannels := make(map[string]string, len(neededChannels))
	if len(neededChannels) > 0 {
		_, err := queryChunked(mapKeys(neededChannels), func(chunk []string) ([]struct{}, error) {
			var (
				rows []sqlitegen.LinkResolveChannelsByIDsRow
				err  error
			)
			if isPostgres(exec) {
				rows, err = pgLinkResolveChannelsByIDs(ctx, exec, chunk)
			} else {
				rows, err = sqliteQ(exec).LinkResolveChannelsByIDs(ctx, chunk)
			}
			if err != nil {
				return nil, wrapErr("entity_link.resolve_channels", err)
			}
			for _, r := range rows {
				ty, err := parseEnum("channel.type", r.Type, protocol.ParseChannelType)
				if err != nil {
					return nil, err
				}
				display := r.ID
				if r.Name.Valid && strings.TrimSpace(r.Name.String) != "" {
					display = "#" + r.Name.String
				} else if ty == protocol.ChannelTypeThread {
					display = "Thread " + r.ID
				}
				resolvedChannels[r.ID] = display
			}
			return nil, nil
		})
		if err != nil {
			return protocol.EntityLinkListResult{}, err
		}
	}

	resolveMeta := func(kind protocol.EntityKind, id string) (*string, *protocol.NoteType) {
		switch kind {
		case protocol.EntityKindNote:
			if m, ok := resolvedNotes[id]; ok {
				t, nt := m.title, m.noteType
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

	toWire := func(r sqlitegen.EntityLink, forTarget bool) (protocol.EntityLink, error) {
		sk, err := parseEnum("entity_link.source_kind", r.SourceKind, protocol.ParseEntityKind)
		if err != nil {
			return protocol.EntityLink{}, err
		}
		tk, err := parseEnum("entity_link.target_kind", r.TargetKind, protocol.ParseEntityKind)
		if err != nil {
			return protocol.EntityLink{}, err
		}
		rk, err := parseEnum("entity_link.kind", r.Kind, protocol.ParseRelationKind)
		if err != nil {
			return protocol.EntityLink{}, err
		}
		org, err := parseEnum("entity_link.origin", r.Origin, protocol.ParseLinkOrigin)
		if err != nil {
			return protocol.EntityLink{}, err
		}
		var title *string
		var nt *protocol.NoteType
		if forTarget {
			title, nt = resolveMeta(tk, r.TargetID)
		} else {
			title, nt = resolveMeta(sk, r.SourceID)
		}
		return protocol.EntityLink{
			ID:         syntheticLinkID(string(sk), r.SourceID, string(rk), string(tk), r.TargetID),
			SourceKind: sk, SourceId: r.SourceID, Kind: rk, TargetKind: tk, TargetId: r.TargetID,
			Origin: org, Reason: optStringPtr(r.Reason), CreatedBy: r.CreatedBy,
			Title: title, NoteType: nt, CreatedAt: r.CreatedAt,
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
		if slices.Contains(relationsMap[ownerID], rel) {
			return
		}
		relationsMap[ownerID] = append(relationsMap[ownerID], rel)
	}

	chunkSize := MaxSQLBindParams - 5
	for start := 0; start < len(issueIDs); start += chunkSize {
		end := min(start+chunkSize, len(issueIDs))
		chunk := issueIDs[start:end]

		var (
			outRaw  []sqlitegen.EntityLink
			backRaw []sqlitegen.EntityLink
			err     error
		)
		if isPostgres(exec) {
			outRaw, backRaw, err = pgLinkHydrateIssues(ctx, exec, chunk)
			if err != nil {
				return err
			}
		} else {
			q := sqliteQ(exec)
			outRaw, err = q.LinkListIssueHydrateOutgoing(ctx, chunk)
			if err != nil {
				return wrapErr("entity_link.hydrate.out", err)
			}
			backRaw, err = q.LinkListIssueHydrateBacklinks(ctx, chunk)
			if err != nil {
				return wrapErr("entity_link.hydrate.back", err)
			}
		}

		for _, r := range outRaw {
			rk := protocol.RelationKind(r.Kind)
			tk := protocol.EntityKind(r.TargetKind)
			switch {
			case rk == protocol.RelationKindRelated && tk == protocol.EntityKindIssue:
				addRel(r.SourceID, protocol.IssueRelation{Kind: protocol.IssueRelationKindRelated, Issue: r.TargetID})
			case rk == protocol.RelationKindDuplicate && tk == protocol.EntityKindIssue:
				addRel(r.SourceID, protocol.IssueRelation{Kind: protocol.IssueRelationKindDuplicate, Issue: r.TargetID})
			case rk == protocol.RelationKindPrimaryProject && tk == protocol.EntityKindProject:
				primaryProjects[r.SourceID] = r.TargetID
				if projectsMap[r.SourceID] == nil {
					projectsMap[r.SourceID] = make(map[string]struct{})
				}
				projectsMap[r.SourceID][r.TargetID] = struct{}{}
			case rk == protocol.RelationKindInProject && tk == protocol.EntityKindProject:
				if projectsMap[r.SourceID] == nil {
					projectsMap[r.SourceID] = make(map[string]struct{})
				}
				projectsMap[r.SourceID][r.TargetID] = struct{}{}
			}
		}

		for _, r := range backRaw {
			if protocol.EntityKind(r.SourceKind) != protocol.EntityKindIssue {
				continue
			}
			k := protocol.IssueRelationKindRelated
			if protocol.RelationKind(r.Kind) == protocol.RelationKindDuplicate {
				k = protocol.IssueRelationKindDuplicate
			}
			addRel(r.TargetID, protocol.IssueRelation{Kind: k, Issue: r.SourceID})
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
			if repo != "" && !slices.Contains(projects, repo) {
				projects = append([]string{repo}, projects...)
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
