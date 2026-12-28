package desktop

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func newDashboardFixtureWorkbench(t *testing.T, dark bool) (*Workbench, *Shell, *stubInProc) {
	t.Helper()
	nowMs := time.Now().UnixMilli()
	recentMs := nowMs - 19*60*1000
	justNowMs := nowMs - 10*1000

	repoGateway := "core-gateway"
	repoWeb := "console-web"
	repoInfra := "infra-deploy"
	repoPeople := "people-handbook"
	repoVV := "vibevalley"

	mkIssue := func(id string, num int64, title string, status protocol.IssueStatus, repo *string) protocol.Issue {
		iss := protocol.NewIssue(id, num, title, nowMs-3600_000)
		iss.Status = status
		iss.Repo = repo
		if status == protocol.IssueStatusDone {
			closed := nowMs - 1200_000
			iss.ClosedAt = &closed
		}
		return iss
	}

	issues := []protocol.Issue{
		mkIssue("iss-3", 3, "通过 MCP 让本机 Coding Agent 接入工单流转", protocol.IssueStatusDone, &repoVV),
		mkIssue("iss-5", 5, "实现 Refresh Token 并发防重放锁与 Redis 降级限流", protocol.IssueStatusInReview, &repoGateway),
		mkIssue("iss-6", 6, "补齐 PostgreSQL 连接池空闲回收指标告警", protocol.IssueStatusDone, &repoGateway),
		mkIssue("iss-15", 15, "完成后端与前端秋招终面评议汇总表", protocol.IssueStatusDone, &repoPeople),
		mkIssue("iss-16", 16, "核对首批 6 名新员工 MacBook Pro 序列号、门禁卡与邮箱开通", protocol.IssueStatusInReview, &repoPeople),
		mkIssue("iss-18", 18, "11 月研发与产品中心差旅报销单据抽检及供应商对账", protocol.IssueStatusInReview, &repoPeople),
		mkIssue("iss-19", 19, "员工请假与调休审批流支持跨自然月自动折算年假余额", protocol.IssueStatusInReview, &repoPeople),
		mkIssue("iss-20", 20, "修复 WebSocket 心跳断线重连时重复订阅问题", protocol.IssueStatusDone, &repoWeb),
		mkIssue("iss-21", 21, "发布 2026 年度绩效互评 (360) 问卷模板", protocol.IssueStatusDone, &repoPeople),
		mkIssue("iss-22", 22, "四楼东侧研发工区人体工学椅与升降桌采购验收", protocol.IssueStatusDone, &repoInfra),
		mkIssue("iss-31", 31, "补齐 OAuth2 PKCE 集成测试", protocol.IssueStatusTodo, &repoGateway),
		mkIssue("iss-32", 32, "梳理工作台深色模式焦点环对比度", protocol.IssueStatusTodo, &repoWeb),
		mkIssue("iss-33", 33, "压测 Outbox 队列批量投递吞吐", protocol.IssueStatusInProgress, &repoGateway),
		mkIssue("iss-34", 34, "更新发布流水线多架构镜像缓存", protocol.IssueStatusInProgress, &repoInfra),
		mkIssue("iss-35", 35, "整理 Q4 架构收敛文档", protocol.IssueStatusTodo, &repoVV),
		mkIssue("iss-36", 36, "优化移动端长列表滚动帧率", protocol.IssueStatusInProgress, &repoWeb),
	}

	repoHealth := []protocol.RepoHealth{
		{Repo: "console-web", Status: protocol.RepoHealthStatusAtRisk, Reasons: []protocol.RepoHealthReason{protocol.RepoHealthReasonBlockedIssues}},
		{Repo: "core-gateway", Status: protocol.RepoHealthStatusAtRisk, Reasons: []protocol.RepoHealthReason{protocol.RepoHealthReasonOverdueIssues}},
		{Repo: "infra-deploy", Status: protocol.RepoHealthStatusOnTrack, LastCommitAt: &justNowMs},
		{Repo: "people-handbook", Status: protocol.RepoHealthStatusOnTrack, LastCommitAt: &justNowMs},
		{Repo: "vibevalley", Status: protocol.RepoHealthStatusOnTrack, LastCommitAt: &recentMs},
	}

	bundle := protocol.SliceBundle{
		Seq: 1,
		Board: protocol.BoardSlice{
			Seq:    1,
			Issues: issues,
			BoardSummary: protocol.BoardSummary{
				LaneCounts: protocol.BoardLaneCounts{
					Todo:       3,
					InProgress: 3,
					InReview:   4,
					Done:       6,
				},
				MaxRunning: 6,
			},
			RepoHealth: repoHealth,
		},
		Sessions: protocol.SessionsSlice{
			Seq:      1,
			Sessions: []protocol.SessionView{},
		},
		Collab: protocol.CollabSlice{
			Seq: 1,
			ChannelSummary: protocol.ChannelSummary{
				UnreadTotal: 2,
			},
		},
		Inbox: protocol.InboxSlice{
			Seq:  1,
			Call: protocol.CallStateIdle,
		},
	}

	stub := &stubInProc{bundle: bundle}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := NewShell(b, platform.NewHost(), dark)
	b.SetOnWakeSlice(sh.Store.SyncSignalsFromBridge)
	sh.OpeningVisible = false
	wb := NewWorkbench()
	wb.Bind(sh)
	return wb, sh, stub
}

func TestDashboardViewTabsAndIssueJump(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	sh.Navigate("/dashboard")

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Refresh morning digest -> invokes issue.digest.get RPC.
	if err := tester.Click("Refresh Digest"); err != nil {
		t.Fatalf("click Refresh Digest: %v", err)
	}
	tester.Frame()
	if !slices.Contains(stub.CallOps(), "issue.digest.get") {
		t.Fatalf("expected issue.digest.get RPC call, got %v", stub.CallOps())
	}

	// Switch to Retro tab and change window to 14d.
	if err := tester.Click("Retro"); err != nil {
		t.Fatalf("click Retro tab: %v", err)
	}
	tester.Frame()
	st := wb.Dashboard
	if st.Tab() != "retro" {
		t.Fatalf("expected tab=retro, got %q", st.Tab())
	}
	if err := tester.Click("Retro 14d"); err != nil {
		t.Fatalf("click Retro 14d: %v", err)
	}
	tester.Frame()
	if st.RetroWindow() != protocol.RetroWindowDays14 {
		t.Fatalf("expected retroWindow=14d, got %q", st.RetroWindow())
	}

	// Standalone Runs tab is removed; sessions are viewed in their host context.
	if _, ok := tester.Find("Runs"); ok {
		t.Fatalf("expected redundant Runs tab removed from Dashboard")
	}

	// Return to Overview and click attention row -> navigates straight to issue #5 on /board.
	if err := tester.Click("Overview"); err != nil {
		t.Fatalf("click Overview tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("Attention #5 实现 Refresh Token 并发防重放锁与 Redis 降级限流"); err != nil {
		t.Fatalf("click attention issue #5: %v", err)
	}
	tester.Frame()
	if sh.CurrentRoute() != state.RouteBoard || wb.Board.SelectedIssue() != "iss-5" {
		t.Fatalf("expected jump to /board iss-5, got route=%s selected=%q", sh.CurrentRoute(), wb.Board.SelectedIssue())
	}
}

func TestRuntimesViewSelectionToggleAndEnvAdd(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	seedSetupRuntimes(t, wb, stub)
	sh.Navigate("/runtimes")

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	st := wb.Runtimes
	if st.SelectedID() != "claude" {
		t.Fatalf("expected initial selectedID=claude, got %q", st.SelectedID())
	}

	// Select Codex in the left sidebar.
	if err := tester.Click("Runtime Codex"); err != nil {
		t.Fatalf("click Runtime Codex: %v", err)
	}
	tester.Frame()
	if st.SelectedID() != "codex" {
		t.Fatalf("expected selectedID=codex, got %q", st.SelectedID())
	}

	// Toggle Codex enabled -> fires runtime.setting.update RPC.
	if err := tester.Click("Toggle Runtime codex"); err != nil {
		t.Fatalf("click Toggle Runtime codex: %v", err)
	}
	tester.Frame()
	if !slices.Contains(stub.CallOps(), "runtime.setting.update") {
		t.Fatalf("expected runtime.setting.update RPC, got %v", stub.CallOps())
	}

	// Add an environment variable to Codex.
	st.EnvKeyInput.Set("OPENAI_BASE_URL")
	st.EnvValInput.Set("https://api.example.com/v1")
	tester.Frame()
	if err := tester.Click("Add Env Var"); err != nil {
		t.Fatalf("click Add Env Var: %v", err)
	}
	tester.Frame()

	foundEnv := false
	for _, rt := range st.Runtimes() {
		if rt.Id == "codex" && rt.Settings.Env["OPENAI_BASE_URL"] == "https://api.example.com/v1" {
			foundEnv = true
		}
	}
	if !foundEnv {
		t.Fatalf("expected OPENAI_BASE_URL env var persisted on codex")
	}

	// Toggle right inspector panel and save an MCP server via runtime.mcpServer.save.
	if err := tester.Click("环境详情面板"); err != nil {
		t.Fatalf("click inspector toggle: %v", err)
	}
	tester.Frame()
	if !st.InspectorOpen() {
		t.Fatalf("expected inspectorOpen=true")
	}
	st.MCPNameInput.Set("github")
	st.MCPCmdInput.Set("npx -y @modelcontextprotocol/server-github")
	tester.Frame()
	if err := tester.Click("保存 MCP 服务器"); err != nil {
		t.Fatalf("click Save MCP Server: %v", err)
	}
	tester.Frame()
	if !slices.Contains(stub.CallOps(), protocol.OpRuntimeMcpServerSave.Op()) {
		t.Fatalf("expected runtime.mcpServer.save RPC, got %v", stub.CallOps())
	}
}

func TestAgentsMediaDevToolsRPCWiring(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	stub.bundle.Board.Issues[0].Owner = &protocol.ActorRef{Kind: protocol.ActorRefKindBot, Id: "worker-claude"}
	if err := sh.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpAgentList.Op():
			return setupReply(t, []protocol.Agent{
				{Id: "worker-claude", Code: "W-01", PersonaMode: protocol.PersonaModeAppend, Name: "Claude Worker", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Runtime: "claude", Enabled: true},
			})
		case protocol.OpRuntimeList.Op():
			return setupReply(t, testSetupRuntimes())
		case protocol.OpProviderGet.Op():
			raw, _ := json.Marshal(protocol.ProviderStatus{Chat: protocol.ReadinessReady(), Revision: 1, Speech: &protocol.ProviderBinding{Provider: "local", Model: "test"}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.OpSessionOpenWorkspace.Op():
			raw, _ := json.Marshal(protocol.SessionWorkspace{
				Id: "sess-worker-1",
				Session: protocol.Session{
					Id:         "sess-worker-1",
					Controller: protocol.SessionControllerUser,
					Policy:     protocol.ExecutionPolicySandboxDir(),
					Phase:      protocol.NewPhaseResting(),
				},
				PermissionMode: protocol.SessionPermissionModeAsk,
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.OpSessionApprovalList.Op():
			raw, _ := json.Marshal([]protocol.SessionApproval{{
				Id:         "sess-worker-1",
				TaskId:     "task-real-42",
				ToolCallId: "call-real-99",
				ToolName:   "shell.exec",
			}})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()

	// 1. Agents detail panel RPCs: runtime.refresh, session.openWorkspace, session.stop, session.approval.resolve, session.eval.create
	sh.Navigate("/agents")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("Select Agent worker-claude"); err != nil {
		t.Fatalf("select worker-claude: %v", err)
	}
	tester.Frame()
	for _, btn := range []string{"刷新环境", "开启工作区会话", "停止会话", "批准待审操作", "新建评测", "推进至待验收"} {
		if err := tester.Click(btn); err != nil {
			t.Fatalf("agents click %q: %v", btn, err)
		}
		tester.Frame()
	}
	ops := stub.CallOps()
	for _, want := range []string{
		protocol.OpRuntimeRefresh.Op(),
		protocol.OpSessionOpenWorkspace.Op(),
		protocol.OpSessionStop.Op(),
		protocol.OpSessionApprovalResolve.Op(),
		protocol.OpSessionEvalCreate.Op(),
		protocol.OpIssueStatusUpdate.Op(),
	} {
		if !slices.Contains(ops, want) {
			t.Fatalf("agents missing RPC %q in %v", want, ops)
		}
	}

	// 2. Media view RPCs: voice.moss.verify, media.image.create, media.speech.create, library.item.add
	sh.Navigate(string(state.RouteMedia))
	sh.Bump()
	tester.Frame()
	clickMedia := func(btn string) {
		t.Helper()
		if err := tester.Click(btn); err != nil {
			t.Fatalf("media click %q: %v", btn, err)
		}
		tester.Advance(250 * time.Millisecond)
		tester.Frame()
	}
	clickMedia("新建素材")
	if _, ok := tester.Find("校验语音"); ok {
		t.Fatal("voice verification in image form")
	}
	clickMedia("media-prompt")
	tester.Type("Evening in the valley")
	clickMedia("media-submit")
	clickMedia("media-task-type")
	clickMedia("合成语音")
	clickMedia("校验语音")
	clickMedia("media-voice")
	tester.Type("test-voice")
	clickMedia("media-submit")
	clickMedia("media-task-type")
	clickMedia("导入已有素材")
	clickMedia("media-input-path")
	tester.Type("/tmp/test.png")
	clickMedia("media-submit")
	ops = stub.CallOps()
	for _, want := range []string{
		protocol.OpVoiceMossVerify.Op(),
		protocol.OpMediaImageCreate.Op(),
		protocol.OpMediaSpeechCreate.Op(),
		protocol.OpLibraryItemAdd.Op(),
	} {
		if !slices.Contains(ops, want) {
			t.Fatalf("media missing RPC %q in %v", want, ops)
		}
	}

	// 3. DevTools RPC Diagnostics tab: debug.snapshot, debug.bundle.export, agent.validate, attachment.create, attachment.file, media.input.create
	sh.Navigate(string(state.RouteDev))
	sh.Bump()
	tester.Frame()
	if err := tester.Click("RPC Diagnostics"); err != nil {
		t.Fatalf("devtools click RPC Diagnostics: %v", err)
	}
	tester.Frame()
	for _, btn := range []string{"Debug Snapshot", "Export Bundle", "Validate Agents", "Upload Attachment", "Read Attachment File", "Create Media Input"} {
		if err := tester.Click(btn); err != nil {
			t.Fatalf("devtools click %q: %v", btn, err)
		}
		tester.Frame()
	}
	ops = stub.CallOps()
	for _, want := range []string{
		protocol.OpDebugSnapshot.Op(),
		protocol.OpDebugBundleExport.Op(),
		protocol.OpAgentValidate.Op(),
		protocol.OpAttachmentCreate.Op(),
		"attachment.file",
		protocol.OpMediaInputCreate.Op(),
	} {
		if !slices.Contains(ops, want) {
			t.Fatalf("devtools missing RPC %q in %v", want, ops)
		}
	}
	_ = wb
}

func TestAgentsViewFilterToggleAndTemplateExpand(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpAgentList.Op():
			return setupReply(t, []protocol.Agent{
				{Id: "worker-claude", Code: "W-01", PersonaMode: protocol.PersonaModeAppend, Name: "Claude Worker", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Runtime: "claude", Enabled: true},
				{Id: "worker-aider", Code: "W-02", PersonaMode: protocol.PersonaModeAppend, Name: "Aider Worker", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Runtime: "aider", Enabled: true},
			})
		case protocol.OpRuntimeList.Op():
			return setupReply(t, testSetupRuntimes())
		case protocol.OpAgentUpdate.Op():
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}
	sh.Navigate("/agents")

	tester := myui.NewTester(sh.View, 1440, 1080)
	defer tester.Close()
	tester.Frame()

	st := wb.Agents

	// Toggle worker-claude enabled -> fires agent.update RPC.
	if err := tester.Click("Toggle Agent worker-claude"); err != nil {
		t.Fatalf("click Toggle Agent worker-claude: %v", err)
	}
	tester.Frame()
	if !slices.Contains(stub.CallOps(), "agent.update") {
		t.Fatalf("expected agent.update RPC, got %v", stub.CallOps())
	}

	// Search narrows to matching bot.
	st.Search.Set("Aider")
	sh.Bump()
	tester.Frame()
	if _, ok := tester.Find("Select Agent worker-aider"); !ok {
		t.Fatalf("expected search to show worker-aider")
	}

	// Clear search and expand Unavailable Runtimes.
	st.Search.Set("")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("Toggle Unavailable Runtimes"); err != nil {
		t.Fatalf("click Toggle Unavailable Runtimes: %v", err)
	}
	tester.Frame()
	if !st.ShowUnavailable() {
		t.Fatalf("expected showUnavailable=true")
	}
}

func TestRenderDashboardRuntimesAgentsShots1440x900(t *testing.T) {
	outDir := os.Getenv("VV_ACCEPT_SHOTS_DIR")
	wb, sh, _ := newDashboardFixtureWorkbench(t, false)
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()

	pages := []struct {
		route state.RouteID
		name  string
	}{
		{state.RouteID("/dashboard"), "dashboard.png"},
		{state.RouteID("/runtimes"), "runtimes.png"},
		{state.RouteID("/agents"), "agents.png"},
	}

	for _, pg := range pages {
		sh.Navigate(string(pg.route))
		sh.Bump()
		tester.Frame()
		img := tester.Image()
		if img == nil || img.Bounds().Dx() != 1440 || img.Bounds().Dy() != 900 {
			t.Fatalf("route %s rendered invalid bounds: %v", pg.route, img)
		}
		if outDir != "" {
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", outDir, err)
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				t.Fatalf("encode %s: %v", pg.name, err)
			}
			if err := os.WriteFile(filepath.Join(outDir, pg.name), buf.Bytes(), 0o644); err != nil {
				t.Fatalf("write %s: %v", pg.name, err)
			}
		}
	}

	// Also verify Dark mode renders cleanly for all 3 routes without panic.
	sh.SetTheme("dark")
	for _, pg := range pages {
		sh.Navigate(string(pg.route))
		sh.Bump()
		tester.Frame()
		if tester.Image() == nil {
			t.Fatalf("dark route %s produced nil image", pg.route)
		}
		if outDir != "" {
			var buf bytes.Buffer
			if err := png.Encode(&buf, tester.Image()); err == nil {
				_ = os.WriteFile(filepath.Join(outDir, "dark-"+pg.name), buf.Bytes(), 0o644)
			}
		}
	}
	_ = wb
}
