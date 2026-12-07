package compat_test

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/views"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func countDistinctColors(img image.Image) int {
	b := img.Bounds()
	seen := make(map[uint32]struct{}, 256)
	stepX := 1
	stepY := 1
	if b.Dx() > 400 {
		stepX = 2
	}
	if b.Dy() > 400 {
		stepY = 2
	}
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, a := img.At(x, y).RGBA()
			key := (r>>8)<<24 | (g>>8)<<16 | (bl>>8)<<8 | (a >> 8)
			seen[key] = struct{}{}
		}
	}
	return len(seen)
}

func assertValidNonBlankPNG(t *testing.T, name string, raw []byte, minW, minH int) (int, int, int) {
	t.Helper()
	if len(raw) < 100 {
		t.Fatalf("%s: PNG too small (%d bytes)", name, len(raw))
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%s: invalid PNG: %v", name, err)
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w < minW || h < minH {
		t.Fatalf("%s: dimensions %dx%d smaller than minimum %dx%d", name, w, h, minW, minH)
	}
	colors := countDistinctColors(img)
	if colors < 6 {
		t.Fatalf("%s: image appears blank/flat (only %d distinct colors)", name, colors)
	}
	return w, h, colors
}

func buildRichVibeValleySliceBundle() protocol.SliceBundle {
	const baseTs int64 = 1765065600000
	sinceWorking := int64(1700000024000)
	sinceAsking := int64(1700000046000)

	// Realistic Chinese issues matching VibeValley Papertrails workbench
	iss4 := protocol.NewIssue("iss-4", 4, "网关 OAuth2 PKCE 令牌轮换与多租户限流改造", baseTs)
	iss4.Priority = protocol.PriorityHigh
	iss4.Status = protocol.IssueStatusInProgress
	iss4.Repo = protocol.Ptr("core-gateway")
	iss4.AssignedAgent = protocol.Ptr("W-01 沈括 · 后端架构")
	iss4.Tags = []string{"Backend", "Gateway", "Security"}
	iss4.Acceptance = &protocol.AcceptanceProgress{Passed: 1, Failed: 0, Pending: 2, Total: 3}
	iss4.Stage = protocol.IssueStage{State: protocol.IssueStageKindWorking, Since: &sinceWorking}

	iss5 := protocol.NewIssue("iss-5", 5, "实现 Refresh Token 并发防重放锁与 Redis 降级限流", baseTs+1000)
	iss5.Priority = protocol.PriorityUrgent
	iss5.Status = protocol.IssueStatusInReview
	iss5.Repo = protocol.Ptr("core-gateway")
	iss5.AssignedAgent = protocol.Ptr("W-01 沈括 · 后端架构")
	iss5.Tags = []string{"Rust", "OAuth2", "P0"}
	iss5.Stage = protocol.IssueStage{State: protocol.IssueStageKindAsking, Since: &sinceAsking}

	iss7 := protocol.NewIssue("iss-7", 7, "排查晚高峰 Webhook 投递队列偶发积压与死信重放死锁", baseTs+2000)
	iss7.Priority = protocol.PriorityUrgent
	iss7.Status = protocol.IssueStatusInProgress
	iss7.Repo = protocol.Ptr("core-gateway")
	iss7.AssignedAgent = protocol.Ptr("W-01 沈括 · 后端架构")
	iss7.Tags = []string{"Outbox", "Latency", "P0"}

	iss9 := protocol.NewIssue("iss-9", 9, "审计日志表按月分区归档并压缩 90 天前冷数据至对象存储", baseTs+3000)
	iss9.Priority = protocol.PriorityMedium
	iss9.Status = protocol.IssueStatusBacklog
	iss9.Repo = protocol.Ptr("core-gateway")
	iss9.Tags = []string{"Postgres", "Archive"}

	iss10 := protocol.NewIssue("iss-10", 10, "导出月度考勤与加班汇总 CSV 时兼容 Excel 与 WPS UTF-8 BOM", baseTs+4000)
	iss10.Priority = protocol.PriorityMedium
	iss10.Status = protocol.IssueStatusBacklog
	iss10.Repo = protocol.Ptr("console-web")
	iss10.Tags = []string{"HR", "Console", "Export"}

	iss13 := protocol.NewIssue("iss-13", 13, "控制台接入 429 退避重试提示与会话续期弹窗", baseTs+5000)
	iss13.Priority = protocol.PriorityHigh
	iss13.Status = protocol.IssueStatusInProgress
	iss13.Repo = protocol.Ptr("console-web")
	iss13.AssignedAgent = protocol.Ptr("W-02 林徽 · 前端研发")
	iss13.Tags = []string{"Frontend", "Auth", "UX"}
	iss13.BlockedBy = []protocol.IssueId{"iss-5"}

	iss14 := protocol.NewIssue("iss-14", 14, "2026 Q4 秋招收尾与 12 月首批新员工集中入职统筹", baseTs+6000)
	iss14.Priority = protocol.PriorityHigh
	iss14.Status = protocol.IssueStatusInProgress
	iss14.Repo = protocol.Ptr("people-handbook")
	iss14.AssignedAgent = protocol.Ptr("W-04 苏晴 · 招聘与入职")
	iss14.Tags = []string{"HR", "Recruiting", "Onboarding"}
	iss14.Acceptance = &protocol.AcceptanceProgress{Passed: 1, Failed: 0, Pending: 2, Total: 3}

	iss16 := protocol.NewIssue("iss-16", 16, "核对首批 6 名新员工 MacBook Pro 序列号、门禁卡与邮箱开通", baseTs+7000)
	iss16.Priority = protocol.PriorityMedium
	iss16.Status = protocol.IssueStatusInReview
	iss16.Repo = protocol.Ptr("people-handbook")
	iss16.AssignedAgent = protocol.Ptr("W-05 顾言 · 行政与薪酬")
	iss16.Tags = []string{"IT", "Admin", "Onboarding"}

	cwdGateway := "/workspace/core-gateway"
	cwdConsole := "/workspace/console-web"
	iss4Ref := protocol.IssueId("iss-4")
	iss13Ref := protocol.IssueId("iss-13")
	unreadOne := int64(1)
	wavFmt := protocol.MediaAudioFormatWav

	return protocol.SliceBundle{
		Seq: 42,
		Board: protocol.BoardSlice{
			Seq:          42,
			Issues:       []protocol.Issue{iss4, iss5, iss7, iss9, iss10, iss13, iss14, iss16},
			BoardSummary: protocol.BoardSummary{RunningSlots: 2, MaxRunning: 4},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 42,
			Sessions: []protocol.SessionView{
				{
					Id:        "sess-gateway-1",
					Name:      "沈括 · 后端架构",
					Runtime:   "claude",
					Issue:     &iss4Ref,
					Cwd:       &cwdGateway,
					Runs:      4,
					Brief:     "核心网关 OAuth2 PKCE 与租户级 KeyLock 压测验证 #4",
					Phase:     protocol.PhaseView{Tag: protocol.PhaseKindWorking},
					PhaseText: "正在修改 refresh_lock.rs",
				},
				{
					Id:        "sess-console-2",
					Name:      "林徽 · 前端研发",
					Runtime:   "codex",
					Issue:     &iss13Ref,
					Cwd:       &cwdConsole,
					Runs:      2,
					Brief:     "联调控制台 429 退避横幅与会话续期弹窗 #13",
					Phase:     protocol.PhaseView{Tag: protocol.PhaseKindResting},
					PhaseText: "等待 #5 合并后联调",
				},
			},
			Machines: []protocol.Machine{
				{Id: "mac-local", Name: "MacBook Pro (本机)", Here: true, Online: true},
			},
		},
		Collab: protocol.CollabSlice{
			Seq: 42,
			Chat: &protocol.Chat{
				Channels: []protocol.Channel{
					{
						Id:          "ch-general",
						Type:        protocol.ChannelTypeChannel,
						Name:        protocol.Ptr("general"),
						Title:       "general",
						Description: "跨团队公告与周会纪要",
						At:          baseTs,
					},
					{
						Id:          "ch-backend-arch",
						Type:        protocol.ChannelTypeChannel,
						Default:     true,
						Name:        protocol.Ptr("backend-arch"),
						Title:       "backend-arch",
						Description: "网关 OAuth2 PKCE、PostgreSQL 连接池、Outbox 性能与上线评审 · 默认仓库 core-gateway",
						Repo:        protocol.Ptr("core-gateway"),
						Last:        &protocol.ChannelLast{Name: "你", Text: "做了「本周版本封板与行政采购周会纪要」", At: baseTs + 120000},
						At:          baseTs + 120000,
					},
					{
						Id:          "ch-product-console",
						Type:        protocol.ChannelTypeChannel,
						Name:        protocol.Ptr("product-console"),
						Title:       "product-console",
						Description: "控制台审批台视觉标注与交互走查",
						Unread:      &unreadOne,
						Last:        &protocol.ChannelLast{Name: "全能主助手", Text: "我还没有 DeepSeek 的钥匙...", At: baseTs + 180000},
						At:          baseTs + 180000,
					},
					{
						Id:          "ch-people-onboarding",
						Type:        protocol.ChannelTypeChannel,
						Name:        protocol.Ptr("people-onboarding"),
						Title:       "people-onboarding",
						Description: "Q4 秋招收尾与 12 月首批新员工入职协同",
						Last:        &protocol.ChannelLast{Name: "苏晴", Text: "首批 6 位新人笔记本序列号已核对", At: baseTs + 240000},
						At:          baseTs + 240000,
					},
				},
				UserMentions: []protocol.UserMention{
					{
						Channel: "ch-backend-arch",
						Address: "#backend-arch",
						Message: protocol.ChatMessage{
							Id:      "msg-1",
							Number:  1,
							Channel: "ch-backend-arch",
							Name:    "你",
							Text:    "昨晚压测数据已同步至监控面板：\n- `core-gateway` 1,500 QPS 稳态 P99 耗时 **6.4 ms**（下降 3.1 ms）\n- 空闲连接回收延迟降至 **1.8 ms**\n- WebSocket 重连偏移校验 `lastSeq` 压测零丢失",
							At:      baseTs + 10000,
							Reactions: []protocol.Reaction{
								{Emoji: "👀", By: []string{"user"}},
								{Emoji: "🚀", By: []string{"shenkuo"}},
							},
						},
					},
					{
						Channel: "ch-backend-arch",
						Address: "#backend-arch",
						Message: protocol.ChatMessage{
							Id:      "msg-2",
							Number:  2,
							Channel: "ch-backend-arch",
							Name:    "你",
							Pinned:  protocol.Ptr(baseTs + 45000),
							Text:    "```rust\nlet _guard = RefreshLock::acquire(&tenant_id);\n// Coalesce concurrent token rotation within KeyLock<TenantId>\nlet next = oauth.rotate_once(refresh_token).await?;\n```\n并发刷新冲突率已归零，请林徽同步联调控制台 #13 的 429 退避重试横幅。",
							At:      baseTs + 45000,
							Reactions: []protocol.Reaction{
								{Emoji: "📌", By: []string{"user"}},
								{Emoji: "👀", By: []string{"linhui"}},
							},
						},
					},
					{
						Channel: "ch-backend-arch",
						Address: "#backend-arch",
						Message: protocol.ChatMessage{
							Id:      "msg-3",
							Number:  3,
							Channel: "ch-backend-arch",
							Name:    "你",
							Text:    "做了「本周版本封板与行政采购周会纪要」",
							At:      baseTs + 90000,
							Note: &protocol.NoteCard{
								ID:       "note-weekly-1",
								Title:    "本周版本封板与行政采购周会纪要",
								NoteType: protocol.NoteTypeDoc,
								Version:  1,
							},
							Reactions: []protocol.Reaction{
								{Emoji: "👀", By: []string{"user"}},
							},
						},
					},
				},
			},
			ChannelSummary: protocol.ChannelSummary{
				UnreadTotal: 1,
				UnreadUnder: map[string]int64{"ch-product-console": 1},
			},
		},
		Inbox: protocol.InboxSlice{
			Seq: 42,
			Items: []protocol.InboxItem{
				{
					Id:   "inbox-1",
					Kind: protocol.InboxKindAsk,
					Who:  "W-01 沈括 · 后端架构",
					Text: "#5 Refresh Token 并发防重放锁已提交 PR，请确认 Redis 降级阈值是否设为 150ms",
					At:   baseTs + 100000,
				},
				{
					Id:   "inbox-2",
					Kind: protocol.InboxKindReview,
					Who:  "W-04 苏晴 · 招聘与入职",
					Text: "#14 首批 6 位新员工入职设备清单已更新至协同台账，请审批门禁与邮箱开通单",
					At:   baseTs + 200000,
				},
			},
		},
		Ops: protocol.OpsSlice{
			Seq: 42,
			Media: protocol.Ptr([]protocol.MediaJob{
				protocol.NewMediaJobImage(protocol.MediaImageJob{
					Kind:       protocol.MediaImageJobKindImage,
					Id:         "mjob-1",
					Prompt:     "江南水乡白墙黛瓦像素小院 · 清晨薄雾与石桥锦鲤",
					Model:      "gpt-image-1",
					Connection: "openai",
					Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindUser},
					Phase:      protocol.MediaPhaseReady,
					PhaseText:  "已生成 1536×1024",
				}),
				protocol.NewMediaJobAudio(protocol.MediaAudioJob{
					Kind:       protocol.MediaAudioJobKindTranscription,
					Id:         "mjob-2",
					Prompt:     "跨部门周会实录：core-gateway 压测复盘转写",
					Model:      "whisper-v3",
					Connection: "openai",
					Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindOrchestrator},
					Phase:      protocol.MediaPhaseGenerating,
					PhaseText:  "正在分段转写 68%",
					Format:     &wavFmt,
				}),
				protocol.NewMediaJobSpeech(protocol.MediaSpeechJob{
					Kind:       protocol.MediaSpeechJobKindSpeech,
					Id:         "mjob-3",
					Prompt:     "Q4 新员工首周入职欢迎语音播报",
					Model:      "tts-1-hd",
					Connection: "openai",
					Voice:      "alloy",
					Format:     protocol.MediaAudioFormatMp3,
					Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindUser},
					Phase:      protocol.MediaPhaseReady,
					PhaseText:  "合成完成",
				}),
				protocol.NewMediaJobUnderstanding(protocol.MediaUnderstandingJob{
					Kind:       protocol.MediaUnderstandingJobKindUnderstanding,
					Id:         "mjob-4",
					Prompt:     "分析控制台审批台视觉走查录屏与交互标注",
					Model:      "gemini-2.5-pro",
					Connection: "gemini",
					Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindOrchestrator},
					Phase:      protocol.MediaUnderstandingPhaseUploading,
					PhaseText:  "上传关键帧中",
					Cleanup:    protocol.MediaCleanupPending,
				}),
			}),
			MediaSummary: protocol.MediaSummary{ActiveCount: 2, ActiveIds: []string{"mjob-2", "mjob-4"}},
		},
		Farm: protocol.FarmFrame{
			Seq: 42,
			View: protocol.FarmView{
				Level: protocol.FarmLevel{Level: 6, Xp: 23, Need: 60},
			},
			Progress: &protocol.Progress{
				Coins:  240,
				Streak: 7,
			},
		},
	}
}

func TestCompatVisualAcceptanceWorkbenchRoutesAndDynamicIsland(t *testing.T) {
	outDir := os.Getenv("VV_ACCEPT_SHOTS_DIR")
	if outDir == "" {
		outDir = t.TempDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir shots dir: %v", err)
	}

	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	b.ApplyBundle(protocol.SliceMaskAll, buildRichVibeValleySliceBundle())

	host := platform.NewHost()
	// Default Papertrails Warm Light (dark = false) matching VibeValley desktop!
	sh := shell.NewShell(b, host, false)
	sh.OpeningVisible = false
	sh.Locale = protocol.LocaleZh
	clock := int64(12000)
	sh.DioramaClockMS = &clock

	wb := views.NewWorkbench()
	wb.Bind(sh)

	tester := myui.NewTester(sh.View, 1280, 760)

	routes := []struct {
		file  string
		route shell.RouteID
	}{
		{"board.png", shell.RouteBoard},
		{"sessions.png", shell.RouteSessions},
		{"channels.png", shell.RouteChannels},
		{"inbox.png", shell.RouteInbox},
		{"notes.png", shell.RouteNotes},
		{"media.png", shell.RouteMedia},
		{"farm.png", shell.RouteFarm},
		{"settings.png", shell.RouteSettings},
		{"devtools.png", shell.RouteDevTools},
	}

	for _, tc := range routes {
		sh.Navigate(string(tc.route))
		tester.Frame()
		img := tester.Image()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatalf("encode %s: %v", tc.file, err)
		}
		w, h, colors := assertValidNonBlankPNG(t, tc.file, buf.Bytes(), 1280, 760)
		dst := filepath.Join(outDir, tc.file)
		if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
		t.Logf("SHOT %s: %dx%d (%d bytes, %d distinct colors)", tc.file, w, h, buf.Len(), colors)
	}

	// Active Dynamic Island Snapshot populated with live working & waiting rows (avatars, waveforms, alert ripple dots)
	islandDir := filepath.Join(outDir, "island")
	glance := platform.BuildGlanceFromSlices(b.Board(), b.Sessions(), b.Inbox(), false, sh.Island.Settings(), false)
	if len(glance.Rows) < 2 || glance.Working < 1 || glance.Waiting < 1 {
		t.Fatalf("expected active Dynamic Island with >=2 working+waiting rows, got rows=%d working=%d waiting=%d",
			len(glance.Rows), glance.Working, glance.Waiting)
	}
	// Enrich agent codes, strip badge & activity details matching live Swift VibeValleyIsland
	glance.Strip.Waiting = "1 项等你确认"
	for i := range glance.Rows {
		switch glance.Rows[i].Number {
		case 5:
			glance.Rows[i].AgentName = protocol.Ptr("祖冲之")
			glance.Rows[i].AgentCode = protocol.Ptr("W-02")
			glance.Rows[i].ActivityKind = protocol.HostIslandActivityKindAsking
			glance.Rows[i].ActivityDetail = "等待确认策略"
		case 4:
			glance.Rows[i].AgentName = protocol.Ptr("沈括")
			glance.Rows[i].AgentCode = protocol.Ptr("W-01")
			glance.Rows[i].ActivityKind = protocol.HostIslandActivityKindEditing
			glance.Rows[i].ActivityDetail = "编辑 refresh_lock.go"
		}
	}
	if err := platform.SnapshotIsland(glance, islandDir); err != nil {
		t.Fatalf("platform.SnapshotIsland: %v", err)
	}
	for _, fn := range []string{"closed.png", "open.png"} {
		raw, err := os.ReadFile(filepath.Join(islandDir, fn))
		if err != nil {
			t.Fatalf("read island/%s: %v", fn, err)
		}
		w, h, colors := assertValidNonBlankPNG(t, "island/"+fn, raw, 120, 24)
		t.Logf("SHOT island/%s: %dx%d (%d bytes, %d distinct colors)", fn, w, h, len(raw), colors)
	}
	framesRaw, err := os.ReadFile(filepath.Join(islandDir, "frames.txt"))
	if err != nil || len(bytes.TrimSpace(framesRaw)) == 0 {
		t.Fatalf("island/frames.txt missing or empty: err=%v", err)
	}
	t.Logf("SHOT island/frames.txt: %d bytes\n%s", len(framesRaw), string(framesRaw))
}
