package server

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/git"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

func (s *issueService) CommentList(ctx context.Context, issueID string) ([]protocol.IssueComment, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, issueID)
	if apiErr != nil {
		return nil, apiErr
	}
	items, err := s.issueRepo.ListComments(ctx, iss.Id, nil, nil)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return items, nil
}

// CommentCreate attaches a comment to an open issue via store.IssueRepo.
func (s *issueService) CommentCreate(ctx context.Context, req protocol.IssueCommentCreateInput) (protocol.Applied, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.Applied{}, apiErr
	}
	if iss.Status == protocol.IssueStatusDone || iss.Status == protocol.IssueStatusCanceled {
		return protocol.Applied{}, protocol.NewApiError(protocol.BizCodeIssueRefused, "cannot comment on closed issue")
	}
	if strings.TrimSpace(req.Text) == "" {
		return protocol.Applied{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "comment text is required")
	}
	commentID := xid.Prefixed("icm")
	author := ActorFrom(ctx).ActorRef()
	body := strings.TrimSpace(req.Text)
	_, inserted, err := s.issueRepo.CreateComment(ctx, store.NewIssueComment{
		ID:        commentID,
		IssueID:   iss.Id,
		Author:    author,
		Body:      body,
		SendKey:   req.SendKey,
		CreatedAt: s.nowMS(),
	})
	if err != nil {
		return protocol.Applied{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if inserted && s.onIssueComment != nil {
		s.onIssueComment(ctx, iss, author, commentID, body)
	}
	seq := s.nextSeq(ctx)
	return protocol.Applied{Seq: seq}, nil
}

// CommentDelete removes a comment from an issue.
func (s *issueService) CommentDelete(ctx context.Context, issueID, commentID string) *protocol.ApiError {
	deleted, err := s.issueRepo.DeleteComment(ctx, issueID, commentID)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !deleted {
		return protocol.NewApiError(protocol.BizCodeNotFound, "comment not found")
	}
	return nil
}

// HistoryList returns joined issues and session history.
func (s *issueService) HistoryList(ctx context.Context) []protocol.IssueHistory {
	issues, _ := s.issueRepo.All(ctx)
	out := make([]protocol.IssueHistory, 0, len(issues))
	for _, iss := range issues {
		out = append(out, protocol.IssueHistory{Issue: iss})
	}
	return out
}

// Timeline returns milestones and token spend for an issue built via core.MilestonesOf.
func (s *issueService) Timeline(ctx context.Context, id string) (protocol.IssueTimeline, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.IssueTimeline{}, apiErr
	}
	acts, _ := s.issueRepo.ListActivities(ctx, iss.Id)
	runs, sessions := s.runsAndSessionsForIssue(ctx, iss)
	sessNames := make(map[string]string, len(sessions)+len(acts))
	for _, sess := range sessions {
		if strings.TrimSpace(sess.Name) != "" {
			sessNames[sess.Id] = sess.Name
		} else {
			sessNames[sess.Id] = sess.Runtime
		}
	}
	for _, act := range acts {
		if act.SessionId == nil {
			continue
		}
		sid := strings.TrimSpace(*act.SessionId)
		if sid == "" {
			continue
		}
		if _, ok := sessNames[sid]; ok {
			continue
		}
		if sess, err := s.sessionRepo.Get(ctx, sid); err == nil && sess != nil {
			if strings.TrimSpace(sess.Name) != "" {
				sessNames[sid] = strings.TrimSpace(sess.Name)
			} else if strings.TrimSpace(sess.Runtime) != "" {
				sessNames[sid] = strings.TrimSpace(sess.Runtime)
			}
		}
	}
	allIssues, _ := s.issueRepo.All(ctx)
	issueLabels := make(map[string]string, len(allIssues))
	for _, other := range allIssues {
		issueLabels[other.Id] = fmt.Sprintf("#%d %s", other.Number, other.Title)
	}
	tl := core.MilestonesOf(
		iss,
		runs,
		acts,
		func(sid string) *string {
			if name, ok := sessNames[sid]; ok && name != "" {
				cp := name
				return &cp
			}
			return nil
		},
		nil,
		func(refID string) string {
			if lbl, ok := issueLabels[refID]; ok {
				return lbl
			}
			return refID
		},
	)
	var totalTokens int64
	for _, r := range runs {
		if r.Spent != nil {
			totalTokens += r.Spent.Tokens
		}
	}
	if totalTokens > 0 {
		tl.Spent = &protocol.Spent{Tokens: totalTokens}
	}
	return tl, nil
}

// Diff returns local git commit, changed-file, and working-tree diff summary for an issue's repo.
func (s *issueService) Diff(ctx context.Context, id string) (protocol.Changes, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Changes{}, apiErr
	}
	repo := ""
	if iss.Repo != nil {
		repo = *iss.Repo
	}
	out := protocol.Changes{
		Repo:        repo,
		Base:        "main",
		Commits:     []protocol.Commit{},
		Files:       []protocol.ChangedFile{},
		Uncommitted: []protocol.UncommittedItem{},
		Conflicts:   []string{},
	}
	repoDir := s.resolveRepoDir(ctx, repo)
	if repoDir == "" {
		return out, nil
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err != nil {
		return out, nil
	}
	s.populateGitChanges(ctx, repoDir, &out)
	return out, nil
}

// Retro computes deterministic issue analytics via internal/core.IssueRetro.
func (s *issueService) Retro(ctx context.Context, window protocol.RetroWindow) protocol.IssueRetroReport {
	if window == "" {
		window = protocol.RetroWindowDays7
	}
	issues, _ := s.issueRepo.All(ctx)
	return core.IssueRetro(issues, window, s.nowMS())
}

// Digest builds the morning digest across open issues, repo health, and triage items via core.BuildMorningDigest.
func (s *issueService) Digest(ctx context.Context) protocol.MorningDigest {
	now := s.nowMS()
	issues, _ := s.issueRepo.All(ctx)
	sessions, _ := s.sessionRepo.All(ctx)
	runs := deriveRunsFromSessions(sessions)
	s.mu.Lock()
	dismissed := make(map[string]bool, len(s.dismissedTriage))
	maps.Copy(dismissed, s.dismissedTriage)
	s.mu.Unlock()
	return core.BuildMorningDigest(core.MorningDigestInput{
		Repos:        s.repoHealthInputs(ctx),
		Issues:       issues,
		Sessions:     sessions,
		Runs:         runs,
		WindowStart:  protocol.Millis(now - 24*3600*1000),
		WindowEnd:    protocol.Millis(now),
		CustomTriage: s.TriageList(ctx),
		DismissedIds: dismissed,
	})
}

// TriageList returns pending backlog triage suggestions.
func (s *issueService) TriageList(_ context.Context) []protocol.BacklogTriageSuggestion {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]protocol.BacklogTriageSuggestion, 0, len(s.triage))
	for _, item := range s.triage {
		out = append(out, item)
	}
	return out
}

// TriageSuggest creates a non-destructive triage suggestion for a backlog issue.
func (s *issueService) TriageSuggest(ctx context.Context, req protocol.BacklogTriageSuggestInput) (protocol.BacklogTriageSuggestion, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.IssueId)
	if apiErr != nil {
		return protocol.BacklogTriageSuggestion{}, apiErr
	}
	summary := req.Reason
	if req.Summary != nil && strings.TrimSpace(*req.Summary) != "" {
		summary = strings.TrimSpace(*req.Summary)
	}
	item := protocol.BacklogTriageSuggestion{
		Id:          xid.Prefixed("trg"),
		IssueId:     iss.Id,
		IssueNumber: iss.Number,
		IssueTitle:  iss.Title,
		Reason:      req.Reason,
		Summary:     summary,
		Source:      ActorFrom(ctx).ActorKind(),
		Patch:       req.Patch,
		CreatedAt:   s.nowMS(),
	}
	s.mu.Lock()
	s.triage[item.Id] = item
	s.mu.Unlock()
	return item, nil
}

// TriageConfirm applies a pending triage suggestion to its issue.
func (s *issueService) TriageConfirm(ctx context.Context, id string) (protocol.AppliedIssue, *protocol.ApiError) {
	s.mu.Lock()
	item, ok := s.triage[id]
	if ok {
		delete(s.triage, id)
	}
	s.mu.Unlock()
	if !ok {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeNotFound, "triage suggestion not found")
	}
	return s.Update(ctx, protocol.IssueUpdateInput{
		Id:        item.IssueId,
		Priority:  item.Patch.Priority,
		Repo:      item.Patch.Repo,
		Agent:     item.Patch.Agent,
		Tags:      item.Patch.Tags,
		Relations: item.Patch.Relations,
		DueAt:     item.Patch.DueAt,
	})
}

// TriageDismiss deletes a pending triage suggestion.
func (s *issueService) TriageDismiss(_ context.Context, id string) *protocol.ApiError {
	s.mu.Lock()
	_, ok := s.triage[id]
	if ok {
		delete(s.triage, id)
	}
	s.dismissedTriage[id] = true
	s.mu.Unlock()
	if !ok {
		return protocol.NewApiError(protocol.BizCodeNotFound, "triage suggestion not found")
	}
	return nil
}

func (s *issueService) recordActivities(ctx context.Context, was, now protocol.Issue) {
	actCtx := ActorFrom(ctx)
	acts := core.DiffIssueActivities(was, now, actCtx.ActorRef(), s.nowMS(), func() string {
		return xid.Prefixed("act")
	})
	if len(acts) == 0 {
		return
	}
	if sid := actCtx.SessionIDPtr(); sid != nil {
		for i := range acts {
			cp := *sid
			acts[i].SessionId = &cp
		}
	}
	_ = s.issueRepo.AppendActivities(ctx, acts)
}

func (s *issueService) runsAndSessionsForIssue(ctx context.Context, iss protocol.Issue) ([]protocol.Run, []protocol.Session) {
	hint := make([]string, 0, len(iss.Sessions))
	for _, sid := range iss.Sessions {
		if trimmed := strings.TrimSpace(string(sid)); trimmed != "" {
			hint = append(hint, trimmed)
		}
	}
	sessions, err := s.sessionsForIssues(ctx, hint, []string{iss.Id})
	if err != nil || len(sessions) == 0 {
		return nil, nil
	}
	return deriveRunsFromSessions(sessions), sessions
}

func deriveRunsFromSessions(sessions []protocol.Session) []protocol.Run {
	var runs []protocol.Run
	for _, sess := range sessions {
		if sess.LastRun == nil {
			continue
		}
		ended := sess.LastRun.At
		outcome := sess.LastRun.Outcome
		runs = append(runs, protocol.Run{
			Id:        sess.Id + ":last",
			Session:   sess.Id,
			StartedAt: sess.LastRun.At,
			EndedAt:   &ended,
			Outcome:   &outcome,
			Summary:   sess.LastRun.Summary,
			Spent:     sess.LastRun.Spent,
		})
	}
	return runs
}

func (s *issueService) repoHealthInputs(ctx context.Context) []core.RepoHealthInput {
	s.mu.Lock()
	fn := s.listRepos
	s.mu.Unlock()
	if fn == nil {
		return nil
	}
	list := fn(ctx)
	out := make([]core.RepoHealthInput, 0, len(list))
	for _, item := range list {
		out = append(out, core.RepoHealthInput{Name: item.Name, LastCommitAt: item.Last})
	}
	return out
}

func (s *issueService) resolveRepoDir(ctx context.Context, repoName string) string {
	name := strings.TrimSpace(repoName)
	if name == "" {
		return ""
	}
	s.mu.Lock()
	fn := s.listRepos
	s.mu.Unlock()
	if fn != nil {
		for _, item := range fn(ctx) {
			if item.Name == name || item.Path == name {
				return item.Path
			}
		}
	}
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return ""
	}
	rooted, err := kitcore.NewRootedPath(filepath.Join(s.workRoot, "repos"))
	if err != nil {
		return ""
	}
	candidate, err := rooted.Join(name)
	if err != nil || candidate == rooted.Root() {
		return ""
	}
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	return ""
}

func (s *issueService) populateGitChanges(ctx context.Context, repoDir string, out *protocol.Changes) {
	repo := git.Open(repoDir)
	if br := repo.CurrentBranch(ctx); br != "" {
		out.Branch = &br
	}
	if base := repo.BaseBranch(ctx); base != "" {
		out.Base = base
	}
	for _, c := range repo.Commits(20) {
		out.Commits = append(out.Commits, protocol.Commit{
			Hash:    c.Hash,
			Subject: c.Subject,
			At:      c.CommittedAtMs,
		})
	}
	var diffNumstat string
	diffRef := "HEAD"
	if out.Branch != nil && *out.Branch != out.Base && repo.VerifyRef(ctx, out.Base) {
		diffRef = out.Base + "...HEAD"
		diffNumstat, _ = repo.DiffNumstatRaw(ctx, diffRef)
	}
	if diffNumstat == "" {
		diffRef = "HEAD"
		diffNumstat, _ = repo.DiffNumstatRaw(ctx, "HEAD")
	}
	var patchesByPath map[string]string
	if strings.TrimSpace(diffNumstat) != "" {
		rawDiff, _ := repo.DiffPatch(ctx, diffRef, 3)
		patchesByPath = splitGitDiffByFile(rawDiff, 8192)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(diffNumstat), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		added, _ := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		removed, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		path := strings.TrimSpace(parts[2])
		var patchPtr *string
		if p := patchesByPath[path]; p != "" {
			patchPtr = &p
		}
		out.Files = append(out.Files, protocol.ChangedFile{
			Path:    path,
			Status:  "modified",
			Added:   added,
			Removed: removed,
			Patch:   patchPtr,
		})
	}
	porcelain, _ := repo.StatusPorcelain(ctx)
	for line := range strings.SplitSeq(strings.TrimRight(porcelain, "\r\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		code := strings.TrimSpace(line[:2])
		path := strings.TrimSpace(line[3:])
		if code == "" || path == "" {
			continue
		}
		out.Uncommitted = append(out.Uncommitted, protocol.UncommittedItem{Path: path, Status: code})
	}
}

func splitGitDiffByFile(rawDiff string, maxPatchBytes int) map[string]string {
	out := make(map[string]string)
	if rawDiff == "" {
		return out
	}
	const prefix = "diff --git "
	flush := func(section string) {
		if section == "" {
			return
		}
		path := parseGitDiffSectionPath(section)
		if path == "" {
			return
		}
		if maxPatchBytes > 0 && len(section) > maxPatchBytes {
			section = section[:maxPatchBytes] + "\n..."
		}
		out[path] = section
	}
	start := -1
	offset := 0
	for line := range strings.SplitSeq(rawDiff, "\n") {
		if strings.HasPrefix(line, prefix) {
			if start >= 0 {
				flush(rawDiff[start:offset])
			}
			start = offset
		}
		offset += len(line) + 1
	}
	if start >= 0 && start < len(rawDiff) {
		flush(rawDiff[start:])
	}
	return out
}

func parseGitDiffSectionPath(section string) string {
	var fallback string
	for line := range strings.SplitSeq(section, "\n") {
		if after, ok := strings.CutPrefix(line, "+++ b/"); ok {
			return strings.TrimSpace(after)
		}
		if after, ok := strings.CutPrefix(line, "--- a/"); ok && fallback == "" {
			fallback = strings.TrimSpace(after)
		}
		if strings.HasPrefix(line, "@@") {
			break
		}
	}
	if fallback != "" {
		return fallback
	}
	firstLine, _, _ := strings.Cut(section, "\n")
	if rest, ok := strings.CutPrefix(firstLine, "diff --git "); ok {
		if _, bPart, found := strings.Cut(rest, " b/"); found {
			return strings.TrimSpace(bPart)
		}
	}
	return ""
}

func stageForStatus(st protocol.IssueStatus) protocol.IssueStageKind {
	switch st {
	case protocol.IssueStatusBacklog:
		return protocol.IssueStageKindDraft
	case protocol.IssueStatusTodo:
		return protocol.IssueStageKindQueued
	case protocol.IssueStatusInProgress:
		return protocol.IssueStageKindWorking
	case protocol.IssueStatusInReview:
		return protocol.IssueStageKindReviewing
	case protocol.IssueStatusDone:
		return protocol.IssueStageKindDone
	case protocol.IssueStatusCanceled:
		return protocol.IssueStageKindCanceled
	default:
		return protocol.IssueStageKindDraft
	}
}
