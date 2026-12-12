package projects

import (
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type composerMentionCacheKey struct {
	repoID      string
	repoPath    string
	branch      string
	treeRoots   int
	treeFirstID string
	treeLastID  string
	changesLen  int
	settledSeq  int64
	openTabsLen int
	agentsLen   int
}

type composerHashRefCacheKey struct {
	issuesLen    int
	firstIssueID string
	lastIssueID  string
	notesLen     int
	firstNoteID  string
	lastNoteID   string
}

type composerMemoCache struct {
	hasMentions   bool
	mentionKey    composerMentionCacheKey
	mentions      []MentionFileItem
	gitStatusMap  map[string]string
	hasHashRefs   bool
	hashKey       composerHashRefCacheKey
	hashRefs      []chat.HashRefItem
	branchAdded   int
	branchRemoved int
}

func makeComposerMentionKey(opts ChatComposerOptions) composerMentionCacheKey {
	k := composerMentionCacheKey{
		openTabsLen: len(opts.OpenFileTabs),
		agentsLen:   len(opts.Agents),
	}
	if opts.Repo != nil {
		k.repoID = opts.Repo.ID
		k.repoPath = opts.Repo.Path
		k.branch = opts.Repo.Branch
		k.treeRoots = len(opts.Repo.Tree)
		if len(opts.Repo.Tree) > 0 {
			k.treeFirstID = opts.Repo.Tree[0].ID
			k.treeLastID = opts.Repo.Tree[len(opts.Repo.Tree)-1].ID
		}
		k.changesLen = len(opts.Repo.Changes)
		k.settledSeq = opts.Repo.LastSettledEditSeq
	}
	return k
}

func makeComposerHashRefKey(issues []protocol.Issue, notes []protocol.Note) composerHashRefCacheKey {
	k := composerHashRefCacheKey{
		issuesLen: len(issues),
		notesLen:  len(notes),
	}
	if len(issues) > 0 {
		k.firstIssueID = string(issues[0].Id)
		k.lastIssueID = string(issues[len(issues)-1].Id)
	}
	if len(notes) > 0 {
		k.firstNoteID = notes[0].ID
		k.lastNoteID = notes[len(notes)-1].ID
	}
	return k
}

func (pg *Page) cachedComposerMentions(opts ChatComposerOptions) ([]MentionFileItem, map[string]string, int, int) {
	key := makeComposerMentionKey(opts)
	if pg != nil {
		pg.mu.Lock()
		if pg.composerCache.hasMentions && pg.composerCache.mentionKey == key {
			m := pg.composerCache.mentions
			gs := pg.composerCache.gitStatusMap
			add, rem := pg.composerCache.branchAdded, pg.composerCache.branchRemoved
			pg.mu.Unlock()
			return m, gs, add, rem
		}
		pg.mu.Unlock()
	}

	var treeFiles []MentionFileItem
	var changes []GitChange
	branchAdded, branchRemoved := 0, 0
	if opts.Repo != nil {
		treeFiles = chat.FlattenTreeFiles(opts.Repo.Tree)
		changes = opts.Repo.Changes
		for _, ch := range changes {
			branchAdded += ch.Added
			branchRemoved += ch.Removed
		}
	}
	rankedMentions, gitStatusMap := rankMentionFilesGitFirst(treeFiles, opts.OpenFileTabs, changes, opts.Agents)

	if pg != nil {
		pg.mu.Lock()
		pg.composerCache.hasMentions = true
		pg.composerCache.mentionKey = key
		pg.composerCache.mentions = rankedMentions
		pg.composerCache.gitStatusMap = gitStatusMap
		pg.composerCache.branchAdded = branchAdded
		pg.composerCache.branchRemoved = branchRemoved
		pg.mu.Unlock()
	}
	return rankedMentions, gitStatusMap, branchAdded, branchRemoved
}

func (pg *Page) cachedComposerHashRefs(issues []protocol.Issue, notes []protocol.Note) []chat.HashRefItem {
	key := makeComposerHashRefKey(issues, notes)
	if pg != nil {
		pg.mu.Lock()
		if pg.composerCache.hasHashRefs && pg.composerCache.hashKey == key {
			refs := pg.composerCache.hashRefs
			pg.mu.Unlock()
			return refs
		}
		pg.mu.Unlock()
	}
	refs := BuildHashRefItems(issues, notes)
	if pg != nil {
		pg.mu.Lock()
		pg.composerCache.hasHashRefs = true
		pg.composerCache.hashKey = key
		pg.composerCache.hashRefs = refs
		pg.mu.Unlock()
	}
	return refs
}

// mergeSessionEventsBySeq merges a delta slice (sorted ascending by Seq) into an existing
// ascending slice, updating matching Seq entries in place and appending newer Seq entries.
func mergeSessionEventsBySeq(existing, delta []protocol.SessionEvent) []protocol.SessionEvent {
	if len(delta) == 0 {
		return existing
	}
	if len(existing) == 0 {
		return delta
	}
	firstDeltaSeq := delta[0].Seq
	cut := len(existing)
	for cut > 0 && existing[cut-1].Seq >= firstDeltaSeq {
		cut--
	}
	out := make([]protocol.SessionEvent, 0, cut+len(delta))
	out = append(out, existing[:cut]...)
	// Merge overlapping tail [cut:] with delta preserving ascending Seq order (delta wins on tie).
	i, j := cut, 0
	for i < len(existing) && j < len(delta) {
		switch {
		case existing[i].Seq < delta[j].Seq:
			out = append(out, existing[i])
			i++
		case existing[i].Seq == delta[j].Seq:
			out = append(out, delta[j])
			i++
			j++
		default:
			out = append(out, delta[j])
			j++
		}
	}
	out = append(out, existing[i:]...)
	out = append(out, delta[j:]...)
	return out
}
