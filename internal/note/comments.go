package note

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

var reCommentMention = regexp.MustCompile(`(?:^|[\s(])@([A-Za-z0-9_.-]{1,48})`)

// CommentRecord is the domain-neutral representation of a stored inline comment or reply row.
type CommentRecord struct {
	ID          string
	NoteID      protocol.NoteId
	ParentID    *string
	BlockID     string
	Quote       string
	CursorStart *string
	CursorEnd   *string
	StartOffset uint32
	EndOffset   uint32
	AuthorID    string
	AuthorName  string
	AuthorKind  protocol.ActorRefKind
	Body        string
	Mentions    []protocol.ActorRef
	Status      protocol.NoteCommentStatus
	CreatedAt   int64
	UpdatedAt   int64
	ResolvedAt  *int64
	ResolvedBy  *string
}

// CommentAnchor holds the resolved persistent CRDT cursors, clamped offsets, and quote snippet.
type CommentAnchor struct {
	BlockID     string
	StartOffset uint32
	EndOffset   uint32
	CursorStart *string
	CursorEnd   *string
	Quote       string
}

// ParseCommentMentions extracts @handle mentions from comment markdown prose.
func ParseCommentMentions(body string) []protocol.ActorRef {
	matches := reCommentMention.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return []protocol.ActorRef{}
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]protocol.ActorRef, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		handle := strings.TrimSpace(m[1])
		if handle == "" {
			continue
		}
		low := strings.ToLower(handle)
		if _, dup := seen[low]; dup {
			continue
		}
		seen[low] = struct{}{}
		kind := protocol.ActorRefKindAgent
		if low == "self" || low == "you" || low == "user" || strings.HasPrefix(low, "user:") {
			kind = protocol.ActorRefKindUser
			handle = strings.TrimPrefix(handle, "user:")
		}
		out = append(out, protocol.ActorRef{Kind: kind, Id: handle})
	}
	return out
}

func sliceRunes(s string, start, end int) string {
	runes := []rune(s)
	if start < 0 {
		start = 0
	}
	if start > len(runes) {
		start = len(runes)
	}
	if end < start {
		end = start
	}
	if end > len(runes) {
		end = len(runes)
	}
	return string(runes[start:end])
}

// AnchorCommentOnDoc computes persistent CRDT cursors and quote text for a block rune range.
func AnchorCommentOnDoc(doc *CollabDoc, blocks []protocol.DocBlock, blockID string, start, end uint32, fallbackQuote string) CommentAnchor {
	s, e := int(start), int(end)
	if e < s {
		s, e = e, s
	}
	var blockText string
	if blk := FindBlock(blocks, blockID); blk != nil {
		if txt, ok := blk.Kind.PrimaryText(); ok {
			blockText = txt
		}
	}
	runeLen := utf8.RuneCountInString(blockText)
	if blockText != "" {
		if s > runeLen {
			s = runeLen
		}
		if e > runeLen {
			e = runeLen
		}
	}
	quote := strings.TrimSpace(fallbackQuote)
	if blockText != "" && e > s {
		if extracted := sliceRunes(blockText, s, e); strings.TrimSpace(extracted) != "" {
			quote = extracted
		}
	}
	out := CommentAnchor{
		BlockID:     blockID,
		StartOffset: uint32(max(0, s)),
		EndOffset:   uint32(max(s, e)),
		Quote:       quote,
	}
	if doc != nil && blockID != "" {
		if anchor, err := doc.Raw().AnchorTextRange(blockID, s, e); err == nil {
			cs, ce := anchor.StartCursor, anchor.EndCursor
			out.CursorStart = &cs
			out.CursorEnd = &ce
		}
	}
	return out
}

// ProjectCommentThreads groups flat CommentRecords into ordered NoteCommentThreads and
// resolves each thread's CRDT cursor anchor against the live CollabDoc and block tree.
func ProjectCommentThreads(records []CommentRecord, doc *CollabDoc, blocks []protocol.DocBlock) []protocol.NoteCommentThread {
	if len(records) == 0 {
		return []protocol.NoteCommentThread{}
	}
	blockTexts := make(map[string]string, len(blocks))
	blockExists := make(map[string]bool, len(blocks))
	var indexBlocks func(list []protocol.DocBlock)
	indexBlocks = func(list []protocol.DocBlock) {
		for _, b := range list {
			blockExists[b.ID] = true
			if txt, ok := b.Kind.PrimaryText(); ok {
				blockTexts[b.ID] = txt
			}
			if b.Children != nil {
				indexBlocks(*b.Children)
			}
		}
	}
	indexBlocks(blocks)

	repliesByParent := make(map[string][]protocol.NoteCommentReply)
	roots := make([]CommentRecord, 0, len(records))
	for _, r := range records {
		if r.ParentID != nil && strings.TrimSpace(*r.ParentID) != "" {
			pid := strings.TrimSpace(*r.ParentID)
			repliesByParent[pid] = append(repliesByParent[pid], protocol.NoteCommentReply{
				ID:         r.ID,
				AuthorId:   r.AuthorID,
				AuthorName: r.AuthorName,
				AuthorKind: r.AuthorKind,
				Body:       r.Body,
				Mentions:   protocol.NonNilSlice(r.Mentions),
				CreatedAt:  r.CreatedAt,
			})
			continue
		}
		roots = append(roots, r)
	}

	out := make([]protocol.NoteCommentThread, 0, len(roots))
	for _, root := range roots {
		start := root.StartOffset
		end := root.EndOffset
		cs := root.CursorStart
		ce := root.CursorEnd
		orphaned := len(blocks) > 0 && !blockExists[root.BlockID]

		if !orphaned && doc != nil && cs != nil && ce != nil && *cs != "" && *ce != "" {
			if resolved, err := doc.Raw().ResolveTextRange(crdt.TextRangeAnchor{
				TextKey:     root.BlockID,
				StartCursor: *cs,
				EndCursor:   *ce,
			}); err == nil {
				start = uint32(max(0, resolved.Start))
				end = uint32(max(resolved.Start, resolved.End))
				ncs, nce := resolved.StartCursor, resolved.EndCursor
				cs, ce = &ncs, &nce
				if start == end && strings.TrimSpace(root.Quote) != "" && root.EndOffset > root.StartOffset {
					orphaned = true
				}
			}
		}

		// Fallback substring re-anchor if CRDT cursors were absent or block text changed offline.
		if !orphaned && len(blocks) > 0 {
			txt := blockTexts[root.BlockID]
			rLen := uint32(utf8.RuneCountInString(txt))
			if end > rLen {
				if q := strings.TrimSpace(root.Quote); q != "" && txt != "" {
					if before, _, ok := strings.Cut(txt, q); ok {
						rs := uint32(utf8.RuneCountInString(before))
						start = rs
						end = rs + uint32(utf8.RuneCountInString(q))
					} else {
						start = min(start, rLen)
						end = min(end, rLen)
						if start == end {
							orphaned = true
						}
					}
				} else {
					start = min(start, rLen)
					end = min(end, rLen)
				}
			}
		}

		out = append(out, protocol.NoteCommentThread{
			ID:          root.ID,
			NoteId:      root.NoteID,
			BlockId:     root.BlockID,
			Quote:       root.Quote,
			CursorStart: cs,
			CursorEnd:   ce,
			StartOffset: start,
			EndOffset:   end,
			Orphaned:    orphaned,
			AuthorId:    root.AuthorID,
			AuthorName:  root.AuthorName,
			AuthorKind:  root.AuthorKind,
			Body:        root.Body,
			Mentions:    protocol.NonNilSlice(root.Mentions),
			Status:      root.Status,
			CreatedAt:   root.CreatedAt,
			UpdatedAt:   root.UpdatedAt,
			ResolvedAt:  root.ResolvedAt,
			ResolvedBy:  root.ResolvedBy,
			Replies:     protocol.NonNilSlice(repliesByParent[root.ID]),
		})
	}
	return out
}

// AnchorCommentSpan loads the note's live CollabDoc + DocBlocks and anchors [start, end) on blockID.
func (m *NoteManager) AnchorCommentSpan(ctx context.Context, noteID protocol.NoteId, blockID string, start, end uint32, quote string) (CommentAnchor, error) {
	m.FlushPendingWrites(ctx, noteID)
	unlock, err := m.docLocks.Lock(ctx, noteID)
	if err != nil {
		return CommentAnchor{}, err
	}
	defer unlock()

	row, err := m.row(ctx, noteID)
	if err != nil {
		return CommentAnchor{}, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return CommentAnchor{}, err
	}
	doc, bootstrapped, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return CommentAnchor{}, err
	}
	if bootstrapped {
		if snap, sErr := doc.ExportSnapshot(); sErr == nil {
			_ = m.host.UpsertCollabSnapshot(ctx, row.ID, snap, m.host.Now())
		}
	}
	blocks := doc.ExportDocBlocks()
	if len(blocks) == 0 {
		blocks = ProjectDocView(row.ID, row.Title, diskFiles).Blocks
	}
	return AnchorCommentOnDoc(doc, blocks, blockID, start, end, quote), nil
}

// ResolveComments projects stored CommentRecords against the live CollabDoc and DocBlocks of noteID.
func (m *NoteManager) ResolveComments(ctx context.Context, noteID protocol.NoteId, records []CommentRecord) ([]protocol.NoteCommentThread, error) {
	m.FlushPendingWrites(ctx, noteID)
	unlock, err := m.docLocks.Lock(ctx, noteID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	row, err := m.row(ctx, noteID)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []protocol.NoteCommentThread{}, nil
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return nil, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return ProjectCommentThreads(records, nil, ProjectDocView(row.ID, row.Title, diskFiles).Blocks), nil
	}
	blocks := doc.ExportDocBlocks()
	if len(blocks) == 0 {
		blocks = ProjectDocView(row.ID, row.Title, diskFiles).Blocks
	}
	return ProjectCommentThreads(records, doc, blocks), nil
}
