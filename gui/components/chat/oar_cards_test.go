package chat_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

func assertCleanTester(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("expected 0 Untracked signal reads, got %d: %+v", len(untracked), untracked)
	}
	if staticFx := tt.StaticEffects(); len(staticFx) > 0 {
		t.Fatalf("expected 0 StaticEffects, got %d: %+v", len(staticFx), staticFx)
	}
}

func TestUserQuestionCardMultiStepAndSecretAnswer(t *testing.T) {
	stepSig := myui.NewSignal(0)
	revealSig := myui.NewSignal(false)
	tokenSig := myui.NewSignal("")
	var gotAnswers map[string]chat.PromptItemAnswer
	declined := false

	tt := myui.NewTester(func() {
		chat.UserQuestionCard(design.LightPalette, chat.UserQuestionCardProps{
			RequestID:       "req-multi",
			StepSig:         stepSig,
			RevealSecretSig: revealSig,
			ItemInputSignal: func(qid string) *myui.Signal[string] {
				if qid == "q_secret" {
					return tokenSig
				}
				return nil
			},
			Questions: []chat.PromptQuestionItem{
				{
					ID:       "q_env",
					Header:   "Target",
					Question: "Select target environment",
					Options: []chat.PromptOption{
						{ID: "staging", Label: "Staging"},
						{ID: "prod", Label: "Production"},
					},
				},
				{
					ID:          "q_checks",
					Header:      "Checks",
					Question:    "Pick required gates",
					MultiSelect: true,
					Options: []chat.PromptOption{
						{ID: "lint", Label: "Lint"},
						{ID: "race", Label: "Race"},
					},
				},
				{
					ID:         "q_secret",
					Header:     "Secret",
					Question:   "Enter deploy API secret",
					AllowOther: true,
					Secret:     true,
				},
			},
			OnSubmitAnswers: func(ans map[string]chat.PromptItemAnswer) bool {
				gotAnswers = ans
				return true
			},
			OnDecline: func() bool {
				declined = true
				return true
			},
		})
	}, 720, 480)
	t.Cleanup(tt.Close)
	tt.Frame()

	// Step 1: select "prod" and advance to Step 2.
	if err := tt.Click("chat-interaction-option-prod"); err != nil {
		t.Fatalf("select prod option: %v", err)
	}
	if err := tt.Click("chat-interaction-submit-req-multi"); err != nil {
		t.Fatalf("advance step 1 -> 2: %v", err)
	}
	if stepSig.Get() != 1 {
		t.Fatalf("expected step 1, got %d", stepSig.Get())
	}

	// Step 2: multi-select both "lint" and "race", then advance to Step 3.
	if err := tt.Click("chat-interaction-option-lint"); err != nil {
		t.Fatalf("toggle lint: %v", err)
	}
	if err := tt.Click("chat-interaction-option-race"); err != nil {
		t.Fatalf("toggle race: %v", err)
	}
	if err := tt.Click("chat-interaction-submit-req-multi"); err != nil {
		t.Fatalf("advance step 2 -> 3: %v", err)
	}
	if stepSig.Get() != 2 {
		t.Fatalf("expected step 2, got %d", stepSig.Get())
	}

	// Step 3: toggle secret reveal button, populate secret token, and submit all 3 answers.
	if err := tt.Click("chat-question-secret-toggle-req-multi"); err != nil {
		t.Fatalf("toggle secret reveal: %v", err)
	}
	if !revealSig.Get() {
		t.Fatalf("expected revealSig=true after secret toggle")
	}
	tokenSig.Set("sk-live-secret-999")
	tt.Frame()

	if err := tt.Click("chat-interaction-submit-req-multi"); err != nil {
		t.Fatalf("submit multi-question card: %v", err)
	}
	if gotAnswers == nil {
		t.Fatalf("expected OnSubmitAnswers callback to fire")
	}
	if !slices.Equal(gotAnswers["q_env"].Selected, []string{"prod"}) {
		t.Fatalf("unexpected q_env answer: %+v", gotAnswers["q_env"])
	}
	if !slices.Equal(gotAnswers["q_checks"].Selected, []string{"lint", "race"}) {
		t.Fatalf("unexpected q_checks answer: %+v", gotAnswers["q_checks"])
	}
	if gotAnswers["q_secret"].Text != "sk-live-secret-999" {
		t.Fatalf("unexpected q_secret text: %+v", gotAnswers["q_secret"])
	}

	// Verify Decline action as well.
	if err := tt.Click("chat-interaction-cancel-req-multi"); err != nil {
		t.Fatalf("click decline: %v", err)
	}
	if !declined {
		t.Fatalf("expected OnDecline to fire")
	}
	assertCleanTester(t, tt)
}

func TestOarObservabilityAndRuntimeCards(t *testing.T) {
	var adviceTriggered string
	var compacted, dismissed bool
	var steeredID, stoppedID, copiedCmd, submittedAuthCode, selectedInv string
	invRefreshed := false
	tabSig := myui.NewSignal("skills")
	pasteSig := myui.NewSignal("oauth-code-7788")
	en := true

	tt := myui.NewTester(func() {
		chat.FailureRecoveryBanner(design.DarkPalette, chat.FailureRecoveryBannerProps{
			ID:              "f1",
			Class:           "context_length",
			HTTPStatus:      413,
			Reason:          "Prompt exceeds maximum context window (204,100 > 200,000 tokens).",
			AdviceAction:    "compact_or_recycle",
			Retryable:       true,
			OnPrimaryAction: func(a string) { adviceTriggered = a },
			OnDismiss:       func() { dismissed = true },
		})
		chat.ContextBreakdownCard(design.DarkPalette, chat.ContextBreakdownCardProps{
			ID:           "c1",
			RuntimeID:    "claude",
			Model:        "claude-opus-4-6",
			UsedTokens:   150_000,
			WindowTokens: 200_000,
			Categories: []chat.ContextCategoryItem{
				{ID: "sys", Label: "System", Tokens: 20_000},
				{ID: "msg", Label: "Messages", Tokens: 130_000},
			},
			AgentUsage: []chat.AgentUsageSlice{
				{AgentName: "root", Runtime: "antigravity", InputTokens: 90_000, OutputTokens: 8_000, CostMicros: 45_000},
			},
			RSSMB:        256.5,
			ProcessCount: 3,
			CanCompact:   true,
			OnCompact:    func() { compacted = true },
		})
		chat.SubagentCrewCard(design.DarkPalette, chat.SubagentCrewCardProps{
			ID:            "crew1",
			MaxConcurrent: 3,
			Members: []chat.CrewMemberItem{
				{ID: "m1", Name: "builder", Runtime: "codex", Attribution: "nested", Status: "running", Tokens: 12_400, Summary: "Editing files"},
				{ID: "m2", Name: "polisher", Runtime: "minimax-code", Attribution: "opaque", Status: "completed", Tokens: 8_100},
			},
			OnSteer: func(id string) { steeredID = id },
			OnStop:  func(id string) { stoppedID = id },
		})
		chat.RuntimeLifecycleCard(design.DarkPalette, chat.RuntimeLifecycleCardProps{
			RuntimeID:        "kimi",
			RuntimeLabel:     "Kimi Code",
			Installed:        true,
			InstalledVersion: "2.7.4",
			SuggestedVersion: "2.7.3",
			MeetsSuggestion:  true,
			UpgradeCommand:   "kimi upgrade -y",
			ShowPasteCode:    true,
			PasteCodeSig:     pasteSig,
			OnCopyCommand:    func(c string) { copiedCmd = c },
			OnSubmitAuthCode: func(c string) { submittedAuthCode = c },
		})
		chat.RuntimeInventoryCard(design.DarkPalette, chat.RuntimeInventoryCardProps{
			RuntimeID:    "kimi",
			ActiveTabSig: tabSig,
			Skills: chat.RuntimeInventoryCatalog{
				Status: "ok", View: "discovered",
				Items: []chat.RuntimeInventoryItem{{Name: "vv-arch", Scope: "project"}},
			},
			Commands: chat.RuntimeInventoryCatalog{
				Status: "ok", View: "discovered",
				Items: []chat.RuntimeInventoryItem{{Name: "review", Scope: "project"}},
			},
			MCP: chat.RuntimeInventoryCatalog{
				Status: "ok", View: "discovered",
				Items: []chat.RuntimeInventoryItem{{Name: "oar-mcp", Badge: "stdio", Enabled: &en}},
			},
			Tools: chat.RuntimeInventoryCatalog{
				Status: "ok", View: "mcp-only",
				Items: []chat.RuntimeInventoryItem{{Name: "oar_runtimes", Badge: "mcp:oar-mcp"}},
			},
			OnRefresh:    func() { invRefreshed = true },
			OnSelectItem: func(tab string, it chat.RuntimeInventoryItem) { selectedInv = tab + ":" + it.Name },
		})
	}, 900, 1600)
	t.Cleanup(tt.Close)
	tt.Frame()

	if err := tt.Click("oar-failure-primary-f1"); err != nil || adviceTriggered != "compact_or_recycle" {
		t.Fatalf("failure primary click: err=%v action=%q", err, adviceTriggered)
	}
	if err := tt.Click("oar-failure-dismiss-f1"); err != nil || !dismissed {
		t.Fatalf("failure dismiss click: err=%v dismissed=%v", err, dismissed)
	}
	if err := tt.Click("oar-context-compact-c1"); err != nil || !compacted {
		t.Fatalf("context compact click: err=%v compacted=%v", err, compacted)
	}
	if err := tt.Click("oar-crew-steer-m1"); err != nil || steeredID != "m1" {
		t.Fatalf("crew steer click: err=%v steered=%q", err, steeredID)
	}
	if err := tt.Click("oar-crew-stop-m1"); err != nil || stoppedID != "m1" {
		t.Fatalf("crew stop click: err=%v stopped=%q", err, stoppedID)
	}
	if err := tt.Click("oar-lifecycle-copy-kimi"); err != nil || copiedCmd != "kimi upgrade -y" {
		t.Fatalf("lifecycle copy click: err=%v copied=%q", err, copiedCmd)
	}
	if err := tt.Click("oar-lifecycle-auth-submit-kimi"); err != nil || submittedAuthCode != "oauth-code-7788" {
		t.Fatalf("lifecycle submit code: err=%v code=%q", err, submittedAuthCode)
	}
	if err := tt.Click("oar-inventory-tab-kimi-mcp"); err != nil || tabSig.Get() != "mcp" {
		t.Fatalf("inventory mcp tab click: err=%v tab=%q", err, tabSig.Get())
	}
	if err := tt.Click("oar-inventory-item-kimi-mcp-0"); err != nil || selectedInv != "mcp:oar-mcp" {
		t.Fatalf("inventory item click: err=%v selected=%q", err, selectedInv)
	}
	if err := tt.Click("oar-inventory-refresh-kimi"); err != nil || !invRefreshed {
		t.Fatalf("inventory refresh click: err=%v refreshed=%v", err, invRefreshed)
	}

	assertCleanTester(t, tt)
}

func TestRuntimeLifecycleCardActionButtons(t *testing.T) {
	p := design.NewEnvironment(false).Palette
	var installed, upgraded, loggedIn, loggedOut bool

	view := func() {
		myui.Column().Style(style.Width(760), style.Padding(16), style.Gap(12)).Children(func() {
			chat.RuntimeLifecycleCard(p, chat.RuntimeLifecycleCardProps{
				RuntimeID:      "codex",
				RuntimeLabel:   "Codex",
				Installed:      false,
				InstallKind:    "plan",
				InstallCommand: "npm install -g @openai/codex",
				Zh:             true,
				OnInstall:      func() { installed = true },
			})
			chat.RuntimeLifecycleCard(p, chat.RuntimeLifecycleCardProps{
				RuntimeID:      "claude",
				RuntimeLabel:   "Claude Code",
				Installed:      true,
				UpgradeCommand: "claude update",
				AuthStatus:     "unauthenticated",
				Zh:             true,
				OnUpgrade:      func() { upgraded = true },
				OnLogin:        func() { loggedIn = true },
			})
			chat.RuntimeLifecycleCard(p, chat.RuntimeLifecycleCardProps{
				RuntimeID:      "kimi",
				RuntimeLabel:   "Kimi",
				Installed:      true,
				UpgradeCommand: "kimi upgrade -y",
				AuthStatus:     "authenticated",
				Zh:             true,
				OnLogout:       func() { loggedOut = true },
			})
		})
	}

	tt := myui.NewTester(view, 760, 720)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("oar-lifecycle-install-codex"); err != nil || !installed {
		t.Fatalf("install click: err=%v installed=%v", err, installed)
	}
	if err := tt.Click("oar-lifecycle-upgrade-claude"); err != nil || !upgraded {
		t.Fatalf("upgrade click: err=%v upgraded=%v", err, upgraded)
	}
	if err := tt.Click("oar-lifecycle-login-btn-claude"); err != nil || !loggedIn {
		t.Fatalf("login click: err=%v loggedIn=%v", err, loggedIn)
	}
	if err := tt.Click("oar-lifecycle-logout-kimi"); err != nil || !loggedOut {
		t.Fatalf("logout click: err=%v loggedOut=%v", err, loggedOut)
	}
}
