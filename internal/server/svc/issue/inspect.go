package issue

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func (s *Service) CommentList(ctx context.Context, issueID string) ([]protocol.IssueComment, *protocol.ApiError) {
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

// CommentCreate attaches a comment to an open issue via store.IssueService.
func (s *Service) CommentCreate(ctx context.Context, req protocol.IssueCommentCreateInput) (protocol.Applied, *protocol.ApiError) {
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
	_, _, err := s.issueRepo.CreateComment(ctx, store.NewIssueComment{
		ID:        kitcore.PrefixedID("icm"),
		IssueID:   iss.Id,
		Author:    actor.From(ctx).ActorRef(),
		Body:      strings.TrimSpace(req.Text),
		SendKey:   req.SendKey,
		CreatedAt: s.nowMS(),
	})
	if err != nil {
		return protocol.Applied{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	seq := s.nextSeq(ctx)
	return protocol.Applied{Seq: seq}, nil
}

// CommentDelete removes a comment from an issue.
func (s *Service) CommentDelete(ctx context.Context, issueID, commentID string) *protocol.ApiError {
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
func (s *Service) HistoryList(ctx context.Context) []protocol.IssueHistory {
	issues, _ := s.issueRepo.All(ctx)
	out := make([]protocol.IssueHistory, 0, len(issues))
	for _, iss := range issues {
		out = append(out, protocol.IssueHistory{Issue: iss})
	}
	return out
}

// Timeline returns milestones and token spend for an issue built via core.MilestonesOf.
func (s *Service) Timeline(ctx context.Context, id string) (protocol.IssueTimeline, *protocol.ApiError) {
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
func (s *Service) Diff(ctx context.Context, id string) (protocol.Changes, *protocol.ApiError) {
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
func (s *Service) Retro(ctx context.Context, window protocol.RetroWindow) protocol.IssueRetroReport {
	if window == "" {
		window = protocol.RetroWindowDays7
	}
	issues, _ := s.issueRepo.All(ctx)
	return core.IssueRetro(issues, window, s.nowMS())
}

// Digest builds the morning digest across open issues, repo health, and triage items via core.BuildMorningDigest.
func (s *Service) Digest(ctx context.Context) protocol.MorningDigest {
	now := s.nowMS()
	issues, _ := s.issueRepo.All(ctx)
	sessions, _ := s.sessionRepo.All(ctx)
	sessIDs := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		sessIDs = append(sessIDs, sess.Id)
	}
	runs, _ := s.sessionRepo.RunsForSessions(ctx, sessIDs)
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
func (s *Service) TriageList(_ context.Context) []protocol.BacklogTriageSuggestion {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]protocol.BacklogTriageSuggestion, 0, len(s.triage))
	for _, item := range s.triage {
		out = append(out, item)
	}
	return out
}

// TriageSuggest creates a non-destructive triage suggestion for a backlog issue.
func (s *Service) TriageSuggest(ctx context.Context, req protocol.BacklogTriageSuggestInput) (protocol.BacklogTriageSuggestion, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.IssueId)
	if apiErr != nil {
		return protocol.BacklogTriageSuggestion{}, apiErr
	}
	summary := req.Reason
	if req.Summary != nil && strings.TrimSpace(*req.Summary) != "" {
		summary = strings.TrimSpace(*req.Summary)
	}
	item := protocol.BacklogTriageSuggestion{
		Id:          kitcore.PrefixedID("trg"),
		IssueId:     iss.Id,
		IssueNumber: iss.Number,
		IssueTitle:  iss.Title,
		Reason:      req.Reason,
		Summary:     summary,
		Source:      protocol.ActorKindUser,
		Patch:       req.Patch,
		CreatedAt:   s.nowMS(),
	}
	s.mu.Lock()
	s.triage[item.Id] = item
	s.mu.Unlock()
	return item, nil
}

// TriageConfirm applies a pending triage suggestion to its issue.
func (s *Service) TriageConfirm(ctx context.Context, id string) (protocol.AppliedIssue, *protocol.ApiError) {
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
func (s *Service) TriageDismiss(_ context.Context, id string) *protocol.ApiError {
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

func (s *Service) recordActivities(ctx context.Context, was, now protocol.Issue) {
	actCtx := actor.From(ctx)
	acts := core.DiffIssueActivities(was, now, actCtx.ActorRef(), s.nowMS(), func() string {
		return kitcore.PrefixedID("act")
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

func (s *Service) runsAndSessionsForIssue(ctx context.Context, iss protocol.Issue) ([]protocol.Run, []protocol.Session) {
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
	ids := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		ids = append(ids, sess.Id)
	}
	runs, _ := s.sessionRepo.RunsForSessions(ctx, ids)
	return runs, sessions
}

func (s *Service) repoHealthInputs(ctx context.Context) []core.RepoHealthInput {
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

func (s *Service) resolveRepoDir(ctx context.Context, repoName string) string {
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

func (s *Service) populateGitChanges(ctx context.Context, repoDir string, out *protocol.Changes) {
	if br := gitOutputLine(ctx, repoDir, "rev-parse", "--abbrev-ref", "HEAD"); br != "" && br != "HEAD" {
		out.Branch = &br
	}
	if base := resolveGitBaseBranch(ctx, repoDir); base != "" {
		out.Base = base
	}
	logOut := gitOutput(ctx, repoDir, "log", "-n", "20", "--format=%H\t%s\t%ct")
	for line := range strings.SplitSeq(strings.TrimSpace(logOut), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		sec, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		out.Commits = append(out.Commits, protocol.Commit{
			Hash:    strings.TrimSpace(parts[0]),
			Subject: parts[1],
			At:      sec * 1000,
		})
	}
	var diffNumstat string
	diffRef := "HEAD"
	if out.Branch != nil && *out.Branch != out.Base {
		if _, err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--verify", out.Base).CombinedOutput(); err == nil {
			diffRef = out.Base + "...HEAD"
			diffNumstat = gitOutput(ctx, repoDir, "diff", "--numstat", diffRef)
		}
	}
	if diffNumstat == "" {
		diffRef = "HEAD"
		diffNumstat = gitOutput(ctx, repoDir, "diff", "--numstat", "HEAD")
	}
	var patchesByPath map[string]string
	if strings.TrimSpace(diffNumstat) != "" {
		patchesByPath = splitGitDiffByFile(gitOutput(ctx, repoDir, "diff", "-U3", diffRef), 8192)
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
	porcelain := gitOutput(ctx, repoDir, "status", "--porcelain")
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

func resolveGitBaseBranch(ctx context.Context, repoDir string) string {
	for _, candidate := range []string{"main", "master"} {
		if err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--verify", candidate).Run(); err == nil {
			return candidate
		}
	}
	return ""
}

func gitOutputLine(ctx context.Context, repoDir string, args ...string) string {
	return strings.TrimSpace(gitOutput(ctx, repoDir, args...))
}

func gitOutput(ctx context.Context, repoDir string, args ...string) string {
	full := append([]string{"-C", repoDir}, args...)
	out, err := exec.CommandContext(ctx, "git", full...).Output()
	if err != nil {
		return ""
	}
	return string(out)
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

func containsString(list []string, target string) bool {
	return slices.Contains(list, target)
}
