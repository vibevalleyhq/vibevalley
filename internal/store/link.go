package store

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	domaincore "vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

func newStoreCanonicalLink(source protocol.EntityRef, kind protocol.RelationKind, target protocol.EntityRef, origin protocol.LinkOrigin, reason *string, createdBy string, createdAt int64) (domaincore.CanonicalLink, error) {
	link, err := domaincore.NewCanonicalLink(source, kind, target, origin, reason, createdBy, createdAt)
	if err != nil {
		return domaincore.CanonicalLink{}, errRefused(err.Error())
	}
	return link, nil
}

func syntheticLinkID(sourceKind, sourceID, kind, targetKind, targetID string) string {
	return sourceKind + ":" + sourceID + ":" + kind + ":" + targetKind + ":" + targetID
}

func clearPrimarySlotExec(ctx context.Context, exec db.Executor, sourceKind, sourceID, kind string) error {
	return sqliteQ(exec).LinkClearPrimarySlot(ctx, sqlitegen.LinkClearPrimarySlotParams{
		SourceKind: sourceKind, SourceID: sourceID, Kind: kind,
	})
}

func upsertLinkExec(ctx context.Context, exec db.Executor, link domaincore.CanonicalLink) (protocol.EntityLink, error) {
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
	var rows []domaincore.CanonicalLink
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
		canon, err := newStoreCanonicalLink(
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
			if canon, err := newStoreCanonicalLink(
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
	canon, err := newStoreCanonicalLink(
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
		if primary, err := newStoreCanonicalLink(
			subject, protocol.RelationKindPrimaryProject,
			protocol.EntityRef{Kind: protocol.EntityKindProject, ID: trimmed},
			protocol.LinkOriginExplicit, nil, createdBy, at,
		); err == nil {
			if _, err := upsertLinkExec(ctx, exec, primary); err != nil {
				return err
			}
		}
		if member, err := newStoreCanonicalLink(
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
		canon, err := newStoreCanonicalLink(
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

func (s *EntityLinkService) Upsert(ctx context.Context, link domaincore.CanonicalLink) (protocol.EntityLink, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (protocol.EntityLink, error) {
		return upsertLinkExec(ctx, tx, link)
	})
	return res, err
}

func (s *EntityLinkService) Delete(ctx context.Context, source protocol.EntityRef, kind protocol.RelationKind, target protocol.EntityRef) error {
	src, dst := source, target
	if kind.IsSymmetric() {
		src, dst = domaincore.NormalizeEntityPair(src, dst)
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

// LinkTriple represents (SourceKind, SourceID, TargetID) from ListLinksByKind.
type LinkTriple struct {
	SourceKind string
	SourceID   string
	TargetID   string
}

func (s *EntityLinkService) FindPrimarySource(ctx context.Context, targetKind protocol.EntityKind, targetID string, kind protocol.RelationKind) (*string, error) {
	srcID, err := sqliteQ(s.db.reader()).LinkFindPrimarySource(ctx, sqlitegen.LinkFindPrimarySourceParams{
		TargetKind: string(targetKind), TargetID: targetID, Kind: string(kind),
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("entity_link.find_primary_source", err)
	}
	return &srcID, nil
}

func (s *EntityLinkService) ListLinksByKind(ctx context.Context, kind protocol.RelationKind) ([]LinkTriple, error) {
	rows, err := sqliteQ(s.db.reader()).LinkListByKind(ctx, string(kind))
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

func listLinkSourceIDsExec(ctx context.Context, exec db.Executor, sourceKind, targetKind, targetID string) ([]string, error) {
	return sqliteQ(exec).LinkListSourceIDsBySourceKindTarget(ctx, sqlitegen.LinkListSourceIDsBySourceKindTargetParams{
		SourceKind: sourceKind, TargetKind: targetKind, TargetID: targetID,
	})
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

type linkNoteMeta struct {
	title    string
	noteType protocol.NoteType
}

type linkIssueMeta struct {
	title  string
	number int64
}

type linkEntityMetadata struct {
	notes      map[string]linkNoteMeta
	issues     map[string]linkIssueMeta
	issueByNum map[string]string
	channels   map[string]string
}

func (s *EntityLinkService) ListForEntity(ctx context.Context, req protocol.EntityLinkListRequest) (protocol.EntityLinkListResult, error) {
	var kindAny, originAny any
	if req.Kind != nil {
		kindAny = string(*req.Kind)
	}
	if req.Origin != nil {
		originAny = string(*req.Origin)
	}
	q := sqliteQ(s.db.reader())
	outgoingRaw, err := q.LinkListOutgoing(ctx, sqlitegen.LinkListOutgoingParams{
		SourceKind: string(req.EntityKind), SourceID: req.EntityId, Kind: kindAny, Origin: originAny,
	})
	if err != nil {
		return protocol.EntityLinkListResult{}, wrapErr("entity_link.list.outgoing", err)
	}
	backlinkRaw, err := q.LinkListBacklinks(ctx, sqlitegen.LinkListBacklinksParams{
		TargetKind: string(req.EntityKind), TargetID: req.EntityId, Kind: kindAny, Origin: originAny,
	})
	if err != nil {
		return protocol.EntityLinkListResult{}, wrapErr("entity_link.list.backlinks", err)
	}

	meta, err := resolveLinkEntityMetadata(ctx, q, outgoingRaw, backlinkRaw)
	if err != nil {
		return protocol.EntityLinkListResult{}, err
	}
	outgoing, err := buildWireEntityLinks(outgoingRaw, &meta, true)
	if err != nil {
		return protocol.EntityLinkListResult{}, err
	}
	backlinks, err := buildWireEntityLinks(backlinkRaw, &meta, false)
	if err != nil {
		return protocol.EntityLinkListResult{}, err
	}
	return protocol.EntityLinkListResult{Outgoing: outgoing, Backlinks: backlinks}, nil
}

func collectNeededLinkEntities(outgoingRaw, backlinkRaw []sqlitegen.EntityLink) (
	notes map[string]struct{},
	issues map[string]struct{},
	issueNums map[int64]struct{},
	channels map[string]struct{},
) {
	notes = make(map[string]struct{})
	issues = make(map[string]struct{})
	issueNums = make(map[int64]struct{})
	channels = make(map[string]struct{})

	add := func(kindStr, id string) {
		switch protocol.EntityKind(kindStr) {
		case protocol.EntityKindNote:
			notes[id] = struct{}{}
		case protocol.EntityKindIssue:
			issues[id] = struct{}{}
			if n, err := strconv.ParseInt(strings.TrimPrefix(id, "#"), 10, 64); err == nil {
				issueNums[n] = struct{}{}
			}
		case protocol.EntityKindChannel:
			channels[id] = struct{}{}
		}
	}
	for _, r := range outgoingRaw {
		add(r.TargetKind, r.TargetID)
	}
	for _, r := range backlinkRaw {
		add(r.SourceKind, r.SourceID)
	}
	return notes, issues, issueNums, channels
}

func resolveLinkEntityMetadata(
	ctx context.Context,
	q *sqlitegen.Queries,
	outgoingRaw, backlinkRaw []sqlitegen.EntityLink,
) (linkEntityMetadata, error) {
	neededNotes, neededIssues, neededIssueNums, neededChannels := collectNeededLinkEntities(outgoingRaw, backlinkRaw)

	notes, err := resolveLinkNotes(ctx, q, neededNotes)
	if err != nil {
		return linkEntityMetadata{}, err
	}
	issues, issueByNum, err := resolveLinkIssues(ctx, q, neededIssues, neededIssueNums)
	if err != nil {
		return linkEntityMetadata{}, err
	}
	channels, err := resolveLinkChannels(ctx, q, neededChannels)
	if err != nil {
		return linkEntityMetadata{}, err
	}
	return linkEntityMetadata{
		notes:      notes,
		issues:     issues,
		issueByNum: issueByNum,
		channels:   channels,
	}, nil
}

func resolveLinkNotes(ctx context.Context, q *sqlitegen.Queries, needed map[string]struct{}) (map[string]linkNoteMeta, error) {
	resolved := make(map[string]linkNoteMeta, len(needed))
	if len(needed) == 0 {
		return resolved, nil
	}
	_, err := queryChunked(mapKeys(needed), func(chunk []string) ([]struct{}, error) {
		rows, err := q.LinkResolveNotesByIDs(ctx, chunk)
		if err != nil {
			return nil, wrapErr("entity_link.resolve_notes", err)
		}
		for _, r := range rows {
			nt, err := parseEnum("note.note_type", r.NoteType, protocol.ParseNoteType)
			if err != nil {
				return nil, err
			}
			resolved[r.ID] = linkNoteMeta{title: r.Title, noteType: nt}
		}
		return nil, nil
	})
	return resolved, err
}

func resolveLinkIssues(
	ctx context.Context,
	q *sqlitegen.Queries,
	neededIDs map[string]struct{},
	neededNums map[int64]struct{},
) (map[string]linkIssueMeta, map[string]string, error) {
	resolved := make(map[string]linkIssueMeta, len(neededIDs))
	byNum := make(map[string]string, len(neededNums))
	record := func(id, title string, num int64) {
		byNum[strconv.FormatInt(num, 10)] = fmt.Sprintf("#%d %s", num, title)
		resolved[id] = linkIssueMeta{title: title, number: num}
	}
	if len(neededIDs) > 0 {
		_, err := queryChunked(mapKeys(neededIDs), func(chunk []string) ([]struct{}, error) {
			rows, err := q.LinkResolveIssuesByIDs(ctx, chunk)
			if err != nil {
				return nil, wrapErr("entity_link.resolve_issues", err)
			}
			for _, r := range rows {
				record(r.ID, r.Title, r.Number)
			}
			return nil, nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	var missingNums []int64
	for n := range neededNums {
		if _, ok := byNum[strconv.FormatInt(n, 10)]; !ok {
			missingNums = append(missingNums, n)
		}
	}
	for start := 0; start < len(missingNums); start += defaultInChunkSize {
		end := min(start+defaultInChunkSize, len(missingNums))
		rows, err := q.LinkResolveIssuesByNumbers(ctx, missingNums[start:end])
		if err != nil {
			return nil, nil, wrapErr("entity_link.resolve_issue_nums", err)
		}
		for _, r := range rows {
			record(r.ID, r.Title, r.Number)
		}
	}
	return resolved, byNum, nil
}

func resolveLinkChannels(ctx context.Context, q *sqlitegen.Queries, needed map[string]struct{}) (map[string]string, error) {
	resolved := make(map[string]string, len(needed))
	if len(needed) == 0 {
		return resolved, nil
	}
	_, err := queryChunked(mapKeys(needed), func(chunk []string) ([]struct{}, error) {
		rows, err := q.LinkResolveChannelsByIDs(ctx, chunk)
		if err != nil {
			return nil, wrapErr("entity_link.resolve_channels", err)
		}
		for _, r := range rows {
			ty, err := parseEnum("channel.type", r.Type, protocol.ParseChannelType)
			if err != nil {
				return nil, err
			}
			resolved[r.ID] = formatLinkChannelDisplay(r.ID, r.Name.Valid, r.Name.String, ty)
		}
		return nil, nil
	})
	return resolved, err
}

func formatLinkChannelDisplay(id string, nameValid bool, name string, ty protocol.ChannelType) string {
	if nameValid && strings.TrimSpace(name) != "" {
		return "#" + name
	}
	if ty == protocol.ChannelTypeThread {
		return "Thread " + id
	}
	return id
}

func lookupLinkEntityMeta(meta *linkEntityMetadata, kind protocol.EntityKind, id string) (*string, *protocol.NoteType) {
	switch kind {
	case protocol.EntityKindNote:
		if m, ok := meta.notes[id]; ok {
			t, nt := m.title, m.noteType
			return &t, &nt
		}
	case protocol.EntityKindIssue:
		if m, ok := meta.issues[id]; ok {
			s := fmt.Sprintf("#%d %s", m.number, m.title)
			return &s, nil
		}
		if s, ok := meta.issueByNum[id]; ok {
			v := s
			return &v, nil
		}
	case protocol.EntityKindChannel:
		if s, ok := meta.channels[id]; ok {
			v := s
			return &v, nil
		}
	case protocol.EntityKindProject:
		v := id
		return &v, nil
	}
	return nil, nil
}

func buildWireEntityLinks(rows []sqlitegen.EntityLink, meta *linkEntityMetadata, forTarget bool) ([]protocol.EntityLink, error) {
	out := make([]protocol.EntityLink, 0, len(rows))
	for _, r := range rows {
		w, err := buildWireEntityLink(r, meta, forTarget)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

func buildWireEntityLink(r sqlitegen.EntityLink, meta *linkEntityMetadata, forTarget bool) (protocol.EntityLink, error) {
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
		title, nt = lookupLinkEntityMeta(meta, tk, r.TargetID)
	} else {
		title, nt = lookupLinkEntityMeta(meta, sk, r.SourceID)
	}
	return protocol.EntityLink{
		ID:         syntheticLinkID(string(sk), r.SourceID, string(rk), string(tk), r.TargetID),
		SourceKind: sk, SourceId: r.SourceID, Kind: rk, TargetKind: tk, TargetId: r.TargetID,
		Origin: org, Reason: optStringPtr(r.Reason), CreatedBy: r.CreatedBy,
		Title: title, NoteType: nt, CreatedAt: r.CreatedAt,
	}, nil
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

	q := sqliteQ(exec)
	chunkSize := MaxSQLBindParams - 5
	for start := 0; start < len(issueIDs); start += chunkSize {
		chunk := issueIDs[start:min(start+chunkSize, len(issueIDs))]

		outRaw, err := q.LinkListIssueHydrateOutgoing(ctx, chunk)
		if err != nil {
			return wrapErr("entity_link.hydrate.out", err)
		}
		backRaw, err := q.LinkListIssueHydrateBacklinks(ctx, chunk)
		if err != nil {
			return wrapErr("entity_link.hydrate.back", err)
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
