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

// modelsPickerLimit caps how many matching models a scene picker lists at once.
const modelsPickerLimit = 10

// ModelsPolicyPanelProps configures the pure Models (scene binding + fallback policy) panel.
//
// Picker state is caller-owned: PickerOpen / PickerQuery are keyed "<scene>:bind" for the
// primary-binding picker and "<scene>:fallback" for the fallback picker. A nil source keeps the
// corresponding picker closed.
type ModelsPolicyPanelProps struct {
	Zh        bool
	Providers []protocol.Provider
	Readiness map[protocol.Feature]protocol.Readiness

	// Bindings holds the primary binding of each scene; absent means "not set".
	// BindingsFromStatus derives it from a protocol.ProviderStatus.
	Bindings map[protocol.ProviderScene]protocol.ProviderBinding
	// Policies carries the ordered fallbacks (and the orchestrator web-search flag) per scene.
	Policies []protocol.ProviderScenePolicy

	PickerOpen  BoolSource
	PickerQuery FieldSource

	// AdvancedOpen enables progressive disclosure on the Models page when non-nil:
	// only the 3 core daily scenes (Orchestrator, Vision, Image) render by default, and clicking
	// "高级路由 ▾" expands the remaining 7 granular sub-scenes & fallback chains.
	AdvancedOpen *myui.Signal[bool]

	// WebSearchOn is the caller-owned orchestrator `webSearch` toggle.
	WebSearchOn *myui.Signal[bool]

	// Deep Web Search block.
	SearchEngine       protocol.WebSearchEngine
	SearchKeyStatus    protocol.KeyStatus
	SearchKeyDraft     *myui.Signal[string]
	SearchKeyRemoving  bool
	SearchBaseURLDraft *myui.Signal[string]
	SearchBaseURLSet   bool // a base URL is already saved/drafted: show the field even for non-searxng engines

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnVerifyProvider  func(id, picker string)
	UndoScene         protocol.ProviderScene
	OnUndoSwitch      func()
	OnBind            func(scene protocol.ProviderScene, b protocol.ProviderBinding)
	OnClearBinding    func(scene protocol.ProviderScene)
	OnFallbackAdd     func(scene protocol.ProviderScene, b protocol.ProviderBinding)
	OnFallbackMove    func(scene protocol.ProviderScene, index, delta int) // delta is -1 (up) or +1 (down)
	OnFallbackRemove  func(scene protocol.ProviderScene, index int)
	OnSelectEngine    func(engine protocol.WebSearchEngine)
	OnRemoveSearchKey func(removing bool)
	OnSave            func()
	OnUndo            func()
	OnFix             func(tab string, missing protocol.Missing)
}

// BindingsFromStatus lifts the per-scene primary bindings out of a provider status snapshot.
func BindingsFromStatus(s protocol.ProviderStatus) map[protocol.ProviderScene]protocol.ProviderBinding {
	out := map[protocol.ProviderScene]protocol.ProviderBinding{}
	for scene, b := range map[protocol.ProviderScene]*protocol.ProviderBinding{
		protocol.ProviderSceneOrchestrator:  s.Orchestrator,
		protocol.ProviderScenePolish:        s.Polish,
		protocol.ProviderSceneTranscription: s.Transcription,
		protocol.ProviderSceneSpeech:        s.Speech,
		protocol.ProviderSceneSpeakers:      s.Speakers,
		protocol.ProviderSceneVoiceDesign:   s.VoiceDesign,
		protocol.ProviderSceneLive:          s.Live,
		protocol.ProviderSceneVision:        s.Vision,
		protocol.ProviderSceneUnderstanding: s.Understanding,
		protocol.ProviderSceneImage:         s.Image,
	} {
		if b != nil {
			out[scene] = *b
		}
	}
	return out
}

type modelsSceneGroup struct {
	title, note string
	scenes      []protocol.ProviderScene
}

func modelsSceneGroups(zh bool) []modelsSceneGroup {
	return []modelsSceneGroup{
		{tr(zh, "Chat", "对话"), tr(zh, "Reasoning and rewriting", "推理与润色"),
			[]protocol.ProviderScene{protocol.ProviderSceneOrchestrator, protocol.ProviderScenePolish}},
		{tr(zh, "Speech", "语音"), tr(zh, "Dictation and read-aloud", "听写与朗读"),
			[]protocol.ProviderScene{protocol.ProviderSceneTranscription, protocol.ProviderSceneSpeech}},
		{tr(zh, "Voices & Live", "声音与实时"), tr(zh, "Characters and realtime calls", "角色声音与实时通话"),
			[]protocol.ProviderScene{protocol.ProviderSceneSpeakers, protocol.ProviderSceneVoiceDesign, protocol.ProviderSceneLive}},
		{tr(zh, "Vision & Media", "视觉与媒体"), tr(zh, "Seeing, understanding and drawing", "看图、理解与生成"),
			[]protocol.ProviderScene{protocol.ProviderSceneVision, protocol.ProviderSceneUnderstanding, protocol.ProviderSceneImage}},
	}
}

// SceneLabel returns the concise <=4-char human title of a provider scene.
func SceneLabel(zh bool, s protocol.ProviderScene) string {
	switch s {
	case protocol.ProviderSceneOrchestrator:
		return tr(zh, "Primary Chat (Vivian)", "主力对话（Vivian）")
	case protocol.ProviderScenePolish:
		return tr(zh, "Polish", "文本润色")
	case protocol.ProviderSceneTranscription:
		return tr(zh, "Transcription", "语音转写")
	case protocol.ProviderSceneSpeech:
		return tr(zh, "Speech", "语音合成")
	case protocol.ProviderSceneSpeakers:
		return tr(zh, "Speakers", "说话音色")
	case protocol.ProviderSceneVoiceDesign:
		return tr(zh, "Voice design", "声音设计")
	case protocol.ProviderSceneLive:
		return tr(zh, "Live", "实时对话")
	case protocol.ProviderSceneVision:
		return tr(zh, "Vision", "视觉理解")
	case protocol.ProviderSceneUnderstanding:
		return tr(zh, "Understanding", "媒体理解")
	case protocol.ProviderSceneImage:
		return tr(zh, "Image", "图像生成")
	default:
		return string(s)
	}
}

func findProviderByID(providers []protocol.Provider, id string) (protocol.Provider, bool) {
	for _, item := range providers {
		if item.Id == id {
			return item, true
		}
	}
	return protocol.Provider{}, false
}

func modelsBindingKind(providers []protocol.Provider, b protocol.ProviderBinding) string {
	if item, ok := findProviderByID(providers, b.Provider); ok {
		return string(item.Kind)
	}
	return b.Provider
}

func modelsSceneHint(zh bool, s protocol.ProviderScene) string {
	if s == protocol.ProviderSceneOrchestrator {
		return tr(zh, "Default provider & model for Vivian and built-in chat", "Vivian 与内置主力对话默认使用的模型商与模型")
	}
	return tr(zh, "Needs a "+string(s.RequiredCapability())+" model", "需要 "+string(s.RequiredCapability())+" 模型")
}

var searchEngineLabels = map[protocol.WebSearchEngine]string{
	protocol.WebSearchEngineTavily:  "Tavily",
	protocol.WebSearchEngineExa:     "Exa",
	protocol.WebSearchEngineBrave:   "Brave",
	protocol.WebSearchEngineBocha:   "Bocha",
	protocol.WebSearchEngineSearxng: "SearXNG",
}

func modelsEngineLabel(zh bool, e protocol.WebSearchEngine) string {
	if e == protocol.WebSearchEngineAuto {
		return tr(zh, "Auto", "自动")
	}
	if lbl, ok := searchEngineLabels[e]; ok {
		return lbl
	}
	return string(e)
}

// modelsBindingText renders "<provider> · <model>".
func modelsBindingText(providers []protocol.Provider, b protocol.ProviderBinding) string {
	name := b.Provider
	if item, ok := findProviderByID(providers, b.Provider); ok {
		name = pmProviderTitle(item)
	}
	return name + " · " + b.Model
}

// ModelsPolicyPanel renders the Models routing form: readiness, core default scenes (with progressive
// disclosure for granular sub-scenes when AdvancedOpen != nil), and Deep Web Search.
func ModelsPolicyPanel(p design.Palette, props ModelsPolicyPanelProps) {
	fallbacks := map[protocol.ProviderScene][]protocol.ProviderBinding{}
	for _, pol := range props.Policies {
		fallbacks[pol.Scene] = pol.Fallbacks
	}

	myui.Column().
		Label("settings-models").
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
				SelfTab:            "models",
				OnFix:              props.OnFix,
			})

			if props.AdvancedOpen != nil {
				coreScenes := []protocol.ProviderScene{
					protocol.ProviderSceneOrchestrator,
					protocol.ProviderSceneVision,
					protocol.ProviderSceneImage,
				}
				advScenes := []protocol.ProviderScene{
					protocol.ProviderScenePolish,
					protocol.ProviderSceneUnderstanding,
					protocol.ProviderSceneLive,
					protocol.ProviderSceneSpeech,
					protocol.ProviderSceneTranscription,
					protocol.ProviderSceneSpeakers,
					protocol.ProviderSceneVoiceDesign,
				}
				Group(p, tr(props.Zh, "Default Models", "默认模型"), tr(props.Zh, "Instant apply", "即选即生效"), func() {
					for _, sc := range coreScenes {
						modelsSceneRow(p, props, sc, fallbacks[sc], false)
					}
					myui.Dynamic(func() {
						open := props.AdvancedOpen.Get()
						rightTxt := tr(props.Zh, "Advanced routing", "高级路由")
						chev := "chevronDown"
						if open {
							rightTxt = tr(props.Zh, "Hide routing", "收起路由")
							chev = "chevronUp"
						}
						myui.ButtonBase().
							Label("models-advanced-toggle").
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Padding(10, 16, 10, 16),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Background(p.Side),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								props.AdvancedOpen.Set(!props.AdvancedOpen.Peek())
							}).
							Children(func() {
								caption(p, tr(props.Zh, "Sub-scene overrides & fallback chains", "细分场景覆盖与容灾回退"), 12.5, 400, p.Muted)
								myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
									caption(p, rightTxt, 12, design.FontWeightMedium, p.Ink)
									design.Icon(chev, 11.5, p.Ink)
								})
							})
					})
					myui.Show(func() bool { return props.AdvancedOpen.Get() }, func() {
						myui.Column().
							Style(style.Width(style.Percent(100)), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).
							Children(func() {
								for i, sc := range advScenes {
									modelsSceneRow(p, props, sc, fallbacks[sc], i == len(advScenes)-1)
								}
							})
					})
				})
			} else {
				for _, g := range modelsSceneGroups(props.Zh) {
					grp := g
					Group(p, grp.title, grp.note, func() {
						for i, scene := range grp.scenes {
							modelsSceneRow(p, props, scene, fallbacks[scene], i == len(grp.scenes)-1)
						}
					})
				}
			}

			modelsSearchGroup(p, props)

			SaveBar(p, SaveBarProps{
				Zh: props.Zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "models", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

func modelsSceneRow(p design.Palette, props ModelsPolicyPanelProps, scene protocol.ProviderScene, fb []protocol.ProviderBinding, last bool) {
	sid := string(scene)
	binding, bound := props.Bindings[scene]
	attrs := []style.Attr{style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(8)}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Column().Label("models-scene-" + sid).Style(attrs...).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				caption(p, SceneLabel(props.Zh, scene), 13.5, design.FontWeightRegular, p.Ink)
				caption(p, modelsSceneHint(props.Zh, scene), 12, 400, p.Muted)
			})
			if bound {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					design.ProviderLogo(modelsBindingKind(props.Providers, binding), 16, p)
					design.Tag(modelsBindingText(props.Providers, binding), design.TagToneOk, p).Label("models-binding-" + sid)
				})
			} else {
				inheritTxt := tr(props.Zh, "Not set", "未设置")
				if props.AdvancedOpen != nil && scene != protocol.ProviderSceneOrchestrator && scene != protocol.ProviderSceneVision && scene != protocol.ProviderSceneImage {
					inheritTxt = tr(props.Zh, "Auto inherit", "自动继承")
				}
				design.Tag(inheritTxt, design.TagToneNeutral, p).Label("models-binding-" + sid)
			}
			pickBtn := design.ActionButton(tr(props.Zh, "Choose", "选择"), design.ButtonSecondary, p).
				Label("models-pick-" + sid).
				OnClick(func() { modelsTogglePicker(props.PickerOpen, sid+":bind") })
			modelsPicker(pickBtn, p, props, scene, "bind", "models-option-", func(b protocol.ProviderBinding) {
				if props.OnBind != nil {
					props.OnBind(scene, b)
				}
			})
			if bound {
				design.ActionButton(tr(props.Zh, "Clear", "清除"), design.ButtonGhost, p).
					Label("models-clear-" + sid).
					OnClick(func() {
						if props.OnClearBinding != nil {
							props.OnClearBinding(scene)
						}
					})
			}
		})

		if props.UndoScene == scene && !props.Dirty && props.OnUndoSwitch != nil {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(10), style.Justify(style.End)).Children(func() {
				design.Text(locales.NotesSaved(), design.RoleMuted, p, style.TextColor(p.OkInk)).Label("models-switch-saved")
				design.ActionButton(locales.SetupUndoModel(), design.ButtonSecondary, p).Label("models-undo-switch").Disabled(props.Busy).OnClick(props.OnUndoSwitch)
			})
		}

		if scene == protocol.ProviderSceneOrchestrator && props.WebSearchOn != nil {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					caption(p, tr(props.Zh, "Web search", "联网搜索"), 13, design.FontWeightRegular, p.Ink)
					caption(p, tr(props.Zh, "Let the orchestrator search the web while answering.", "允许编排器在回答时联网搜索。"), 12, 400, p.Muted)
				})
				design.Switch(props.WebSearchOn, tr(props.Zh, "Web search", "联网搜索"), p).Label("models-websearch")
			})
		}

		if props.AdvancedOpen == nil || props.AdvancedOpen.Peek() || len(fb) > 0 {
			modelsFallbacks(p, props, scene, fb)
		}
	})
}

func modelsFallbacks(p design.Palette, props ModelsPolicyPanelProps, scene protocol.ProviderScene, fb []protocol.ProviderBinding) {
	sid := string(scene)
	myui.Column().Label("models-fallbacks-"+sid).Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
			caption(p, tr(props.Zh, "Fallbacks", "备用模型"), 12, design.FontWeightRegular, p.Muted)
			myui.Box().Style(style.Grow(1))
			addFbBtn := design.ActionButtonWithIcon("add", tr(props.Zh, "Add fallback", "添加备用"), design.ButtonGhost, p).
				Label("models-fallback-add-" + sid).
				OnClick(func() { modelsTogglePicker(props.PickerOpen, sid+":fallback") })
			modelsPicker(addFbBtn, p, props, scene, "fallback", "models-fb-option-", func(b protocol.ProviderBinding) {
				if props.OnFallbackAdd != nil {
					props.OnFallbackAdd(scene, b)
				}
			})
		})
		for i, b := range fb {
			idx, bind := i, b
			myui.Row().
				Label(fmt.Sprintf("models-fallback-%s-%d", sid, idx)).
				Style(
					style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center),
					style.PaddingX(10), style.Height(30), style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
				).
				Children(func() {
					caption(p, fmt.Sprintf("%d", idx+1), 11, design.FontWeightRegular, p.Faint)
					design.Ellipsis(modelsBindingText(props.Providers, bind), design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
					if idx > 0 {
						design.IconButton("moveUp", tr(props.Zh, "Move up", "上移"), false, p).
							Label(fmt.Sprintf("models-fallback-up-%s-%d", sid, idx)).
							OnClick(func() {
								if props.OnFallbackMove != nil {
									props.OnFallbackMove(scene, idx, -1)
								}
							})
					}
					if idx < len(fb)-1 {
						design.IconButton("moveDown", tr(props.Zh, "Move down", "下移"), false, p).
							Label(fmt.Sprintf("models-fallback-down-%s-%d", sid, idx)).
							OnClick(func() {
								if props.OnFallbackMove != nil {
									props.OnFallbackMove(scene, idx, +1)
								}
							})
					}
					design.IconButton("close", tr(props.Zh, "Remove fallback", "移除备用"), false, p).
						Label(fmt.Sprintf("models-fallback-remove-%s-%d", sid, idx)).
						OnClick(func() {
							if props.OnFallbackRemove != nil {
								props.OnFallbackRemove(scene, idx)
							}
						})
				})
		}
	})
}

func modelsTogglePicker(src BoolSource, key string) {
	if open := src.Bind(key); open != nil {
		open.Set(!open.Peek())
	}
}

// modelsPicker renders the searchable (provider, model) option list inside an anchored Popover.
// Options are the models whose capabilities include the scene's required capability.
// Prefer a saved but unverified key, then a provider with the requested capability.
func modelsSetupTarget(providers []protocol.Provider, scene protocol.ProviderScene) (protocol.Provider, bool) {
	var best protocol.Provider
	bestScore := -1
	for _, item := range providers {
		if pmProviderActive(item) {
			continue
		}
		score := 0
		for _, m := range item.Models {
			if slices.Contains(m.Capabilities, scene.RequiredCapability()) {
				score = 2
				break
			}
		}
		if item.Key.Source != nil {
			score++
		}
		if score > bestScore {
			best = item
			bestScore = score
		}
	}
	return best, bestScore >= 0
}

func modelsPicker(anchor myui.Element, p design.Palette, props ModelsPolicyPanelProps, scene protocol.ProviderScene, mode, labelPrefix string, pick func(protocol.ProviderBinding)) {
	key := string(scene) + ":" + mode
	open := props.PickerOpen.Bind(key)
	if open == nil {
		return
	}
	all := pmModelsFor(props.Providers, scene)
	query := props.PickerQuery.Bind(key)
	endPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
	design.Popover(anchor, open, design.PopoverOptions{Width: 340, Placement: &endPlace}, func() {
		myui.Column().
			Label("models-picker-"+key).
			Style(style.Width(style.Percent(100)), style.Padding(2), style.Gap(6)).
			Children(func() {
				cursor := myui.NewSignal(0)
				var visible []protocol.ProviderBinding
				if query != nil {
					filter := design.TextField(query, tr(props.Zh, "Filter models…", "筛选模型…"), p)
					filter.Label("models-filter-" + key).Style(style.Width(style.Percent(100))).AutoFocus()
					filter.OnTextKey(func(k myui.TextKey) bool {
						if len(visible) == 0 {
							return false
						}
						idx := min(cursor.Peek(), len(visible)-1)
						switch k.Key {
						case myui.KeyUp:
							cursor.Set((idx + len(visible) - 1) % len(visible))
						case myui.KeyDown:
							cursor.Set((idx + 1) % len(visible))
						case myui.KeyEnter:
							b := visible[idx]
							open.Set(false)
							pick(b)
						default:
							return false
						}
						return true
					})
					myui.Watch(func() string { return query.Get() }, func(_, _ string) { cursor.Set(0) })
				}
				myui.Dynamic(func() {
					rawQ := ""
					if query != nil {
						rawQ = strings.TrimSpace(query.Get())
					}
					q := strings.ToLower(rawQ)
					var matches []protocol.ProviderBinding
					for _, b := range all {
						if q == "" || strings.Contains(strings.ToLower(modelsBindingText(props.Providers, b)), q) {
							matches = append(matches, b)
						}
					}
					visible = nil
					if len(matches) == 0 {
						if len(all) > 0 {
							caption(p, locales.SetupNoFilterMatches(), 12, 400, p.Muted).Label("models-empty-" + key)
							return
						}
						if scene.RequiredCapability() == protocol.ModelCapabilityChat {
							for _, item := range props.Providers {
								if pmProviderActive(item) && item.Kind != protocol.ProviderKindMoss {
									target := item
									if props.OnVerifyProvider != nil {
										design.ActionButton(
											tr(props.Zh, "Add models in "+pmProviderTitle(target), "去 "+pmProviderTitle(target)+" 添加模型"),
											design.ButtonPrimary, p,
										).Label("models-add-models-" + target.Id).OnClick(func() {
											open.Set(false)
											props.OnVerifyProvider(target.Id, key)
										})
									}
									caption(p, tr(props.Zh, "This provider has no models yet. Add models in Model Providers first.", "该供应商下暂无模型，请先在模型服务商页添加模型。"), 12, 400, p.Muted).Label("models-empty-" + key)
									return
								}
							}
						}
						if target, ok := modelsSetupTarget(props.Providers, scene); ok && props.OnVerifyProvider != nil {
							design.ActionButton(locales.SetupVerifyProvider(pmProviderTitle(target)), design.ButtonPrimary, p).Label("models-verify-" + target.Id).OnClick(func() {
								open.Set(false)
								props.OnVerifyProvider(target.Id, key)
							})
						}
						caption(p, tr(props.Zh, "No matching models. Verify a provider first.", "没有匹配的模型，请先验证服务商。"), 12, 400, p.Muted).Label("models-empty-" + key)
						return
					}
					visible = matches
					if len(visible) > modelsPickerLimit {
						visible = visible[:modelsPickerLimit]
					}
					idx := min(cursor.Get(), len(visible)-1)
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
						for i, b := range visible {
							bg := style.Transparent
							if idx == i {
								bg = p.Hover
							}
							text := modelsBindingText(props.Providers, b)
							myui.ButtonBase().
								Label(labelPrefix+string(scene)+"-"+b.Provider+"-"+b.Model).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Height(30),
									style.PaddingX(8),
									style.Gap(8),
									style.Align(style.Center),
									style.Radius(design.DefaultRadii.MD),
									style.Background(bg),
									style.Hover(style.Background(p.Hover)),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									open.Set(false)
									pick(b)
								}).
								Children(func() {
									if idx == i {
										design.Icon("next", 12, p.Accent).Label("models-cursor-" + b.Provider + "-" + b.Model)
									}
									design.ProviderLogo(modelsBindingKind(props.Providers, b), 16, p)
									design.Ellipsis(text, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
									if mode == "bind" && props.Bindings[scene] == b {
										design.TagWithIcon("check", locales.SetupCurrentModel(), design.TagToneOk, p).Label("models-current-" + b.Provider + "-" + b.Model)
									}
								})
						}
						if extra := len(matches) - len(visible); extra > 0 {
							caption(p, tr(props.Zh, fmt.Sprintf("+%d more — refine the filter", extra), fmt.Sprintf("另有 %d 个，请缩小筛选范围", extra)), 11, 400, p.Faint)
						}
					})
				})
			})
	}, p)
}

func modelsSearchGroup(p design.Palette, props ModelsPolicyPanelProps) {
	engine := props.SearchEngine
	if engine == "" {
		engine = protocol.WebSearchEngineAuto
	}
	showKey := engine != protocol.WebSearchEngineAuto && engine != protocol.WebSearchEngineSearxng
	showBase := engine == protocol.WebSearchEngineSearxng || props.SearchBaseURLSet
	Group(p, tr(props.Zh, "Web Search", "联网检索"), "", func() {
		Row(p, tr(props.Zh, "Search engine", "搜索引擎"), tr(props.Zh, "Auto uses the best engine available.", "自动模式选用当前最合适的检索源"), !showKey && !showBase, func() {
			opts := make([]design.SegmentedOption, 0, len(protocol.AllWebSearchEngines))
			for _, e := range protocol.AllWebSearchEngines {
				opts = append(opts, design.SegmentedOption{ID: string(e), TestLabel: "models-search-engine-" + string(e), Label: modelsEngineLabel(props.Zh, e)})
			}
			sel := myui.NewSignal(max(0, slices.IndexFunc(opts, func(o design.SegmentedOption) bool { return o.ID == string(engine) })))
			design.Segmented(sel, opts, false, p).OnChange(func() {
				if props.OnSelectEngine != nil {
					props.OnSelectEngine(protocol.WebSearchEngine(opts[sel.Peek()].ID))
				}
			})
		})
		if showKey {
			KeyRow(p, KeyRowProps{
				Zh:          props.Zh,
				Title:       tr(props.Zh, "Search API key", "搜索 API 密钥"),
				Status:      props.SearchKeyStatus,
				Draft:       props.SearchKeyDraft,
				Placeholder: tr(props.Zh, "Paste a key to replace the saved one", "粘贴密钥以替换已保存的密钥"),
				TestID:      "models-search-key",
				Removing:    props.SearchKeyRemoving,
				OnRemove:    props.OnRemoveSearchKey,
				Last:        !showBase,
			})
		}
		if showBase && props.SearchBaseURLDraft != nil {
			InputRow(p, tr(props.Zh, "Search base URL", "搜索服务地址"), tr(props.Zh, "Your SearXNG instance, e.g. http://127.0.0.1:8080", "你的 SearXNG 实例地址，如 http://127.0.0.1:8080"), "https://", "models-search-baseurl", props.SearchBaseURLDraft, true)
		}
	})
}
