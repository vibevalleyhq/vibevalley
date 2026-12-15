package chat

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestShouldShowJumpToLatestThreshold(t *testing.T) {
	cases := []struct {
		name string
		maxY float32
		curY float32
		want bool
	}{
		{"empty_no_overflow", 0, 0, false},
		{"short_list_below_threshold", 180, 0, false},
		{"at_bottom", 800, 800, false},
		{"tiny_scroll_up_48px", 800, 752, false},
		{"moderate_scroll_up_180px", 800, 620, false},
		{"past_threshold_220px", 800, 580, true},
		{"scrolled_to_top", 800, 0, true},
	}
	for _, tc := range cases {
		if got := ShouldShowJumpToLatest(tc.maxY, tc.curY); got != tc.want {
			t.Errorf("%s: ShouldShowJumpToLatest(maxY=%.0f, curY=%.0f) = %v, want %v", tc.name, tc.maxY, tc.curY, got, tc.want)
		}
	}
}

func TestComposerFloatingTelemetryAndQuotaPopoversDoNotShiftLayout(t *testing.T) {
	p := design.NewEnvironment(false).Palette
	draftSig := myui.NewSignal("")
	telOpenSig := myui.NewSignal(false)
	quotaOpenSig := myui.NewSignal(false)
	refreshed := false

	view := func() {
		myui.Column().Style(style.Width(960), style.Height(640), style.Justify(style.End), style.Padding(24)).Children(func() {
			PromptInput(p, PromptInputProps{
				DraftSig:         draftSig,
				TelemetryOpenSig: telOpenSig,
				QuotaOpenSig:     quotaOpenSig,
				ReadSnapshot: func() ComposerSnapshot {
					return ComposerSnapshot{
						SessionID:     "sess-1",
						TelemetryOpen: telOpenSig.Get(),
						QuotaOpen:     quotaOpenSig.Get(),
						Telemetry: TelemetrySummary{
							Turns:         3,
							ContextUsed:   42000,
							ContextWindow: 200000,
							ContextPct:    21,
						},
						Quota: RuntimeQuotaSummary{
							RuntimeID:    "claude",
							RuntimeLabel: "Claude Code",
							Status:       "ok",
							Plan:         "Max",
							PrimaryLeft:  78,
							Windows: []QuotaWindowItem{
								{Label: "5h", UsedPct: 22, LeftPct: 78, ResetsAt: "2h"},
								{Label: "7d", UsedPct: 14, LeftPct: 86},
							},
						},
						Zh: true,
					}
				},
				OnToggleTelemetry: func() {
					quotaOpenSig.Set(false)
					telOpenSig.Set(!telOpenSig.Peek())
				},
				OnToggleQuota: func() {
					telOpenSig.Set(false)
					quotaOpenSig.Set(!quotaOpenSig.Peek())
				},
				OnRefreshQuota: func() {
					refreshed = true
				},
			})
		})
	}

	tt := myui.NewTester(view, 960, 640)
	defer tt.Close()
	tt.Frame()

	cardBefore, ok := tt.Find("chat-composer-card")
	if !ok {
		t.Fatal("expected chat-composer-card")
	}

	// Opening Context Window popover must float without moving the composer card.
	if err := tt.Click("chat-telemetry-toggle"); err != nil {
		t.Fatalf("click chat-telemetry-toggle: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("chat-telemetry-drawer"); !ok {
		t.Fatal("expected floating chat-telemetry-drawer popover to open")
	}
	cardAfterTel, _ := tt.Find("chat-composer-card")
	if cardAfterTel.Y != cardBefore.Y || cardAfterTel.H != cardBefore.H {
		t.Fatalf("telemetry popover shifted composer card: before=%+v after=%+v", cardBefore, cardAfterTel)
	}

	// Close telemetry popover, then open Quota popover above footer and wire refresh button.
	if err := tt.Click("chat-telemetry-toggle"); err != nil {
		t.Fatalf("close chat-telemetry-toggle: %v", err)
	}
	tt.Frame()
	if err := tt.Click("chat-quota-toggle"); err != nil {
		t.Fatalf("click chat-quota-toggle: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("chat-quota-popover-card"); !ok {
		t.Fatal("expected floating chat-quota-popover-card to open")
	}
	cardAfterQuota, _ := tt.Find("chat-composer-card")
	if cardAfterQuota.Y != cardBefore.Y || cardAfterQuota.H != cardBefore.H {
		t.Fatalf("quota popover shifted composer card: before=%+v after=%+v", cardBefore, cardAfterQuota)
	}
	if err := tt.Click("chat-quota-refresh"); err != nil {
		t.Fatalf("click chat-quota-refresh: %v", err)
	}
	if !refreshed {
		t.Fatal("expected OnRefreshQuota callback to fire")
	}
}
