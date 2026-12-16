package chat_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

func agentThemes() []struct {
	name string
	p    design.Palette
} {
	return []struct {
		name string
		p    design.Palette
	}{{"light", design.PaperLight}, {"dark", design.PaperDark}}
}

func assertAgentClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected Untracked reads (%d): %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected StaticEffects (%d): %v", len(got), got)
	}
}

func contextSegments(items int) []chat.AgentContextSegment {
	mk := func(n int) []chat.AgentContextItem {
		out := make([]chat.AgentContextItem, 0, n)
		for i := range n {
			out = append(out, chat.AgentContextItem{Label: fmt.Sprintf("item %d", i), Tokens: 500 + i*37})
		}
		return out
	}
	return []chat.AgentContextSegment{
		{ID: "messages", Label: "Messages", Tokens: 61_200, Items: mk(items)},
		{ID: "system", Label: "System", Tokens: 8_400, Items: mk(2)},
		{ID: "mcp", Label: "MCP", Tokens: 12_000},
		{ID: "skills", Label: "Skills", Tokens: 4_100, Items: mk(1)},
		{ID: "deferred", Label: "Deferred", Tokens: 30_000, Hatched: true},
	}
}

func TestAgentLoadingContextUsageSearchAndWorkspace(t *testing.T) {
	for _, th := range agentThemes() {
		for _, motionOff := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/motionOff=%v", th.name, motionOff), func(t *testing.T) {
				p := th.p
				design.SetMotionDisabled(motionOff)
				t.Cleanup(design.ResetMotionOverride)
				expanded := myui.NewSignal("")
				wsTab := myui.NewSignal(chat.WorkspaceTabFiles)
				compacted := 0
				openedURL := ""
				tt := myui.NewTester(func() {
					design.ApplyTheme(p)
					myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(640), style.Height(1600)).Children(func() {
						for _, m := range []chat.AgentLoadingMode{chat.AgentLoadingWave, chat.AgentLoadingSpin, chat.AgentLoadingStars, chat.AgentLoadingInfinity, chat.AgentLoadingTimer} {
							chat.AgentLoading(chat.AgentLoadingProps{Mode: m, Label: "Planning the migration", Stage: "Step 1", Detail: "3 files", ElapsedSec: 14, Active: true}, p)
							chat.AgentLoading(chat.AgentLoadingProps{Mode: m, Active: false}, p)
						}
						chat.ContextUsageBar(p, chat.ContextUsageBarProps{
							Mode: chat.ContextUsageFull,
							Telemetry: chat.TelemetrySummary{
								ContextUsed:   170_000,
								ContextWindow: 200_000,
								ContextPct:    85,
								CacheHitPct:   62,
							},
							Segments: contextSegments(6),
							Expanded: expanded,
							Quotas: []chat.AgentQuota{
								{Label: "5-hour", Ratio: 0.42, ValueLabel: "42%", ResetLabel: "Resets in 2h 14m"},
								{Label: "Weekly", Ratio: 0.93, ValueLabel: "93%", ResetLabel: "Resets Mon 09:00"},
							},
							CanCompact: true,
							OnCompact:  func() { compacted++ },
						})
						chat.SearchSourceList(chat.SearchSourceListProps{
							Query: "mygo run-once signals",
							Sources: []chat.SearchSourceItem{
								{Title: "MyGo UI Guide", Domain: "mygo.dev", Snippet: "Run-once reactive primitives.", URL: "https://mygo.dev/ui"},
							},
							OnOpenURL: func(u string) { openedURL = u },
						}, p)
						chat.ThoughtChain(p, chat.ThoughtChainProps{
							Items: []chat.ThoughtChainItem{
								{Kind: chat.ThoughtChainThinking, Thinking: &chat.ThinkingBlockProps{Seq: 1, Text: "Checking layout", DurationMs: 1200}},
								{Kind: chat.ThoughtChainTool, Tool: &chat.ToolUseBarProps{Seq: 2, Preview: chat.ToolPreviewData{Kind: chat.ToolPreviewRead, ToolName: "Read", Title: "Read", FilePath: "a.go"}}},
							},
						})
						myui.Dynamic(func() {
							chat.AgentWorkspace(p, chat.AgentWorkspaceProps{
								ActiveTab:    wsTab.Get(),
								ChangesCount: 3,
								ActivePath:   "gui/components/chat/composer.go",
								OnSelectTab:  func(next chat.WorkspaceTab) { wsTab.Set(next) },
								Body: func() {
									design.Text("workspace body", design.RoleMuted, p)
								},
							})
						})
					})
				}, 640, 1600)
				defer tt.Close()
				tt.Frame()
				if !motionOff {
					tt.Advance(300 * time.Millisecond)
				}
				if !tt.HasText("0:14") || !tt.HasText("Thinking…") {
					t.Fatalf("missing timer or loading label; texts=%v", tt.Texts())
				}
				if err := tt.Click("limits-seg-messages"); err != nil {
					t.Fatalf("click limits-seg-messages: %v", err)
				}
				if expanded.Peek() != "messages" {
					t.Fatalf("expanded = %q", expanded.Peek())
				}
				if err := tt.Click("limits-seg-system"); err != nil {
					t.Fatalf("click limits-seg-system: %v", err)
				}
				if expanded.Peek() != "system" {
					t.Fatalf("expanded = %q", expanded.Peek())
				}
				if err := tt.Click("limits-seg-system"); err != nil || expanded.Peek() != "" {
					t.Fatalf("second click should collapse: err=%v expanded=%q", err, expanded.Peek())
				}
				if err := tt.Click("chat-context-compact-now"); err != nil || compacted != 1 {
					t.Fatalf("compact click err=%v n=%d", err, compacted)
				}
				if err := tt.Click("search-source-item-0"); err != nil || openedURL != "https://mygo.dev/ui" {
					t.Fatalf("search source click err=%v url=%q", err, openedURL)
				}
				assertAgentClean(t, tt)
			})
		}
	}
}
