package compat_test

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/platform/island"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/views"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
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
	const baseTs int64 = 1765065600000 // 2025-12-07 00:00:00 UTC
	day := func(d int64) *protocol.JsNumber {
		ts := protocol.JsNumber(baseTs + (d-7)*86400000)
		return &ts
	}
	sinceWorking := int64(1700000024000)

	// Backlog (6 issues matching /tmp/vv-vdp-baseline/issues-board-light.png)
	iss1 := protocol.NewIssue("iss-1", 1, "快速上手：挂仓库、建任务、派给编码角色", baseTs)
	iss1.Status = protocol.IssueStatusBacklog
	iss1.Acceptance = &protocol.AcceptanceProgress{Total: 3, Pending: 3}

	iss2 := protocol.NewIssue("iss-2", 2, "在频道里和主助手一起拆任务与跟进度", baseTs+100)
	iss2.Status = protocol.IssueStatusBacklog
	iss2.Acceptance = &protocol.AcceptanceProgress{Total: 2, Pending: 2}

	iss9 := protocol.NewIssue("iss-9", 9, "审计日志表按月分区归档并压缩 90 天前冷数据至对象存储", baseTs+200)
	iss9.Priority = protocol.PriorityMedium
	iss9.Status = protocol.IssueStatusBacklog
	iss9.Repo = protocol.Ptr("core-gateway")
	iss9.AssignedAgent = protocol.Ptr("W-01 沈括")
	iss9.Tags = []string{"Postgres", "Archive"}
	iss9.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss9.DueAt = day(14)

	iss10 := protocol.NewIssue("iss-10", 10, "导出月度考勤与加班汇总 CSV 时兼容 Excel 与 WPS UTF-8 BOM", baseTs+300)
	iss10.Priority = protocol.PriorityMedium
	iss10.Status = protocol.IssueStatusBacklog
	iss10.Repo = protocol.Ptr("console-web")
	iss10.AssignedAgent = protocol.Ptr("W-02 林徽")
	iss10.Tags = []string{"HR", "Console", "Export"}
	iss10.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss10.DueAt = day(16)

	iss12 := protocol.NewIssue("iss-12", 12, "制定春节前后值班补贴标准与异地返岗弹性办公细则", baseTs+400)
	iss12.Priority = protocol.PriorityMedium
	iss12.Status = protocol.IssueStatusBacklog
	iss12.Repo = protocol.Ptr("people-handbook")
	iss12.AssignedAgent = protocol.Ptr("W-04 苏晴")
	iss12.Tags = []string{"HR", "Policy", "Admin"}
	iss12.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss12.DueAt = day(18)

	iss23 := protocol.NewIssue("iss-23", 23, "演练主从数据库故障自动切换 (Failover) 与只读降级开关", baseTs+500)
	iss23.Priority = protocol.PriorityMedium
	iss23.Status = protocol.IssueStatusBacklog
	iss23.Repo = protocol.Ptr("infra-deploy")
	iss23.AssignedAgent = protocol.Ptr("W-01 沈括")
	iss23.Tags = []string{"SRE", "Postgres", "DR"}
	iss23.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss23.DueAt = day(19)

	// In Progress (6 issues matching /tmp/vv-vdp-baseline/issues-board-light.png)
	iss4 := protocol.NewIssue("iss-4", 4, "网关 OAuth2 PKCE 令牌轮换与多租户限流改造", baseTs+1000)
	iss4.Priority = protocol.PriorityHigh
	iss4.Status = protocol.IssueStatusInProgress
	iss4.Repo = protocol.Ptr("core-gateway")
	iss4.AssignedAgent = protocol.Ptr("W-01 沈括 · 后端架构")
	iss4.Tags = []string{"Backend", "Gateway", "Security"}
	iss4.Acceptance = &protocol.AcceptanceProgress{Passed: 1, Pending: 2, Total: 3}
	iss4.DueAt = day(11)
	iss4.Stage = protocol.IssueStage{State: protocol.IssueStageKindWorking, Since: &sinceWorking}

	iss7 := protocol.NewIssue("iss-7", 7, "排查晚高峰 Webhook 投递队列偶发积压与死信重放死锁", baseTs+1100)
	iss7.Priority = protocol.PriorityUrgent
	iss7.Status = protocol.IssueStatusInProgress
	iss7.Repo = protocol.Ptr("core-gateway")
	iss7.AssignedAgent = protocol.Ptr("W-01 沈括 · 后端架构")
	iss7.Tags = []string{"Outbox", "Latency", "P0"}
	iss7.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss7.DueAt = day(6)

	iss8 := protocol.NewIssue("iss-8", 8, "打通 macOS 客户端 Developer ID 自动签名与公证流水线", baseTs+1200)
	iss8.Priority = protocol.PriorityHigh
	iss8.Status = protocol.IssueStatusInProgress
	iss8.Repo = protocol.Ptr("infra-deploy")
	iss8.AssignedAgent = protocol.Ptr("W-03 顾言")
	iss8.Tags = []string{"Release", "macOS", "CI/CD"}
	iss8.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss8.DueAt = day(10)

	iss13 := protocol.NewIssue("iss-13", 13, "控制台接入 429 退避重试提示与会话续期弹窗", baseTs+1300)
	iss13.Priority = protocol.PriorityHigh
	iss13.Status = protocol.IssueStatusInProgress
	iss13.Repo = protocol.Ptr("console-web")
	iss13.AssignedAgent = protocol.Ptr("W-02 林徽 · 前端研发")
	iss13.Parent = protocol.Ptr(protocol.IssueId("iss-4"))
	iss13.BlockedBy = []protocol.IssueId{"iss-5"}
	iss13.Tags = []string{"Frontend", "Auth", "UX"}
	iss13.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss13.DueAt = day(12)

	iss14 := protocol.NewIssue("iss-14", 14, "2026 Q4 秋招收尾与 12 月首批新员工集中入职统筹", baseTs+1400)
	iss14.Priority = protocol.PriorityHigh
	iss14.Status = protocol.IssueStatusInProgress
	iss14.Repo = protocol.Ptr("people-handbook")
	iss14.AssignedAgent = protocol.Ptr("W-04 苏晴 · 招聘与入职")
	iss14.Tags = []string{"HR", "Recruiting", "Onboarding"}
	iss14.Acceptance = &protocol.AcceptanceProgress{Passed: 1, Pending: 2, Total: 3}
	iss14.DueAt = day(12)
	iss14.Stage = protocol.IssueStage{State: protocol.IssueStageKindWorking, Since: &sinceWorking}

	iss17 := protocol.NewIssue("iss-17", 17, "更新首周入职导师带教计划表与保密协议电子签归档", baseTs+1500)
	iss17.Priority = protocol.PriorityHigh
	iss17.Status = protocol.IssueStatusInProgress
	iss17.Repo = protocol.Ptr("people-handbook")
	iss17.AssignedAgent = protocol.Ptr("W-04 苏晴")
	iss17.Parent = protocol.Ptr(protocol.IssueId("iss-14"))
	iss17.Tags = []string{"HR", "Mentor", "Onboarding"}
	iss17.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss17.DueAt = day(11)

	// In Review (4 issues matching /tmp/vv-vdp-baseline/issues-board-light.png)
	iss5 := protocol.NewIssue("iss-5", 5, "实现 Refresh Token 并发防重放锁与 Redis 降级限流", baseTs+2000)
	iss5.Priority = protocol.PriorityHigh
	iss5.Status = protocol.IssueStatusInReview
	iss5.Repo = protocol.Ptr("core-gateway")
	iss5.AssignedAgent = protocol.Ptr("W-01 沈括 · 后端架构")
	iss5.Parent = protocol.Ptr(protocol.IssueId("iss-4"))
	iss5.Tags = []string{"Rust", "OAuth2", "P0"}
	iss5.Acceptance = &protocol.AcceptanceProgress{Total: 2, Pending: 2}
	iss5.DueAt = day(8)

	iss16 := protocol.NewIssue("iss-16", 16, "核对首批 6 名新员工 MacBook Pro 序列号、门禁卡与邮箱开通", baseTs+2100)
	iss16.Priority = protocol.PriorityHigh
	iss16.Status = protocol.IssueStatusInReview
	iss16.Repo = protocol.Ptr("people-handbook")
	iss16.AssignedAgent = protocol.Ptr("W-05 顾言 · 行政与薪酬")
	iss16.Parent = protocol.Ptr(protocol.IssueId("iss-14"))
	iss16.Tags = []string{"IT", "Admin", "Onboarding"}
	iss16.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss16.DueAt = day(9)

	iss18 := protocol.NewIssue("iss-18", 18, "11 月研发与产品中心差旅报销单据抽检及供应商对账", baseTs+2200)
	iss18.Priority = protocol.PriorityHigh
	iss18.Status = protocol.IssueStatusInReview
	iss18.Repo = protocol.Ptr("people-handbook")
	iss18.AssignedAgent = protocol.Ptr("W-05 顾言")
	iss18.Tags = []string{"Finance", "Admin", "Audit"}
	iss18.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss18.DueAt = day(8)

	iss19 := protocol.NewIssue("iss-19", 19, "员工请假与调休审批流支持跨自然月自动折算年假余额", baseTs+2300)
	iss19.Priority = protocol.PriorityHigh
	iss19.Status = protocol.IssueStatusInReview
	iss19.Repo = protocol.Ptr("console-web")
	iss19.AssignedAgent = protocol.Ptr("W-02 林徽")
	iss19.Tags = []string{"HR", "Console", "Workflow"}
	iss19.Acceptance = &protocol.AcceptanceProgress{Total: 1, Pending: 1}
	iss19.DueAt = day(10)

	cwdGateway := "/workspace/core-gateway"
	cwdConsole := "/workspace/console-web"
	iss4Ref := protocol.IssueId("iss-4")
	iss13Ref := protocol.IssueId("iss-13")
	unreadOne := int64(1)
	wavFmt := protocol.MediaAudioFormatWav

	return protocol.SliceBundle{
		Seq: 42,
		Board: protocol.BoardSlice{
			Seq: 42,
			Issues: []protocol.Issue{
				iss1, iss2, iss9, iss10, iss12, iss23,
				iss4, iss7, iss8, iss13, iss14, iss17,
				iss5, iss16, iss18, iss19,
			},
			BoardSummary: protocol.BoardSummary{RunningSlots: 2, MaxRunning: 4},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 42,
			Sessions: []protocol.SessionView{
				{Id: "sess-claude", Name: "Claude Code", Runtime: "claude", Issue: &iss4Ref, Cwd: &cwdGateway, Runs: 4, Brief: "核心网关 OAuth2 PKCE 与租户级 KeyLock 压测验证 #4", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}, PhaseText: "就绪"},
				{Id: "sess-codex", Name: "Codex", Runtime: "codex", Issue: &iss13Ref, Cwd: &cwdConsole, Runs: 2, Brief: "联调控制台 429 退避横幅与会话续期弹窗 #13", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}, PhaseText: "就绪"},
				{Id: "sess-opencode", Name: "opencode", Runtime: "opencode", Runs: 1, Brief: "本地代码检查与单测验证", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}, PhaseText: "就绪"},
				{Id: "sess-vivian", Name: "Vivian", Runtime: "vivian", Runs: 1, Brief: "多维台账与协同文档维护", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}, PhaseText: "就绪"},
				{Id: "sess-grok", Name: "Grok", Runtime: "grok", Runs: 1, Brief: "性能压测与日志排查", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}, PhaseText: "就绪"},
				{Id: "sess-kimi", Name: "Kimi", Runtime: "kimi", Runs: 1, Brief: "长文方案评审与验收核对", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}, PhaseText: "就绪"},
				{Id: "sess-antigravity", Name: "Antigravity", Runtime: "antigravity", Runs: 1, Brief: "跨仓架构设计与自动化回归", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}, PhaseText: "就绪"},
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
						Id:          "general",
						Type:        protocol.ChannelTypeChannel,
						Name:        protocol.Ptr("general"),
						Title:       "general",
						Description: "跨团队公告与周会纪要",
						At:          baseTs,
					},
					{
						Id:           "backend-arch",
						Type:         protocol.ChannelTypeChannel,
						Default:      true,
						Name:         protocol.Ptr("backend-arch"),
						Title:        "backend-arch",
						Description:  "网关 OAuth2 PKCE、PostgreSQL 连接池、Outbox 性能与上线评审",
						Repo:         protocol.Ptr("core-gateway"),
						Orchestrator: protocol.Ptr("orchestrator"),
						Last:         &protocol.ChannelLast{Name: "你", Text: "做了「本周版本封板与行政采购周会纪要」", At: baseTs + 1560000},
						At:           baseTs + 1560000,
					},
					{
						Id:          "product-console",
						Type:        protocol.ChannelTypeChannel,
						Name:        protocol.Ptr("product-console"),
						Title:       "product-console",
						Description: "控制台审批台视觉标注与交互走查",
						Unread:      &unreadOne,
						Last:        &protocol.ChannelLast{Name: "全能主助手", Text: "我还没有可用的...", At: baseTs + 1560000},
						At:          baseTs + 1560000,
					},
					{
						Id:          "admin-finance",
						Type:        protocol.ChannelTypeChannel,
						Name:        protocol.Ptr("admin-finance"),
						Title:       "admin-finance",
						Description: "财务差旅报销与供应商对账",
						Unread:      &unreadOne,
						Last:        &protocol.ChannelLast{Name: "全能主助手", Text: "我还没有可用的...", At: baseTs + 1560000},
						At:          baseTs + 1560000,
					},
					{
						Id:          "release-oncall",
						Type:        protocol.ChannelTypeChannel,
						Name:        protocol.Ptr("release-oncall"),
						Title:       "release-oncall",
						Description: "版本封板与值班响应",
						Last:        &protocol.ChannelLast{Name: "你", Text: "Alpha 0.1.0-alpha.17 本...", At: baseTs + 1560000},
						At:          baseTs + 1560000,
					},
					{
						Id:          "people-onboarding",
						Type:        protocol.ChannelTypeChannel,
						Name:        protocol.Ptr("people-onboarding"),
						Title:       "people-onboarding",
						Description: "Q4 秋招收尾与 12 月首批新员工入职协同",
						Last:        &protocol.ChannelLast{Name: "你", Text: "后端组 沈括、前端组 林徽...", At: baseTs + 1560000},
						At:          baseTs + 1560000,
					},
				},
				UserMentions: []protocol.UserMention{
					{
						Channel: "backend-arch",
						Address: "#backend-arch",
						Message: protocol.ChatMessage{
							Id:      "msg-0",
							Number:  0,
							Channel: "backend-arch",
							Name:    "你",
							Text:    "和 #7 排查晚高峰 Webhook 投递队列... 晚高峰 Outbox 死锁排查：#6 PR #412 已合入主干。",
							At:      baseTs + 1500000,
						},
					},
					{
						Channel: "backend-arch",
						Address: "#backend-arch",
						Message: protocol.ChatMessage{
							Id:      "msg-1",
							Number:  1,
							Channel: "backend-arch",
							Name:    "你",
							Text:    "昨晚压测数据已同步至监控面板：\n- `core-gateway` 1,500 QPS 稳态 P99 耗时 **6.4 ms**（下降 3.1 ms）\n- 空闲连接回收延迟降至 **1.8 ms**\n- WebSocket 重连偏移校验 `lastSeq` 压测零丢失",
							At:      baseTs + 1560000,
						},
					},
					{
						Channel: "backend-arch",
						Address: "#backend-arch",
						Message: protocol.ChatMessage{
							Id:      "msg-2",
							Number:  2,
							Channel: "backend-arch",
							Name:    "你",
							Pinned:  protocol.Ptr(baseTs + 1560000),
							Text:    "```rust\nlet _guard = RefreshLock::acquire(&tenant_id);\n// Coalesce concurrent token rotation within KeyLock<TenantId>\nlet next = oauth.rotate_once(refresh_token).await?;\n```\n并发刷新冲突率已归零，请林徽同步联调控制台 #10 导出月度考勤与加班汇总 CSV 时兼... 的 429 退避重试横幅。",
							At:      baseTs + 1560000,
							Reactions: []protocol.Reaction{
								{Emoji: "📌", By: []string{"user"}},
							},
						},
					},
					{
						Channel: "backend-arch",
						Address: "#backend-arch",
						Message: protocol.ChatMessage{
							Id:      "msg-3",
							Number:  3,
							Channel: "backend-arch",
							Name:    "全能主助手",
							Text:    "我还没有可用的对话模型 API 密钥，想不了事。请到「设置 -> 模型商」里配置 API 密钥，填好再跟我说一遍。",
							At:      baseTs + 1560000,
						},
					},
					{
						Channel: "backend-arch",
						Address: "#backend-arch",
						Message: protocol.ChatMessage{
							Id:      "msg-4",
							Number:  4,
							Channel: "backend-arch",
							Name:    "你",
							Text:    "做了「本周版本封板与行政采购周会纪要」",
							At:      baseTs + 1560000,
							Note: &protocol.NoteCard{
								ID:       "note-weekly-1",
								Title:    "本周版本封板与行政采购周会纪要",
								NoteType: protocol.NoteTypeDoc,
								Version:  1,
							},
						},
					},
				},
			},
			ChannelSummary: protocol.ChannelSummary{
				UnreadTotal: 2,
				UnreadUnder: map[string]int64{"product-console": 1, "admin-finance": 1},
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
				Coins:  75,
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
	// Mark providers unconfigured for visual acceptance so Channels shows the readiness banner matching chat-channel-light.png.
	for i := range wb.ProviderConfigs {
		wb.ProviderConfigs[i].Configured = false
	}
	wb.Bind(sh)

	tester := myui.NewTester(sh.View, 1440, 900)

	captureShot := func(file string) {
		tester.Frame()
		img := tester.Image()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatalf("encode %s: %v", file, err)
		}
		w, h, colors := assertValidNonBlankPNG(t, file, buf.Bytes(), 1440, 900)
		dst := filepath.Join(outDir, file)
		if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
		t.Logf("SHOT %s: %dx%d (%d bytes, %d distinct colors)", file, w, h, buf.Len(), colors)
	}

	// Capture ALL 10 real Papertrails rail pages + auxiliary views at exact 1440x900 matching /tmp/vv-vdp-baseline/.
	routes := []struct {
		file  string
		route shell.RouteID
	}{
		{"dashboard.png", shell.RouteDashboard},
		{"channels.png", shell.RouteChannels},
		{"board.png", shell.RouteBoard},
		{"projects.png", shell.RouteProjects},
		{"video.png", shell.RouteVideo},
		{"notes.png", shell.RouteNotes},
		{"runtimes.png", shell.RouteRuntimes},
		{"agents.png", shell.RouteAgents},
		{"settings.png", shell.RouteSettings},
		{"sessions.png", shell.RouteSessions},
		{"inbox.png", shell.RouteInbox},
		{"media.png", shell.RouteMedia},
		{"devtools.png", shell.RouteDevTools},
	}

	for _, tc := range routes {
		sh.Navigate(string(tc.route))
		captureShot(tc.file)
	}

	// Farm: capture BOTH Light daytime warm-paper HUD (farm-day-light.png) and Night (farm.png matching /tmp/vv-vdp-baseline/farm-light.png).
	sh.Navigate(string(shell.RouteFarm))
	captureShot("farm-day-light.png")
	if err := tester.Click("Night"); err != nil {
		t.Fatalf("switch farm to Night for apples-to-apples baseline match: %v", err)
	}
	captureShot("farm.png")

	// 5 Sub-View Light captures matching /tmp/vv-vdp-baseline/{note-base,note-whiteboard,note-media,library,settings-providers}-light.png:
	sh.Navigate(string(shell.RouteNotes))
	tester.Frame()
	if err := tester.Click("note-tree-note-tracker"); err != nil {
		t.Fatalf("select Base note for note-base.png: %v", err)
	}
	captureShot("note-base.png")

	if err := tester.Click("note-tree-note-canvas"); err != nil {
		t.Fatalf("select Whiteboard note for note-whiteboard.png: %v", err)
	}
	captureShot("note-whiteboard.png")

	if err := tester.Click("note-tree-note-weekly-rec"); err != nil {
		t.Fatalf("select Media note for note-media.png: %v", err)
	}
	captureShot("note-media.png")

	// Library 4-column "全部最近" Notes gallery matching /tmp/vv-vdp-baseline/library-light.png.
	wb.OpenNotesLibrary(sh)
	captureShot("library.png")

	// Restore default Doc note before dark mode capture.
	if err := tester.Click("note-tree-note-arch"); err != nil {
		t.Fatalf("restore Doc note before dark capture: %v", err)
	}

	// Settings -> Model Providers sub-view.
	wb.SettingsTab = "providers"
	sh.Navigate("/settings/providers")
	captureShot("settings-providers.png")
	wb.SettingsTab = "general"

	// 4 Dark Mode captures matching /tmp/vv-vdp-baseline/{issues-board,chat-channel,note-doc,settings-general}-dark.png:
	sh.SetTheme("dark")
	darkRoutes := []struct {
		file  string
		route string
	}{
		{"board-dark.png", string(shell.RouteBoard)},
		{"channels-dark.png", string(shell.RouteChannels)},
		{"notes-dark.png", string(shell.RouteNotes)},
		{"settings-dark.png", string(shell.RouteSettings)},
	}
	for _, tc := range darkRoutes {
		sh.Navigate(tc.route)
		captureShot(tc.file)
	}
	sh.SetTheme("light")

	// Active Dynamic Island Snapshot matching /tmp/vv-vdp-baseline/island/{closed,open}.png 1:1
	// (2 visible rows: working 沈括 W-01 #4 first, waiting 祖冲之 W-02 #5 second, +1 overflow item).
	islandDir := filepath.Join(outDir, "island")
	glance := hostproto.HostIslandGlance{
		Working: 2,
		Waiting: 1,
		Strip: hostproto.HostIslandGlanceStrip{
			Working: "2 项推进中",
			Waiting: "1 项等你确认",
		},
		Rows: []hostproto.HostIslandGlanceRow{
			{
				Issue:          "iss-4",
				Number:         4,
				Title:          "核心网关实现多端并发 Refresh Token 防重放锁",
				Tone:           "working",
				AgentName:      protocol.Ptr("沈括"),
				AgentCode:      protocol.Ptr("W-01"),
				ActivityKind:   hostproto.HostIslandActivityKindEditing,
				ActivityDetail: "编辑 refresh_lock.go",
			},
			{
				Issue:          "iss-5",
				Number:         5,
				Title:          "多模态对话管线与流式工具审批拦截器",
				Tone:           "waiting",
				NeedsHuman:     true,
				AgentName:      protocol.Ptr("祖冲之"),
				AgentCode:      protocol.Ptr("W-02"),
				ActivityKind:   hostproto.HostIslandActivityKindAsking,
				ActivityDetail: "等待确认策略",
			},
		},
	}
	if err := island.SnapshotIsland(glance, islandDir); err != nil {
		t.Fatalf("island.SnapshotIsland: %v", err)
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
