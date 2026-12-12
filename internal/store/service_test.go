package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	domaincore "vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func openTestService(t *testing.T) *Service {
	t.Helper()
	svc, err := OpenService(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("OpenService: %v", err)
	}
	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("Service.Close: %v", err)
		}
	})
	return svc
}

func makeTestIssue(id string, num int64, title string, createdAt int64) protocol.Issue {
	return protocol.Issue{
		Id:          id,
		Number:      num,
		Title:       title,
		Description: "desc for " + title,
		Mandate:     protocol.IssueMandateInferred("test"),
		Assignments: []protocol.Assignment{},
		Priority:    protocol.PriorityMedium,
		CreatedAt:   createdAt,
		BlockedBy:   []protocol.IssueId{},
		Status:      protocol.IssueStatusBacklog,
		Moves:       []protocol.IssueMoveOption{},
		Deliver:     protocol.DeliverableChange,
		Findings:    []protocol.Finding{},
		Questions:   []protocol.Question{},
		Stage:       protocol.IssueStageDraft(createdAt),
		BodyNoteId:  "issue-" + id,
	}
}

func makeTestSession(id string, controller protocol.SessionController, role *protocol.AgentRole, hiredAt int64) protocol.Session {
	return protocol.Session{
		Id:         id,
		Controller: controller,
		Role:       role,
		Name:       "Agent " + id,
		Runtime:    "claude",
		Brief:      "test brief",
		Policy:     protocol.ExecutionPolicySandboxDir(),
		Bindings:   []protocol.ContextRef{},
		HiredAt:    hiredAt,
		Phase:      protocol.NewPhaseResting(),
	}
}

func TestBatchChunkingExceedsSQLBindParamLimit(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	// 1. >500 session events upsert + COALESCE preserves existing run_id.
	roleWorker := protocol.AgentRoleWorker
	sess := makeTestSession("sess-batch-1", protocol.SessionControllerUser, &roleWorker, 1000)
	if err := svc.Session.Put(ctx, &sess, false); err != nil {
		t.Fatalf("Session.Put: %v", err)
	}
	runID := "run-keep-me"
	events := make([]protocol.SessionEvent, 520)
	for i := range events {
		ev := protocol.NewSessionEvent(int64(i), 1, 1000+int64(i), protocol.SessionEventTypeAssistantMessage, fmt.Sprintf("ev-%d", i))
		if i == 0 {
			ev.Run = &runID
		}
		events[i] = ev
	}
	if err := svc.Session.UpsertEventsBatch(ctx, []SessionEventBatch{{SessionID: "sess-batch-1", Events: events}}); err != nil {
		t.Fatalf("UpsertEventsBatch(520): %v", err)
	}
	maxSeq, err := svc.Session.MaxEventSeq(ctx, "sess-batch-1")
	if err != nil || maxSeq != 519 {
		t.Fatalf("MaxEventSeq = (%d, %v), want (519, nil)", maxSeq, err)
	}
	// Overwrite seq=0 with nil run_id -> DB must preserve existing run_id.
	evOverwrite := protocol.NewSessionEvent(0, 2, 2000, protocol.SessionEventTypeAssistantMessage, "updated-0")
	if err := svc.Session.UpsertEventsBatch(ctx, []SessionEventBatch{{SessionID: "sess-batch-1", Events: []protocol.SessionEvent{evOverwrite}}}); err != nil {
		t.Fatalf("UpsertEventsBatch(overwrite): %v", err)
	}
	runEvents, err := svc.Session.ListEventsTail(ctx, "sess-batch-1", runID, 10)
	if err != nil || len(runEvents) != 1 || runEvents[0].Text != "updated-0" {
		t.Fatalf("expected run_id preserved on seq=0 overwrite, got %+v (err=%v)", runEvents, err)
	}

	// 2. >75 issues batch upsert (35 cols * 80 = 2800 params -> chunked) + dedup last-write-wins.
	issues := make([]protocol.Issue, 0, 81)
	for i := 1; i <= 80; i++ {
		issues = append(issues, makeTestIssue(fmt.Sprintf("iss-b-%03d", i), int64(i), fmt.Sprintf("Batch %d", i), int64(i*10)))
	}
	dup := makeTestIssue("iss-b-001", 1, "Batch 1 Overwritten", 10)
	issues = append(issues, dup)
	if err := svc.Issue.PutBatch(ctx, issues); err != nil {
		t.Fatalf("Issue.PutBatch(81): %v", err)
	}
	got1, err := svc.Issue.Get(ctx, "iss-b-001")
	if err != nil || got1 == nil || got1.Title != "Batch 1 Overwritten" {
		t.Fatalf("PutBatch dedup failed: got %+v (err=%v)", got1, err)
	}
	allIssues, err := svc.Issue.All(ctx)
	if err != nil || len(allIssues) != 80 {
		t.Fatalf("Issue.All len = %d (err=%v), want 80", len(allIssues), err)
	}

	// 3. 140 memory notes rewrite (2100 params -> chunked) while preserving user-authored notes.
	if _, err := svc.Memory.InsertSuperseding(ctx, NewMemory{
		ID: "mem-user-keep", Agent: "coder", Kind: protocol.MemoryKindNote, Scope: "agent",
		Body: "user pinned note", Author: protocol.ActorKindUser, Importance: 5, CreatedAt: 100,
	}, nil); err != nil {
		t.Fatalf("InsertSuperseding user note: %v", err)
	}
	agentNotes := make([]NewMemory, 140)
	for i := range agentNotes {
		agentNotes[i] = NewMemory{
			ID: fmt.Sprintf("mem-a-%03d", i), Agent: "coder", Kind: protocol.MemoryKindNote, Scope: "agent",
			Body: fmt.Sprintf("note body %d", i), Author: protocol.ActorKindAgent, Importance: 1, CreatedAt: int64(200 + i),
		}
	}
	written, err := svc.Memory.RewriteAgentNotes(ctx, "coder", agentNotes)
	if err != nil || written != 140 {
		t.Fatalf("RewriteAgentNotes = (%d, %v), want (140, nil)", written, err)
	}
	listedMem, err := svc.Memory.List(ctx, "coder")
	if err != nil || len(listedMem) != 141 {
		t.Fatalf("Memory.List len = %d (err=%v), want 141", len(listedMem), err)
	}

	// 4. Connector 230 inbound + 250 outgoing pieces.
	if err := svc.Connector.Connect(ctx, protocol.ConnectorIDWeixin, "secret-token", "u1", nil, 1000, "retired"); err != nil {
		t.Fatalf("Connector.Connect: %v", err)
	}
	inRows := make([]ConnectorInboundRow, 230)
	for i := range inRows {
		inRows[i] = ConnectorInboundRow{ID: fmt.Sprintf("ext-%03d", i), From: "u1", Text: fmt.Sprintf("msg %d", i)}
	}
	accepted, err := svc.Connector.Accept(ctx, protocol.ConnectorIDWeixin, inRows, "cur-230", 1100)
	if err != nil || !accepted {
		t.Fatalf("Connector.Accept(230) = (%v, %v)", accepted, err)
	}
	pendingIn, err := svc.Connector.PendingInbound(ctx, protocol.ConnectorIDWeixin)
	if err != nil || len(pendingIn) != 230 {
		t.Fatalf("PendingInbound = %d (err=%v), want 230", len(pendingIn), err)
	}
	pieces := make([]string, 250)
	for i := range pieces {
		pieces[i] = fmt.Sprintf("piece-%03d", i)
	}
	if err := svc.Connector.AddOutgoing(ctx, protocol.ConnectorIDWeixin, "msg-out-1", pieces, 1200); err != nil {
		t.Fatalf("AddOutgoing(250): %v", err)
	}
	pendingOut, err := svc.Connector.PendingOutgoing(ctx, protocol.ConnectorIDWeixin)
	if err != nil || len(pendingOut) != 250 {
		t.Fatalf("PendingOutgoing = %d (err=%v), want 250", len(pendingOut), err)
	}
	acct, err := svc.Connector.Account(ctx, protocol.ConnectorIDWeixin)
	if err != nil || acct == nil || acct.Cursor != "cur-230" {
		t.Fatalf("Connector.Account: %+v, err=%v", acct, err)
	}
	if strings.Contains(acct.String(), "secret-token") {
		t.Fatalf("ConnectorAccountRow.String() leaked secret!")
	}

	// 5. 240 parsed links (2160 params -> chunked) while preserving explicit links.
	explicitLink, err := domaincore.NewCanonicalLink(
		protocol.EntityRef{Kind: protocol.EntityKindNote, ID: "note-hub"},
		protocol.RelationKindInProject,
		protocol.EntityRef{Kind: protocol.EntityKindProject, ID: "repo-1"},
		protocol.LinkOriginExplicit, nil, "user:self", 1000,
	)
	if err != nil {
		t.Fatalf("NewCanonicalLink: %v", err)
	}
	if _, err := svc.Link.Upsert(ctx, explicitLink); err != nil {
		t.Fatalf("Link.Upsert: %v", err)
	}
	parsedLinks := make([]protocol.NoteLinkRef, 240)
	for i := range parsedLinks {
		parsedLinks[i] = protocol.NoteLinkRef{
			Kind:     protocol.EntityKindNote,
			ID:       fmt.Sprintf("target-%03d", i),
			Relation: protocol.RelationKindLink,
		}
	}
	if err := svc.Link.ReplaceParsedLinks(ctx, protocol.EntityRef{Kind: protocol.EntityKindNote, ID: "note-hub"}, parsedLinks, "user:self", 1100); err != nil {
		t.Fatalf("ReplaceParsedLinks(240): %v", err)
	}
	linkList, err := svc.Link.ListForEntity(ctx, protocol.EntityLinkListRequest{
		EntityKind: protocol.EntityKindNote, EntityId: "note-hub",
	})
	if err != nil || len(linkList.Outgoing) != 241 {
		t.Fatalf("Link.ListForEntity outgoing = %d (err=%v), want 241", len(linkList.Outgoing), err)
	}
}

func TestOptimisticLockingCASAndHooksRollback(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	// 1. Issue optimistic locking.
	iss := makeTestIssue("iss-rev-1", 1, "Initial title", 1000)
	if err := svc.Issue.Put(ctx, &iss); err != nil {
		t.Fatalf("Issue.Put: %v", err)
	}
	_, rev1, err := svc.Issue.GetWithRevision(ctx, "iss-rev-1")
	if err != nil || rev1 != 1 {
		t.Fatalf("GetWithRevision = (%d, %v), want 1", rev1, err)
	}
	iss.Title = "Updated title"
	rev2, err := svc.Issue.PutChecked(ctx, &iss, rev1)
	if err != nil || rev2 != 2 {
		t.Fatalf("PutChecked = (%d, %v), want 2", rev2, err)
	}
	iss.Title = "Stale write"
	if _, err := svc.Issue.PutChecked(ctx, &iss, rev1); !IsRevisionConflict(err) {
		t.Fatalf("expected revision conflict, got %v", err)
	}
	stored, curRev, err := svc.Issue.GetWithRevision(ctx, "iss-rev-1")
	if err != nil || curRev != 2 || stored.Title != "Updated title" {
		t.Fatalf("unexpected stored issue: %+v rev=%d err=%v", stored, curRev, err)
	}

	// 2. Cron optimistic locking & MutateCAS.
	cron := protocol.Cron{
		Id:      "cron-rev-1",
		Name:    "Daily check",
		Text:    "ping",
		Channel: "general",
		When:    protocol.CronWhen{Kind: protocol.CronWhenKindCron, Cron: &protocol.CronWhenExpr{Expr: "0 * * * *"}},
		Tz:      "UTC",
		Enabled: true,
		Created: 1000,
		By:      protocol.ActorKindUser,
	}
	crev1, err := svc.Cron.UpsertChecked(ctx, &cron, nil, nil)
	if err != nil || crev1 != 1 {
		t.Fatalf("Cron.UpsertChecked insert = (%d, %v), want 1", crev1, err)
	}
	cron.Enabled = false
	crev2, err := svc.Cron.UpsertChecked(ctx, &cron, nil, &crev1)
	if err != nil || crev2 != 2 {
		t.Fatalf("Cron.UpsertChecked update = (%d, %v), want 2", crev2, err)
	}
	cron.Enabled = true
	if _, err := svc.Cron.UpsertChecked(ctx, &cron, nil, &crev1); !IsRevisionConflict(err) {
		t.Fatalf("expected cron revision conflict, got %v", err)
	}
	updatedCron, err := svc.Cron.MutateCAS(ctx, "cron-rev-1", func(c *protocol.Cron) { c.Pending = true })
	if err != nil || updatedCron == nil || !updatedCron.Pending {
		t.Fatalf("Cron.MutateCAS = (%+v, %v)", updatedCron, err)
	}
	_, crev3, err := svc.Cron.GetWithRevision(ctx, "cron-rev-1")
	if err != nil || crev3 != 3 {
		t.Fatalf("cron rev after MutateCAS = (%d, %v), want 3", crev3, err)
	}

	// 3. PostCommitHooks & RunTxWithEvents discard on rollback / retry, fire FIFO on commit.
	const sliceBoard = db.DirtyMask(1 << 0)
	var hookLog []string
	_, _, _, err = db.RunTxWithEvents[struct{}, string](ctx, svc.Pool(), db.TxOptions{MaxAttempts: 1}, func(tx *db.Tx, ev *db.EventCollector[string]) (struct{}, error) {
		tx.OnCommit(func() { hookLog = append(hookLog, "should-not-run") })
		ev.Emit("rolled-back-event")
		return struct{}{}, fmt.Errorf("intentional rollback")
	})
	if err == nil || len(hookLog) != 0 {
		t.Fatalf("expected rollback to discard hooks, err=%v hookLog=%v", err, hookLog)
	}
	attempts := 0
	_, mask, events, err := db.RunTxWithEvents[struct{}, string](ctx, svc.Pool(), db.TxOptions{
		MaxAttempts: 3,
		IsRetryable: IsRevisionConflict,
	}, func(tx *db.Tx, ev *db.EventCollector[string]) (struct{}, error) {
		attempts++
		tx.MarkDirty(sliceBoard)
		tx.OnCommit(func() { hookLog = append(hookLog, fmt.Sprintf("attempt-%d-a", attempts)) })
		tx.OnCommit(func() { hookLog = append(hookLog, fmt.Sprintf("attempt-%d-b", attempts)) })
		ev.Emit(fmt.Sprintf("ev-%d", attempts))
		if attempts == 1 {
			return struct{}{}, &DbError{Kind: DbErrRevisionConflict, ConflictEntity: "test", ConflictID: "1", ExpectedRev: 1}
		}
		return struct{}{}, nil
	})
	if err != nil || attempts != 2 || !mask.Has(sliceBoard) || len(events) != 1 || events[0] != "ev-2" {
		t.Fatalf("retry result mismatch: attempts=%d mask=%v events=%v err=%v", attempts, mask, events, err)
	}
	if strings.Join(hookLog, ",") != "attempt-2-a,attempt-2-b" {
		t.Fatalf("expected FIFO hooks from winning attempt only, got %v", hookLog)
	}
}

func TestCorruptCheckAndJSONFailLoudly(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	// CHECK constraint rejects invalid enum value at write time.
	_, err := svc.Pool().Writer().ExecVal(ctx, `INSERT INTO "remote_device" ("id","name","platform","token_hash","scope","created_at") VALUES ('d1','bad','invalid_os','h1','client',1)`)
	if err == nil {
		t.Fatalf("expected SQLite CHECK constraint to reject invalid platform")
	}

	// Corrupt JSON in cron.spec fails loudly on read.
	_, err = svc.Pool().Writer().ExecVal(ctx, `INSERT INTO "cron" ("id","name","body","channel_id","spec","tz","enabled","created_at","set_by","pending","revision") VALUES ('c-bad','bad','body','general','{not-json','UTC',1,100,'user',0,1)`)
	if err != nil {
		t.Fatalf("seed corrupt cron row: %v", err)
	}
	if _, err := svc.Cron.List(ctx); err == nil {
		t.Fatalf("expected Cron.List to fail loudly on corrupt JSON")
	}
}

func TestIssueCommentsActivitiesAndSessionOwnerSpine(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	iss1 := makeTestIssue("i1", 1, "Issue 1", 10)
	iss2 := makeTestIssue("i2", 2, "Issue 2", 20)
	if err := svc.Issue.Put(ctx, &iss1); err != nil {
		t.Fatalf("Put i1: %v", err)
	}
	if err := svc.Issue.Put(ctx, &iss2); err != nil {
		t.Fatalf("Put i2: %v", err)
	}

	// Comments CRUD + idempotency + pagination + cascade.
	c1, ins1, err := svc.Issue.CreateComment(ctx, NewIssueComment{
		ID: "ic_1", IssueID: "i1", Author: protocol.ActorRefSelfUser(),
		Body: "first comment", Mentions: []protocol.ActorRef{protocol.ActorRefAgent("coder")},
		SendKey: strPtr("k1"), CreatedAt: 100,
	})
	if err != nil || !ins1 || c1.Id != "ic_1" {
		t.Fatalf("CreateComment c1: (%+v, %v, %v)", c1, ins1, err)
	}
	dup, insDup, err := svc.Issue.CreateComment(ctx, NewIssueComment{
		ID: "ic_dup", IssueID: "i1", Author: protocol.ActorRefSelfUser(),
		Body: "ignored", SendKey: strPtr("k1"), CreatedAt: 150,
	})
	if err != nil || insDup || dup.Id != "ic_1" {
		t.Fatalf("CreateComment idempotent replay: (%+v, %v, %v)", dup, insDup, err)
	}
	_, _, _ = svc.Issue.CreateComment(ctx, NewIssueComment{
		ID: "ic_2", IssueID: "i1", Author: protocol.ActorRefAgent("coder"),
		Body: "second", Attachments: []protocol.Attachment{{Id: "att_1", Name: "log.txt", Type: "text/plain", Size: 12}}, CreatedAt: 200,
	})
	_, _, _ = svc.Issue.CreateComment(ctx, NewIssueComment{
		ID: "ic_3", IssueID: "i1", Author: protocol.ActorRefSelfUser(), Body: "third", CreatedAt: 300,
	})
	_, _, _ = svc.Issue.CreateComment(ctx, NewIssueComment{
		ID: "ic_other", IssueID: "i2", Author: protocol.ActorRefSelfUser(), Body: "other", SendKey: strPtr("k1"), CreatedAt: 250,
	})
	lim2 := 2
	latest2, err := svc.Issue.ListComments(ctx, "i1", &lim2, nil)
	if err != nil || len(latest2) != 2 || latest2[0].Id != "ic_2" || latest2[1].Id != "ic_3" {
		t.Fatalf("ListComments(limit=2): %+v err=%v", latest2, err)
	}
	lim1 := 1
	before300 := int64(300)
	b300, err := svc.Issue.ListComments(ctx, "i1", &lim1, &before300)
	if err != nil || len(b300) != 1 || b300[0].Id != "ic_2" {
		t.Fatalf("ListComments(limit=1, before=300): %+v err=%v", b300, err)
	}
	if ok, err := svc.Issue.DeleteComment(ctx, "i2", "ic_2"); err != nil || ok {
		t.Fatalf("mismatched delete should be false, got (%v, %v)", ok, err)
	}
	if ok, err := svc.Issue.DeleteComment(ctx, "i1", "ic_2"); err != nil || !ok {
		t.Fatalf("scoped delete failed: (%v, %v)", ok, err)
	}
	if n, err := svc.Issue.DeleteCommentsForIssue(ctx, "i1"); err != nil || n != 2 {
		t.Fatalf("DeleteCommentsForIssue = (%d, %v), want 2", n, err)
	}

	// Activities.
	acts := []protocol.IssueActivityRecord{
		{
			Id: "act_2", IssueId: "i1", Actor: protocol.ActorRefSelfUser(), CreatedAt: 200,
			Payload: protocol.IssueActivityPayload{
				Kind:            protocol.IssueActivityPayloadKindPriorityChanged,
				PriorityChanged: &protocol.IssueActivityPriorityChanged{From: protocol.PriorityMedium, To: protocol.PriorityHigh},
			},
		},
		{
			Id: "act_1", IssueId: "i1", Actor: protocol.ActorRefSelfUser(), CreatedAt: 100,
			Payload: protocol.IssueActivityPayload{
				Kind:          protocol.IssueActivityPayloadKindStatusChanged,
				StatusChanged: &protocol.IssueActivityStatusChanged{From: protocol.IssueStatusBacklog, To: protocol.IssueStatusTodo},
			},
		},
	}
	if err := svc.Issue.AppendActivities(ctx, acts); err != nil {
		t.Fatalf("AppendActivities: %v", err)
	}
	listedActs, err := svc.Issue.ListActivities(ctx, "i1")
	if err != nil || len(listedActs) != 2 || listedActs[0].Id != "act_1" || listedActs[1].Id != "act_2" {
		t.Fatalf("ListActivities: %+v err=%v", listedActs, err)
	}

	// Session owner spine.
	roleOrch := protocol.AgentRoleOrchestrator
	roleWorker := protocol.AgentRoleWorker
	sOrch := makeTestSession("s-orch", protocol.SessionControllerDaemon, &roleOrch, 100)
	sWS := makeTestSession("s-ws", protocol.SessionControllerUser, &roleWorker, 200)
	sWorker := makeTestSession("s-worker", protocol.SessionControllerIssueBoard, &roleWorker, 300)
	sRefine := makeTestSession("s-refine", protocol.SessionControllerIssueBoard, &roleWorker, 400)
	sHelper := makeTestSession("s-helper", protocol.SessionControllerIssueBoard, &roleWorker, 500)
	for _, s := range []*protocol.Session{&sOrch, &sWS, &sWorker, &sRefine, &sHelper} {
		if err := svc.Session.Put(ctx, s, false); err != nil {
			t.Fatalf("Session.Put(%s): %v", s.Id, err)
		}
	}
	if own, err := svc.Session.OwnerOf(ctx, "s-orch"); err != nil || own == nil || own.OwnerType != "orchestrator" {
		t.Fatalf("s-orch owner: %+v err=%v", own, err)
	}
	if own, err := svc.Session.OwnerOf(ctx, "s-ws"); err != nil || own == nil || own.OwnerType != "workspace" {
		t.Fatalf("s-ws owner: %+v err=%v", own, err)
	}

	issOwner := makeTestIssue("iss-owner-1", 10, "Owner spine", 1000)
	issOwner.Assignments = []protocol.Assignment{{
		Id: "asg-1", Issue: "iss-owner-1", Agent: "coder", AssignedAt: 1000,
		Executions: []protocol.Execution{
			{Kind: protocol.ExecutionKindWorker, Session: "s-worker", StartedAt: 1000},
			{Kind: protocol.ExecutionKindOrchestrator, Session: "s-orch", StartedAt: 1001},
		},
	}}
	issOwner.Refining = &protocol.IssueRefining{Session: "s-refine", Name: "Refiner"}
	if err := svc.Issue.Put(ctx, &issOwner); err != nil {
		t.Fatalf("Issue.Put(iss-owner-1): %v", err)
	}
	if own, _ := svc.Session.OwnerOf(ctx, "s-orch"); own == nil || own.OwnerType != "orchestrator" {
		t.Fatalf("s-orch should keep orchestrator owner, got %+v", own)
	}
	if own, _ := svc.Session.OwnerOf(ctx, "s-worker"); own == nil || own.OwnerType != "issue" || own.OwnerID != "iss-owner-1" {
		t.Fatalf("s-worker should have issue owner, got %+v", own)
	}
	sub := protocol.SessionSubjectIssue("iss-owner-1")
	modeReview := protocol.SessionModeReview
	sHelper.Subject = &sub
	sHelper.Mode = &modeReview
	if err := svc.Session.Put(ctx, &sHelper, false); err != nil {
		t.Fatalf("Put s-helper: %v", err)
	}
	for _, sid := range []string{"s-worker", "s-refine", "s-helper"} {
		found, err := svc.IssueForSession(ctx, sid)
		if err != nil || found == nil || found.Id != "iss-owner-1" {
			t.Fatalf("IssueForSession(%s) = (%+v, %v)", sid, found, err)
		}
	}
	snap, err := svc.Issue.BoardProjectionSnapshot(ctx, svc.Session, 10)
	if err != nil || len(snap.Sessions) != 5 || len(snap.Issues) != 3 {
		t.Fatalf("BoardProjectionSnapshot: sessions=%d issues=%d err=%v", len(snap.Sessions), len(snap.Issues), err)
	}
}

func TestChannelFTSDeliveriesAndNoteLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	// metaAttachmentFlags parity.
	if f, img := metaAttachmentFlags(nil); f || img {
		t.Fatalf("nil meta should be false,false")
	}
	if f, img := metaAttachmentFlags(strPtr(`{"attachments":[]}`)); f || img {
		t.Fatalf("empty attachments should be false,false")
	}
	if f, img := metaAttachmentFlags(strPtr(`{"attachments":[{"type":"application/pdf"}]}`)); !f || img {
		t.Fatalf("pdf attachment should be true,false")
	}
	if f, img := metaAttachmentFlags(strPtr(`{"attachments":[{"type":"image/png"}]}`)); !f || !img {
		t.Fatalf("png attachment should be true,true")
	}

	// Channel + message + FTS5 search + delivery settle + delete channel cleanup.
	tx, err := svc.BeginTx(ctx)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	if err := svc.Channel.CreateChannelInTx(ctx, tx, NewChannel{ID: "ch-1", Name: "general", At: 100}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	num, err := svc.Channel.InsertMessageInTx(ctx, tx, NewMessage{
		ID: "m1", ChannelID: "ch-1", Sender: "user:self", SenderKind: protocol.ActorKindUser,
		SenderName: "User", Kind: protocol.MessageKindChat,
		Body: "Check https://example.com about quantum widgets", Meta: strPtr(`{"attachments":[{"type":"image/png"}]}`),
		At: 200, Revision: 1,
	})
	if err != nil || num != 1 {
		t.Fatalf("InsertMessage = (%d, %v)", num, err)
	}
	delivID, err := svc.Channel.InsertDeliveryInTx(ctx, tx, NewDelivery{
		MessageID: "m1", ChannelID: "ch-1", Recipient: protocol.ParticipantAgent("coder"),
		Reason: "mention", Wakes: true, At: 200,
	})
	if err != nil || delivID <= 0 {
		t.Fatalf("InsertDelivery = (%d, %v)", delivID, err)
	}
	if _, err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	hits, err := svc.Channel.SearchMessages(ctx, SearchParams{
		Text: "quantum", HasFile: true, HasImage: true, HasLink: true, After: 0, Before: 1000, N: 10,
	})
	if err != nil || len(hits) != 1 || hits[0].Row.ID != "m1" {
		t.Fatalf("FTS5 SearchMessages: %+v err=%v", hits, err)
	}
	// Settle delivery advances agent read cursor monotonically.
	if err := svc.Channel.SettleDelivery(ctx, delivID, DeliveryStatusDelivered, 300); err != nil {
		t.Fatalf("SettleDelivery: %v", err)
	}
	cur, err := svc.Channel.ReadCursor(ctx, "agent:coder", "ch-1")
	if err != nil || cur == nil || *cur != 1 {
		t.Fatalf("ReadCursor after settle = (%v, %v), want 1", cur, err)
	}
	// DeleteChannelInTx cleans session_inbox too.
	tx2, _ := svc.BeginTx(ctx)
	if err := svc.Channel.DeleteChannelInTx(ctx, tx2, "ch-1"); err != nil {
		t.Fatalf("DeleteChannelInTx: %v", err)
	}
	if _, err := tx2.Commit(); err != nil {
		t.Fatalf("Commit delete: %v", err)
	}
	var inboxLeft int64
	_ = svc.Pool().Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM "session_inbox" WHERE "channel_id" = 'ch-1'`).Scan(&inboxLeft)
	if inboxLeft != 0 {
		t.Fatalf("expected 0 session_inbox rows after channel delete, got %d", inboxLeft)
	}

	// Note 5-table lifecycle + cycle detection.
	err = svc.CreateNoteCommit(ctx, NoteCreateCommit{
		Note:        NewNote{ID: "n-root", Title: "Root", NoteType: protocol.NoteTypeDoc, InTree: true, ByID: "user:self", ByName: "User", Version: 1, CreatedAt: 100},
		Version:     NewVersion{NoteID: "n-root", Version: 1, StorageID: "st-1", Size: 10, Note: "init", ByID: "user:self", ByName: "User", CreatedAt: 100},
		DocSnapshot: []byte("snap-1"), Actor: "user:self", Paths: []string{"structure/doc.json"}, At: 100,
	})
	if err != nil {
		t.Fatalf("CreateNoteCommit(n-root): %v", err)
	}
	err = svc.CreateNoteCommit(ctx, NoteCreateCommit{
		Note:        NewNote{ID: "n-child", Title: "Child", NoteType: protocol.NoteTypeDoc, ParentID: strPtr("n-root"), InTree: true, ByID: "user:self", ByName: "User", Version: 1, CreatedAt: 110},
		Version:     NewVersion{NoteID: "n-child", Version: 1, StorageID: "st-2", Size: 10, Note: "init", ByID: "user:self", ByName: "User", CreatedAt: 110},
		DocSnapshot: []byte("snap-2"), Actor: "user:self", Paths: []string{"structure/doc.json"}, At: 110,
	})
	if err != nil {
		t.Fatalf("CreateNoteCommit(n-child): %v", err)
	}
	// Moving n-root under n-child must be refused (cycle).
	if err := svc.UpdateNoteMeta(ctx, NoteMetaUpdate{
		NoteID:    "n-root",
		TreeOrder: &NoteTreeOrderUpdate{ParentID: strPtr("n-child"), SortOrder: 1},
		At:        200,
	}); !IsRefused(err) {
		t.Fatalf("expected cycle refusal, got %v", err)
	}
	// Deleting n-root must re-parent n-child to nil.
	if err := svc.Note.Delete(ctx, "n-root"); err != nil {
		t.Fatalf("Note.Delete(n-root): %v", err)
	}
	child, err := svc.Note.Get(ctx, "n-child")
	if err != nil || child == nil || child.ParentID != nil {
		t.Fatalf("expected n-child re-parented to nil, got %+v err=%v", child, err)
	}
}

func TestDomainsRemotePullMediaStorageMemoryOutboxMailbox(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	// Remote.
	dev := protocol.RemoteDeviceSummary{Id: "dev-1", Name: "iPhone", Platform: protocol.RemotePlatformIos, Scope: "client", CreatedAt: 100}
	if err := svc.Remote.InsertDevice(ctx, dev, "hash-1"); err != nil {
		t.Fatalf("Remote.InsertDevice: %v", err)
	}
	rot, err := svc.Remote.RotateDeviceToken(ctx, "dev-1", "hash-2", 9999, 200)
	if err != nil || rot == nil || *rot.ExpiresAt != 9999 {
		t.Fatalf("RotateDeviceToken: %+v err=%v", rot, err)
	}
	if ok, err := svc.Remote.RevokeDevice(ctx, "dev-1", 300); err != nil || !ok {
		t.Fatalf("RevokeDevice: (%v, %v)", ok, err)
	}
	if rot2, err := svc.Remote.RotateDeviceToken(ctx, "dev-1", "hash-3", 99999, 400); err != nil || rot2 != nil {
		t.Fatalf("revoked device should not rotate: (%+v, %v)", rot2, err)
	}

	// Pull (seed issue i1 first so FK pull.issue_id -> issue.id succeeds).
	iss1 := makeTestIssue("i1", 1, "PR issue", 50)
	if err := svc.Issue.Put(ctx, &iss1); err != nil {
		t.Fatalf("Issue.Put(i1): %v", err)
	}
	pr, err := svc.Pull.Upsert(ctx, UpsertPullInput{
		Platform: protocol.PublishPlatformGithub, Repo: "org/repo", Number: 42,
		URL: "https://github.com/org/repo/pull/42", Branch: "feat", Base: "main",
		State: protocol.PullRequestStateOpen, IssueID: strPtr("i1"), At: 100,
	})
	if err != nil || pr.Number != 42 {
		t.Fatalf("Pull.Upsert: %+v err=%v", pr, err)
	}
	if err := svc.Pull.KeepEvent(ctx, pr.ID, "evt-1", nil, nil); err != nil {
		t.Fatalf("Pull.KeepEvent: %v", err)
	}
	if err := svc.Pull.KeepEvent(ctx, pr.ID, "evt-1", nil, nil); err != nil {
		t.Fatalf("Pull.KeepEvent dup: %v", err)
	}
	evts, err := svc.Pull.KnownEvents(ctx, pr.ID)
	if err != nil || len(evts) != 1 {
		t.Fatalf("Pull.KnownEvents: %+v err=%v", evts, err)
	}
	if _, err := svc.Pull.SetState(ctx, pr.ID, protocol.PullRequestStateMerged, 200); err != nil {
		t.Fatalf("Pull.SetState(merged): %v", err)
	}
	if evts2, _ := svc.Pull.KnownEvents(ctx, pr.ID); len(evts2) != 0 {
		t.Fatalf("merging PR should clear known_events, got %+v", evts2)
	}

	// Storage + Media + FTS5 library search.
	if err := svc.Storage.InsertAttachment(ctx, "att-img", "sunset-beach.png", "image/png", 4096, 100); err != nil {
		t.Fatalf("InsertAttachment: %v", err)
	}
	if err := svc.Media.KeepLibraryItem(ctx, "att-img", protocol.LibraryOriginUploaded(nil, nil), 100); err != nil {
		t.Fatalf("KeepLibraryItem: %v", err)
	}
	imgKind := protocol.LibraryFileKindImage
	libItems, err := svc.Media.ListLibraryItems(ctx, protocol.LibraryListRequest{Type: &imgKind, Text: strPtr("sunset")}, 10)
	if err != nil || len(libItems) != 1 || libItems[0].Attachment.Id != "att-img" {
		t.Fatalf("ListLibraryItems FTS: %+v err=%v", libItems, err)
	}
	mi, err := svc.Storage.ReserveMediaInput(ctx, "mi-1", protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindImage, Name: "a.png", Mime: "image/png", Size: 100,
	}, 100, 500, 1, 200)
	if err != nil || mi == nil {
		t.Fatalf("ReserveMediaInput: %+v err=%v", mi, err)
	}
	if mi2, err := svc.Storage.ReserveMediaInput(ctx, "mi-2", protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindImage, Name: "b.png", Mime: "image/png", Size: 10,
	}, 100, 500, 1, 200); err != nil || mi2 != nil {
		t.Fatalf("expected quota rejection, got (%+v, %v)", mi2, err)
	}

	// Memory FTS5 + superseding.
	if _, err := svc.Memory.InsertSuperseding(ctx, NewMemory{
		ID: "m-old", Agent: "a1", Kind: protocol.MemoryKindProfile, Scope: "agent",
		Body: "prefers darkroom theme", Author: protocol.ActorKindUser, Importance: 2, CreatedAt: 100,
	}, nil); err != nil {
		t.Fatalf("Memory insert old: %v", err)
	}
	sup, err := svc.Memory.InsertSuperseding(ctx, NewMemory{
		ID: "m-new", Agent: "a1", Kind: protocol.MemoryKindProfile, Scope: "agent",
		Body: "prefers sunlight theme", Author: protocol.ActorKindUser, Importance: 3, CreatedAt: 200,
	}, func(m protocol.Memory) bool { return m.Id == "m-old" })
	if err != nil || len(sup) != 1 || sup[0] != "m-old" {
		t.Fatalf("InsertSuperseding: %v err=%v", sup, err)
	}
	memHits, err := svc.Memory.Search(ctx, "a1", "sunlight", 10)
	if err != nil || len(memHits) != 1 || memHits[0].Id != "m-new" {
		t.Fatalf("Memory.Search FTS: %+v err=%v", memHits, err)
	}

	// Outbox.
	oid, err := svc.Outbox.Enqueue(ctx, "webhook.deliver", `{"ok":true}`, 100)
	if err != nil || oid <= 0 {
		t.Fatalf("Outbox.Enqueue: (%d, %v)", oid, err)
	}
	claimed, err := svc.Outbox.ClaimPending(ctx, 100, 10)
	if err != nil || len(claimed) != 1 || claimed[0].ID != oid {
		t.Fatalf("Outbox.ClaimPending: %+v err=%v", claimed, err)
	}
	if err := svc.Outbox.Complete(ctx, oid); err != nil {
		t.Fatalf("Outbox.Complete: %v", err)
	}

	// Session mailbox + telemetry cache.
	mb, err := svc.Session.EnqueueMailbox(ctx, "s-mb", "key-1", MailboxSourceWorkspaceUser, nil, "hello", 100)
	if err != nil || mb.Status != MailboxStatusPending {
		t.Fatalf("EnqueueMailbox: %+v err=%v", mb, err)
	}
	nextMB, err := svc.Session.ClaimNextMailbox(ctx, "s-mb", 110)
	if err != nil || nextMB == nil || nextMB.ID != mb.ID || nextMB.Status != MailboxStatusClaimed {
		t.Fatalf("ClaimNextMailbox: %+v err=%v", nextMB, err)
	}
	if err := svc.Session.SettleMailbox(ctx, mb.ID, true, strPtr("done"), 120); err != nil {
		t.Fatalf("SettleMailbox: %v", err)
	}
}

func TestServiceReadsFrozenRustSeededDatabase(t *testing.T) {
	ctx := context.Background()
	fixtureDir := filepath.Join("..", "..", "tests", "compat", "fixtures")
	schemaBytes, err := os.ReadFile(filepath.Join(fixtureDir, "server_schema.sql"))
	if err != nil {
		t.Fatalf("read server_schema.sql: %v", err)
	}
	seedBytes, err := os.ReadFile(filepath.Join(fixtureDir, "server_seed.sql"))
	if err != nil {
		t.Fatalf("read server_seed.sql: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "rust-seeded.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, string(schemaBytes)); err != nil {
		t.Fatalf("apply rust schema: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, string(seedBytes)); err != nil {
		t.Fatalf("apply rust seed: %v", err)
	}
	// Normalize synthetic SQL-fixture JSON placeholders to canonical Rust serde wire JSON.
	normalizations := []string{
		`UPDATE "note" SET "preview_json" = '{"_tag":"doc","excerpt":"Spec for issue 1","blockCount":1,"slideCount":0,"outline":[]}' WHERE "id" = 'note_body_1'`,
		`UPDATE "note_version" SET "note" = NULL WHERE "note_id" = 'note_body_1'`,
		`UPDATE "note" SET "preview_json" = '{"_tag":"base","columns":["a"],"rows":[["1"]],"totalRows":1,"totalCols":1}' WHERE "id" = 'note_acc_1'`,
		`UPDATE "cron" SET "spec" = '{"kind":"cron","expr":"0 9 * * *"}' WHERE "id" = 'cron_1'`,
		`UPDATE "session" SET "policy" = '{"kind":"sandboxDir"}', "phase" = '{"_tag":"resting"}', "last_run" = '{"at":1765065610000,"outcome":"completed"}', "spent" = '{"tokens":1550}' WHERE "id" = 'sess_1'`,
	}
	for _, stmt := range normalizations {
		if _, err := rawDB.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("normalize fixture (%s): %v", stmt, err)
		}
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw sqlite: %v", err)
	}

	svc, err := OpenServiceAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenServiceAt(rust-seeded.db): %v", err)
	}
	defer func() { _ = svc.Close() }()

	if issues, err := svc.Issue.All(ctx); err != nil || len(issues) == 0 {
		t.Fatalf("Issue.All on Rust seed: len=%d err=%v", len(issues), err)
	}
	if sessions, err := svc.Session.All(ctx); err != nil || len(sessions) == 0 {
		t.Fatalf("Session.All on Rust seed: len=%d err=%v", len(sessions), err)
	}
	if channels, err := svc.Channel.AllChannels(ctx); err != nil || len(channels) == 0 {
		t.Fatalf("Channel.AllChannels on Rust seed: len=%d err=%v", len(channels), err)
	}
	if crons, err := svc.Cron.List(ctx); err != nil || len(crons) == 0 {
		t.Fatalf("Cron.List on Rust seed: len=%d err=%v", len(crons), err)
	}
	if mems, err := svc.Memory.ListAllActive(ctx); err != nil || len(mems) == 0 {
		t.Fatalf("Memory.ListAllActive on Rust seed: len=%d err=%v", len(mems), err)
	}
	if pulls, err := svc.Pull.List(ctx); err != nil || len(pulls) == 0 {
		t.Fatalf("Pull.List on Rust seed: len=%d err=%v", len(pulls), err)
	}
	if devices, err := svc.Remote.ListDevices(ctx); err != nil || len(devices) == 0 {
		t.Fatalf("Remote.ListDevices on Rust seed: len=%d err=%v", len(devices), err)
	}
	if outbox, err := svc.Outbox.List(ctx); err != nil || len(outbox) == 0 {
		t.Fatalf("Outbox.List on Rust seed: len=%d err=%v", len(outbox), err)
	}
	if notes, err := svc.Note.List(ctx, nil, 100); err != nil {
		t.Fatalf("Note.List on Rust seed: err=%v", err)
	} else if len(notes) == 0 {
		t.Fatalf("Note.List on Rust seed returned 0 rows")
	} else if vers, err := svc.Note.VersionsByNoteIDs(ctx, []string{"note_body_1"}); err != nil {
		t.Fatalf("Note.VersionsByNoteIDs with NULL note: %v", err)
	} else if len(vers["note_body_1"]) == 0 {
		t.Fatalf("expected versions for note_body_1")
	}
	if conv, err := svc.Durable.GetConversation(ctx, "dconv_1"); err != nil || conv == nil {
		t.Fatalf("Durable.GetConversation on Rust seed: (%+v, %v)", conv, err)
	}
	if task, err := svc.Durable.GetTask(ctx, "dtask_1"); err != nil || task == nil {
		t.Fatalf("Durable.GetTask on Rust seed: (%+v, %v)", task, err)
	}

	// Verify concurrent WAL reads via Service while a write transaction is open.
	tx, err := svc.BeginTx(ctx)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			if _, err := svc.Issue.All(ctx); err != nil {
				errCh <- err
			}
		})
	}
	wg.Wait()
	close(errCh)
	_ = tx.Rollback()
	for err := range errCh {
		t.Fatalf("concurrent WAL read failed under active writer: %v", err)
	}
}
