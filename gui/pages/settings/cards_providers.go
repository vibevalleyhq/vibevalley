package settings

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// providerModelChipLimit caps the discovered-model chips drawn per connection card;
// the remainder is summarised as "+N more".
const providerModelChipLimit = 12

// ModelProvidersPanelProps configures the pure Model Providers settings panel.
//
// Every signal is caller-owned: per-connection drafts are resolved through FieldSource /
// BoolSource keyed by the connection ID, and the panel never allocates signals while rendering.
type ModelProvidersPanelProps struct {
	Zh          bool
	Connections []protocol.ProviderConnection
	Readiness   map[protocol.Feature]protocol.Readiness

	// KeyDrafts, BaseURLDrafts and NameDrafts are keyed by connection ID.
	// EnabledDrafts is the per-connection enable switch (keyed by connection ID).
	KeyDrafts     FieldSource
	BaseURLDrafts FieldSource
	NameDrafts    FieldSource
	EnabledDrafts BoolSource

	// AddOpen expands the adapter picker under the Add Provider button.
	// When nil the picker is always shown.
	AddOpen *myui.Signal[bool]

	RemovingKeys map[string]bool // connection ID -> saved key staged for removal
	VerifyingID  string          // connection currently being verified ("" = none)

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnAddProvider      func(adapter protocol.ProviderConnectionAdapter)
	OnAddConnection    func(adapter protocol.ProviderConnectionAdapter)
	OnRemoveConnection func(id string)
	OnRemoveKey        func(id string, removing bool)
	OnVerify           func(id string)
	OnSave             func()
	OnUndo             func()
	OnFix              func(tab string, missing protocol.Missing)
}

// ProviderAdapterName returns the human brand name of a provider adapter.
func ProviderAdapterName(a protocol.ProviderConnectionAdapter) string {
	switch a {
	case protocol.ProviderConnectionAdapterDeepSeek:
		return "DeepSeek"
	case protocol.ProviderConnectionAdapterMiniMax:
		return "MiniMax"
	case protocol.ProviderConnectionAdapterMoss:
		return "MOSS"
	case protocol.ProviderConnectionAdapterKimi:
		return "Kimi"
	case protocol.ProviderConnectionAdapterOpenRouter:
		return "OpenRouter"
	case protocol.ProviderConnectionAdapterQwen:
		return "Qwen"
	case protocol.ProviderConnectionAdapterZhipu:
		return "Zhipu"
	case protocol.ProviderConnectionAdapterSiliconFlow:
		return "SiliconFlow"
	case protocol.ProviderConnectionAdapterDoubao:
		return "Doubao"
	case protocol.ProviderConnectionAdapterOpenAi:
		return "OpenAI"
	case protocol.ProviderConnectionAdapterAnthropic:
		return "Anthropic"
	case protocol.ProviderConnectionAdapterGemini:
		return "Gemini"
	case protocol.ProviderConnectionAdapterGrok:
		return "Grok"
	case protocol.ProviderConnectionAdapterCustomOpenAi:
		return "Custom OpenAI"
	default:
		return string(a)
	}
}

func pmCapabilityLabel(c protocol.ModelCapability) string {
	switch c {
	case protocol.ModelCapabilityChat:
		return "chat"
	case protocol.ModelCapabilityAsr:
		return "asr"
	case protocol.ModelCapabilityTts:
		return "tts"
	case protocol.ModelCapabilityRealtime:
		return "realtime"
	case protocol.ModelCapabilityVision:
		return "vision"
	case protocol.ModelCapabilityImage:
		return "image"
	default:
		return string(c)
	}
}

func pmCapabilityTone(c protocol.ModelCapability) design.TagTone {
	switch c {
	case protocol.ModelCapabilityAsr, protocol.ModelCapabilityTts:
		return design.TagToneOk
	case protocol.ModelCapabilityRealtime:
		return design.TagToneWait
	case protocol.ModelCapabilityImage:
		return design.TagToneNeutral
	default:
		return design.TagToneInfo
	}
}

func pmContextWindow(tokens int64) string {
	switch {
	case tokens >= 1_000_000:
		if tokens%1_000_000 == 0 {
			return fmt.Sprintf("%dM", tokens/1_000_000)
		}
		return fmt.Sprintf("%.1fM", float64(tokens)/1_000_000)
	case tokens >= 1_000:
		return fmt.Sprintf("%dk", (tokens+500)/1_000)
	default:
		return fmt.Sprintf("%d", tokens)
	}
}

// pmConnActive reports whether a connection belongs in the "Active" group.
func pmConnActive(c protocol.ProviderConnection) bool {
	return c.Enabled || c.Key.Source != nil
}

func pmConnTitle(c protocol.ProviderConnection) string {
	if strings.TrimSpace(c.Name) != "" {
		return c.Name
	}
	return ProviderAdapterName(c.Adapter)
}

// pmVerifyTag maps the saved verification state to a status tag.
func pmVerifyTag(zh bool, c protocol.ProviderConnection) (string, design.TagTone) {
	switch {
	case c.Key.Source == nil:
		return tr(zh, "Not configured", "未配置"), design.TagToneNeutral
	case c.Verification != nil && c.Verification.Status == protocol.ProviderVerificationStatusVerified:
		return tr(zh, fmt.Sprintf("Verified · %d models", len(c.Models)), fmt.Sprintf("已验证 · %d 个模型", len(c.Models))), design.TagToneOk
	case c.Verification != nil && c.Verification.Status == protocol.ProviderVerificationStatusFailed:
		return tr(zh, "Verification failed", "验证失败"), design.TagToneBad
	case *c.Key.Source == protocol.KeySourceConfig:
		return tr(zh, "From config", "来自配置"), design.TagToneInfo
	default:
		return tr(zh, "Unverified", "未验证"), design.TagToneWait
	}
}

// ModelProvidersPanel renders the Model Providers form: readiness, Active / Idle connection
// groups, the Add Provider picker and the sticky save bar. Root label `settings-providers`.
func ModelProvidersPanel(p design.Palette, props ModelProvidersPanelProps) {
	var active, idle []protocol.ProviderConnection
	perAdapter := map[protocol.ProviderConnectionAdapter]int{}
	firstOfAdapter := map[string]bool{}
	for _, c := range props.Connections {
		perAdapter[c.Adapter]++
		if perAdapter[c.Adapter] == 1 {
			firstOfAdapter[c.Id] = true
		}
		if pmConnActive(c) {
			active = append(active, c)
		} else {
			idle = append(idle, c)
		}
	}

	myui.Column().
		Label("settings-providers").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			ReadinessCard(p, ReadinessCardProps{
				Zh: props.Zh,
				Features: []protocol.Feature{
					protocol.FeatureOrchestrator, protocol.FeatureImage, protocol.FeatureUnderstanding,
					protocol.FeatureSpeech, protocol.FeatureTranscription,
				},
				All:                props.Readiness,
				CollapseSameReason: true,
				SelfTab:            "providers",
				OnFix:              props.OnFix,
			})

			pmAddProvider(p, props)

			card := func(c protocol.ProviderConnection, last bool) {
				pmConnectionCard(p, props, c, last, firstOfAdapter[c.Id], perAdapter[c.Adapter])
			}
			if len(active) > 0 {
				Group(p, locales.CommonActive(), tr(props.Zh, fmt.Sprintf("%d connections", len(active)), fmt.Sprintf("%d 个连接", len(active))), func() {
					for i, c := range active {
						card(c, i == len(active)-1)
					}
				})
			}
			if len(idle) > 0 {
				Group(p, tr(props.Zh, "Idle", "闲置"), tr(props.Zh, "Disabled and without a key", "已停用且未配置密钥"), func() {
					for i, c := range idle {
						card(c, i == len(idle)-1)
					}
				})
			}
			if len(props.Connections) == 0 {
				caption(p, tr(props.Zh, "No provider connections yet — add one above.", "还没有服务商连接，请先在上方添加。"), 13, 400, p.Muted).Label("providers-empty")
			}

			SaveBar(p, SaveBarProps{
				Zh: props.Zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "providers", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

// pmAddProvider renders the Add Provider button and its anchored adapter Popover.
func pmAddProvider(p design.Palette, props ModelProvidersPanelProps) {
	picker := func() {
		myui.Column().
			Label("provider-add-picker").
			Style(style.Width(style.Percent(100)), style.Gap(2)).
			Children(func() {
				for _, a := range protocol.AllProviderConnectionAdapters {
					adapter := a
					design.ActionButton(ProviderAdapterName(adapter), design.ButtonGhost, p).
						Label("provider-add-" + string(adapter)).
						Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
						OnClick(func() {
							if props.AddOpen != nil {
								props.AddOpen.Set(false)
							}
							if props.OnAddProvider != nil {
								props.OnAddProvider(adapter)
							}
						})
				}
			})
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			caption(p, locales.SettingsConfigureApiKeysAcross(), 12, 400, p.Muted)
			addBtn := design.ActionButtonWithIcon("add", tr(props.Zh, "Add Provider", "添加服务商"), design.ButtonSecondary, p).
				Label("provider-add").
				OnClick(func() {
					if props.AddOpen != nil {
						props.AddOpen.Set(!props.AddOpen.Peek())
					}
				})
			if props.AddOpen != nil {
				endPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
				design.Popover(addBtn, props.AddOpen, design.PopoverOptions{Width: 240, Placement: &endPlace}, picker, p)
			}
		})
		if props.AddOpen == nil {
			picker()
		}
	})
}

// pmConnectionCard renders one connection inside an Active / Idle group.
func pmConnectionCard(p design.Palette, props ModelProvidersPanelProps, c protocol.ProviderConnection, last, firstOfAdapter bool, siblings int) {
	id := c.Id
	attrs := []style.Attr{style.Width(style.Percent(100)), style.Gap(0)}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	statusText, statusTone := pmVerifyTag(props.Zh, c)
	verifying := props.VerifyingID == id
	canRemove := siblings > 1 || id != string(c.Adapter)

	myui.Column().Label("provider-card-" + id).Style(attrs...).Children(func() {
		// Header: title, adapter, verification status, enable switch.
		myui.Row().Style(
			style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(8), style.Align(style.Center),
		).Children(func() {
			design.Ellipsis(pmConnTitle(c), design.RoleHeading, p, style.MinWidth(0))
			design.Tag(ProviderAdapterName(c.Adapter), design.TagToneNeutral, p).Label("provider-adapter-" + id)
			design.Tag(statusText, statusTone, p).Label("provider-status-" + id)
			myui.Box().Style(style.Grow(1))
			if sw := props.EnabledDrafts.Bind(id); sw != nil {
				design.Switch(sw, tr(props.Zh, "Enable "+pmConnTitle(c), "启用 "+pmConnTitle(c)), p).Label("provider-enabled-" + id)
			}
		})

		if sig := props.NameDrafts.Bind(id); sig != nil {
			InputRow(p, tr(props.Zh, "Connection name", "连接名称"), "", ProviderAdapterName(c.Adapter), "provider-name-"+id, sig, false)
		}
		KeyRow(p, KeyRowProps{
			Zh:          props.Zh,
			Title:       tr(props.Zh, "API key", "API 密钥"),
			Status:      c.Key,
			Draft:       props.KeyDrafts.Bind(id),
			Placeholder: tr(props.Zh, "Paste a key to replace the saved one", "粘贴密钥以替换已保存的密钥"),
			TestID:      "provider-key-" + id,
			Removing:    props.RemovingKeys[id],
			OnRemove: func(removing bool) {
				if props.OnRemoveKey != nil {
					props.OnRemoveKey(id, removing)
				}
			},
		})
		if sig := props.BaseURLDrafts.Bind(id); sig != nil {
			InputRow(p, tr(props.Zh, "Base URL", "接口地址"), tr(props.Zh, "Leave empty for the default endpoint.", "留空使用默认端点。"), "https://", "provider-baseurl-"+id, sig, false)
		}

		if c.Verification != nil && c.Verification.Status == protocol.ProviderVerificationStatusFailed {
			msg := tr(props.Zh, "Verification failed", "验证失败")
			if c.Verification.Error != nil && *c.Verification.Error != "" {
				msg = *c.Verification.Error
			}
			myui.Row().
				Label("provider-verify-error-"+id).
				Style(
					style.Width(style.Percent(100)), style.Padding(8, 16, 8, 16), style.Gap(8), style.Align(style.Center),
					style.Background(p.Berry.Alpha(0.1)),
				).
				Children(func() {
					design.Icon("warn", 14, p.Berry)
					caption(p, msg, 12, 400, p.Berry)
				})
		}

		// Actions.
		myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			verifyLabel := locales.SettingsVerify()
			if verifying {
				design.Spinner(14, p.Muted)
				verifyLabel = tr(props.Zh, "Verifying…", "验证中…")
			}
			design.ActionButton(verifyLabel, design.ButtonSecondary, p).
				Label("provider-verify-" + id).
				OnClick(func() {
					if props.OnVerify != nil && !verifying && !props.Busy {
						props.OnVerify(id)
					}
				})
			myui.Box().Style(style.Grow(1))
			if firstOfAdapter {
				design.ActionButtonWithIcon("add", tr(props.Zh, "Add Connection", "添加连接"), design.ButtonGhost, p).
					Label("provider-add-connection-" + string(c.Adapter)).
					OnClick(func() {
						if props.OnAddConnection != nil {
							props.OnAddConnection(c.Adapter)
						}
					})
			}
			if canRemove {
				design.ActionButton(tr(props.Zh, "Remove", "移除"), design.ButtonDanger, p).
					Label("provider-remove-" + id).
					OnClick(func() {
						if props.OnRemoveConnection != nil {
							props.OnRemoveConnection(id)
						}
					})
			}
		})

		pmModelChips(p, props.Zh, c)
	})
}

// pmModelChips lists the discovered models of a connection: id, capability tags, context window.
func pmModelChips(p design.Palette, zh bool, c protocol.ProviderConnection) {
	if len(c.Models) == 0 {
		return
	}
	shown := c.Models
	if len(shown) > providerModelChipLimit {
		shown = shown[:providerModelChipLimit]
	}
	myui.Row().
		Label("provider-models-"+c.Id).
		Style(style.Width(style.Percent(100)), style.Padding(0, 16, 12, 16), style.Gap(6), style.Wrap(true)).
		Children(func() {
			for _, m := range shown {
				model := m
				myui.Row().
					Label("provider-model-"+c.Id+"-"+model.Id).
					Style(
						style.Gap(6), style.Align(style.Center), style.PaddingX(8), style.Height(24),
						style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
						style.BorderWidth(1), style.BorderColor(p.Line),
					).
					Children(func() {
						mono(p, model.Id, 11, p.Ink)
						for _, cp := range model.Capabilities {
							design.Tag(pmCapabilityLabel(cp), pmCapabilityTone(cp), p)
						}
						if model.ContextWindow != nil && *model.ContextWindow > 0 {
							caption(p, pmContextWindow(*model.ContextWindow), 11, 400, p.Faint)
						}
					})
			}
			if extra := len(c.Models) - len(shown); extra > 0 {
				caption(p, tr(zh, fmt.Sprintf("+%d more", extra), fmt.Sprintf("另有 %d 个", extra)), 11, 400, p.Faint).Label("provider-models-more-" + c.Id)
			}
		})
}

// pmModelsFor lists the (connection, model) pairs that can serve a scene, honouring the
// scene's required capability and skipping disabled/keyless connections.
func pmModelsFor(conns []protocol.ProviderConnection, scene protocol.ProviderScene) []protocol.ProviderBinding {
	want := scene.RequiredCapability()
	var out []protocol.ProviderBinding
	for _, c := range conns {
		if !pmConnActive(c) {
			continue
		}
		for _, m := range c.Models {
			if slices.Contains(m.Capabilities, want) {
				out = append(out, protocol.ProviderBinding{Connection: c.Id, Model: m.Id})
			}
		}
	}
	return out
}
