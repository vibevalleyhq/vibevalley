package domains

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/servertest"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/kit/core"
)

type testEnv struct {
	ctx       context.Context
	home      string
	workRoot  string
	sqlSvc    *store.Service
	store     *Store
	setting   *SettingService
	provider  *ProviderService
	repo      *RepoService
	issue     *IssueService
	channel   *ChannelService
	connector *ConnectorService
	voice     *VoiceWorkflow
	agent     *AgentService
	media     *MediaService
	note      *NoteService
	syncMu    sync.Mutex
	synced    protocol.SliceMask
}

func (e *testEnv) resetSynced() {
	e.syncMu.Lock()
	e.synced = 0
	e.syncMu.Unlock()
}

func (e *testEnv) syncedMask() protocol.SliceMask {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	return e.synced
}

func TestIssueBoardRankPlacementAndCrossLaneBefore(t *testing.T) {
	env := newTestEnv(t)
	a, apiErr := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "First"})
	if apiErr != nil {
		t.Fatalf("create A: %v", apiErr)
	}
	b, apiErr := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Second"})
	if apiErr != nil {
		t.Fatalf("create B: %v", apiErr)
	}
	c, apiErr := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Third"})
	if apiErr != nil {
		t.Fatalf("create C: %v", apiErr)
	}

	// Intra-lane reorder: place C before A in Backlog.
	beforeA := a.Issue.Id
	if _, apiErr := env.issue.Update(env.ctx, protocol.IssueUpdateInput{
		Id:     c.Issue.Id,
		Before: &beforeA,
	}); apiErr != nil {
		t.Fatalf("intra-lane reorder C before A: %v", apiErr)
	}

	list := env.issue.List(env.ctx, protocol.IssueFilter{})
	// Expect C before A before B in core.IssueOrder.
	byID := map[string]protocol.Issue{}
	for _, iss := range list {
		byID[iss.Id] = iss
	}
	if byID[c.Issue.Id].Rank == nil || byID[a.Issue.Id].Rank == nil || !(*byID[c.Issue.Id].Rank < *byID[a.Issue.Id].Rank) {
		t.Fatalf("expected C.Rank < A.Rank, got C=%v A=%v", byID[c.Issue.Id].Rank, byID[a.Issue.Id].Rank)
	}

	// Cross-lane move: move A to Todo, then move B to Todo before A.
	if _, apiErr := env.issue.UpdateStatus(env.ctx, protocol.IssueStatusUpdateInput{
		Id:     a.Issue.Id,
		Status: protocol.IssueStatusTodo,
	}); apiErr != nil {
		t.Fatalf("move A to todo: %v", apiErr)
	}
	if _, apiErr := env.issue.UpdateStatus(env.ctx, protocol.IssueStatusUpdateInput{
		Id:     b.Issue.Id,
		Status: protocol.IssueStatusTodo,
		Edit:   &protocol.IssueUpdate{Before: &beforeA},
	}); apiErr != nil {
		t.Fatalf("move B to todo before A: %v", apiErr)
	}
	list2 := env.issue.List(env.ctx, protocol.IssueFilter{})
	byID2 := map[string]protocol.Issue{}
	for _, iss := range list2 {
		byID2[iss.Id] = iss
	}
	if byID2[b.Issue.Id].Rank == nil || byID2[a.Issue.Id].Rank == nil || !(*byID2[b.Issue.Id].Rank < *byID2[a.Issue.Id].Rank) {
		t.Fatalf("expected cross-lane B.Rank < A.Rank, got B=%v A=%v", byID2[b.Issue.Id].Rank, byID2[a.Issue.Id].Rank)
	}
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	workRoot := filepath.Join(home, "work")
	sqlSvc, err := store.OpenService(ctx, home)
	if err != nil {
		t.Fatalf("open storesql: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlSvc.Close()
	})
	clock := core.NewManualClock(1_735_000_000_000)
	stateFeed := feed.NewStateFeed()
	backend := storage.NewMemoryBackend(clock)
	tasks := core.NewTaskGroup(ctx)
	t.Cleanup(func() {
		tasks.Shutdown(time.Second)
	})
	st := NewStore(sqlSvc, clock, home, workRoot, "0.9.0-test", stateFeed, backend, tasks)

	setting := OpenSetting(st, "sk-env-secret-999999", "ghp_envtoken999999", "memory")
	provider := NewProviderService(setting)
	repo := OpenRepo(st, setting)
	issue := OpenIssue(ctx, st)
	channel := OpenChannel(ctx, st)
	wxMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ilink/bot/get_bot_qrcode":
			_, _ = w.Write([]byte(`{"qrcode":"test-qr-code","qrcode_img_content":"https://liteapp.weixin.qq.com/q/test"}`))
		case "/ilink/bot/get_qrcode_status":
			select {
			case <-r.Context().Done():
			case <-time.After(100 * time.Millisecond):
				_, _ = w.Write([]byte(`{"status":"wait"}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	connector := OpenConnectorWithOptions(ctx, st, ConnectorOptions{
		WeixinBaseURL: wxMock.URL,
		Moment:        50 * time.Millisecond,
		Reconnect:     50 * time.Millisecond,
	})
	t.Cleanup(func() {
		connector.Close()
		wxMock.Close()
	})
	voice := OpenVoice(st, setting, servertest.NewFakeVoicePort())
	agent := OpenAgent(ctx, st, setting, servertest.NewFakeRuntime("deterministic assistant reply 1", "deterministic assistant reply 2"))
	media := OpenMedia(ctx, st)
	noteSvc := OpenNote(ctx, st)
	noteSvc.SetIssueService(issue)
	issue.SetRepoService(repo)
	media.SetNoteService(noteSvc)

	env := &testEnv{
		ctx:       ctx,
		home:      home,
		workRoot:  workRoot,
		sqlSvc:    sqlSvc,
		store:     st,
		setting:   setting,
		provider:  provider,
		repo:      repo,
		issue:     issue,
		channel:   channel,
		connector: connector,
		voice:     voice,
		agent:     agent,
		media:     media,
		note:      noteSvc,
	}
	st.Feed.BindFlusher(func(_ context.Context, mask protocol.SliceMask) {
		env.syncMu.Lock()
		env.synced |= mask
		env.syncMu.Unlock()
	})
	return env
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: 77, G: 122, B: 42, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestSettingAndProviderServices(t *testing.T) {
	env := newTestEnv(t)

	en := protocol.LocaleEn
	key := "sk-test-secret-key-1234567890"
	st, apiErr := env.setting.Update(protocol.SettingsUpdate{
		Locale:         &en,
		DeepseekApiKey: &key,
	})
	if apiErr != nil {
		t.Fatalf("setting update: %v", apiErr)
	}
	if st.Locale != protocol.LocaleEn {
		t.Fatalf("locale = %q, want en", st.Locale)
	}
	if st.DeepseekApiKey.Hint == nil || strings.Contains(*st.DeepseekApiKey.Hint, "secret-key") {
		t.Fatalf("deepseek hint leaked or missing: %v", st.DeepseekApiKey.Hint)
	}

	ps := env.provider.Get()
	if len(ps.Connections) == 0 {
		t.Fatalf("expected default provider connections")
	}
	connID := ps.Connections[0].Id
	if _, apiErr := env.provider.Verify(env.ctx, protocol.ProviderVerifyRequest{Connection: connID}); apiErr != nil {
		t.Fatalf("provider verify: %v", apiErr)
	}
}

func TestRepoService(t *testing.T) {
	env := newTestEnv(t)

	if v := env.repo.Validate(protocol.NewRepo{Name: "my-demo"}); v.Problem != "" {
		t.Fatalf("validate failed: %s", v.Problem)
	}
	created, apiErr := env.repo.Create(env.ctx, protocol.NewRepo{Name: "my-demo"})
	if apiErr != nil {
		t.Fatalf("repo create: %v", apiErr)
	}
	if created.Name == "" {
		t.Fatalf("empty repo name")
	}
	list := env.repo.List(env.ctx)
	if len(list) == 0 {
		t.Fatalf("expected repo in list")
	}
	if _, apiErr := env.repo.Languages(env.ctx, created.Name); apiErr != nil {
		t.Fatalf("repo languages: %v", apiErr)
	}
	if _, apiErr := env.repo.Templates(env.ctx, created.Name); apiErr != nil {
		t.Fatalf("repo templates: %v", apiErr)
	}
	if _, apiErr := env.repo.Activity(env.ctx, created.Name); apiErr != nil {
		t.Fatalf("repo activity: %v", apiErr)
	}
	extDir := t.TempDir()
	mounted, apiErr := env.repo.Mount(env.ctx, protocol.MountRepo{Path: extDir, Name: strPtr("ext-repo")})
	if apiErr != nil || mounted.Name != "ext-repo" {
		t.Fatalf("repo mount: %+v err=%v", mounted, apiErr)
	}
	if apiErr := env.repo.Unmount(env.ctx, mounted.Name); apiErr != nil {
		t.Fatalf("repo unmount: %v", apiErr)
	}
}

func TestIssueServiceLifecycle(t *testing.T) {
	env := newTestEnv(t)
	var onDoneCount int
	env.issue.SetOnDone(func(_ context.Context, _ protocol.Issue) {
		onDoneCount++
	})

	created, apiErr := env.issue.Create(env.ctx, protocol.IssueRequest{
		Title: "Implement M3 domain tests",
	})
	if apiErr != nil {
		t.Fatalf("issue create: %v", apiErr)
	}
	if created.Issue.Number <= 0 {
		t.Fatalf("expected positive issue number, got %d", created.Issue.Number)
	}

	if _, apiErr := env.issue.CommentCreate(env.ctx, protocol.IssueCommentCreateInput{
		Id:   created.Issue.Id,
		Text: "Looks solid!",
	}); apiErr != nil {
		t.Fatalf("issue comment create: %v", apiErr)
	}
	comments, apiErr := env.issue.CommentList(env.ctx, created.Issue.Id)
	if apiErr != nil || len(comments) != 1 {
		t.Fatalf("comment list: len=%d err=%v", len(comments), apiErr)
	}

	env.resetSynced()
	if _, apiErr := env.issue.UpdateStatus(env.ctx, protocol.IssueStatusUpdateInput{
		Id:     created.Issue.Id,
		Status: protocol.IssueStatusDone,
	}); apiErr != nil {
		t.Fatalf("issue done: %v", apiErr)
	}
	if env.syncedMask()&protocol.SliceMaskBoard == 0 {
		t.Fatalf("expected UpdateStatus to trigger SliceMaskBoard sync")
	}
	doneIss, apiErr := env.issue.Get(env.ctx, created.Issue.Id)
	if apiErr != nil || doneIss.Status != protocol.IssueStatusDone {
		t.Fatalf("expected issue status done, got %+v err=%v", doneIss, apiErr)
	}
	tl, apiErr := env.issue.Timeline(env.ctx, created.Issue.Id)
	if apiErr != nil || len(tl.Milestones) < 2 {
		t.Fatalf("expected >= 2 timeline milestones (opened + status_changed), got len=%d err=%v", len(tl.Milestones), apiErr)
	}
	if onDoneCount != 1 {
		t.Fatalf("expected onDone callback fired once, got %d", onDoneCount)
	}
}

func TestChannelAndConnectorServices(t *testing.T) {
	env := newTestEnv(t)

	chs := env.channel.List(env.ctx)
	if len(chs) == 0 || chs[0].Id != "general" {
		t.Fatalf("expected default general channel, got %+v", chs)
	}
	newID, apiErr := env.channel.Create(env.ctx, protocol.ChannelRequest{Name: "engineering"})
	if apiErr != nil {
		t.Fatalf("channel create: %v", apiErr)
	}
	msg, apiErr := env.channel.Send(env.ctx, protocol.SayRequest{Id: newID, Text: "Hello VibeValley!"})
	if apiErr != nil {
		t.Fatalf("channel send: %v", apiErr)
	}
	if _, apiErr := env.channel.ReactionSet(env.ctx, protocol.ReactionSet{
		Id:    msg.Id,
		Emoji: "thumbs_up",
		On:    true,
	}); apiErr != nil {
		t.Fatalf("reaction set: %v", apiErr)
	}
	if _, apiErr := env.channel.PinSet(env.ctx, protocol.ChannelPinSetInput{
		Id: msg.Id,
		On: true,
	}); apiErr != nil {
		t.Fatalf("pin set: %v", apiErr)
	}
	msgs, apiErr := env.channel.MessageList(env.ctx, protocol.ChannelMessageListInput{Id: newID})
	if apiErr != nil || len(msgs) != 1 || msgs[0].Text != "Hello VibeValley!" {
		t.Fatalf("message list: len=%d err=%v", len(msgs), apiErr)
	}
	pins, apiErr := env.channel.PinList(env.ctx, newID)
	if apiErr != nil || len(pins) != 1 {
		t.Fatalf("pin list: len=%d err=%v", len(pins), apiErr)
	}
	if env.store.Feed.Collab() == nil || env.store.Feed.Inbox() == nil {
		t.Fatalf("expected CollabSlice and InboxSlice published")
	}

	if _, apiErr := env.connector.Login(env.ctx, protocol.ConnectorLoginInput{Id: string(protocol.ConnectorIDWeixin)}); apiErr != nil {
		t.Fatalf("connector login: %v", apiErr)
	}
	if _, apiErr := env.connector.SetChannel(env.ctx, protocol.ConnectorChannelSetInput{Id: string(protocol.ConnectorIDWeixin), Channel: newID}); apiErr != nil {
		t.Fatalf("connector set channel: %v", apiErr)
	}
	if _, apiErr := env.connector.Logout(env.ctx, protocol.ConnectorLogoutInput{Id: string(protocol.ConnectorIDWeixin)}); apiErr != nil {
		t.Fatalf("connector logout: %v", apiErr)
	}
}

func TestVoiceWorkflowService(t *testing.T) {
	env := newTestEnv(t)

	if apiErr := env.voice.Start(env.ctx, "orchestrator"); apiErr != nil {
		t.Fatalf("voice start: %v", apiErr)
	}
	st, _ := env.voice.State()
	if st != protocol.CallStateLive {
		t.Fatalf("voice state = %q, want live", st)
	}
	if err := env.voice.Stop(env.ctx, "done"); err != nil {
		t.Fatalf("voice stop: %v", err)
	}
}

func TestAgentService(t *testing.T) {
	env := newTestEnv(t)

	// Templates & install
	tpls := env.agent.TemplateList(env.ctx)
	if len(tpls) == 0 {
		t.Fatalf("expected embedded built-in agent templates")
	}
	installed, apiErr := env.agent.TemplateInstall(env.ctx, protocol.AgentTemplateInstallInput{Id: tpls[0].Id})
	if apiErr != nil {
		t.Fatalf("template install: %v", apiErr)
	}
	if _, apiErr := env.agent.TemplateUpdate(env.ctx, protocol.AgentTemplateUpdateInput{Agent: installed.Id}); apiErr != nil {
		t.Fatalf("template update: %v", apiErr)
	}

	// Agent CRUD + Validate + Register
	created, apiErr := env.agent.Create(env.ctx, protocol.Agent{
		Name:    "Go Specialist",
		Runtime: "claude",
		Enabled: true,
	})
	if apiErr != nil {
		t.Fatalf("agent create: %v", apiErr)
	}
	vals := env.agent.Validate(env.ctx, protocol.AgentValidateRequest{Agents: []protocol.Agent{created, {Id: "bad"}}})
	if len(vals) != 2 || len(vals[0].Problems) != 0 || len(vals[1].Problems) == 0 {
		t.Fatalf("unexpected validation result: %+v", vals)
	}
	ext, apiErr := env.agent.Register(env.ctx, protocol.AgentRegisterInput{Name: "External Bot"})
	if apiErr != nil || ext.Mode != protocol.AgentExecutionModeExternal {
		t.Fatalf("agent register: %+v err=%v", ext, apiErr)
	}
	if _, apiErr := env.agent.PreviewDelete(env.ctx, created.Id); apiErr != nil {
		t.Fatalf("agent preview delete: %v", apiErr)
	}
	if apiErr := env.agent.Delete(env.ctx, created.Id); apiErr != nil {
		t.Fatalf("agent delete: %v", apiErr)
	}

	// Skills
	if len(env.agent.SkillList(env.ctx)) == 0 {
		t.Fatalf("expected built-in skills")
	}
	sk, apiErr := env.agent.SkillCreate(env.ctx, protocol.Skill{
		Id:          "custom-go",
		Name:        "Custom Go",
		Description: "Writes idiomatic Go",
		Body:        "Always check errors.",
	})
	if apiErr != nil {
		t.Fatalf("skill create: %v", apiErr)
	}
	sk.Body = "Always run -race."
	if _, apiErr := env.agent.SkillUpdate(env.ctx, sk); apiErr != nil {
		t.Fatalf("skill update: %v", apiErr)
	}
	if apiErr := env.agent.SkillDelete(env.ctx, sk.Id); apiErr != nil {
		t.Fatalf("skill delete: %v", apiErr)
	}

	// Runtimes & Host MCP config
	if len(env.agent.RuntimeList(env.ctx)) == 0 {
		t.Fatalf("expected runtime presets")
	}
	if _, apiErr := env.agent.RuntimeSettingUpdate(env.ctx, protocol.RuntimeSettingUpdateInput{
		Id:           "claude",
		Enabled:      true,
		DefaultModel: "claude-sonnet",
	}); apiErr != nil {
		t.Fatalf("runtime setting update: %v", apiErr)
	}
	if res, apiErr := env.agent.McpInstall(env.ctx, protocol.McpInstallInput{Host: protocol.McpHostIdClaude}); apiErr != nil || len(res.Hosts) == 0 {
		t.Fatalf("mcp install: err=%v", apiErr)
	}
	cmd := "npx"
	if _, apiErr := env.agent.McpServerSave(env.ctx, protocol.McpServerSaveInput{
		Host:      protocol.McpHostIdClaude,
		Name:      "filesystem",
		Transport: protocol.McpServerTransportKindStdio,
		Command:   &cmd,
		Enabled:   true,
	}); apiErr != nil {
		t.Fatalf("mcp server save: %v", apiErr)
	}
	if _, apiErr := env.agent.McpServerToggle(env.ctx, protocol.McpServerToggleInput{Host: protocol.McpHostIdClaude, Name: "filesystem", Enabled: false}); apiErr != nil {
		t.Fatalf("mcp server toggle: %v", apiErr)
	}
	if _, apiErr := env.agent.McpServerRemove(env.ctx, protocol.McpServerRemoveInput{Host: protocol.McpHostIdClaude, Name: "filesystem"}); apiErr != nil {
		t.Fatalf("mcp server remove: %v", apiErr)
	}

	// SQL-backed Memories
	mem, apiErr := env.agent.MemoryCreate(env.ctx, protocol.MemoryCreateInput{
		Agent: installed.Id,
		Text:  "Prefer pure-Go modernc sqlite with WAL",
	})
	if apiErr != nil {
		t.Fatalf("memory create: %v", apiErr)
	}
	mList, apiErr := env.agent.MemoryList(env.ctx, protocol.MemoryListInput{Agent: installed.Id})
	if apiErr != nil || len(mList.Memories) != 1 {
		t.Fatalf("memory list: len=%d err=%v", len(mList.Memories), apiErr)
	}
	recall, apiErr := env.agent.MemoryRecall(env.ctx, protocol.MemoryRecallInput{Agent: installed.Id})
	if apiErr != nil || len(recall.Lines) != 1 {
		t.Fatalf("memory recall: %+v err=%v", recall, apiErr)
	}
	q := "modernc"
	mSearch, apiErr := env.agent.MemorySearch(env.ctx, protocol.MemorySearchInput{Agent: &installed.Id, Text: &q})
	if apiErr != nil || len(mSearch.Found) != 1 {
		t.Fatalf("memory search: %+v err=%v", mSearch, apiErr)
	}
	if apiErr := env.agent.MemoryDelete(env.ctx, protocol.MemoryDeleteInput{Agent: installed.Id, Memory: mem.Id}); apiErr != nil {
		t.Fatalf("memory delete: %v", apiErr)
	}

	// SQL-backed Sessions, Events, Approvals, Evals & SessionsSlice
	ws, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "vivian",
		Title:   strPtr("Test Workspace"),
	})
	if apiErr != nil {
		t.Fatalf("open workspace: %v", apiErr)
	}
	if apiErr := env.agent.SessionSend(env.ctx, protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "Run diagnostics",
	}); apiErr != nil {
		t.Fatalf("session send: %v", apiErr)
	}
	page, apiErr := env.agent.SessionEventList(env.ctx, protocol.SessionEventListInput{Id: ws.Id})
	if apiErr != nil || len(page.Events) != 3 {
		t.Fatalf("expected 3 events (user + assistant + run/end), got %d err=%v", len(page.Events), apiErr)
	}
	if page.Events[1].Text != "deterministic assistant reply 1" {
		t.Fatalf("assistant reply = %q", page.Events[1].Text)
	}
	if _, apiErr := env.agent.SessionCompact(env.ctx, ws.Id); apiErr != nil {
		t.Fatalf("session compact: %v", apiErr)
	}
	if _, apiErr := env.agent.SessionRunCode(env.ctx, protocol.SessionRunCodeInput{Id: ws.Id, Script: "return 1"}); apiErr != nil {
		t.Fatalf("session run code: %v", apiErr)
	}
	evRes, apiErr := env.agent.SessionEvalCreate(env.ctx, protocol.SessionEvalRequest{On: 1, Want: "pass"})
	if apiErr != nil {
		t.Fatalf("session eval create: %v", apiErr)
	}
	if _, err := os.Stat(evRes.File); err != nil {
		t.Fatalf("eval file missing: %v", err)
	}
	env.agent.EnqueueApproval(protocol.SessionApproval{Id: ws.Id, TaskId: "t1", ToolCallId: "tc1", ToolName: "bash"})
	if len(env.agent.SessionApprovalList(env.ctx, protocol.SessionApprovalListInput{Id: &ws.Id})) != 1 {
		t.Fatalf("expected 1 approval")
	}
	if apiErr := env.agent.SessionApprovalResolve(env.ctx, protocol.SessionApprovalResolveInput{Id: ws.Id, TaskId: "t1", ToolCallId: "tc1", Approved: true}); apiErr != nil {
		t.Fatalf("approval resolve: %v", apiErr)
	}
	env.resetSynced()
	if apiErr := env.agent.SessionCloseWorkspace(env.ctx, ws.Id); apiErr != nil {
		t.Fatalf("close workspace: %v", apiErr)
	}
	if env.syncedMask()&protocol.SliceMaskSessions == 0 {
		t.Fatalf("expected SessionCloseWorkspace to trigger SliceMaskSessions sync")
	}
	machines := env.agent.MachineList(env.ctx)
	if len(machines) == 0 || !machines[0].Here {
		t.Fatalf("expected local machine in MachineList")
	}
}

func TestMediaService(t *testing.T) {
	env := newTestEnv(t)

	// CAS SHA-256 deduplication + seekable OpenAttachment
	raw := []byte("hello pure-go attachment bytes")
	b64 := base64.StdEncoding.EncodeToString(raw)
	att1, apiErr := env.media.AttachmentCreate(env.ctx, protocol.AttachmentUpload{
		Name: "hello.txt",
		Type: "text/plain",
		Data: b64,
	})
	if apiErr != nil {
		t.Fatalf("attachment create 1: %v", apiErr)
	}
	att2, apiErr := env.media.AttachmentCreate(env.ctx, protocol.AttachmentUpload{
		Name: "hello-copy.txt",
		Type: "text/plain",
		Data: b64,
	})
	if apiErr != nil {
		t.Fatalf("attachment create 2: %v", apiErr)
	}
	if att1.Id != att2.Id {
		t.Fatalf("CAS dedup failed: %s != %s", att1.Id, att2.Id)
	}
	mf, apiErr := env.media.OpenAttachment(env.ctx, att1.Id)
	if apiErr != nil {
		t.Fatalf("open attachment: %v", apiErr)
	}
	rc, err := mf.Open()
	if err != nil {
		t.Fatalf("media file open: %v", err)
	}
	gotBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(gotBytes, raw) {
		t.Fatalf("attachment bytes mismatch")
	}

	// MediaInput reserve -> upload -> open -> adopt -> delete
	inp, apiErr := env.media.InputCreate(env.ctx, protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindAudio,
		Name: "voice.wav",
		Mime: "audio/wav",
		Size: 16,
	})
	if apiErr != nil {
		t.Fatalf("input create: %v", apiErr)
	}
	if _, apiErr := env.media.UploadMediaInput(env.ctx, inp.Id, "audio/wav", bytes.NewReader([]byte("RIFF0000WAVEfmt "))); apiErr != nil {
		t.Fatalf("upload media input: %v", apiErr)
	}
	miFile, apiErr := env.media.OpenMediaInput(env.ctx, inp.Id)
	if apiErr != nil || miFile.Size != 16 {
		t.Fatalf("open media input: file=%+v err=%v", miFile, apiErr)
	}
	adopted, apiErr := env.media.InputAdopt(env.ctx, att1.Id)
	if apiErr != nil || adopted.Phase != protocol.MediaInputPhaseReady {
		t.Fatalf("input adopt: %+v err=%v", adopted, apiErr)
	}

	// Media jobs + OpsSlice projection
	imgJob, apiErr := env.media.ImageCreate(env.ctx, protocol.MediaImageRequest{
		Prompt: "Jiangnan rice terrace pixel art",
		Format: protocol.MediaImageFormatText,
		Width:  512,
		Height: 512,
	})
	if apiErr != nil {
		t.Fatalf("image create: %v", apiErr)
	}
	env.resetSynced()
	speechJob, apiErr := env.media.SpeechCreate(env.ctx, protocol.MediaSpeechRequest{
		Text:       "Good morning, farmer!",
		Voice:      "narrator",
		Format:     protocol.MediaAudioFormatMp3,
		Connection: "moss",
		Revision:   1,
	})
	if apiErr != nil {
		t.Fatalf("speech create: %v", apiErr)
	}
	if env.syncedMask()&protocol.SliceMaskOps == 0 {
		t.Fatalf("expected SpeechCreate to trigger SliceMaskOps sync")
	}
	if _, summary := env.media.OpsSnapshot(env.ctx); summary.ActiveCount < 2 {
		t.Fatalf("expected MediaService OpsSnapshot ActiveCount >= 2, got %+v", summary)
	}
	if _, apiErr := env.media.JobCancel(env.ctx, imgJob.Id); apiErr != nil {
		t.Fatalf("job cancel: %v", apiErr)
	}
	if _, apiErr := env.media.JobRelease(env.ctx, speechJob.Id); apiErr != nil {
		t.Fatalf("job release: %v", apiErr)
	}

	// Library
	libItem, apiErr := env.media.LibraryAdd(env.ctx, protocol.LibraryAddRequest{Attachment: &att1.Id})
	if apiErr != nil || libItem.Attachment.Id != att1.Id {
		t.Fatalf("library add: %+v err=%v", libItem, apiErr)
	}
	if len(env.media.LibraryList(env.ctx, protocol.LibraryListRequest{})) != 1 {
		t.Fatalf("expected 1 library item")
	}
	if apiErr := env.media.LibraryDelete(env.ctx, att1.Id); apiErr != nil {
		t.Fatalf("library delete: %v", apiErr)
	}
}

func TestNoteService(t *testing.T) {
	env := newTestEnv(t)

	// Type guides
	if len(env.note.TypeList(env.ctx)) != 4 {
		t.Fatalf("expected 4 note type specs")
	}
	guide, apiErr := env.note.TypeRead(env.ctx, protocol.NoteTypeReadRequest{Type: protocol.NoteTypeDoc})
	if apiErr != nil || guide.Content == "" {
		t.Fatalf("type read doc: err=%v", apiErr)
	}

	// Doc create + version + tree cycle rejection
	md := "# Architecture Spec\n\nPure Go CRDT engine.\n"
	parent, apiErr := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "Parent Doc",
		NoteType: protocol.NoteTypeDoc,
		Markdown: &md,
	})
	if apiErr != nil {
		t.Fatalf("note create parent: %v", apiErr)
	}
	child, apiErr := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "Child Doc",
		NoteType: protocol.NoteTypeDoc,
		ParentId: &parent.ID,
	})
	if apiErr != nil {
		t.Fatalf("note create child: %v", apiErr)
	}
	// Moving parent under child must be rejected (cycle protection!)
	if _, apiErr := env.note.TreeMove(env.ctx, protocol.NoteTreeMoveRequest{
		ID:       parent.ID,
		ParentId: &child.ID,
	}); apiErr == nil {
		t.Fatalf("expected cycle error when moving parent under child")
	}
	if _, apiErr := env.note.VersionCreate(env.ctx, protocol.NoteVersionRequest{ID: parent.ID}); apiErr != nil {
		t.Fatalf("version create: %v", apiErr)
	}

	// Entity link upsert/list/delete
	if _, apiErr := env.note.EntityLinkUpsert(env.ctx, protocol.EntityLinkUpsertRequest{
		Source: protocol.EntityRef{Kind: protocol.EntityKindNote, ID: parent.ID},
		Kind:   protocol.RelationKindRelated,
		Target: protocol.EntityRef{Kind: protocol.EntityKindNote, ID: child.ID},
	}); apiErr != nil {
		t.Fatalf("entity link upsert: %v", apiErr)
	}
	links, apiErr := env.note.EntityLinkList(env.ctx, protocol.EntityLinkListRequest{
		EntityKind: protocol.EntityKindNote,
		EntityId:   parent.ID,
	})
	if apiErr != nil || len(links.Outgoing)+len(links.Backlinks) == 0 {
		t.Fatalf("entity link list: %+v err=%v", links, apiErr)
	}

	// DocView + CoverSet + OpenCover + ExportHtml
	dv, apiErr := env.note.DocView(env.ctx, protocol.NoteDocViewRequest{ID: parent.ID})
	if apiErr != nil || len(dv.Blocks) == 0 {
		t.Fatalf("doc view: %+v err=%v", dv, apiErr)
	}
	pngBytes := makeTestPNG(t, 32, 32)
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)
	pngMime := "image/png"
	cover, apiErr := env.note.CoverSet(env.ctx, protocol.NoteCoverSetRequest{
		ID:   parent.ID,
		Mime: &pngMime,
		Data: &pngB64,
	})
	if apiErr != nil || cover == nil {
		t.Fatalf("cover set: %+v err=%v", cover, apiErr)
	}
	coverFile, apiErr := env.media.OpenNoteCover(env.ctx, parent.ID)
	if apiErr != nil || coverFile.Size == 0 {
		t.Fatalf("open note cover: %+v err=%v", coverFile, apiErr)
	}
	exportRes, apiErr := env.note.ExportHtml(env.ctx, protocol.NoteExportHtmlRequest{ID: parent.ID})
	if apiErr != nil || exportRes.Bytes == 0 {
		t.Fatalf("export html: %+v err=%v", exportRes, apiErr)
	}
	htmlBody, apiErr := env.media.ExportNoteHTML(env.ctx, parent.ID)
	if apiErr != nil || !strings.Contains(htmlBody, "Architecture Spec") {
		t.Fatalf("export html content missing title: err=%v", apiErr)
	}

	// Canvas + MeetingWrapUp spawning issues
	board, apiErr := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "Sprint Board",
		NoteType: protocol.NoteTypeCanvas,
	})
	if apiErr != nil {
		t.Fatalf("canvas create: %v", apiErr)
	}
	frameRes, apiErr := env.note.CanvasAllocateFrame(env.ctx, protocol.NoteCanvasAllocateFrameRequest{
		ID:    board.ID,
		Title: "Action Items",
	})
	if apiErr != nil || frameRes.FrameId == "" {
		t.Fatalf("canvas allocate frame: %+v err=%v", frameRes, apiErr)
	}
	cat := protocol.CanvasStickyCategoryTodo
	if _, apiErr := env.note.CanvasAddSticky(env.ctx, protocol.NoteCanvasAddStickyRequest{
		ID:       board.ID,
		FrameId:  &frameRes.FrameId,
		Category: cat,
		Title:    "Ship pure-Go server",
	}); apiErr != nil {
		t.Fatalf("canvas add sticky: %v", apiErr)
	}
	createIssues := true
	wrap, apiErr := env.note.CanvasMeetingWrapUp(env.ctx, protocol.NoteCanvasMeetingWrapUpRequest{
		ID:           board.ID,
		CreateIssues: &createIssues,
	})
	if apiErr != nil || wrap.DocId == "" || len(wrap.CreatedIssues) != 1 {
		t.Fatalf("meeting wrap-up: %+v err=%v", wrap, apiErr)
	}

	// Base create + upsert row
	baseRes, apiErr := env.note.BaseCreate(env.ctx, protocol.BaseCreateRequest{Title: "Milestones"})
	if apiErr != nil || baseRes.Note.ID == "" {
		t.Fatalf("base create: err=%v", apiErr)
	}
	if _, apiErr := env.note.BaseUpsertRow(env.ctx, protocol.BaseUpsertRowRequest{
		ID: baseRes.Note.ID,
		Cells: map[string]protocol.BaseCellValue{
			baseRes.Snapshot.Columns[0].ID: note.TextCell("M3 Server"),
		},
	}); apiErr != nil {
		t.Fatalf("base upsert row: %v", apiErr)
	}

	// Collab export + History list
	if _, apiErr := env.note.CollabExport(env.ctx, protocol.NoteCollabExportRequest{ID: parent.ID}); apiErr != nil {
		t.Fatalf("collab export: %v", apiErr)
	}
	if hist, apiErr := env.note.HistoryList(env.ctx, protocol.NoteHistoryListRequest{ID: parent.ID}); apiErr != nil || len(hist) == 0 {
		t.Fatalf("history list: len=%d err=%v", len(hist), apiErr)
	}
}

func TestConcurrentDomainsRace(t *testing.T) {
	env := newTestEnv(t)

	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Concurrent issue"})
			_, _ = env.channel.Send(env.ctx, protocol.SayRequest{Id: "general", Text: "Concurrent ping"})
			_, _ = env.note.Create(env.ctx, protocol.NoteRequest{Title: "Concurrent note", NoteType: protocol.NoteTypeDoc})
		}()
	}
	wg.Wait()

	if len(env.issue.List(env.ctx, protocol.IssueFilter{})) < 6 {
		t.Fatalf("expected >= 6 concurrent issues")
	}
}
