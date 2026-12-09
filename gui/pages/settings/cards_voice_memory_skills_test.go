package settings_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/pages/settings"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func vmsClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) != 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func vmsClick(t *testing.T, tt *myui.Tester, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if err := tt.Click(l); err != nil {
			t.Fatalf("click %q: %v", l, err)
		}
		tt.Frame()
	}
}

func vmsHas(t *testing.T, tt *myui.Tester, label string, want bool) {
	t.Helper()
	if _, ok := tt.Find(label); ok != want {
		t.Fatalf("label %q present=%v, want %v", label, ok, want)
	}
}

func vmsStr(s string) *string { return &s }

// --- Voice ---

func voiceFixture() (map[protocol.Feature]protocol.Readiness, protocol.VoiceSettings) {
	return map[protocol.Feature]protocol.Readiness{
			protocol.FeatureCall:          protocol.ReadinessReady(),
			protocol.FeatureLive:          protocol.ReadinessReady(),
			protocol.FeatureSpeech:        protocol.ReadinessNotReady(protocol.MissingMossKey),
			protocol.FeatureTranscription: protocol.ReadinessNotReady(protocol.MissingMossKey),
			protocol.FeatureSpeakers:      protocol.ReadinessNotReady(protocol.MissingBinding),
			protocol.FeatureVoiceDesign:   protocol.ReadinessReady(),
		}, protocol.VoiceSettings{
			Persona:  "You are Shen Kuo, a calm senior engineer who speaks briefly.",
			Greeting: "Hi, what are we building today?",
		}
}

func TestVoicePanelCallbacksAndReset(t *testing.T) {
	ready, defaults := voiceFixture()
	persona := myui.NewSignal("custom persona")
	greeting := myui.NewSignal("custom greeting")
	var calls, moss, saves, undos, resets int
	var fixTab string
	var fixMissing protocol.Missing

	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			settings.VoicePanel(design.LightPalette, settings.VoicePanelProps{
				Readiness:          ready,
				OnFix:              func(tab string, m protocol.Missing) { fixTab, fixMissing = tab, m },
				CallState:          protocol.CallStateIdle,
				OnVerifyCall:       func() { calls++ },
				OnVerifyMoss:       func() { moss++ },
				SpeechModel:        "moss-tts-v2",
				TranscriptionModel: "",
				Voices:             []string{"Aria", "Bo", "Cleo"},
				PersonaDraft:       persona,
				GreetingDraft:      greeting,
				Defaults:           defaults,
				Dirty:              true,
				OnSave:             func() { saves++ },
				OnUndo:             func() { undos++ },
				OnReset:            func() { resets++ },
			})
		})
	}, 820, 1600)
	defer tt.Close()
	tt.Frame()

	for _, l := range []string{"settings-voice-panel", "readiness", "readiness-row-ready", "readiness-row-lacking",
		"voice-call-state", "voice-call-verify", "voice-moss-verify", "voice-binding-speech", "voice-binding-transcription",
		"voice-catalog", "voice-persona", "voice-greeting", "voice-reset", "voice-savebar"} {
		vmsHas(t, tt, l, true)
	}
	vmsHas(t, tt, "moss-ok", false)

	vmsClick(t, tt, "voice-call-verify", "voice-moss-verify", "readiness-fix")
	if calls != 1 || moss != 1 {
		t.Fatalf("verify callbacks: call=%d moss=%d", calls, moss)
	}
	if fixTab != "providers" && fixTab != "models" || fixMissing == "" {
		t.Fatalf("fix callback: tab=%q missing=%q", fixTab, fixMissing)
	}

	vmsClick(t, tt, "voice-persona")
	tt.Type("!")
	tt.Frame()
	if got := persona.Peek(); got == "custom persona" {
		t.Fatalf("typing did not reach the persona draft: %q", got)
	}

	vmsClick(t, tt, "voice-reset")
	if persona.Peek() != defaults.Persona || greeting.Peek() != defaults.Greeting || resets != 1 {
		t.Fatalf("reset: persona=%q greeting=%q resets=%d", persona.Peek(), greeting.Peek(), resets)
	}
	// Already at defaults: a second press is a no-op.
	vmsClick(t, tt, "voice-reset")
	if resets != 1 {
		t.Fatalf("reset at defaults should not call OnReset again, got %d", resets)
	}

	vmsClick(t, tt, "voice-save", "voice-undo")
	if saves != 1 || undos != 1 {
		t.Fatalf("savebar callbacks: save=%d undo=%d", saves, undos)
	}
	vmsClean(t, tt)
}

func TestVoicePanelVerifyStates(t *testing.T) {
	ready, defaults := voiceFixture()
	callState := myui.NewSignal(protocol.CallStateConnecting)
	moss := myui.NewSignal(settings.MossVerifyState{Busy: true})
	var calls, mossCalls int

	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			settings.VoicePanel(design.DarkPalette, settings.VoicePanelProps{
				Zh:            true,
				Readiness:     ready,
				CallState:     callState.Get(),
				CallReason:    "mic permission denied",
				CallBusy:      callState.Get() == protocol.CallStateConnecting,
				OnVerifyCall:  func() { calls++ },
				Moss:          moss.Get(),
				OnVerifyMoss:  func() { mossCalls++ },
				PersonaDraft:  myui.NewSignal(defaults.Persona),
				GreetingDraft: myui.NewSignal(defaults.Greeting),
				Defaults:      defaults,
			})
		})
	}, 820, 1400)
	defer tt.Close()
	tt.Frame()

	vmsHas(t, tt, "moss-checking", true)
	vmsHas(t, tt, "voice-savebar", false) // clean form without messages hides the bar
	// Busy: both verify buttons swallow the click.
	vmsClick(t, tt, "voice-call-verify", "voice-moss-verify")
	if calls != 0 || mossCalls != 0 {
		t.Fatalf("busy verify buttons fired callbacks: call=%d moss=%d", calls, mossCalls)
	}

	moss.Set(settings.MossVerifyState{Checked: true, OK: true})
	callState.Set(protocol.CallStateLive)
	tt.Frame()
	vmsHas(t, tt, "moss-ok", true)
	vmsHas(t, tt, "moss-checking", false)
	vmsClick(t, tt, "voice-call-verify", "voice-moss-verify")
	if calls != 1 || mossCalls != 1 {
		t.Fatalf("idle verify buttons: call=%d moss=%d", calls, mossCalls)
	}

	moss.Set(settings.MossVerifyState{Checked: true, Error: "MOSS key rejected (401)"})
	callState.Set(protocol.CallStateError)
	tt.Frame()
	vmsHas(t, tt, "moss-problem", true)
	vmsHas(t, tt, "moss-ok", false)
	if !tt.HasText("MOSS key rejected (401)") || !tt.HasText("通话失败 · mic permission denied") {
		t.Fatalf("missing failure texts: %v", tt.Texts())
	}
	vmsClean(t, tt)
}

// --- Memory ---

func memoryFixture() (srcs []protocol.MemorySource, fields map[string]*myui.Signal[string], flags map[string]*myui.Signal[bool]) {
	hint := "…a1b2"
	srcKey := protocol.KeySourceSettings
	srcs = []protocol.MemorySource{{
		Kind: protocol.MemorySourceKindNowledge, Url: "http://127.0.0.1:14242/mcp/",
		Enabled: true, Read: true, Write: false, Everything: true,
		Key: protocol.KeyStatus{Source: &srcKey, Hint: &hint},
	}}
	fields = map[string]*myui.Signal[string]{}
	flags = map[string]*myui.Signal[bool]{}
	for _, k := range protocol.AllMemorySourceKinds {
		fields[settings.MemorySourceKey(k, "url")] = myui.NewSignal("")
		fields[settings.MemorySourceKey(k, "user")] = myui.NewSignal("")
		fields[settings.MemorySourceKey(k, "key")] = myui.NewSignal("")
		for _, f := range []string{"enabled", "read", "write", "everything", "open", "removeKey"} {
			flags[settings.MemorySourceKey(k, f)] = myui.NewSignal(false)
		}
	}
	fields["nowledge:url"].Set("http://127.0.0.1:14242/mcp/")
	flags["nowledge:enabled"].Set(true)
	flags["nowledge:read"].Set(true)
	return srcs, fields, flags
}

func TestMemorySourcesPanelCardsAndControls(t *testing.T) {
	srcs, fields, flags := memoryFixture()
	var saves, undos int

	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			settings.MemorySourcesPanel(design.LightPalette, settings.MemorySourcesPanelProps{
				Sources: srcs,
				Fields:  func(k string) *myui.Signal[string] { return fields[k] },
				Flags:   func(k string) *myui.Signal[bool] { return flags[k] },
				Dirty:   true,
				OnSave:  func() { saves++ },
				OnUndo:  func() { undos++ },
			})
		})
	}, 820, 1600)
	defer tt.Close()
	tt.Frame()

	for _, l := range []string{"settings-memory-panel", "source-nowledge", "source-everos", "source-mark-on", "source-mark-unset",
		"source-enable-nowledge", "source-enable-everos", "source-configure-nowledge", "source-configure-everos", "memory-savebar"} {
		vmsHas(t, tt, l, true)
	}
	// Collapsed cards hide their forms.
	vmsHas(t, tt, "source-address-nowledge", false)

	vmsClick(t, tt, "source-enable-everos", "source-configure-nowledge", "source-configure-everos")
	if !flags["everos:enabled"].Peek() || !flags["nowledge:open"].Peek() || !flags["everos:open"].Peek() {
		t.Fatalf("flags after clicks: enabled=%v open=%v/%v", flags["everos:enabled"].Peek(), flags["nowledge:open"].Peek(), flags["everos:open"].Peek())
	}
	for _, l := range []string{"source-address-nowledge", "source-key-nowledge", "source-key-nowledge-status", "source-key-nowledge-remove",
		"source-read-nowledge", "source-write-nowledge", "source-everything-nowledge",
		"source-address-everos", "source-key-everos", "source-user-everos", "source-read-everos", "source-write-everos"} {
		vmsHas(t, tt, l, true)
	}
	vmsHas(t, tt, "source-everything-everos", false)
	vmsHas(t, tt, "source-user-nowledge", false)
	vmsHas(t, tt, "source-key-everos-remove", false) // nothing saved to remove

	vmsClick(t, tt, "source-address-everos")
	tt.Type("x")
	tt.Frame()
	if fields["everos:url"].Peek() == "" {
		t.Fatalf("typing did not reach the EverOS address draft")
	}

	vmsClick(t, tt, "source-write-nowledge", "source-key-nowledge-remove")
	if !flags["nowledge:write"].Peek() || !flags["nowledge:removeKey"].Peek() {
		t.Fatalf("write=%v removeKey=%v", flags["nowledge:write"].Peek(), flags["nowledge:removeKey"].Peek())
	}
	if !tt.HasText("Will be removed") {
		t.Fatalf("expected staged-removal chip, texts=%v", tt.Texts())
	}
	// Collapse again.
	vmsClick(t, tt, "source-configure-nowledge")
	vmsHas(t, tt, "source-address-nowledge", false)

	vmsClick(t, tt, "memory-save", "memory-undo")
	if saves != 1 || undos != 1 {
		t.Fatalf("savebar: save=%d undo=%d", saves, undos)
	}
	vmsClean(t, tt)
}

func TestMemorySourcesPanelOffStateAndZh(t *testing.T) {
	srcs, fields, flags := memoryFixture()
	srcs[0].Enabled = false
	tt := myui.NewTester(func() {
		settings.MemorySourcesPanel(design.DarkPalette, settings.MemorySourcesPanelProps{
			Zh:      true,
			Sources: srcs,
			Fields:  func(k string) *myui.Signal[string] { return fields[k] },
			Flags:   func(k string) *myui.Signal[bool] { return flags[k] },
			Error:   "地址不可达",
		})
	}, 820, 900)
	defer tt.Close()
	tt.Frame()

	vmsHas(t, tt, "source-mark-off", true)
	vmsHas(t, tt, "source-mark-on", false)
	vmsHas(t, tt, "memory-error", true)
	if !tt.HasText("配置") {
		t.Fatalf("expected zh configure button, texts=%v", tt.Texts())
	}
	vmsClean(t, tt)
}

// --- GitHub ---

func TestGitHubTokenPanelGhStatusAndTokenForm(t *testing.T) {
	src := protocol.KeySourceSettings
	hint := "…9f3c"
	token := myui.NewSignal("")
	removing := myui.NewSignal(false)
	var refreshes, saves, undos, links int

	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			settings.GitHubTokenPanel(design.LightPalette, settings.GitHubTokenPanelProps{
				GhInstalled:     true,
				GhAuthed:        true,
				GhUser:          "shenkuo",
				GhVersion:       "2.62.0",
				Reason:          "Pull requests are opened through the gh CLI.",
				OnRefresh:       func() { refreshes++ },
				Status:          protocol.KeyStatus{Source: &src, Hint: &hint},
				TokenDraft:      token,
				Removing:        removing,
				OnOpenTokenPage: func() { links++ },
				Dirty:           true,
				OnSave:          func() { saves++ },
				OnUndo:          func() { undos++ },
			})
		})
	}, 820, 1000)
	defer tt.Close()
	tt.Frame()

	for _, l := range []string{"settings-github-panel", "github-mode-token", "github-gh-state", "github-refresh",
		"github-token", "github-token-status", "github-token-remove", "github-token-link", "github-savebar"} {
		vmsHas(t, tt, l, true)
	}
	if !tt.HasText("Signed in · shenkuo · 2.62.0") {
		t.Fatalf("expected gh user chip, texts=%v", tt.Texts())
	}

	vmsClick(t, tt, "github-refresh", "github-token-link", "github-token-remove")
	if refreshes != 1 || links != 1 || !removing.Peek() {
		t.Fatalf("refresh=%d link=%d removing=%v", refreshes, links, removing.Peek())
	}
	vmsClick(t, tt, "github-token")
	tt.Type("ghp_abc")
	tt.Frame()
	if token.Peek() == "" {
		t.Fatalf("typing did not reach the token draft")
	}
	vmsClick(t, tt, "github-save", "github-undo")
	if saves != 1 || undos != 1 {
		t.Fatalf("savebar: save=%d undo=%d", saves, undos)
	}
	vmsClean(t, tt)
}

func TestGitHubTokenPanelNoGhStates(t *testing.T) {
	mode := myui.NewSignal(0)
	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			props := settings.GitHubTokenPanelProps{
				Zh:         true,
				TokenDraft: myui.NewSignal(""),
				Removing:   myui.NewSignal(false),
				Refreshing: true,
				OnRefresh:  func() { t.Errorf("refresh must be swallowed while refreshing") },
			}
			switch mode.Get() {
			case 1: // installed, not signed in
				props.GhInstalled = true
			case 2: // signed in
				props.GhInstalled, props.GhAuthed, props.GhUser = true, true, "lin"
			}
			settings.GitHubTokenPanel(design.DarkPalette, props)
		})
	}, 820, 800)
	defer tt.Close()
	tt.Frame()

	vmsHas(t, tt, "github-mode-none", true)
	if !tt.HasText("未安装 gh") {
		t.Fatalf("expected not-installed chip, texts=%v", tt.Texts())
	}
	vmsClick(t, tt, "github-refresh")
	vmsHas(t, tt, "github-token-link", false)
	vmsHas(t, tt, "github-token-remove", false) // no saved token

	mode.Set(1)
	tt.Frame()
	if !tt.HasText("未登录") {
		t.Fatalf("expected signed-out chip, texts=%v", tt.Texts())
	}
	mode.Set(2)
	tt.Frame()
	vmsHas(t, tt, "github-mode-gh", true)
	if !tt.HasText("已登录 · lin") {
		t.Fatalf("expected signed-in chip, texts=%v", tt.Texts())
	}
	vmsClean(t, tt)
}

// --- Skills ---

func skillsFixture() []settings.SkillItem {
	builtIn := true
	return []settings.SkillItem{
		settings.SkillItemFromProtocol(protocol.Skill{Id: "review", Name: "Code review", Description: "Review a diff like a staff engineer", Body: "# Code review\n\n1. Read the diff\n2. Flag **risks**\n\n```go\nfmt.Println(\"ok\")\n```", BuiltIn: &builtIn}),
		settings.SkillItemFromProtocol(protocol.Skill{Id: "release", Name: "Release checklist", Description: "Steps before tagging a release", Body: "Run `just check` first."}),
		settings.SkillItemFromProtocol(protocol.Skill{Id: "triage", Name: "Bug triage", Description: "Sort incoming issues", Body: "Label, assign, schedule."}),
		{ID: "claude:refactor", Name: "Refactor", Description: "Provided by Claude Code", Body: "## Refactor\n\nSmall steps.", Source: settings.SkillSourceInstalled, Enabled: true, Users: []string{"Shen Kuo", "Lin Huiyin"}},
	}
}

func TestSkillsCatalogPanelMasterDetailFlow(t *testing.T) {
	skills := skillsFixture()
	filter := myui.NewSignal("installed")
	selected := myui.NewSignal("")
	creating := myui.NewSignal(false)
	search := myui.NewSignal("")
	fields := map[string]*myui.Signal[string]{"name": myui.NewSignal(""), "desc": myui.NewSignal(""), "body": myui.NewSignal("")}
	var toggled, deleted string
	var toggledTo bool
	var saves, cancels int

	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			settings.SkillsCatalogPanel(design.LightPalette, settings.SkillsCatalogPanelProps{
				Skills:     skills,
				Filter:     filter.Get(),
				OnFilter:   func(id string) { filter.Set(id); selected.Set(""); creating.Set(false) },
				Search:     search,
				SelectedID: selected.Get(),
				OnSelect:   func(id string) { selected.Set(id); creating.Set(false) },
				Creating:   creating.Get(),
				OnNew:      func() { creating.Set(true) },
				Fields:     func(k string) *myui.Signal[string] { return fields[k] },
				OnToggle:   func(id string, on bool) { toggled, toggledTo = id, on },
				OnSave:     func() { saves++ },
				OnCancel:   func() { cancels++; creating.Set(false) },
				OnDelete:   func(id string) { deleted = id },
			})
		})
	}, 1100, 1500)
	defer tt.Close()
	tt.Frame()

	for _, l := range []string{"settings-skills-panel", "skills-book", "skills-filter-installed", "skills-filter-builtin", "skills-filter-custom",
		"skill-new", "skill-row-claude:refactor", "skill-detail-empty"} {
		vmsHas(t, tt, l, true)
	}
	vmsHas(t, tt, "skill-row-review", false) // built-in filtered out

	// Installed skill: read-only detail with preview, users and enable switch.
	vmsClick(t, tt, "skill-row-claude:refactor")
	for _, l := range []string{"skill-detail", "skill-preview", "skill-users", "skill-enable", "skill-source"} {
		vmsHas(t, tt, l, true)
	}
	vmsHas(t, tt, "skill-save", false)
	vmsClick(t, tt, "skill-enable")
	if toggled != "claude:refactor" || toggledTo {
		t.Fatalf("toggle: id=%q to=%v", toggled, toggledTo)
	}

	// Built-in tab.
	vmsClick(t, tt, "skills-filter-builtin")
	vmsHas(t, tt, "skill-row-review", true)
	vmsHas(t, tt, "skill-row-claude:refactor", false)
	vmsClick(t, tt, "skill-row-review")
	vmsHas(t, tt, "skill-preview", true)
	vmsHas(t, tt, "skill-delete", false)

	// Custom tab: editor with CRUD.
	vmsClick(t, tt, "skills-filter-custom")
	vmsHas(t, tt, "skill-row-release", true)
	vmsHas(t, tt, "skill-row-triage", true)
	vmsClick(t, tt, "skill-row-release")
	for _, l := range []string{"skill-editor", "skill-name", "skill-desc", "skill-body", "skill-preview", "skill-save", "skill-delete"} {
		vmsHas(t, tt, l, true)
	}
	vmsHas(t, tt, "skill-cancel", false)
	vmsClick(t, tt, "skill-save", "skill-delete")
	if saves != 1 || deleted != "release" {
		t.Fatalf("custom CRUD: saves=%d deleted=%q", saves, deleted)
	}

	// Search narrows the list.
	vmsClick(t, tt, "skill-row-release")
	search.Set("triage")
	tt.Frame()
	vmsHas(t, tt, "skill-row-triage", true)
	vmsHas(t, tt, "skill-row-release", false)
	search.Set("zzz")
	tt.Frame()
	vmsHas(t, tt, "skills-empty", true)
	search.Set("")
	tt.Frame()

	// New skill editor: cancel instead of delete.
	vmsClick(t, tt, "skill-new")
	vmsHas(t, tt, "skill-editor", true)
	vmsHas(t, tt, "skill-delete", false)
	vmsHas(t, tt, "skill-cancel", true)
	vmsClick(t, tt, "skill-name")
	tt.Type("My skill")
	tt.Frame()
	if fields["name"].Peek() == "" {
		t.Fatalf("typing did not reach the skill name draft")
	}
	vmsClick(t, tt, "skill-body")
	tt.Type("# Hello")
	tt.Frame()
	if fields["body"].Peek() == "" {
		t.Fatalf("typing did not reach the skill body draft")
	}
	vmsClick(t, tt, "skill-save")
	if saves != 2 {
		t.Fatalf("saves = %d, want 2", saves)
	}
	vmsClick(t, tt, "skill-cancel")
	if cancels != 1 {
		t.Fatalf("cancels = %d, want 1", cancels)
	}
	vmsClean(t, tt)
}

func TestSkillsCatalogPanelBusyErrorAndZh(t *testing.T) {
	skills := skillsFixture()
	var saves int
	tt := myui.NewTester(func() {
		settings.SkillsCatalogPanel(design.DarkPalette, settings.SkillsCatalogPanelProps{
			Zh:         true,
			Skills:     skills,
			Filter:     "custom",
			SelectedID: "triage",
			Search:     myui.NewSignal(""),
			Fields: func(k string) *myui.Signal[string] {
				return map[string]*myui.Signal[string]{"name": myui.NewSignal("Bug triage"), "desc": myui.NewSignal(""), "body": myui.NewSignal("")}[k]
			},
			Busy:   true,
			Error:  "技能名称已存在",
			OnSave: func() { saves++ },
		})
	}, 1100, 1200)
	defer tt.Close()
	tt.Frame()

	vmsHas(t, tt, "skill-error", true)
	vmsClick(t, tt, "skill-save")
	if saves != 0 {
		t.Fatalf("busy save fired callback")
	}
	if !tt.HasText("保存中…") || !tt.HasText("新建技能") {
		t.Fatalf("expected zh strings, texts=%v", tt.Texts())
	}
	vmsClean(t, tt)
}

func TestSkillItemFromProtocol(t *testing.T) {
	yes := true
	b := settings.SkillItemFromProtocol(protocol.Skill{Id: "a", Name: "A", Description: "d", Body: "b", BuiltIn: &yes})
	c := settings.SkillItemFromProtocol(protocol.Skill{Id: "c", Name: "C"})
	if b.Source != settings.SkillSourceBuiltIn || c.Source != settings.SkillSourceCustom || b.ID != "a" || b.Body != "b" {
		t.Fatalf("unexpected mapping: %+v %+v", b, c)
	}
}
