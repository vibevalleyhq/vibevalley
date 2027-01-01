package server

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/agent"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/servertest"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/db"
)

func newWave2TestBot(name, code, runtime string) protocol.Agent {
	return protocol.Agent{
		Name:        name,
		Code:        code,
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Enabled:     true,
		Runtime:     runtime,
	}
}

func TestWave2ReplyPolicySeedingAndPreservesAuto(t *testing.T) {
	dir := t.TempDir()
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	ctx := context.Background()

	bAuto := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), newWave2TestBot("AutoBot", "autobot", "claude"))
	bMention := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), newWave2TestBot("MentionBot", "mentionbot", "codex"))
	bMute := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), newWave2TestBot("MuteBot", "mutebot", "codex"))

	// SeedDefaultChannelAgents assigns auto to 1st bot and mention to subsequent bots.
	app.router.d.channel.SeedDefaultChannelAgents(ctx, []protocol.Agent{bAuto, bMention, bMute})
	genPolicies := app.router.d.channel.ActiveBotPolicies(ctx, "general")
	if genPolicies[bAuto.Id] != protocol.ChannelReplyPolicyAuto {
		t.Fatalf("expected 1st seeded bot auto, got %+v", genPolicies)
	}
	if genPolicies[bMention.Id] != protocol.ChannelReplyPolicyMention || genPolicies[bMute.Id] != protocol.ChannelReplyPolicyMention {
		t.Fatalf("expected 2nd+ seeded bots mention, got %+v", genPolicies)
	}

	// Custom room with explicit auto / mention / mute bots.
	chID := callServerTyped[string](t, app, protocol.OpChannelCreate.ID(), protocol.ChannelRequest{Name: "policy-room"})
	autoPol := protocol.ChannelReplyPolicyAuto
	mentionPol := protocol.ChannelReplyPolicyMention
	mutePol := protocol.ChannelReplyPolicyMute
	for _, m := range []protocol.ChannelMemberRequest{
		{Id: chID, Participant: "agent:" + bAuto.Id, ReplyPolicy: &autoPol},
		{Id: chID, Participant: "agent:" + bMention.Id, ReplyPolicy: &mentionPol},
		{Id: chID, Participant: "agent:" + bMute.Id, ReplyPolicy: &mutePol},
	} {
		if apiErr := app.router.d.channel.MemberAdd(ctx, m); apiErr != nil {
			t.Fatalf("MemberAdd(%s): %v", m.Participant, apiErr)
		}
	}

	var turns atomic.Int32
	fakeRT.OnPrompt = func(prompt string) string {
		turns.Add(1)
		return "reply:" + prompt
	}

	// 1. Unmentioned message wakes ONLY auto bot, and auto policy MUST stay auto after bot replies.
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{
		Id: chID, Text: "plain hello",
	})
	msgs := waitForChannelMessages(t, app, chID, 2)
	time.Sleep(60 * time.Millisecond)
	if turns.Load() != 1 || msgs[1].From != "agent:"+bAuto.Id {
		t.Fatalf("expected only auto bot to reply (turns=%d), msgs=%+v", turns.Load(), msgs)
	}
	afterPol := app.router.d.channel.ActiveBotPolicies(ctx, chID)
	if afterPol[bAuto.Id] != protocol.ChannelReplyPolicyAuto {
		t.Fatalf("sendAs demoted auto bot policy to %q", afterPol[bAuto.Id])
	}

	// 2. Mentioning @mutebot does NOT wake muted bot (only auto stays silent since explicit mention targeted mute).
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{
		Id: chID, Text: "@mutebot ping",
	})
	time.Sleep(80 * time.Millisecond)
	if turns.Load() != 1 {
		t.Fatalf("expected @mutebot not to wake any bot, turns=%d", turns.Load())
	}

	// 3. Mentioning @mentionbot wakes mention bot.
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{
		Id: chID, Text: "@mentionbot please review",
	})
	msgs = waitForChannelMessages(t, app, chID, 5)
	if msgs[4].From != "agent:"+bMention.Id {
		t.Fatalf("expected mentionbot reply, got %+v", msgs[4])
	}
}

func TestWave2CodeFenceMentionsIgnored(t *testing.T) {
	dir := t.TempDir()
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	ctx := context.Background()

	mentionBot := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), newWave2TestBot("CodeBot", "codebot", "codex"))
	chID := callServerTyped[string](t, app, protocol.OpChannelCreate.ID(), protocol.ChannelRequest{Name: "code-room"})
	mentionPol := protocol.ChannelReplyPolicyMention
	if apiErr := app.router.d.channel.MemberAdd(ctx, protocol.ChannelMemberRequest{
		Id: chID, Participant: "agent:" + mentionBot.Id, ReplyPolicy: &mentionPol,
	}); apiErr != nil {
		t.Fatalf("MemberAdd: %v", apiErr)
	}
	var turns atomic.Int32
	fakeRT.OnPrompt = func(string) string { turns.Add(1); return "should-not-fire" }

	_, apiErr := app.router.d.channel.Send(ctx, protocol.SayRequest{
		Id: chID, Text: "inline `@codebot` and `@self`\n```\n@codebot @self\n```",
	})
	if apiErr != nil {
		t.Fatalf("Send: %v", apiErr)
	}
	time.Sleep(80 * time.Millisecond)
	if turns.Load() != 0 {
		t.Fatalf("expected code-span/fence @bot not to wake bot, turns=%d", turns.Load())
	}
	userInbox, err := app.store.SQL.Inbox.ListActiveForUser(ctx, "self", 20)
	if err != nil || len(userInbox) != 0 {
		t.Fatalf("expected no user mention inbox items from code spans, got %+v err=%v", userInbox, err)
	}
}

func TestWave2MessageDeleteCancelsPendingBotInbox(t *testing.T) {
	dir := t.TempDir()
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	ctx := context.Background()
	app.router.d.orch.SetChannelDebounce(400 * time.Millisecond)

	bot := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), newWave2TestBot("CancelBot", "cancelbot", "claude"))
	chID := callServerTyped[string](t, app, protocol.OpChannelCreate.ID(), protocol.ChannelRequest{
		Name: "cancel-room", Members: []string{bot.Id},
	})
	var turns atomic.Int32
	fakeRT.OnPrompt = func(string) string { turns.Add(1); return "late" }

	sent, apiErr := app.router.d.channel.Send(ctx, protocol.SayRequest{
		Id: chID, Text: "delete me immediately",
	})
	if apiErr != nil {
		t.Fatalf("Send: %v", apiErr)
	}
	if apiErr := app.router.d.channel.MessageDelete(ctx, sent.Id); apiErr != nil {
		t.Fatalf("MessageDelete: %v", apiErr)
	}
	time.Sleep(550 * time.Millisecond)
	if turns.Load() != 0 {
		t.Fatalf("expected deleted trigger message to execute 0 turns, got %d", turns.Load())
	}
	pool, err := db.OpenSQLiteFile(ctx, app.store.SQL.Path())
	if err != nil {
		t.Fatalf("OpenSQLiteFile: %v", err)
	}
	defer func() { _ = pool.Close() }()
	var status string
	if err := pool.Reader().QueryRowVal(
		ctx, `SELECT status FROM inbox WHERE trigger_id = ? LIMIT 1`, db.TextVal(sent.Id),
	).Scan(&status); err != nil || status != string(store.InboxStatusCancelled) {
		t.Fatalf("expected inbox status cancelled for trigger %s, got %q err=%v", sent.Id, status, err)
	}
}

func TestWave2MessageListPaginationAscending(t *testing.T) {
	dir := t.TempDir()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	ctx := context.Background()

	chID := callServerTyped[string](t, app, protocol.OpChannelCreate.ID(), protocol.ChannelRequest{Name: "page-room"})
	for i := 1; i <= 5; i++ {
		if _, apiErr := app.router.d.channel.Send(ctx, protocol.SayRequest{Id: chID, Text: "m" + string(rune('0'+i))}); apiErr != nil {
			t.Fatalf("Send %d: %v", i, apiErr)
		}
	}
	numsOf := func(msgs []protocol.ChatMessage) []int64 {
		out := make([]int64, len(msgs))
		for i, m := range msgs {
			out[i] = m.Number
		}
		return out
	}
	limit3 := int64(3)
	latest, apiErr := app.router.d.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: chID, Limit: &limit3})
	if apiErr != nil || !slices.Equal(numsOf(latest), []int64{3, 4, 5}) {
		t.Fatalf("default latest(3) = %v err=%v, want [3 4 5]", numsOf(latest), apiErr)
	}
	limit2, before4, after2 := int64(2), int64(4), int64(2)
	prev, apiErr := app.router.d.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: chID, Before: &before4, Limit: &limit2})
	if apiErr != nil || !slices.Equal(numsOf(prev), []int64{2, 3}) {
		t.Fatalf("Before(4,2) = %v err=%v, want [2 3]", numsOf(prev), apiErr)
	}
	next, apiErr := app.router.d.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: chID, After: &after2, Limit: &limit2})
	if apiErr != nil || !slices.Equal(numsOf(next), []int64{3, 4}) {
		t.Fatalf("After(2,2) = %v err=%v, want [3 4]", numsOf(next), apiErr)
	}
}

func TestWave2MidTurnSendDedupPreservesDistinctFinal(t *testing.T) {
	dir := t.TempDir()
	stubLive := &stubChannelTurnCapture{}
	var chID string
	var app *App
	var mu sync.Mutex
	var callNum int
	stubLive.sendTurnFn = func(ctx context.Context, _ agent.LiveTurnRequest, sink agent.LiveTurnSink) error {
		mu.Lock()
		callNum++
		n := callNum
		mu.Unlock()
		_, _ = app.router.d.channel.sendAs(ctx, protocol.SayRequest{Id: chID, Text: "正在运行测试..."}, "agent:dedupbot", protocol.ActorKindBot, "DedupBot", new("dedupbot"))
		if sink.OnTextDelta != nil {
			if n == 1 {
				sink.OnTextDelta("测试通过，已修复 2 处问题。")
			} else {
				sink.OnTextDelta("正在运行测试...")
			}
		}
		if sink.OnTurnFinished != nil {
			sink.OnTurnFinished(protocol.OutcomeCompleted, "")
		}
		return nil
	}

	cfg := ConfigForTest(dir)
	cfg.FakeMode = false
	var err error
	app, err = CreateAppWithOverrides(context.Background(), cfg, TestOverrides{Runtime: stubLive})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	app.router.d.orch.SetChannelDebounce(0)

	bot := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), newWave2TestBot("DedupBot", "dedupbot", "codex"))
	chID = callServerTyped[string](t, app, protocol.OpChannelCreate.ID(), protocol.ChannelRequest{
		Name: "dedup-room", Members: []string{bot.Id},
	})

	// Turn 1: mid-turn progress + distinct final -> BOTH appear (user + progress + final = 3).
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{Id: chID, Text: "run1"})
	msgs := waitForChannelMessages(t, app, chID, 3)
	if !strings.Contains(msgs[1].Text, "正在运行测试") || !strings.Contains(msgs[2].Text, "测试通过") {
		t.Fatalf("expected both progress and distinct final reply, got %+v", msgs)
	}

	// Turn 2: mid-turn matches final -> final is deduplicated (3 + user + progress = 5, not 6).
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{Id: chID, Text: "run2"})
	_ = waitForChannelMessages(t, app, chID, 5)
	time.Sleep(80 * time.Millisecond)
	msgs2, _ := app.router.d.channel.MessageList(context.Background(), protocol.ChannelMessageListInput{Id: chID})
	if len(msgs2) != 5 {
		t.Fatalf("expected identical final reply deduplicated (5 msgs), got %d", len(msgs2))
	}
}

func TestWave2IssueAssignedOutboxToBotInboxSession(t *testing.T) {
	dir := t.TempDir()
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	ctx := context.Background()

	bot := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), newWave2TestBot("IssueBot", "issuebot", "claude"))
	botOwner := protocol.ActorRef{Kind: protocol.ActorRefKindBot, Id: bot.Id}
	applied, apiErr := app.router.d.issue.Create(ctx, protocol.IssueRequest{
		Title: "Fix cache bug",
		Owner: &botOwner,
	})
	if apiErr != nil {
		t.Fatalf("issue.Create: %v", apiErr)
	}
	issID := applied.Issue.Id
	if _, apiErr := app.router.d.issue.UpdateStatus(ctx, protocol.IssueStatusUpdateInput{
		Id:     issID,
		Status: protocol.IssueStatusTodo,
	}); apiErr != nil {
		t.Fatalf("issue.UpdateStatus: %v", apiErr)
	}
	app.router.d.orch.drainIssueOutbox(ctx)

	pool, err := db.OpenSQLiteFile(ctx, app.store.SQL.Path())
	if err != nil {
		t.Fatalf("OpenSQLiteFile: %v", err)
	}
	defer func() { _ = pool.Close() }()
	r := pool.Reader()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var inbStatus string
		err := r.QueryRowVal(
			ctx, `SELECT status FROM inbox WHERE recipient_kind='bot' AND recipient_id=? AND subject_kind='issue' AND subject_id=? LIMIT 1`,
			db.TextVal(bot.Id), db.TextVal(issID),
		).Scan(&inbStatus)
		if err == nil && inbStatus == string(store.InboxStatusDone) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	var outStatus, inbStatus, sessOwnerType, sessOwnerID string
	if err := r.QueryRowVal(ctx, `SELECT status FROM outbox WHERE topic = ? LIMIT 1`, db.TextVal(issueAssignedOutboxTopic)).Scan(&outStatus); err != nil || outStatus != "done" {
		t.Fatalf("expected issue.assigned outbox done, got %q err=%v", outStatus, err)
	}
	if err := r.QueryRowVal(ctx, `SELECT status FROM inbox WHERE subject_kind='issue' AND subject_id=? LIMIT 1`, db.TextVal(issID)).Scan(&inbStatus); err != nil || inbStatus != string(store.InboxStatusDone) {
		t.Fatalf("expected bot issue inbox done, got %q err=%v", inbStatus, err)
	}
	if err := r.QueryRowVal(ctx, `SELECT owner_type, owner_id FROM session WHERE owner_type='issue' AND owner_id=? LIMIT 1`, db.TextVal(issID)).Scan(&sessOwnerType, &sessOwnerID); err != nil || sessOwnerType != "issue" || sessOwnerID != issID {
		t.Fatalf("expected issue-owned session created, got (%q, %q) err=%v", sessOwnerType, sessOwnerID, err)
	}
}

func TestWave2InboxSliceProjectsDurableApprovalAndQuestion(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	cwd := t.TempDir()
	ws, apiErr := app.router.d.agent.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	now := app.store.NowMS()
	if err := app.store.SQL.Session.SetPendingAction(ctx, ws.Id, new(protocol.SessionPendingActionApproval), new("req-1")); err != nil {
		t.Fatalf("SetPendingAction: %v", err)
	}
	if _, _, err := app.store.SQL.Inbox.Enqueue(ctx, store.NewInboxItem{
		IdempotencyKey: "perm:" + ws.Id + ":req-1",
		RecipientKind:  store.InboxRecipientUser,
		RecipientID:    "self",
		Kind:           store.InboxEntryApproval,
		SubjectKind:    store.InboxSubjectSession,
		SubjectID:      ws.Id,
		SenderKind:     protocol.ActorKindBot,
		SenderID:       "coder",
		SenderName:     "Coder",
		Title:          "Approve shell",
		Body:           "rm -rf dist",
		CreatedAt:      now,
	}); err != nil {
		t.Fatalf("Inbox.Enqueue: %v", err)
	}
	app.router.d.projector.Flush(ctx, protocol.SliceMaskSessions|protocol.SliceMaskInbox)
	sessSnap := app.Feed().Sessions().Load()
	var foundPending bool
	for _, sv := range sessSnap.Data.Sessions {
		if sv.Id == ws.Id && sv.PendingAction != nil && *sv.PendingAction == protocol.SessionPendingActionApproval {
			foundPending = true
		}
	}
	if !foundPending {
		t.Fatalf("expected SessionView.PendingAction=approval in SessionsSlice")
	}
	inbox := app.router.d.projector.BuildInboxSliceForActor(ctx, SoloOwnerActor(), 1)
	var foundAsk bool
	for _, it := range inbox.Items {
		if it.Kind == protocol.InboxKindAsk && it.Target.Kind == protocol.InboxTargetKindSession && it.Target.Session != nil && it.Target.Session.Id == ws.Id {
			foundAsk = true
		}
	}
	if !foundAsk {
		t.Fatalf("expected durable approval projected as ask in InboxSlice, got %+v", inbox.Items)
	}

	// Clearing pending action and settling inbox item removes it from both slices.
	_ = app.store.SQL.Session.SetPendingAction(ctx, ws.Id, nil, nil)
	_ = app.store.SQL.Inbox.SettleByIdempotencyKey(ctx, "perm:"+ws.Id+":req-1", store.InboxStatusDone, nil, now+1)
	app.router.d.projector.Flush(ctx, protocol.SliceMaskSessions|protocol.SliceMaskInbox)
	afterInbox := app.router.d.projector.BuildInboxSliceForActor(ctx, SoloOwnerActor(), 2)
	for _, it := range afterInbox.Items {
		if it.Kind == protocol.InboxKindAsk && it.Target.Session != nil && it.Target.Session.Id == ws.Id {
			t.Fatalf("expected settled approval removed from InboxSlice, got %+v", afterInbox.Items)
		}
	}
}

func TestRunDueCronsSkipsMissingExplicitBotWithoutConsumingOnce(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()

	botID := "cron-specialist"
	dueAt := app.store.NowMS() - 1000
	created := protocol.Cron{
		Id:      "cron_once_missing_bot",
		Name:    "Once check",
		Text:    "Run once when bot is enabled",
		Channel: app.router.d.channel.DefaultChannelID(ctx),
		Agent:   &botID,
		When:    protocol.CronWhen{Kind: protocol.CronWhenKindOnce, Once: &protocol.CronWhenOnce{At: dueAt}},
		Tz:      "Local",
		Enabled: true,
		Created: app.store.NowMS(),
		By:      protocol.ActorKindUser,
	}
	if err := app.store.SQL.Cron.Upsert(ctx, &created, nil); err != nil {
		t.Fatalf("cron.Upsert: %v", err)
	}

	// Bot does not exist yet: RunDueCrons must NOT consume the one-shot cron.
	if n := app.router.d.orch.RunDueCrons(ctx); n != 0 {
		t.Fatalf("expected 0 dispatched with missing explicit bot, got %d", n)
	}
	stillEnabled, _, err := app.store.SQL.Cron.GetWithRevision(ctx, created.Id)
	if err != nil || stillEnabled == nil || !stillEnabled.Enabled || stillEnabled.LastRun != nil {
		t.Fatalf("expected one-shot cron untouched while explicit bot missing, got %+v err=%v", stillEnabled, err)
	}

	// Also verify a non-default channel with 0 bots does NOT pull in FirstEnabledAgent.
	_, apiErr := app.router.d.agent.Create(ctx, protocol.Agent{
		Id:      botID,
		Name:    "Cron Specialist",
		Runtime: "claude",
		Enabled: true,
	})
	if apiErr != nil {
		t.Fatalf("agent.Create: %v", apiErr)
	}
	emptyChID, apiErr := app.router.d.channel.Create(ctx, protocol.ChannelRequest{Name: "humans-only"})
	if apiErr != nil {
		t.Fatalf("channel.Create: %v", apiErr)
	}
	unassignedCron := protocol.Cron{
		Id:      "cron_once_humans_only",
		Name:    "No bot in humans-only",
		Text:    "Should not intrude",
		Channel: emptyChID,
		When:    protocol.CronWhen{Kind: protocol.CronWhenKindOnce, Once: &protocol.CronWhenOnce{At: dueAt}},
		Tz:      "Local",
		Enabled: true,
		Created: app.store.NowMS(),
		By:      protocol.ActorKindUser,
	}
	if err := app.store.SQL.Cron.Upsert(ctx, &unassignedCron, nil); err != nil {
		t.Fatalf("cron.Upsert unassigned: %v", err)
	}

	// Now explicit bot cron dispatches cleanly, while unassigned cron on empty non-default channel stays untouched.
	if n := app.router.d.orch.RunDueCrons(ctx); n != 1 {
		t.Fatalf("expected exactly 1 dispatched cron, got %d", n)
	}
	ranCron, _, err := app.store.SQL.Cron.GetWithRevision(ctx, created.Id)
	if err != nil || ranCron == nil || ranCron.LastRun == nil {
		t.Fatalf("expected explicit bot cron marked ran after dispatch, got %+v err=%v", ranCron, err)
	}
	untouched, _, err := app.store.SQL.Cron.GetWithRevision(ctx, unassignedCron.Id)
	if err != nil || untouched == nil || !untouched.Enabled || untouched.LastRun != nil {
		t.Fatalf("expected non-default empty channel cron untouched, got %+v err=%v", untouched, err)
	}
}
