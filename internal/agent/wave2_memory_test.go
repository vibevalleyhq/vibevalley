package agent

import (
	"context"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

func TestWave2MemoryCreateRedactsProtectsUserAndSearchRanks(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)

	// 1. Secret redaction on MemoryCreate.
	secret := "sk-abcdefghijklmnopqrstuvwxyz123456"
	userTitle := "数据库迁移约定"
	createdUser, apiErr := svc.MemoryCreate(ctx, protocol.MemoryCreateInput{
		Agent: "coder",
		Title: &userTitle,
		Text:  "用户偏好：数据库迁移使用前向 SQL 脚本，不要泄漏密钥 " + secret,
	})
	if apiErr != nil {
		t.Fatalf("MemoryCreate(user): %v", apiErr)
	}
	if strings.Contains(createdUser.Text, secret) {
		t.Fatalf("expected secret redacted from memory text, got %q", createdUser.Text)
	}
	if createdUser.Author != protocol.ActorKindUser {
		t.Fatalf("expected default author=user, got %q", createdUser.Author)
	}

	// 2. Bot-authored >=0.8 Jaccard similar memory must NOT supersede user-authored memory.
	svc.mu.Lock()
	svc.actorKindOf = func(context.Context) protocol.ActorKind { return protocol.ActorKindBot }
	svc.mu.Unlock()

	if _, apiErr := svc.MemoryCreate(ctx, protocol.MemoryCreateInput{
		Agent: "coder",
		Title: &userTitle,
		Text:  createdUser.Text,
	}); apiErr != nil {
		t.Fatalf("MemoryCreate(bot duplicate): %v", apiErr)
	}
	stillUser, err := db.Memory.Get(ctx, createdUser.Id)
	if err != nil || stillUser == nil {
		t.Fatalf("Memory.Get(%s): %+v err=%v", createdUser.Id, stillUser, err)
	}
	if stillUser.ReplacedBy != nil {
		t.Fatalf("bot memory must not supersede user memory, got ReplacedBy=%q", *stillUser.ReplacedBy)
	}

	// 3. MemorySearch ranks exact CJK/title match above body noise.
	noiseTitle := "日常琐事"
	if _, apiErr := svc.MemoryCreate(ctx, protocol.MemoryCreateInput{
		Agent: "coder",
		Title: &noiseTitle,
		Text:  "今天整理日志顺便提到一次前向迁移。",
	}); apiErr != nil {
		t.Fatalf("MemoryCreate(noise): %v", apiErr)
	}
	exactTitle := "前向迁移检查清单"
	exactMem, apiErr := svc.MemoryCreate(ctx, protocol.MemoryCreateInput{
		Agent: "coder",
		Title: &exactTitle,
		Text:  "发布前执行前向迁移并保留回滚快照",
	})
	if apiErr != nil {
		t.Fatalf("MemoryCreate(exact): %v", apiErr)
	}
	q := "前向迁移检查清单"
	ag := "coder"
	res, apiErr := svc.MemorySearch(ctx, protocol.MemorySearchInput{
		Agent: &ag,
		Text:  &q,
	})
	if apiErr != nil {
		t.Fatalf("MemorySearch: %v", apiErr)
	}
	if len(res.Found) == 0 || res.Found[0].Id != exactMem.Id {
		t.Fatalf("expected exact CJK title match %q ranked first, got %+v", exactMem.Id, res.Found)
	}
}

func TestWave2DurablePendingActionEnqueuesAndClearsUserInbox(t *testing.T) {
	ctx := t.Context()
	svc, db, _, _, _ := openTestAgentService(t)
	cwd := t.TempDir()
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}

	w := newSessionStreamWriter(svc, ws.Id, "run-1", 0)
	w.onPermissionRequest(protocol.SessionPermissionRequest{
		RequestId: "perm-99",
		Summary:   "Run rm -rf",
		Tool:      "shell",
	})
	sess, err := db.Session.Get(ctx, ws.Id)
	if err != nil || sess == nil {
		t.Fatalf("Session.Get: %v", err)
	}
	if sess.PendingAction == nil || *sess.PendingAction != protocol.SessionPendingActionApproval {
		t.Fatalf("expected PendingAction=approval, got %+v", sess.PendingAction)
	}
	if sess.PendingRequestId == nil || *sess.PendingRequestId != "perm-99" {
		t.Fatalf("expected PendingRequestId=perm-99, got %+v", sess.PendingRequestId)
	}
	rows, err := db.Inbox.ListActiveForUser(ctx, "self", 20)
	if err != nil || len(rows) != 1 || rows[0].Kind != store.InboxEntryApproval {
		t.Fatalf("expected 1 active approval inbox row, got %+v err=%v", rows, err)
	}

	svc.mu.Lock()
	svc.runtime = persistentOnlyRuntime{}
	svc.mu.Unlock()
	if err := svc.SessionRespondPermission(ctx, protocol.SessionRespondPermissionInput{
		Id:        ws.Id,
		RequestId: "perm-99",
		Decision:  protocol.SessionPermissionDecisionDeny,
	}); err != nil {
		t.Fatalf("SessionRespondPermission: %v", err)
	}
	afterSess, err := db.Session.Get(ctx, ws.Id)
	if err != nil || afterSess == nil || afterSess.PendingAction != nil || afterSess.PendingRequestId != nil {
		t.Fatalf("expected PendingAction cleared after response, got %+v err=%v", afterSess, err)
	}
	afterRows, err := db.Inbox.ListActiveForUser(ctx, "self", 20)
	if err != nil || len(afterRows) != 0 {
		t.Fatalf("expected approval inbox row settled, got %+v err=%v", afterRows, err)
	}
}
