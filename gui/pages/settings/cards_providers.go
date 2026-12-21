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

// providerModelChipLimit caps the discovered-model chips drawn per provider card;
// the remainder is summarised as "+N more".
const providerModelChipLimit = 12

// ModelProvidersPanelProps configures the pure Model Providers settings panel.
//
// Every signal is caller-owned: per-provider drafts are resolved through FieldSource /
// BoolSource keyed by the provider ID, and the panel never allocates signals while rendering.
type ModelProvidersPanelProps struct {
	Zh        bool
	Providers []protocol.Provider
	Readiness map[protocol.Feature]protocol.Readiness

	// KeyDrafts, BaseURLDrafts, NameDrafts and CustomModelDrafts are keyed by provider ID.
	// EnabledDrafts is the per-provider enable switch (keyed by provider ID).
	KeyDrafts         FieldSource
	BaseURLDrafts     FieldSource
	NameDrafts        FieldSource
	CustomModelDrafts FieldSource
	EnabledDrafts     BoolSource

	// AddOpen expands the provider kind picker under the Add Provider button.
	// When nil the picker is always shown.
	AddOpen *myui.Signal[bool]

	// ExpandedID enables compact accordion mode when non-nil: only the provider matching
	// ExpandedID.Get() expands its inline key/URL editor drawer (nil renders all cards open).
	ExpandedID *myui.Signal[string]

	FocusID      string
	FailedID     string
	RemovingKeys map[string]bool // provider ID -> saved key staged for removal
	VerifyingID  string          // provider currently being verified ("" = none)

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnAddProvider    func(kind protocol.ProviderKind)
	OnRemoveProvider func(id string)
	OnRemoveKey      func(id string, removing bool)
	OnToggleEnabled  func(id string, enabled bool)
	OnAddModel       func(id, modelID string)
	OnRemoveModel    func(id, modelID string)
	OnVerify         func(id string)
	OnSave           func()
	OnUndo           func()
	OnFix            func(tab string, missing protocol.Missing)
}

var providerKindNames = map[protocol.ProviderKind]string{
	protocol.ProviderKindDeepSeek:     "DeepSeek",
	protocol.ProviderKindMiniMax:      "MiniMax",
	protocol.ProviderKindMoss:         "MOSS",
	protocol.ProviderKindKimi:         "Kimi",
	protocol.ProviderKindOpenRouter:   "OpenRouter",
	protocol.ProviderKindQwen:         "Qwen",
	protocol.ProviderKindZhipu:        "Zhipu",
	protocol.ProviderKindSiliconFlow:  "SiliconFlow",
	protocol.ProviderKindDoubao:       "Doubao",
	protocol.ProviderKindOpenAi:       "OpenAI",
	protocol.ProviderKindAnthropic:    "Anthropic",
	protocol.ProviderKindGemini:       "Gemini",
	protocol.ProviderKindGrok:         "Grok",
	protocol.ProviderKindCustomOpenAi: "Custom OpenAI",
}

// ProviderKindName returns the human brand name of a provider kind.
func ProviderKindName(k protocol.ProviderKind) string {
	if name, ok := providerKindNames[k]; ok {
		return name
	}
	return string(k)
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

// pmProviderActive reports whether a provider belongs in the "Active" group.
func pmProviderActive(prov protocol.Provider) bool {
	return prov.Enabled && prov.Key.Source != nil && prov.Verification != nil && prov.Verification.Status == protocol.ProviderVerificationStatusVerified
}

func pmProviderTitle(prov protocol.Provider) string {
	if strings.TrimSpace(prov.Name) != "" {
		return prov.Name
	}
	return ProviderKindName(prov.Kind)
}

// pmVerifyTag maps the saved verification state to a concise status tag.
func pmVerifyTag(zh bool, prov protocol.Provider) (string, design.TagTone) {
	switch {
	case prov.Key.Source == nil:
		return tr(zh, "Not configured", "未配置"), design.TagToneNeutral
	case prov.Verification != nil && prov.Verification.Status == protocol.ProviderVerificationStatusVerified:
		if !prov.Enabled {
			return locales.CommonDisabled(), design.TagToneNeutral
		}
		return locales.SetupLocalVerified(), design.TagToneOk
	case prov.Verification != nil && prov.Verification.Status == protocol.ProviderVerificationStatusFailed:
		return tr(zh, "Verification failed", "验证失败"), design.TagToneBad
	case *prov.Key.Source == protocol.KeySourceConfig:
		return tr(zh, "From config", "环境变量"), design.TagToneInfo
	default:
		return tr(zh, "Unverified", "待验证"), design.TagToneWait
	}
}

func pmModelSummaryLine(zh bool, prov protocol.Provider) string {
	if len(prov.Models) == 0 {
		if prov.Key.Source == nil {
			return tr(zh, "Click to configure API key", "点击填入密钥启用")
		}
		return ""
	}
	limit := min(len(prov.Models), 3)
	names := make([]string, 0, limit)
	for i := range limit {
		names = append(names, prov.Models[i].Id)
	}
	s := strings.Join(names, ", ")
	if len(prov.Models) > limit {
		s += "…"
	}
	return s
}

// ModelProvidersPanel renders the Model Providers form: readiness, Active / Idle provider
// groups, the Add Provider picker and the sticky save bar. Root label `settings-providers`.
func ModelProvidersPanel(p design.Palette, props ModelProvidersPanelProps) {
	var active, idle []protocol.Provider
	for _, prov := range props.Providers {
		if pmProviderActive(prov) {
			active = append(active, prov)
		} else {
			idle = append(idle, prov)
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

			card := func(prov protocol.Provider, last bool) {
				pmProviderCard(p, props, prov, last)
			}
			if len(active) > 0 {
				Group(p, locales.SetupLocalVerified(), locales.SetupVerifiedCount(fmt.Sprint(len(active))), func() {
					for i, prov := range active {
						card(prov, i == len(active)-1)
					}
				})
			}
			if len(idle) > 0 {
				Group(p, locales.SetupUnverified(), tr(props.Zh, "Click any row to add an API key", "点击任意行展开配置"), func() {
					for i, prov := range idle {
						card(prov, i == len(idle)-1)
					}
				})
			}
			if len(props.Providers) == 0 {
				caption(p, tr(props.Zh, "No providers yet — add one above.", "还没有模型供应商，请先在上方添加。"), 13, 400, p.Muted).Label("providers-empty")
			}

			SaveBar(p, SaveBarProps{
				Zh: props.Zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "providers", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

// pmAddProvider renders the Add Provider button and its anchored kind Popover with brand logos.
func pmAddProvider(p design.Palette, props ModelProvidersPanelProps) {
	picker := func() {
		myui.Column().
			Label("provider-add-picker").
			Style(style.Width(style.Percent(100)), style.Gap(2)).
			Children(func() {
				for _, k := range protocol.AllProviderKinds {
					kind := k
					myui.ButtonBase().
						Label("provider-add-"+string(kind)).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Height(30),
							style.PaddingX(8),
							style.Gap(8),
							style.Align(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.Background(style.Transparent),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if props.AddOpen != nil {
								props.AddOpen.Set(false)
							}
							if props.OnAddProvider != nil {
								props.OnAddProvider(kind)
							}
						}).
						Children(func() {
							design.ProviderLogo(string(kind), 18, p)
							design.Text(ProviderKindName(kind), design.RoleBody, p, style.SingleLine(true))
						})
				}
			})
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.End)).Children(func() {
			addBtn := design.ActionButtonWithIcon("add", tr(props.Zh, "Add Provider", "新增供应商"), design.ButtonSecondary, p).
				Label("provider-add").
				OnClick(func() {
					if props.AddOpen != nil {
						props.AddOpen.Set(!props.AddOpen.Peek())
					}
				})
			if props.AddOpen != nil {
				endPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
				design.Popover(addBtn, props.AddOpen, design.PopoverOptions{Width: 236, Placement: &endPlace}, picker, p)
			}
		})
		if props.AddOpen == nil {
			picker()
		}
	})
}

// pmProviderCard renders one provider row (with embedded brand logo and accordion drawer when ExpandedID != nil).
func pmProviderCard(p design.Palette, props ModelProvidersPanelProps, prov protocol.Provider, last bool) {
	id := prov.Id
	attrs := []style.Attr{style.Width(style.Percent(100)), style.Gap(0)}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	statusText, statusTone := pmVerifyTag(props.Zh, prov)
	verifying := props.VerifyingID == id
	isBuiltin := id == string(protocol.ProviderKindDeepSeek) || id == string(protocol.ProviderKindMoss)
	canRemove := !isBuiltin
	accordion := props.ExpandedID != nil

	myui.Column().Label("provider-card-" + id).Style(attrs...).Children(func() {
		// Summary row: Brand Logo, Name, Status Tag, Model Preview, Instant Enable Switch, Chevron.
		myui.Row().
			Style(
				style.Width(style.Percent(100)),
				style.MinHeight(48),
				style.Padding(10, 16, 10, 16),
				style.Gap(10),
				style.Align(style.Center),
			).
			Children(func() {
				clickHeader := myui.Row().
					Label("provider-summary-"+id).
					Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Gap(10),
						style.Align(style.Center),
					)
				if accordion {
					clickHeader.Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						if props.ExpandedID.Peek() == id {
							props.ExpandedID.Set("")
						} else {
							props.ExpandedID.Set(id)
						}
					})
				}
				clickHeader.Children(func() {
					design.ProviderLogo(string(prov.Kind), 22, p)
					nameCol := p.Ink
					if !pmProviderActive(prov) {
						nameCol = p.Muted
					}
					design.Text(pmProviderTitle(prov), design.RoleHeading, p, style.TextColor(nameCol), style.SingleLine(true))
					if strings.TrimSpace(prov.Name) != "" && prov.Name != ProviderKindName(prov.Kind) {
						design.Tag(ProviderKindName(prov.Kind), design.TagToneNeutral, p).Label("provider-kind-" + id)
					}
					design.Tag(statusText, statusTone, p).Label("provider-status-" + id)
					if summary := pmModelSummaryLine(props.Zh, prov); summary != "" {
						design.Ellipsis(summary, design.RoleMuted, p, style.FontSize(12), style.Grow(1), style.MinWidth(0))
					} else {
						myui.Box().Style(style.Grow(1))
					}
				})

				if sw := props.EnabledDrafts.Bind(id); sw != nil {
					swEl := design.Switch(sw, tr(props.Zh, "Enable "+pmProviderTitle(prov), "启用 "+pmProviderTitle(prov)), p).Label("provider-enabled-" + id)
					if props.OnToggleEnabled != nil {
						first := true
						myui.Watch(func() bool { return sw.Get() }, func(val, _ bool) {
							if first {
								first = false
								return
							}
							props.OnToggleEnabled(id, val)
						})
					}
					_ = swEl
				}

				if accordion {
					myui.Dynamic(func() {
						open := props.ExpandedID.Get() == id
						chev := "chevronDown"
						if open {
							chev = "chevronUp"
						}
						myui.ButtonBase().
							Style(style.Padding(4), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if props.ExpandedID.Peek() == id {
									props.ExpandedID.Set("")
								} else {
									props.ExpandedID.Set(id)
								}
							}).
							Children(func() { design.Icon(chev, 12, p.Faint) })
					})
				}
			})

		failed := prov.Verification != nil && prov.Verification.Status == protocol.ProviderVerificationStatusFailed
		if failed || props.FailedID == id {
			msg := locales.SetupVerifyInterrupted()
			if failed {
				msg = locales.SetupKeySavedFailed()
			}
			myui.Row().
				Label("provider-verify-error-"+id).
				Style(
					style.Width(style.Percent(100)), style.Padding(8, 16, 8, 16), style.Gap(8), style.Align(style.Center),
					style.Background(p.Berry.Alpha(0.1)),
				).
				Children(func() {
					design.Icon("warn", 14, p.Berry)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						caption(p, msg, 12, 400, p.Berry)
						if failed && prov.Verification.Error != nil {
							design.Ellipsis(*prov.Verification.Error, design.RoleCaption, p, style.TextColor(p.Berry), style.Width(style.Percent(100)))
						}
					})
					design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("provider-retry-" + id).Disabled(props.Busy || props.VerifyingID != "").OnClick(func() {
						if props.OnVerify != nil {
							props.OnVerify(id)
						}
					})
				})
		}

		renderDrawer := func() {
			drawerAttrs := []style.Attr{style.Width(style.Percent(100)), style.Gap(0)}
			if accordion {
				drawerAttrs = append(drawerAttrs,
					style.Background(p.Side),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
				)
			}
			myui.Column().Style(drawerAttrs...).Children(func() {
				if sig := props.NameDrafts.Bind(id); sig != nil {
					InputRow(p, tr(props.Zh, "Name", "供应商名称"), "", ProviderKindName(prov.Kind), "provider-name-"+id, sig, false)
				}
				KeyRow(p, KeyRowProps{
					AutoFocus:   props.FocusID == id,
					Zh:          props.Zh,
					Title:       tr(props.Zh, "API key", "API 密钥"),
					Status:      prov.Key,
					Draft:       props.KeyDrafts.Bind(id),
					Placeholder: tr(props.Zh, "Paste a key to replace the saved one", "粘贴新密钥以保存或替换"),
					TestID:      "provider-key-" + id,
					Removing:    props.RemovingKeys[id],
					OnRemove: func(removing bool) {
						if props.OnRemoveKey != nil {
							props.OnRemoveKey(id, removing)
						}
					},
				})
				if sig := props.BaseURLDrafts.Bind(id); sig != nil {
					urlHint := tr(props.Zh, "Leave empty for the default endpoint.", "留空使用官方默认地址")
					urlPlaceholder := "https://"
					if prov.Kind == protocol.ProviderKindCustomOpenAi {
						urlHint = tr(props.Zh, "Required for OpenAI-compatible relays (e.g. https://relay.example/v1).", "OpenAI 兼容中转必填（如 https://relay.example/v1）")
						urlPlaceholder = "https://relay.example/v1"
					}
					InputRow(p, tr(props.Zh, "Endpoint", "接口地址"), urlHint, urlPlaceholder, "provider-baseurl-"+id, sig, false)
				}

				myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10, 16, 10, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
					verifyLabel := tr(props.Zh, "Save and verify", "保存并验证")
					if !prov.Enabled {
						verifyLabel = locales.SetupEnableAndCheck()
					} else if failed {
						verifyLabel = locales.SetupVerifyAgain()
					}
					if !accordion {
						verifyLabel = locales.SettingsVerify()
					}
					if verifying {
						design.Spinner(14, p.Muted)
						verifyLabel = tr(props.Zh, "Verifying…", "验证中…")
					}
					btnKind := design.ButtonSecondary
					if accordion {
						btnKind = design.ButtonPrimary
					}
					design.ActionButton(verifyLabel, btnKind, p).
						Label("provider-verify-" + id).Disabled(props.VerifyingID != "" || props.Busy).
						OnClick(func() {
							if props.OnVerify != nil && !verifying && !props.Busy {
								props.OnVerify(id)
							}
						})
					myui.Box().Style(style.Grow(1))
					if canRemove {
						design.ActionButton(tr(props.Zh, "Remove", "移除"), design.ButtonDanger, p).
							Label("provider-remove-" + id).
							OnClick(func() {
								if props.OnRemoveProvider != nil {
									props.OnRemoveProvider(id)
								}
							})
					}
				})

				myui.Box().Style(style.Padding(0, 16, 10, 16)).Children(func() {
					caption(p, tr(props.Zh, "Verification queries the free /models endpoint to discover available models (no chat tokens consumed).", "验证将请求上游免费 /models 接口发现可用模型，不消耗对话额度。"), 12, 400, p.Muted)
				})
				pmModelsSection(p, props, prov)
			})
		}

		if accordion {
			myui.Show(func() bool { return props.ExpandedID.Get() == id || verifying }, renderDrawer)
		} else {
			renderDrawer()
		}
	})
}

// pmModelsSection renders the provider's model catalog header, chips, empty guidance, and inline add-model input.
func pmModelsSection(p design.Palette, props ModelProvidersPanelProps, prov protocol.Provider) {
	if prov.Kind == protocol.ProviderKindMoss {
		pmModelChips(p, props, prov)
		return
	}
	myui.Column().
		Style(style.Width(style.Percent(100)), style.Gap(0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Padding(10, 16, 6, 16), style.Gap(8), style.Align(style.Center)).
				Children(func() {
					design.Text(tr(props.Zh, "Models", "模型列表"), design.RoleHeading, p, style.FontSize(12))
					caption(p, fmt.Sprintf("%d", len(prov.Models)), 11, 500, p.Faint)
				})
			if len(prov.Models) > 0 {
				pmModelChips(p, props, prov)
			} else {
				myui.Box().Style(style.Padding(0, 16, 8, 16)).Children(func() {
					caption(p, tr(props.Zh, "No models yet. Click Save and verify to discover from /models, or add model IDs below.", "暂无模型。点击“保存并验证”自动从 /models 发现，或在下方手动添加模型 ID。"), 12, 400, p.Muted).
						Label("provider-models-empty-" + prov.Id)
				})
			}
			pmCustomModelInput(p, props, prov)
		})
}

// pmModelChips lists the discovered and custom models of a provider: id, capability tags, context window.
func pmModelChips(p design.Palette, props ModelProvidersPanelProps, prov protocol.Provider) {
	if len(prov.Models) == 0 {
		return
	}
	zh := props.Zh
	shown := prov.Models
	if len(shown) > providerModelChipLimit {
		shown = shown[:providerModelChipLimit]
	}
	myui.Row().
		Label("provider-models-"+prov.Id).
		Style(style.Width(style.Percent(100)), style.Padding(0, 16, 12, 16), style.Gap(6), style.Wrap(true)).
		Children(func() {
			for _, m := range shown {
				model := m
				myui.Row().
					Label("provider-model-"+prov.Id+"-"+model.Id).
					Style(
						style.Gap(6), style.Align(style.Center), style.PaddingX(8), style.Height(24),
						style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
						style.BorderWidth(1), style.BorderColor(p.Line),
					).
					Children(func() {
						mono(p, model.Id, 11, p.Ink)
						for _, cp := range model.Capabilities {
							design.Tag(string(cp), pmCapabilityTone(cp), p)
						}
						if model.ContextWindow != nil && *model.ContextWindow > 0 {
							caption(p, pmContextWindow(*model.ContextWindow), 11, 400, p.Faint)
						}
						if props.OnRemoveModel != nil {
							mid := model.Id
							myui.ButtonBase().
								Label("provider-model-remove-"+prov.Id+"-"+mid).
								Style(style.Padding(2), style.Cursor(style.CursorPointer)).
								OnClick(func() { props.OnRemoveModel(prov.Id, mid) }).
								Children(func() { design.Icon("close", 10, p.Faint) })
						}
					})
			}
			if extra := len(prov.Models) - len(shown); extra > 0 {
				caption(p, tr(zh, fmt.Sprintf("+%d more", extra), fmt.Sprintf("另有 %d 个", extra)), 11, 400, p.Faint).Label("provider-models-more-" + prov.Id)
			}
		})
}

func pmCustomModelInput(p design.Palette, props ModelProvidersPanelProps, prov protocol.Provider) {
	if props.CustomModelDrafts == nil || props.OnAddModel == nil || prov.Kind == protocol.ProviderKindMoss {
		return
	}
	sig := props.CustomModelDrafts.Bind(prov.Id)
	if sig == nil {
		return
	}
	submit := func() {
		mid := strings.TrimSpace(sig.Peek())
		if mid == "" {
			return
		}
		sig.Set("")
		props.OnAddModel(prov.Id, mid)
	}
	myui.Row().
		Label("provider-custom-model-"+prov.Id).
		Style(style.Width(style.Percent(100)), style.Padding(0, 16, 12, 16), style.Gap(8), style.Align(style.Center)).
		Children(func() {
			inp := design.TextField(sig, tr(props.Zh, "Add model ID (e.g. gpt-5, claude-sonnet-4)…", "手动添加模型 ID（如 gpt-5、claude-sonnet-4）…"), p)
			inp.Label("provider-add-model-input-"+prov.Id).Style(style.Grow(1), style.MinWidth(0), style.Height(28), design.FontMono(), style.FontSize(11.5))
			inp.OnSubmit(submit)
			design.ActionButtonWithIcon("add", tr(props.Zh, "Add Model", "添加模型"), design.ButtonSecondary, p).
				Label("provider-add-model-btn-" + prov.Id).
				Disabled(props.Busy).
				OnClick(submit)
		})
}

// pmModelsFor lists the (provider, model) pairs that can serve a scene, honouring the
// scene's required capability and skipping disabled/keyless providers.
func pmModelsFor(providers []protocol.Provider, scene protocol.ProviderScene) []protocol.ProviderBinding {
	want := scene.RequiredCapability()
	var out []protocol.ProviderBinding
	for _, prov := range providers {
		if !pmProviderActive(prov) {
			continue
		}
		for _, m := range prov.Models {
			if slices.Contains(m.Capabilities, want) {
				out = append(out, protocol.ProviderBinding{Provider: prov.Id, Model: m.Id})
			}
		}
	}
	return out
}
