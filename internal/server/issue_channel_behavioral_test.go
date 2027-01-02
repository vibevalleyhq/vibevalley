package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestIssueCreateValidationAndSequentialNumbers(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	if _, err := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "   "}); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
		t.Fatalf("expected BizCodeInvalidInput for blank title, got %v", err)
	}
	a, err := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "First"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Second"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Issue.Number != 1 || b.Issue.Number != 2 {
		t.Fatalf("expected sequential numbers 1,2 got %d,%d", a.Issue.Number, b.Issue.Number)
	}
}

func TestIssueFilterByStatusAssigneeAndRepo(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	repoA := "repo-alpha"
	repoB := "repo-beta"
	agent1 := "worker-1"
	i1, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Alpha task", Repo: &repoA, Agent: &agent1})
	_, _ = env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Beta task", Repo: &repoB})
	_, _ = env.issue.UpdateStatus(env.ctx, protocol.IssueStatusUpdateInput{Id: i1.Issue.Id, Status: protocol.IssueStatusInProgress})

	inProg := protocol.IssueStatusInProgress
	gotStatus := env.issue.List(env.ctx, protocol.IssueFilter{Status: &inProg})
	if len(gotStatus) != 1 || gotStatus[0].Id != i1.Issue.Id {
		t.Fatalf("status filter mismatch: %+v", gotStatus)
	}
	gotRepo := env.issue.List(env.ctx, protocol.IssueFilter{Repo: &repoB})
	if len(gotRepo) != 1 || gotRepo[0].Title != "Beta task" {
		t.Fatalf("repo filter mismatch: %+v", gotRepo)
	}
}

func TestIssueUpdateFieldsAndRejectBlankTitle(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	created, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Original"})
	blank := "   "
	if _, err := env.issue.Update(env.ctx, protocol.IssueUpdateInput{Id: created.Issue.Id, Title: &blank}); err == nil {
		t.Fatalf("expected error updating title to blank")
	}
	newTitle := "Renamed"
	newDesc := "Detailed acceptance spec"
	updated, err := env.issue.Update(env.ctx, protocol.IssueUpdateInput{
		Id:          created.Issue.Id,
		Title:       &newTitle,
		Description: &newDesc,
	})
	if err != nil || updated.Issue.Title != "Renamed" || updated.Issue.Description != "Detailed acceptance spec" {
		t.Fatalf("update mismatch: %+v err=%v", updated.Issue, err)
	}
}

func TestIssueStatusTransitionsPreviewAndHistory(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	created, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Lifecycle"})
	prev, err := env.issue.PreviewStatusUpdate(env.ctx, protocol.IssueStatusUpdateInput{
		Id:     created.Issue.Id,
		Status: protocol.IssueStatusInProgress,
	})
	if err != nil || len(prev.Does) == 0 {
		t.Fatalf("PreviewStatusUpdate failed: %+v err=%v", prev, err)
	}
	// Preview must NOT mutate status.
	got, _ := env.issue.Get(env.ctx, created.Issue.Id)
	if got.Status == protocol.IssueStatusInProgress {
		t.Fatalf("PreviewStatusUpdate mutated issue status")
	}
	_, err = env.issue.UpdateStatus(env.ctx, protocol.IssueStatusUpdateInput{
		Id:     created.Issue.Id,
		Status: protocol.IssueStatusInProgress,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.issue.UpdateStatus(env.ctx, protocol.IssueStatusUpdateInput{
		Id:     created.Issue.Id,
		Status: protocol.IssueStatusDone,
	})
	if err != nil {
		t.Fatal(err)
	}
	hist := env.issue.HistoryList(env.ctx)
	if len(hist) == 0 {
		t.Fatalf("expected issue history entries after transitions")
	}
}

func TestIssueReviewRecordsFindingsAndTimestamp(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	created, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Review me"})
	findings := []string{"Missing edge case check", "Add race test"}
	reviewed, err := env.issue.Review(env.ctx, protocol.IssueReviewInput{
		Id:       created.Issue.Id,
		Findings: &findings,
	})
	if err != nil {
		t.Fatalf("Review failed: %v", err)
	}
	if reviewed.ReviewedAt == nil || len(reviewed.Findings) != 2 {
		t.Fatalf("expected ReviewedAt and 2 findings, got %+v", reviewed)
	}
}

func TestIssueCommentsCreateListAndDelete(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	created, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Comment thread"})
	if _, err := env.issue.CommentCreate(env.ctx, protocol.IssueCommentCreateInput{
		Id:   created.Issue.Id,
		Text: "First comment",
	}); err != nil {
		t.Fatal(err)
	}
	list, err := env.issue.CommentList(env.ctx, created.Issue.Id)
	if err != nil || len(list) != 1 || list[0].Body != "First comment" {
		t.Fatalf("CommentList mismatch: %+v err=%v", list, err)
	}
	if err := env.issue.CommentDelete(env.ctx, created.Issue.Id, list[0].Id); err != nil {
		t.Fatalf("CommentDelete failed: %v", err)
	}
	after, _ := env.issue.CommentList(env.ctx, created.Issue.Id)
	if len(after) != 0 {
		t.Fatalf("expected 0 comments after delete, got %d", len(after))
	}
}

func TestIssueDeletePreviewAndActualRemoval(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	created, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Temp issue"})
	prev, err := env.issue.PreviewDelete(env.ctx, created.Issue.Id)
	if err != nil || len(prev.Does) == 0 {
		t.Fatalf("PreviewDelete failed: %+v err=%v", prev, err)
	}
	if err := env.issue.Delete(env.ctx, created.Issue.Id); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := env.issue.Get(env.ctx, created.Issue.Id); err == nil {
		t.Fatalf("deleted issue should not be retrievable")
	}
}

func TestIssueTimelineAndDiffQueries(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	created, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Inspect timeline"})
	tl, err := env.issue.Timeline(env.ctx, created.Issue.Id)
	if err != nil {
		t.Fatalf("Timeline failed: %v", err)
	}
	_ = tl
	if _, err := env.issue.Diff(env.ctx, created.Issue.Id); err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if _, err := env.issue.Timeline(env.ctx, "iss_missing"); err == nil {
		t.Fatalf("Timeline for missing issue should fail")
	}
}

func TestIssueReviewPassDoneGitDiffAndBodyNoteLink(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	// Prepare real git repo with an initial commit, one modified tracked file, and one untracked file.
	rep, apiErr := env.repo.Create(env.ctx, protocol.NewRepo{Name: "git-diff-demo"})
	if apiErr != nil {
		t.Fatalf("repo create: %v", apiErr)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", rep.Path}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("config", "user.name", "Tester")
	runGit("config", "user.email", "tester@example.com")
	trackedPath := filepath.Join(rep.Path, "main.go")
	if err := os.WriteFile(trackedPath, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "initial commit")
	if err := os.WriteFile(trackedPath, []byte("package main\n\nfunc main() { println(1) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rep.Path, "notes.txt"), []byte("untracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	repoName := rep.Name
	created, err := env.issue.Create(env.ctx, protocol.IssueRequest{
		Title: "Review and diff check",
		Repo:  &repoName,
	})
	if err != nil {
		t.Fatalf("issue create: %v", err)
	}

	// BodyNote creation automatically links Issue.BodyNoteId
	docNote, nErr := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "Spec Doc",
		NoteType: protocol.NoteTypeDoc,
		Issue:    &created.Issue.Id,
	})
	if nErr != nil {
		t.Fatalf("note create: %v", nErr)
	}
	reloaded, err := env.issue.Get(env.ctx, created.Issue.Id)
	if err != nil || reloaded.BodyNoteId != docNote.ID {
		t.Fatalf("expected BodyNoteId=%q linked on issue, got %q err=%v", docNote.ID, reloaded.BodyNoteId, err)
	}

	// Diff returns real branch, commit, changed file, and uncommitted entries.
	ch, err := env.issue.Diff(env.ctx, created.Issue.Id)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if len(ch.Commits) == 0 || len(ch.Files) == 0 || len(ch.Uncommitted) == 0 {
		t.Fatalf("expected populated commits/files/uncommitted in git Diff, got %+v", ch)
	}

	// Review pass=true transitions to Done, sets ClosedAt, invokes onDone (awarding farm coins), and records Timeline activity.
	coinsBefore := env.app.router.d.game.ShopList().Coins
	reviewed, err := env.issue.Review(env.ctx, protocol.IssueReviewInput{
		Id:   created.Issue.Id,
		Pass: true,
	})
	if err != nil {
		t.Fatalf("Review(pass=true) failed: %v", err)
	}
	coinsAfter := env.app.router.d.game.ShopList().Coins
	if reviewed.Status != protocol.IssueStatusDone || reviewed.ClosedAt == nil || coinsAfter <= coinsBefore {
		t.Fatalf("expected Status=done, ClosedAt!=nil, and farm coins awarded (%d -> %d); got %+v", coinsBefore, coinsAfter, reviewed)
	}
	tl, err := env.issue.Timeline(env.ctx, created.Issue.Id)
	if err != nil || len(tl.Milestones) < 2 {
		t.Fatalf("expected >= 2 milestones after Review transition, got %+v err=%v", tl, err)
	}
}

func TestIssueDigestAndRetroReports(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	i1, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Shipped item"})
	_, _ = env.issue.UpdateStatus(env.ctx, protocol.IssueStatusUpdateInput{Id: i1.Issue.Id, Status: protocol.IssueStatusDone})
	_, _ = env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Open backlog item"})

	digest := env.issue.Digest(env.ctx)
	if digest.GeneratedAt == 0 {
		t.Fatalf("expected non-zero digest timestamp: %+v", digest)
	}
	retro := env.issue.Retro(env.ctx, protocol.RetroWindowDays7)
	if retro.CompletedCount < 1 {
		t.Fatalf("expected Retro CompletedCount >= 1, got %+v", retro)
	}
}

func TestIssueBacklogTriageSuggestConfirmAndDismiss(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	i1, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Needs triage 1"})
	i2, _ := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Needs triage 2"})

	todoStatus := protocol.IssueStatusTodo
	doneStatus := protocol.IssueStatusDone
	sug1, err := env.issue.TriageSuggest(env.ctx, protocol.BacklogTriageSuggestInput{
		IssueId: i1.Issue.Id,
		Reason:  "High impact",
		Patch:   protocol.TriagePatch{Status: &todoStatus},
	})
	if err != nil {
		t.Fatalf("TriageSuggest 1 failed: %v", err)
	}
	sug2, err := env.issue.TriageSuggest(env.ctx, protocol.BacklogTriageSuggestInput{
		IssueId: i2.Issue.Id,
		Reason:  "Duplicate",
		Patch:   protocol.TriagePatch{Status: &doneStatus},
	})
	if err != nil {
		t.Fatalf("TriageSuggest 2 failed: %v", err)
	}
	if len(env.issue.TriageList(env.ctx)) != 2 {
		t.Fatalf("expected 2 triage suggestions")
	}
	if _, err := env.issue.TriageConfirm(env.ctx, sug1.Id); err != nil {
		t.Fatalf("TriageConfirm failed: %v", err)
	}
	if err := env.issue.TriageDismiss(env.ctx, sug2.Id); err != nil {
		t.Fatalf("TriageDismiss failed: %v", err)
	}
	if len(env.issue.TriageList(env.ctx)) != 0 {
		t.Fatalf("expected 0 remaining triage suggestions")
	}
}

func TestChannelCreateUpdateAndRejectEmptyName(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	if _, err := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "   "}); err == nil {
		t.Fatalf("blank channel name must fail")
	}
	id, err := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "backend"})
	if err != nil {
		t.Fatal(err)
	}
	newName := "backend-core"
	desc := "Go migration"
	if err := env.channel.Update(env.ctx, protocol.ChannelUpdateInput{Id: id, Name: &newName, Description: &desc}); err != nil {
		t.Fatalf("channel Update failed: %v", err)
	}
	var found *protocol.Channel
	for _, ch := range env.channel.List(env.ctx) {
		if ch.Id == id {
			c := ch
			found = &c
		}
	}
	if found == nil || found.Name == nil || *found.Name != "backend-core" || found.Description != "Go migration" {
		t.Fatalf("updated channel mismatch: %+v", found)
	}
}

func TestChannelDirectCreateIsIdempotent(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	if _, err := env.channel.DirectCreate(env.ctx, protocol.ChannelDirectCreateInput{Agent: "  "}); err == nil {
		t.Fatalf("empty agent id must fail DirectCreate")
	}
	dm1, err := env.channel.DirectCreate(env.ctx, protocol.ChannelDirectCreateInput{Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	dm2, err := env.channel.DirectCreate(env.ctx, protocol.ChannelDirectCreateInput{Agent: "claude"})
	if err != nil || dm1 != dm2 {
		t.Fatalf("DirectCreate should be idempotent: %q vs %q err=%v", dm1, dm2, err)
	}
}

func TestChannelThreadCreateIsIdempotentAndLinked(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	msg, err := env.channel.Send(env.ctx, protocol.SayRequest{Id: "general", Text: "Root topic"})
	if err != nil {
		t.Fatal(err)
	}
	th1, err := env.channel.ThreadCreate(env.ctx, protocol.ChannelThreadCreateInput{Id: msg.Id})
	if err != nil {
		t.Fatal(err)
	}
	th2, err := env.channel.ThreadCreate(env.ctx, protocol.ChannelThreadCreateInput{Id: msg.Id})
	if err != nil || th1 != th2 {
		t.Fatalf("ThreadCreate should be idempotent: %q vs %q err=%v", th1, th2, err)
	}
	reply, err := env.channel.Send(env.ctx, protocol.SayRequest{Id: th1, Text: "Thread reply"})
	if err != nil || reply.Text != "Thread reply" {
		t.Fatalf("sending to thread failed: %+v err=%v", reply, err)
	}
}

func TestChannelMessageUpdateDeleteAndPreviewDelete(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	msg, _ := env.channel.Send(env.ctx, protocol.SayRequest{Id: "general", Text: "Initial text"})
	edited, err := env.channel.MessageUpdate(env.ctx, protocol.MessageEdit{Id: msg.Id, Text: "Edited text"})
	if err != nil || edited.Text != "Edited text" {
		t.Fatalf("MessageUpdate failed: %+v err=%v", edited, err)
	}
	if err := env.channel.MessageDelete(env.ctx, msg.Id); err != nil {
		t.Fatalf("MessageDelete failed: %v", err)
	}
	msgs, _ := env.channel.MessageList(env.ctx, protocol.ChannelMessageListInput{Id: "general"})
	var sawDeleted bool
	for _, m := range msgs {
		if m.Id == msg.Id {
			if m.Deleted == nil {
				t.Fatalf("deleted message %s missing Deleted timestamp: %+v", msg.Id, m)
			}
			sawDeleted = true
		}
	}
	if !sawDeleted {
		t.Fatalf("soft-deleted message %s should preserve tombstone row", msg.Id)
	}
}

func TestChannelMessageSearchFiltersByChannelAndQuery(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ch2, _ := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "design"})
	_, _ = env.channel.Send(env.ctx, protocol.SayRequest{Id: "general", Text: "Deploy PostgreSQL cluster"})
	_, _ = env.channel.Send(env.ctx, protocol.SayRequest{Id: ch2, Text: "PostgreSQL icon mockup"})

	allHits := env.channel.MessageSearch(env.ctx, protocol.MessageSearch{Text: "PostgreSQL"})
	if len(allHits) != 2 {
		t.Fatalf("expected 2 global search hits, got %d", len(allHits))
	}
	scoped := env.channel.MessageSearch(env.ctx, protocol.MessageSearch{Channel: &ch2, Text: "PostgreSQL"})
	if len(scoped) != 1 || !strings.Contains(scoped[0].Message.Text, "mockup") {
		t.Fatalf("channel-scoped search mismatch: %+v", scoped)
	}
}

func TestChannelReactionsToggleOnAndOff(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	msg, _ := env.channel.Send(env.ctx, protocol.SayRequest{Id: "general", Text: "Ship it!"})
	added, err := env.channel.ReactionSet(env.ctx, protocol.ReactionSet{Id: msg.Id, Emoji: "rocket", On: true})
	if err != nil || len(added.Reactions) != 1 || added.Reactions[0].Emoji != "rocket" {
		t.Fatalf("add reaction failed: %+v err=%v", added.Reactions, err)
	}
	removed, err := env.channel.ReactionSet(env.ctx, protocol.ReactionSet{Id: msg.Id, Emoji: "rocket", On: false})
	if err != nil || len(removed.Reactions) != 0 {
		t.Fatalf("remove reaction failed: %+v err=%v", removed.Reactions, err)
	}
}

func TestChannelPinAndUnpinLifecycle(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	msg, _ := env.channel.Send(env.ctx, protocol.SayRequest{Id: "general", Text: "Important SOP"})
	if _, err := env.channel.PinSet(env.ctx, protocol.ChannelPinSetInput{Id: msg.Id, On: true}); err != nil {
		t.Fatal(err)
	}
	if pins, _ := env.channel.PinList(env.ctx, "general"); len(pins) != 1 {
		t.Fatalf("expected 1 pin, got %d", len(pins))
	}
	if _, err := env.channel.PinSet(env.ctx, protocol.ChannelPinSetInput{Id: msg.Id, On: false}); err != nil {
		t.Fatal(err)
	}
	if pins, _ := env.channel.PinList(env.ctx, "general"); len(pins) != 0 {
		t.Fatalf("expected 0 pins after unpin, got %d", len(pins))
	}
}

func TestChannelArchiveAndUnarchiveState(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	id, _ := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "old-proj"})
	if err := env.channel.ArchiveSet(env.ctx, protocol.OnSet{Id: id, On: true}); err != nil {
		t.Fatalf("archive failed: %v", err)
	}
	var archived bool
	for _, ch := range env.channel.List(env.ctx) {
		if ch.Id == id && ch.Archived != nil {
			archived = true
		}
	}
	if !archived {
		t.Fatalf("expected channel %s archived", id)
	}
	if err := env.channel.ArchiveSet(env.ctx, protocol.OnSet{Id: id, On: false}); err != nil {
		t.Fatalf("unarchive failed: %v", err)
	}
}

func TestChannelNotifyLevelUpdate(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	id, _ := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "alerts"})
	mute, _ := protocol.ParseNotify("muted")
	if mute == "" {
		mute = protocol.NotifyAll
	}
	if err := env.channel.NotifySet(env.ctx, protocol.NotifyRequest{Id: id, Notify: mute}); err != nil {
		t.Fatalf("NotifySet failed: %v", err)
	}
	for _, ch := range env.channel.List(env.ctx) {
		if ch.Id == id && ch.Notify != mute {
			t.Fatalf("expected notify %q, got %q", mute, ch.Notify)
		}
	}
}

func TestChannelMarkReadMarkUnreadAndUnreadList(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	id, _ := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "updates"})
	msg, _ := env.channel.Send(env.ctx, protocol.SayRequest{Id: id, Text: "Release 1.0"})
	if err := env.channel.MarkUnread(env.ctx, protocol.ChannelMarkUnreadInput{Id: id, Number: msg.Number}); err != nil {
		t.Fatalf("MarkUnread failed: %v", err)
	}
	unreads := env.channel.UnreadList(env.ctx)
	var sawUnread bool
	for _, u := range unreads {
		if u.Channel == id && u.Unread > 0 {
			sawUnread = true
		}
	}
	if !sawUnread {
		t.Fatalf("expected unread count > 0 for %s, got %+v", id, unreads)
	}
	if err := env.channel.MarkRead(env.ctx, protocol.ChannelMarkReadInput{Id: id}); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}
}

func TestChannelDeletePreviewAndRejectGeneralDelete(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	if err := env.channel.Delete(env.ctx, "general"); err == nil {
		t.Fatalf("deleting default general channel must be rejected")
	}
	id, _ := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "disposable"})
	prev, err := env.channel.PreviewDelete(env.ctx, id)
	if err != nil || len(prev.Does) == 0 {
		t.Fatalf("PreviewDelete failed: %+v err=%v", prev, err)
	}
	if err := env.channel.Delete(env.ctx, id); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
}

func TestChannelNewMessageHookFiresOnSend(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	var hooked []protocol.ChatMessage
	env.channel.SetOnNewMessage(func(_ context.Context, msg protocol.ChatMessage) {
		hooked = append(hooked, msg)
	})
	_, err := env.channel.Send(env.ctx, protocol.SayRequest{Id: "general", Text: "Trigger hook"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hooked) != 1 || hooked[0].Text != "Trigger hook" {
		t.Fatalf("expected OnNewMessage hook called once, got %+v", hooked)
	}
}

func TestIssueBodyNoteOwnerRelationsDoneListAndChannelResidentPreserved(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	// 1. Long initial markdown (>140 chars) is persisted verbatim into a real BodyNoteId (no 140-char truncation),
	//    and Agent field on IssueRequest does not fabricate AssignedAgent (Owner is the sole owner).
	longBody := strings.Repeat("Architecture detail line for note body persistence. ", 8)
	owner := &protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: "lucas"}
	ghostAgent := "worker-legacy"
	target, err := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Related target"})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}
	rels := []protocol.IssueRelation{{Kind: protocol.IssueRelationKindRelated, Issue: target.Issue.Id}}
	created, err := env.issue.Create(env.ctx, protocol.IssueRequest{
		Title:       "BodyNote & Relations SSOT",
		Description: &longBody,
		Owner:       owner,
		Agent:       &ghostAgent,
		Relations:   &rels,
	})
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}
	if created.Issue.BodyNoteId == "" || strings.HasPrefix(string(created.Issue.BodyNoteId), "issue-") {
		t.Fatalf("expected real non-synthetic BodyNoteId on create, got %q", created.Issue.BodyNoteId)
	}
	if created.Issue.AssignedAgent != nil {
		t.Fatalf("expected AssignedAgent nil (Owner-only model), got %+v", created.Issue.AssignedAgent)
	}
	if created.Issue.Owner == nil || created.Issue.Owner.Id != "lucas" {
		t.Fatalf("expected Owner=lucas, got %+v", created.Issue.Owner)
	}

	// Verify full >140-char markdown is in the backing Note doc, and survives reload + issue.update.
	content, nErr := env.note.ContentGet(env.ctx, protocol.NoteReadRequest{ID: created.Issue.BodyNoteId})
	if nErr != nil || !strings.Contains(content.Content, "Architecture detail line") || len(content.Content) < 350 {
		t.Fatalf("expected full body persisted in Note doc, got len=%d err=%v", len(content.Content), nErr)
	}
	updatedBody := "Updated full specification after note already materialized: " + strings.Repeat("Z", 220)
	if _, uErr := env.issue.Update(env.ctx, protocol.IssueUpdateInput{
		Id:          created.Issue.Id,
		Description: &updatedBody,
	}); uErr != nil {
		t.Fatalf("issue.Update description: %v", uErr)
	}
	contentAfter, nErr := env.note.ContentGet(env.ctx, protocol.NoteReadRequest{ID: created.Issue.BodyNoteId})
	if nErr != nil || !strings.Contains(contentAfter.Content, strings.Repeat("Z", 220)) {
		t.Fatalf("expected issue.Update description synced into real Note doc, got content=%q err=%v", contentAfter.Content, nErr)
	}

	// Verify Relations survived SQLite reload.
	reloaded, gErr := env.issue.Get(env.ctx, created.Issue.Id)
	if gErr != nil || len(reloaded.Relations) != 1 || reloaded.Relations[0].Issue != target.Issue.Id {
		t.Fatalf("expected Relations persisted in entity_link, got %+v err=%v", reloaded.Relations, gErr)
	}

	// 2. issue.list({status: done}) returns done issues even when Closed is omitted.
	if _, sErr := env.issue.UpdateStatus(env.ctx, protocol.IssueStatusUpdateInput{
		Id:     created.Issue.Id,
		Status: protocol.IssueStatusDone,
	}); sErr != nil {
		t.Fatalf("UpdateStatus done: %v", sErr)
	}
	doneStatus := protocol.IssueStatusDone
	doneList := env.issue.List(env.ctx, protocol.IssueFilter{Status: &doneStatus})
	if len(doneList) != 1 || doneList[0].Id != created.Issue.Id {
		t.Fatalf("expected issue.list(status=done) to return closed done issue, got %+v", doneList)
	}

	// 3. channel.update editing description only must NOT wipe active channel members.
	chID, cErr := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "ops-room", Members: []string{"coder-1"}})
	if cErr != nil {
		t.Fatalf("channel create: %v", cErr)
	}
	newChDesc := "Updated room description"
	if uErr := env.channel.Update(env.ctx, protocol.ChannelUpdateInput{Id: chID, Description: &newChDesc}); uErr != nil {
		t.Fatalf("channel.Update description: %v", uErr)
	}
	members := env.channel.ActiveAgentMemberIDs(env.ctx, chID)
	if len(members) != 1 || members[0] != "coder-1" {
		t.Fatalf("expected agent member coder-1 preserved on description edit, got %v", members)
	}
}

func TestIssueCreateZeroZombieNotesAndCompensation(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	pool, err := db.OpenSQLiteFile(env.ctx, env.store.SQL.Path())
	if err != nil {
		t.Fatalf("OpenSQLiteFile: %v", err)
	}
	defer func() { _ = pool.Close() }()
	countNotes := func() int {
		t.Helper()
		var n int
		if err := pool.Reader().QueryRowVal(env.ctx, `SELECT COUNT(*) FROM note`).Scan(&n); err != nil {
			t.Fatalf("count note rows: %v", err)
		}
		return n
	}

	// 1. issue.Create produces exactly 1 real note_* (version=1, seq=1, disk + CRDT) and 0 issue-* zombie rows.
	created, apiErr := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Real note only"})
	if apiErr != nil {
		t.Fatalf("issue.Create: %v", apiErr)
	}
	if total := countNotes(); total != 1 {
		t.Fatalf("expected 1 total note row (including hidden), got %d", total)
	}
	bodyNote, err := env.store.SQL.Note.Get(env.ctx, created.Issue.BodyNoteId)
	if err != nil || bodyNote == nil {
		t.Fatalf("Note.Get(%q): %+v err=%v", created.Issue.BodyNoteId, bodyNote, err)
	}
	if strings.HasPrefix(bodyNote.ID, "issue-") {
		t.Fatalf("expected real non-synthetic BodyNoteId, got %q", bodyNote.ID)
	}
	if bodyNote.Version != 1 || bodyNote.Seq != 1 {
		t.Fatalf("expected version=1 seq=1, got version=%d seq=%d", bodyNote.Version, bodyNote.Seq)
	}
	if exists, err := env.note.Manager().Storage.HasDirectory(bodyNote.ID); err != nil || !exists {
		t.Fatalf("expected live note directory on disk for %q, exists=%v err=%v", bodyNote.ID, exists, err)
	}
	if snap, err := env.store.SQL.Note.CollabSnapshot(env.ctx, bodyNote.ID); err != nil || len(snap) == 0 {
		t.Fatalf("expected non-empty collab snapshot for %q, len=%d err=%v", bodyNote.ID, len(snap), err)
	}

	// 2. When CreateBodyNote fails, issue.Create fails loudly and inserts 0 issue rows.
	origCreate := env.issue.createBodyNote
	env.issue.createBodyNote = func(context.Context, string, string) (string, error) {
		return "", os.ErrPermission
	}
	if _, failErr := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Should fail note"}); failErr == nil {
		t.Fatal("expected error when CreateBodyNote fails")
	}
	env.issue.createBodyNote = origCreate
	issuesAfterFail, err := env.store.SQL.Issue.All(env.ctx)
	if err != nil || len(issuesAfterFail) != 1 {
		t.Fatalf("expected only 1 issue after CreateBodyNote error, got len=%d err=%v", len(issuesAfterFail), err)
	}

	// 3. When issueRepo.Put fails, the newly created body note is compensated/deleted from SQL and disk.
	writer := pool.Writer()
	if _, err := writer.ExecContext(env.ctx, `
		CREATE TRIGGER test_abort_issue_insert
		BEFORE INSERT ON issue
		WHEN NEW.title = 'trigger-abort'
		BEGIN
			SELECT RAISE(ABORT, 'injected insert failure');
		END;
	`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if _, failErr := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "trigger-abort"}); failErr == nil {
		t.Fatal("expected error when issueRepo.Put aborts")
	}
	if total := countNotes(); total != 1 {
		t.Fatalf("expected compensated note deleted (1 total note left), got %d", total)
	}
	entries, err := os.ReadDir(filepath.Join(env.store.Home, "note"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 note directory on disk after compensation, got %d err=%v", len(entries), err)
	}
	if _, err := writer.ExecContext(env.ctx, `DROP TRIGGER test_abort_issue_insert`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}

	// 4. Creating a visible Doc note linked to an issue with an empty hidden body note rebinds BodyNoteId and deletes the old stub.
	oldStubID := created.Issue.BodyNoteId
	md := "# Detailed spec\n\nFull content here."
	visible, nErr := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "Full Spec Note",
		NoteType: protocol.NoteTypeDoc,
		Issue:    &created.Issue.Id,
		Markdown: &md,
	})
	if nErr != nil {
		t.Fatalf("create visible doc note: %v", nErr)
	}
	reloaded, gErr := env.issue.Get(env.ctx, created.Issue.Id)
	if gErr != nil || reloaded.BodyNoteId != visible.ID {
		t.Fatalf("expected BodyNoteId rebound to %q, got %q err=%v", visible.ID, reloaded.BodyNoteId, gErr)
	}
	if _, getErr := env.note.Get(env.ctx, oldStubID); getErr == nil {
		t.Fatalf("expected old empty hidden body note %q to be deleted", oldStubID)
	}
}
