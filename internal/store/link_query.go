package store

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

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

func (s *EntityLinkService) ListForEntity(ctx context.Context, req protocol.EntityLinkListRequest) (protocol.EntityLinkListResult, error) {
	exec := s.db.reader()
	var kindAny, originAny any
	if req.Kind != nil {
		kindAny = string(*req.Kind)
	}
	if req.Origin != nil {
		originAny = string(*req.Origin)
	}
	q := sqliteQ(exec)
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
			rows, err := q.LinkResolveNotesByIDs(ctx, chunk)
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
			rows, err := q.LinkResolveIssuesByIDs(ctx, chunk)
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
		rows, err := q.LinkResolveIssuesByNumbers(ctx, missingNums[start:end])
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
			rows, err := q.LinkResolveChannelsByIDs(ctx, chunk)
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
