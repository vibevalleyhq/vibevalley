package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	domaincore "vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	svc, err := OpenStore(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("Service.Close: %v", err)
		}
	})
	return svc
}

func seedTestIssueBodyNote(tb testing.TB, svc *Store, noteID, title, description string) {
	tb.Helper()
	var preview *protocol.NotePreview
	if description != "" {
		prev := markdown.ExtractPreview(description, 140)
		var heading *string
		if prev.Heading != "" {
			h := prev.Heading
			heading = &h
		}
		p := protocol.NotePreview{
			Tag: protocol.NotePreviewTagDoc,
			Doc: &protocol.NotePreviewDoc{
				Heading:    heading,
				Excerpt:    prev.Excerpt,
				BlockCount: uint32(prev.BlockCount),
				Outline:    []protocol.NotePreviewOutlineItem{},
			},
		}
		preview = &p
	}
	if err := svc.CreateNoteCommit(context.Background(), NoteCreateCommit{
		Note: NewNote{
			ID:        noteID,
			Title:     title,
			NoteType:  protocol.NoteTypeDoc,
			InTree:    false,
			Preview:   preview,
			ByID:      "user:self",
			ByName:    "User",
			Version:   1,
			CreatedAt: 1000,
		},
		Version: NewVersion{
			NoteID:    noteID,
			Version:   1,
			StorageID: "v1-" + noteID,
			Size:      int64(len(description)),
			Note:      "seed",
			ByID:      "user:self",
			ByName:    "User",
			CreatedAt: 1000,
		},
		DocSnapshot: []byte("test-snap"),
		Actor:       "user:self",
		Paths:       []string{"structure/doc.json"},
		At:          1000,
	}); err != nil {
		tb.Fatalf("seedTestIssueBodyNote(%s): %v", noteID, err)
	}
}

func seedTestIssue(tb testing.TB, svc *Store, iss *protocol.Issue) {
	tb.Helper()
	if strings.TrimSpace(iss.BodyNoteId) == "" {
		iss.BodyNoteId = "note_" + iss.Id
	}
	seedTestIssueBodyNote(tb, svc, iss.BodyNoteId, iss.Title, iss.Description)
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
		BodyNoteId:  "note_" + id,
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
	t.Parallel()
	ctx := context.Background()
	svc := openTestStore(t)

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
		iss := makeTestIssue(fmt.Sprintf("iss-b-%03d", i), int64(i), fmt.Sprintf("Batch %d", i), int64(i*10))
		seedTestIssue(t, svc, &iss)
		issues = append(issues, iss)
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
			Body: fmt.Sprintf("note body %d", i), Author: protocol.ActorKindBot, Importance: 1, CreatedAt: int64(200 + i),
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
	t.Parallel()
	ctx := context.Background()
	svc := openTestStore(t)

	// 1. Issue optimistic locking.
	iss := makeTestIssue("iss-rev-1", 1, "Initial title", 1000)
	seedTestIssue(t, svc, &iss)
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
	if _, err := svc.Issue.PutChecked(ctx, &iss, rev1); !isRevisionConflict(err) {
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
	if _, err := svc.Cron.UpsertChecked(ctx, &cron, nil, &crev1); !isRevisionConflict(err) {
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

	// 3. PostCommitHooks discard on rollback / retry, fire FIFO on commit via WriteTx / WriteTxRetry.
	var hookLog []string
	err = svc.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		tx.OnCommit(func() { hookLog = append(hookLog, "should-not-run") })
		return fmt.Errorf("intentional rollback")
	})
	if err == nil || len(hookLog) != 0 {
		t.Fatalf("expected rollback to discard hooks, err=%v hookLog=%v", err, hookLog)
	}
	attempts := 0
	err = svc.WriteTxRetry(ctx, 0, nil, func(tx *Tx) error {
		attempts++
		tx.OnCommit(func() { hookLog = append(hookLog, fmt.Sprintf("attempt-%d-a", attempts)) })
		tx.OnCommit(func() { hookLog = append(hookLog, fmt.Sprintf("attempt-%d-b", attempts)) })
		if attempts == 1 {
			return &dbError{Kind: dbErrRevisionConflict, ConflictEntity: "test", ConflictID: "1", ExpectedRev: 1}
		}
		return nil
	})
	if err != nil || attempts != 2 {
		t.Fatalf("retry result mismatch: attempts=%d err=%v", attempts, err)
	}
	if strings.Join(hookLog, ",") != "attempt-2-a,attempt-2-b" {
		t.Fatalf("expected FIFO hooks from winning attempt only, got %v", hookLog)
	}
}

func TestCorruptCheckAndJSONFailLoudly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc := openTestStore(t)

	// CHECK constraint rejects invalid enum value at write time.
	_, err := ExportStorePool(svc).Writer().ExecVal(ctx, `INSERT INTO "remote_device" ("id","name","platform","token_hash","scope","created_at") VALUES ('d1','bad','invalid_os','h1','client',1)`)
	if err == nil {
		t.Fatalf("expected SQLite CHECK constraint to reject invalid platform")
	}

	// Corrupt JSON in cron.spec fails loudly on read.
	_, err = ExportStorePool(svc).Writer().ExecVal(ctx, `INSERT INTO "cron" ("id","name","body","channel_id","spec","tz","enabled","created_at","set_by","pending","revision") VALUES ('c-bad','bad','body','general','{not-json','UTC',1,100,'user',0,1)`)
	if err != nil {
		t.Fatalf("seed corrupt cron row: %v", err)
	}
	if _, err := svc.Cron.List(ctx); err == nil {
		t.Fatalf("expected Cron.List to fail loudly on corrupt JSON")
	}
}

func TestIssueCommentsActivitiesAndSessionOwnerSpine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc := openTestStore(t)

	iss1 := makeTestIssue("i1", 1, "Issue 1", 10)
	seedTestIssue(t, svc, &iss1)
	iss2 := makeTestIssue("i2", 2, "Issue 2", 20)
	seedTestIssue(t, svc, &iss2)
	if err := svc.Issue.Put(ctx, &iss1); err != nil {
		t.Fatalf("Put i1: %v", err)
	}
	if err := svc.Issue.Put(ctx, &iss2); err != nil {
		t.Fatalf("Put i2: %v", err)
	}

	// Comments CRUD + idempotency + pagination + cascade.
	c1, ins1, err := svc.Issue.CreateComment(ctx, NewIssueComment{
		ID: "ic_1", IssueID: "i1", Author: protocol.ActorRefSelfUser(),
		Body: "first comment", Mentions: []protocol.ActorRef{protocol.ActorRefBot("coder")},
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
		ID: "ic_2", IssueID: "i1", Author: protocol.ActorRefBot("coder"),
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
	roleWorker := protocol.AgentRoleWorker
	sOrch := makeTestSession("s-orch", protocol.SessionControllerDaemon, &roleWorker, 100)
	subProj := protocol.SessionSubjectProject("proj-1")
	sOrch.Subject = &subProj
	sWS := makeTestSession("s-ws", protocol.SessionControllerUser, &roleWorker, 200)
	sWorker := makeTestSession("s-worker", protocol.SessionControllerIssueBoard, &roleWorker, 300)
	sRefine := makeTestSession("s-refine", protocol.SessionControllerIssueBoard, &roleWorker, 400)
	sHelper := makeTestSession("s-helper", protocol.SessionControllerIssueBoard, &roleWorker, 500)
	for _, s := range []*protocol.Session{&sOrch, &sWS, &sWorker, &sRefine, &sHelper} {
		if err := svc.Session.Put(ctx, s, false); err != nil {
			t.Fatalf("Session.Put(%s): %v", s.Id, err)
		}
	}
	if own, err := svc.Session.OwnerOf(ctx, "s-orch"); err != nil || own == nil || own.OwnerType != "project" {
		t.Fatalf("s-orch owner: %+v err=%v", own, err)
	}
	if own, err := svc.Session.OwnerOf(ctx, "s-ws"); err != nil || own == nil || own.OwnerType != "project" {
		t.Fatalf("s-ws owner: %+v err=%v", own, err)
	}

	issOwner := makeTestIssue("iss-owner-1", 10, "Owner spine", 1000)
	seedTestIssue(t, svc, &issOwner)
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
	if own, _ := svc.Session.OwnerOf(ctx, "s-orch"); own == nil || own.OwnerType != "project" {
		t.Fatalf("s-orch should keep project owner, got %+v", own)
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
	t.Parallel()
	ctx := context.Background()
	svc := openTestStore(t)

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
	if err := svc.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *Tx) error {
		if err := svc.Channel.CreateChannelInTx(ctx, tx, NewChannel{ID: "ch-1", Name: "general", At: 100}); err != nil {
			return err
		}
		num, err := svc.Channel.InsertMessageInTx(ctx, tx, NewMessage{
			ID: "m1", ChannelID: "ch-1", Sender: "user:self", SenderKind: protocol.ActorKindUser,
			SenderName: "User", Kind: protocol.MessageKindChat,
			Body: "Check https://example.com about quantum widgets", Meta: strPtr(`{"attachments":[{"type":"image/png"}]}`),
			At: 200, Revision: 1,
		})
		if err != nil || num != 1 {
			return fmt.Errorf("InsertMessage = (%d, %v)", num, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("CreateChannel + InsertMessage WriteTx: %v", err)
	}

	hits, err := svc.Channel.SearchMessages(ctx, SearchParams{
		Text: "quantum", HasFile: true, HasImage: true, HasLink: true, After: 0, Before: 1000, N: 10,
	})
	if err != nil || len(hits) != 1 || hits[0].Row.ID != "m1" {
		t.Fatalf("FTS5 SearchMessages: %+v err=%v", hits, err)
	}
	// DeleteChannelInTx cleans unified inbox too.
	if err := svc.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *Tx) error {
		return svc.Channel.DeleteChannelInTx(ctx, tx, "ch-1")
	}); err != nil {
		t.Fatalf("DeleteChannelInTx WriteTx: %v", err)
	}
	var inboxLeft int64
	_ = ExportStorePool(svc).Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM "inbox" WHERE "subject_kind" = 'channel' AND "subject_id" = 'ch-1'`).Scan(&inboxLeft)
	if inboxLeft != 0 {
		t.Fatalf("expected 0 inbox rows after channel delete, got %d", inboxLeft)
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
	}); !isRefused(err) {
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
	t.Parallel()
	ctx := context.Background()
	svc := openTestStore(t)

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

	// Bot registry CRUD.
	if err := svc.Bot.Upsert(ctx, BotRow{
		ID: "b1", Name: "Reviewer", Runtime: "codex", Prompt: "Review code", Skills: []string{"lint"}, Enabled: true, UpdatedAt: 100,
	}); err != nil {
		t.Fatalf("Bot.Upsert: %v", err)
	}
	if b, err := svc.Bot.Get(ctx, "b1"); err != nil || b == nil || b.Name != "Reviewer" || len(b.Skills) != 1 {
		t.Fatalf("Bot.Get: %+v err=%v", b, err)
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
	obItem, inserted, err := svc.Outbox.Enqueue(ctx, "webhook.deliver", "wh:1", `{"ok":true}`, 100, 100)
	if err != nil || !inserted || obItem.ID == "" {
		t.Fatalf("Outbox.Enqueue: (%+v, %v, %v)", obItem, inserted, err)
	}
	claimed, err := svc.Outbox.ClaimPending(ctx, 100, 10)
	if err != nil || len(claimed) != 1 || claimed[0].ID != obItem.ID {
		t.Fatalf("Outbox.ClaimPending: %+v err=%v", claimed, err)
	}
	if err := svc.Outbox.Complete(ctx, obItem.ID, 120); err != nil {
		t.Fatalf("Outbox.Complete: %v", err)
	}

	// Unified Actor Inbox (bot lane single-working claim + settle).
	inb, inbOK, err := svc.Inbox.Enqueue(ctx, NewInboxItem{
		IdempotencyKey: "bot:msg:ch1:b1:m1",
		RecipientKind:  InboxRecipientBot,
		RecipientID:    "b1",
		Kind:           InboxEntryMessage,
		SubjectKind:    InboxSubjectChannel,
		SubjectID:      "ch1",
		SenderKind:     protocol.ActorKindUser,
		SenderID:       "self",
		Body:           "hello",
		AvailableAt:    100,
		CreatedAt:      100,
	})
	if err != nil || !inbOK || inb.Status != InboxStatusPending {
		t.Fatalf("Inbox.Enqueue: %+v inserted=%v err=%v", inb, inbOK, err)
	}
	batch, err := svc.Inbox.ClaimBotLaneBatch(ctx, "b1", string(InboxSubjectChannel), "ch1", 110, 60_000, 16)
	if err != nil || len(batch) != 1 || batch[0].ID != inb.ID || batch[0].Status != InboxStatusWorking {
		t.Fatalf("ClaimBotLaneBatch: %+v err=%v", batch, err)
	}
	if err := svc.Inbox.SettleBatch(ctx, []string{inb.ID}, InboxStatusDone, strPtr("done"), 120); err != nil {
		t.Fatalf("Inbox.SettleBatch: %v", err)
	}
}

func TestServiceReadsFrozenRustSeededDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fixtureDir := filepath.Join("..", "..", "tests", "compat", "fixtures")
	seedBytes, err := os.ReadFile(filepath.Join(fixtureDir, "server_seed.sql"))
	if err != nil {
		t.Fatalf("read server_seed.sql: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "rust-seeded.db")
	rawPool, err := db.OpenSQLiteSplit(ctx, dbPath, db.WriterSQLiteConfig(dbPath).WithServerPragmas(), db.ReaderSQLiteConfig(dbPath, 1).WithServerPragmas())
	if err != nil {
		t.Fatalf("OpenSQLiteSplit: %v", err)
	}
	if _, err := db.RunMigrations(ctx, rawPool, MigrationsTable, migrations[:len(migrations)-1], 1700000000); err != nil {
		_ = rawPool.Close()
		t.Fatalf("run pre-0006 migrations: %v", err)
	}
	if err := rawPool.ExecScript(ctx, string(seedBytes)); err != nil {
		_ = rawPool.Close()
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
		if err := rawPool.ExecScript(ctx, stmt); err != nil {
			_ = rawPool.Close()
			t.Fatalf("normalize fixture (%s): %v", stmt, err)
		}
	}
	if err := rawPool.Close(); err != nil {
		t.Fatalf("close raw sqlite: %v", err)
	}

	svc, err := OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenStoreAt(rust-seeded.db): %v", err)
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
	if devices, err := svc.Remote.ListDevices(ctx); err != nil || len(devices) == 0 {
		t.Fatalf("Remote.ListDevices on Rust seed: len=%d err=%v", len(devices), err)
	}
	if outbox, err := svc.Outbox.List(ctx); err != nil || len(outbox) < 2 {
		t.Fatalf("Outbox.List on Rust seed (migrated outbox_item+connector_outbox): len=%d err=%v", len(outbox), err)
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
	// Verify concurrent WAL reads via Service while a write transaction is open.
	if err := svc.WriteTx(ctx, 0, nil, func(_ *Tx) error {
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
		for err := range errCh {
			return fmt.Errorf("concurrent WAL read failed under active writer: %w", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestIssuePutRequiresExistingBodyNote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc := openTestStore(t)

	// 1. Empty BodyNoteId is rejected without inserting any note row.
	empty := makeTestIssue("iss-empty-note", 1, "Empty note", 1000)
	empty.BodyNoteId = ""
	if err := svc.Issue.Put(ctx, &empty); err == nil {
		t.Fatal("expected error for empty BodyNoteId")
	}
	if stubs, err := svc.Note.ListSyntheticStubs(ctx); err != nil || len(stubs) != 0 {
		t.Fatalf("expected 0 synthetic note rows after empty BodyNoteId Put, got len=%d err=%v", len(stubs), err)
	}

	// 2. Non-existent BodyNoteId fails SQLite foreign key check without fabricating a note row.
	missing := makeTestIssue("iss-missing-note", 2, "Missing note", 1000)
	missing.BodyNoteId = "note_does_not_exist"
	if err := svc.Issue.Put(ctx, &missing); err == nil {
		t.Fatal("expected FK error for non-existent BodyNoteId")
	}
	if got, err := svc.Note.Get(ctx, missing.BodyNoteId); err != nil || got != nil {
		t.Fatalf("expected no note row fabricated for %q, got %+v err=%v", missing.BodyNoteId, got, err)
	}

	// 3. Updating an issue via Issue.Put never mutates its backing note row.
	iss := makeTestIssue("iss-immutable-note", 3, "Original title", 1000)
	iss.Description = "Original body text"
	seedTestIssue(t, svc, &iss)
	before, err := svc.Note.Get(ctx, iss.BodyNoteId)
	if err != nil || before == nil {
		t.Fatalf("Note.Get before: %+v err=%v", before, err)
	}
	if err := svc.Issue.Put(ctx, &iss); err != nil {
		t.Fatalf("Issue.Put initial: %v", err)
	}
	iss.Title = "Mutated issue title"
	iss.Description = "Mutated description must not overwrite note preview"
	if err := svc.Issue.Put(ctx, &iss); err != nil {
		t.Fatalf("Issue.Put update: %v", err)
	}
	after, err := svc.Note.Get(ctx, iss.BodyNoteId)
	if err != nil || after == nil {
		t.Fatalf("Note.Get after: %+v err=%v", after, err)
	}
	if after.Title != before.Title || after.Seq != before.Seq || after.UpdatedAt != before.UpdatedAt {
		t.Fatalf("Issue.Put mutated note row: before=%+v after=%+v", before, after)
	}
	if before.Preview == nil || after.Preview == nil || before.Preview.Doc == nil || after.Preview.Doc == nil ||
		after.Preview.Doc.Excerpt != before.Preview.Doc.Excerpt {
		t.Fatalf("Issue.Put mutated note preview: before=%+v after=%+v", before.Preview, after.Preview)
	}
}
