package chat

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// ComposerSnapshot carries the reactive per-render state for Composer's Dynamic regions.
type ComposerSnapshot struct {
	SessionID                   string
	RuntimeDisplayName          string
	ModelTriggerLabel           string
	ModelsLoading, ModelsFailed bool
	ActiveAgentID               string
	ActiveRuntime               string
	ActiveModel                 string
	ActiveEffort                string
	ActiveMachineID             string
	ActiveMachineLabel          string
	PermissionMode              string
	UserQuestionsOff            bool
	Agents                      []AgentOption
	Models                      []ModelOption
	Machines                    []MachineOption
	EffortLevels                []string
	SlashCommands               []SlashCommandInput
	MentionFiles                []MentionFileItem
	MentionGitStatus            map[string]string
	HashRefs                    []HashRefItem
	Attachments                 []AttachmentView
	PastedSnippets              []PastedSnippet
	QueuedPrompts               []QueuedPrompt
	Telemetry                   TelemetrySummary
	LastTurnMs                  int64
	TelemetryOpen               bool
	QuotaOpen                   bool
	Quota                       RuntimeQuotaSummary
	ModelMenuOpen               bool
	MachineMenuOpen             bool
	ModeMenuOpen                bool
	SwarmOpen                   bool
	Swarm                       *SwarmView
	VoiceRecording              bool
	Working                     bool
	EscStopArmed                bool
	EditingSeq                  int64
	EditingPreview              string
	QuoteText                   string
	QuoteSource                 string
	VerboseProcess              bool
	AutocompleteIdx             int
	AutocompleteDismissed       string
	Branch                      string
	BranchAdded                 int
	BranchRemoved               int
	SentCount                   int
	ShortcutHintOpen            bool
	Compacted                   bool
	SteerMemberLabel            string
	SteerMemberRuntime          string
	SteerMemberRunning          bool
	Zh                          bool
}

// PromptInputProps configures the persistent multi-line ChatUI prompt entry card and footer.
type PromptInputProps struct {
	DraftSig              *myui.Signal[string]
	FocusedSig            *myui.Signal[bool]
	ModelMenuSig          *myui.Signal[bool]
	MachineMenuSig        *myui.Signal[bool]
	ModeMenuSig           *myui.Signal[bool]
	TelemetryOpenSig      *myui.Signal[bool]
	QuotaOpenSig          *myui.Signal[bool]
	ModelSearchSig        *myui.Signal[string]
	ReadSnapshot          func() ComposerSnapshot
	PeekSnapshot          func() ComposerSnapshot
	QuoteText             string
	QuoteSource           string
	OnClearQuote          func()
	OnBindInput           func(el *myui.TextAreaElement)
	OnFocusInput          func()
	IsInputFocused        func() bool
	OnFocusChange         func(focused bool)
	OnDraftChange         func(draft string)
	OnPaste               func(pastedText string) bool
	OnHistoryKey          func(inp *myui.TextAreaElement, ev myui.TextKey, draft string) bool
	OnSubmit              func()
	OnExecuteSlash        func(SlashItem)
	OnStepAutocomplete    func(delta, total int)
	OnResetAutocomplete   func()
	OnDismissMenu         func(draft string)
	OnTriggerQueued       func(idx int)
	OnEditQueued          func(idx int)
	OnRemoveQueued        func(idx int)
	OnCancelEditing       func()
	OnCancelSteer         func()
	OnRemoveAttachment    func(idx int)
	OnToggleSnippet       func(idx int)
	OnRemoveSnippet       func(idx int)
	OnAttachFile          func()
	OnDropPaths           func(paths []string)
	OnToggleModelMenu     func()
	OnModelMenuWatch      func(open bool)
	OnToggleMachineMenu   func()
	OnSelectMachine       func(machineID string)
	OnCopyText            func(text string)
	OnToggleModeMenu      func()
	OnModeMenuWatch       func(open bool)
	OnRefreshAgents       func()
	OnSelectAgent         func(agentID, runtimeID string)
	OnSelectModel         func(modelID string)
	OnSelectEffort        func(effort string)
	OnSelectPermMode      func(mode SessionPermMode)
	OnToggleUserQuestions func()
	OnClearDraft          func()
	OnToggleSwarm         func()
	OnToggleVoice         func()
	OnStop                func()
	OnToggleVerbose       func()
	OnToggleTelemetry     func()
	OnTelemetryMenuWatch  func(open bool)
	OnToggleQuota         func()
	OnQuotaMenuWatch      func(open bool)
	OnRefreshQuota        func()
	OnCompactContext      func()
	OnToggleShortcutHint  func()
	OnClosePopovers       func() bool
	OnEscapeStop          func() bool
	OnCyclePermMode       func()
	OnCycleSession        func(delta int)
	OnNewSession          func()
	OnArchiveSession      func()
}

// ComposerProps is a backward-compatible alias for PromptInputProps.
type ComposerProps = PromptInputProps

// Composer forwards to PromptInput for existing callers.
func Composer(p design.Palette, props ComposerProps) {
	PromptInput(p, props)
}

// PromptInput renders the unified rounded-xl floating prompt composer card + footer row.
// TextAreaBase stays mounted outside Dynamic blocks so typing, caret, undo, and IME survive updates.
func PromptInput(p design.Palette, props PromptInputProps) {
	var input *myui.TextAreaElement
	readSnap := props.ReadSnapshot
	peekSnap := props.PeekSnapshot
	if peekSnap == nil {
		peekSnap = readSnap
	}

	col := myui.Column().
		Label("chat-composer").
		OnShortcut(myui.Cmd, myui.KeyL, func() {
			if props.OnFocusInput != nil {
				props.OnFocusInput()
			}
		}).
		OnShortcut(myui.Cmd, myui.KeyPeriod, func() {
			if props.OnStop != nil && peekSnap().Working {
				props.OnStop()
			}
		}).
		OnShortcut(myui.Shift, myui.KeyTab, func() {
			if props.OnCyclePermMode != nil {
				props.OnCyclePermMode()
			}
		}).
		OnShortcut(myui.Cmd, myui.KeyBracketLeft, func() {
			if props.OnCycleSession != nil {
				props.OnCycleSession(-1)
			}
		}).
		OnShortcut(myui.Cmd, myui.KeyBracketRight, func() {
			if props.OnCycleSession != nil {
				props.OnCycleSession(1)
			}
		}).
		OnShortcut(myui.Cmd|myui.Alt, myui.KeyUp, func() {
			if props.OnCycleSession != nil {
				props.OnCycleSession(-1)
			}
		}).
		OnShortcut(myui.Cmd|myui.Alt, myui.KeyDown, func() {
			if props.OnCycleSession != nil {
				props.OnCycleSession(1)
			}
		}).
		OnShortcut(myui.Cmd, myui.KeyN, func() {
			if props.OnNewSession != nil {
				props.OnNewSession()
			}
		}).
		OnShortcut(myui.Cmd, myui.KeyW, func() {
			if props.OnArchiveSession != nil {
				props.OnArchiveSession()
			}
		}).
		OnKey(func(ev myui.KeyEvent) bool {
			if ev.Mods != 0 || ev.Key != myui.KeyEscape {
				return false
			}
			if (props.ModelMenuSig != nil && props.ModelMenuSig.Peek()) ||
				(props.ModeMenuSig != nil && props.ModeMenuSig.Peek()) {
				return false
			}
			if props.OnClosePopovers != nil && props.OnClosePopovers() {
				return true
			}
			return props.OnEscapeStop != nil && props.OnEscapeStop()
		})
	design.OnKeyOutsideTextIf(col, 0, myui.KeySlash, props.IsInputFocused, props.OnFocusInput).
		Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(6, 12, 10, 12), style.Background(p.Page)).
		Children(func() {
			innerCol := myui.Column().
				Style(style.Width(style.Percent(100)), style.MaxWidth(800), style.Gap(6))
			composerSize := innerCol.Size()
			// widthTier quantizes live composer width so desktop mount (0 -> 800) stays tier 0
			// without triggering any post-frame Dynamic rebuild:
			//   0: >= 560px (or 0 before first layout)
			//   1: 430..559px (compact footer shortcut hint)
			//   2: 390..429px (also hide thought-level pill in model trigger)
			//   3: < 390px    (also compact permission mode trigger & footer labels to icon-only)
			widthTier := myui.NewMemo(func() uint8 {
				w := composerSize.Get().Width
				switch {
				case w <= 0 || w >= 560:
					return 0
				case w >= 430:
					return 1
				case w >= 390:
					return 2
				default:
					return 3
				}
			})
			readTier := widthTier.Get
			innerCol.Children(func() {
				// 1. Contextual /, @, # autocomplete popovers
				myui.Dynamic(func() {
					snap := readSnap()
					draft := props.DraftSig.Get()
					if snap.Compacted && draft == "" {
						design.Text(locales.ChatCompactDone(), design.RoleCaption, p, style.TextColor(p.Leaf)).Label("chat-compact-result")
					}
					if snap.AutocompleteDismissed != "" && snap.AutocompleteDismissed == draft {
						return
					}
					if sq, ok := SlashQuery(draft); ok {
						SlashMenu(p, composerCommands(snap, sq), snap.AutocompleteIdx, func(item SlashItem) {
							if props.OnExecuteSlash != nil {
								props.OnExecuteSlash(item)
							}
						})
					} else if mq, ok := MentionQuery(draft); ok {
						MentionMenu(p, FilterMentionFiles(snap.MentionFiles, mq, 8), snap.MentionGitStatus, snap.AutocompleteIdx, func(item MentionFileItem) {
							SetComposerText(input, ApplyMention(props.DraftSig.Peek(), item.Path))
							if props.OnResetAutocomplete != nil {
								props.OnResetAutocomplete()
							}
						})
					} else if hq, ok := HashQuery(draft); ok {
						HashRefMenu(p, FilterHashRefs(snap.HashRefs, hq, 8), snap.AutocompleteIdx, func(item HashRefItem) {
							SetComposerText(input, ApplyHashReference(props.DraftSig.Peek(), item.Token))
							if props.OnResetAutocomplete != nil {
								props.OnResetAutocomplete()
							}
						})
					}
				})

				// 2. Queued follow-up messages strip while agent turn is running
				renderComposerQueuedPrompts(p, props, readSnap)

				watchComposerMenus(props)

				// 3. Unified elevated floating composer card
				composerDragOver := myui.NewSignal(false)
				composerCard := myui.Column().
					Label("chat-composer-card").
					Style(
						style.Width(style.Percent(100)),
						style.Radius(14),
						style.Background(func() style.Color {
							if composerDragOver.Get() {
								return p.Selected
							}
							return p.Elevated
						}),
						style.BorderWidth(1),
						style.BorderColor(func() style.Color {
							if composerDragOver.Get() {
								return p.Accent
							}
							if props.FocusedSig != nil && props.FocusedSig.Get() {
								return p.Focus
							}
							return p.LineStrong
						}),
						style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 10, Color: p.Raise}),
						style.Overflow(style.Clip),
					)
				BindPathDropTarget(composerCard, composerDragOver, props.OnDropPaths).
					Children(func() {
						myui.Show(composerDragOver.Get, func() {
							snap := peekSnap()
							hint := design.PickLocale(snap.Zh, "松手放入文件、文件夹、图片或文档（大文件仅引用路径）", "Drop files, folders, images, or documents (large files link by path)")
							myui.Row().
								Label("chat-composer-drop-hint").
								Style(style.Width(style.Percent(100)), style.Padding(5, 12, 5, 12), style.Gap(6), style.Align(style.Center), style.Background(p.Selected), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Accent.Alpha(0.35))).
								Children(func() {
									design.Icon("attach", 12, p.Accent)
									design.Text(hint, design.RoleCaption, p, style.TextColor(p.Accent), style.SingleLine(true))
								})
						})
						// Quoted prose/code/file-range reference strip
						myui.Dynamic(func() {
							snap := readSnap()
							qText := strings.TrimSpace(snap.QuoteText)
							qSource := snap.QuoteSource
							if qText == "" {
								qText = strings.TrimSpace(props.QuoteText)
								qSource = props.QuoteSource
							}
							if qText == "" {
								return
							}
							ContextQuote(p, ContextQuoteProps{
								Text:    qText,
								Source:  qSource,
								Zh:      snap.Zh,
								OnClear: props.OnClearQuote,
							})
						})

						// Editing message or targeted Crew Steer banner
						myui.Dynamic(func() {
							snap := readSnap()
							if snap.SteerMemberLabel != "" {
								CrewSteerBanner(p, snap.SteerMemberLabel, snap.SteerMemberRuntime, snap.SteerMemberRunning, snap.Zh, props.OnCancelSteer)
							}
							if snap.EditingSeq <= 0 {
								return
							}
							lbl := design.PickLocale(snap.Zh, "正在编辑历史消息", "Editing message")
							if snap.EditingPreview != "" {
								lbl += " · " + snap.EditingPreview
							}
							myui.Row().
								Label("chat-editing-banner").
								Style(style.Width(style.Percent(100)), style.Padding(5, 10, 5, 12), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
								Children(func() {
									myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(5)).Children(func() {
										design.Icon("edit", 11.5, p.Accent)
										design.Text(lbl, design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
									})
									if props.OnCancelEditing != nil {
										design.CompactIconButton("close", locales.CommonCancel(), design.CompactToneDefault, p).
											Label("chat-editing-cancel").
											OnClick(props.OnCancelEditing)
									}
								})
						})

						// Attachments, smart pasted snippets, and double-Esc stop hint
						myui.Dynamic(func() {
							snap := readSnap()
							draft := props.DraftSig.Get()
							AttachmentStrip(p, snap.Attachments, draft, func(part DraftInlinePart) {
								props.DraftSig.Set(RemoveDraftPart(props.DraftSig.Get(), part.Token))
								if props.OnResetAutocomplete != nil {
									props.OnResetAutocomplete()
								}
							}, props.OnRemoveAttachment)
							PastedSnippetStrip(p, snap.PastedSnippets, props.OnToggleSnippet, props.OnRemoveSnippet)
							if snap.Working && snap.EscStopArmed {
								msg := design.PickLocale(snap.Zh, "再按一次 Esc 停止当前轮次", "Press Esc again to stop current turn")
								myui.Row().Label("chat-esc-stop-hint").Style(style.Width(style.Percent(100)), style.Padding(4, 12, 4, 12), style.Gap(6), style.Align(style.Center), style.Background(p.WarnSoft), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
									design.Icon("stop", 11, p.WarnInk)
									design.Text(msg, design.RoleCaption, p, style.TextColor(p.WarnInk))
								})
							}
						})

						// Persistent multi-line BareTextArea
						inp := design.BareTextArea(props.DraftSig, p)
						input = inp
						if props.OnBindInput != nil {
							props.OnBindInput(inp)
						}
						inp.Lines(1, 6)
						if props.OnPaste != nil {
							inp.OnPaste(props.OnPaste)
						}
						inp.Placeholder(func() string {
							snap := readSnap()
							if snap.Working {
								return locales.ChatSteerTheCurrentRun()
							}
							rtName := snap.RuntimeDisplayName
							if rtName == "" {
								rtName = "Antigravity"
							}
							return fmt.Sprintf(locales.ChatMessageSForCommands(), rtName)
						})
						inp.OnFocus(func(in bool) {
							if props.FocusedSig != nil {
								props.FocusedSig.Set(in)
							}
							if props.OnFocusChange != nil {
								props.OnFocusChange(in)
							}
						})
						inp.OnChange(func() {
							if props.OnDraftChange != nil {
								props.OnDraftChange(props.DraftSig.Peek())
							}
						})
						inp.OnSubmit(func() {
							if inp.Composing() {
								return
							}
							if props.OnSubmit != nil {
								props.OnSubmit()
							}
						})
						inp.OnTextKey(func(ev myui.TextKey) bool {
							return handleComposerTextKey(inp, ev, props, peekSnap)
						})
						inp.Label("chat-composer-input").Style(
							style.Width(style.Percent(100)),
							style.MinWidth(0),
							style.MinHeight(48),
							style.Padding(10, 12, 4, 12),
							design.FontSans(),
							style.FontSize(14),
							style.LineHeight(1.45),
							style.TextColor(p.Ink),
							style.Background(style.Transparent),
							style.BorderWidth(0),
						)

						renderComposerToolbar(p, props, readSnap, readTier)
					})

				renderComposerFooter(p, props, readSnap, readTier)
			})
		})
}

func handleComposerTextKey(inp *myui.TextAreaElement, ev myui.TextKey, props ComposerProps, peekSnap func() ComposerSnapshot) bool {
	if inp.Composing() {
		return false
	}
	draft := props.DraftSig.Peek()
	snap := peekSnap()
	menuDismissed := snap.AutocompleteDismissed != "" && snap.AutocompleteDismissed == draft

	stepMenu := func(total int, onPick func(int)) bool {
		if total <= 0 {
			return false
		}
		switch ev.Key {
		case myui.KeyDown:
			if props.OnStepAutocomplete != nil {
				props.OnStepAutocomplete(1, total)
			}
			return true
		case myui.KeyUp:
			if props.OnStepAutocomplete != nil {
				props.OnStepAutocomplete(-1, total)
			}
			return true
		case myui.KeyTab, myui.KeyEnter:
			if ev.Mods == 0 {
				idx := snap.AutocompleteIdx % total
				if props.OnResetAutocomplete != nil {
					props.OnResetAutocomplete()
				}
				onPick(idx)
				return true
			}
		case myui.KeyEscape:
			if props.OnDismissMenu != nil {
				props.OnDismissMenu(draft)
			}
			return true
		}
		return false
	}

	if !menuDismissed {
		if sq, ok := SlashQuery(draft); ok {
			items := composerCommands(snap, sq)
			limit := min(8, len(items))
			if stepMenu(limit, func(idx int) {
				if props.OnExecuteSlash != nil {
					props.OnExecuteSlash(items[idx])
				}
			}) {
				return true
			}
		} else if mq, ok := MentionQuery(draft); ok {
			filtered := FilterMentionFiles(snap.MentionFiles, mq, 8)
			if stepMenu(len(filtered), func(idx int) {
				SetComposerText(inp, ApplyMention(draft, filtered[idx].Path))
			}) {
				return true
			}
		} else if hq, ok := HashQuery(draft); ok {
			items := FilterHashRefs(snap.HashRefs, hq, 8)
			if stepMenu(len(items), func(idx int) {
				SetComposerText(inp, ApplyHashReference(draft, items[idx].Token))
			}) {
				return true
			}
		}
	}

	if props.OnHistoryKey != nil && props.OnHistoryKey(inp, ev, draft) {
		return true
	}
	if ev.Key == myui.KeyEnter && ev.Mods == 0 {
		if props.OnSubmit != nil {
			props.OnSubmit()
		}
		return true
	}
	if ev.Key == myui.KeyEscape {
		if props.OnClosePopovers != nil && props.OnClosePopovers() {
			return true
		}
		if props.OnEscapeStop != nil && props.OnEscapeStop() {
			return true
		}
	}
	return false
}

func renderComposerToolbar(p design.Palette, props ComposerProps, readSnap func() ComposerSnapshot, readTier func() uint8) {
	var initialPermission string
	tier := func() uint8 {
		if readTier == nil {
			return 0
		}
		return readTier()
	}
	myui.Row().
		Style(style.Height(36), style.Width(style.Percent(100)), style.Padding(0, 8, 6, 8), style.Gap(4), style.Align(style.Center), style.Justify(style.SpaceBetween)).
		Children(func() {
			myui.Dynamic(func() {
				snap := readSnap()
				modeIcon, modeLabel, _ := PermissionModeDisplay(snap.PermissionMode, snap.Zh)
				thoughtLabel := ThoughtDisplayLabel(snap.ActiveEffort, snap.Zh)

				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
					myui.ButtonBase().
						Label("chat-attach-file").
						Tooltip(design.PickLocale(snap.Zh, "附加当前文件", "Attach active file")).
						Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.NoShrink(true)).
						OnClick(func() {
							if props.OnAttachFile != nil {
								props.OnAttachFile()
							}
						}).
						Children(func() { design.Icon("attach", 15, p.Muted) })

					modelBg := style.Transparent
					if snap.ModelMenuOpen {
						modelBg = p.Selected
					}
					modelBtn := myui.ButtonBase().
						Label("chat-model-select").
						Tooltip(ModelTriggerTooltip(snap.ModelTriggerLabel, snap.ActiveEffort, snap.Zh)).
						Style(style.Direction(style.Horizontal), style.Height(28), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(modelBg), style.Cursor(style.CursorPointer), style.Shrink(1), style.MinWidth(0), style.Overflow(style.Clip), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if props.OnToggleModelMenu != nil {
								if !snap.ModelMenuOpen {
									initialPermission = snap.PermissionMode
								}
								props.OnToggleModelMenu()
							}
						}).
						Children(func() {
							design.Ellipsis(snap.ModelTriggerLabel, design.RoleMuted, p, style.Shrink(1), style.MinWidth(0), style.MaxWidth(160))
							myui.Show(func() bool { return tier() < 2 && snap.ActiveEffort != "" }, func() {
								myui.Row().Label("chat-thought-level").Style(style.Align(style.Center), style.Gap(2), style.Padding(2, 4, 2, 4), style.Radius(4), style.Background(p.Hover), style.NoShrink(true)).Children(func() {
									design.Icon("idea", 10, p.Faint)
									design.Text(thoughtLabel, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
								})
							})
							modelChev := "chevronDown"
							if snap.ModelMenuOpen {
								modelChev = "chevronUp"
							}
							design.Icon(modelChev, 10, p.Faint)
						})
					if props.ModelMenuSig != nil {
						modelListScroll := myui.NewScrollState()
						design.Popover(modelBtn, props.ModelMenuSig, design.PopoverOptions{
							Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
						}, func() {
							myui.Dynamic(func() {
								cur := readSnap()
								ModelPopover(p, ModelPopoverProps{
									PermissionMode:    cur.PermissionMode,
									PermissionChanged: initialPermission != "" && cur.PermissionMode != initialPermission,
									Agents:            cur.Agents,
									Models:            cur.Models, ModelsLoading: cur.ModelsLoading, ModelsFailed: cur.ModelsFailed,
									EffortLevels:    cur.EffortLevels,
									ActiveAgentID:   cur.ActiveAgentID,
									ActiveRuntime:   cur.ActiveRuntime,
									ActiveModel:     cur.ActiveModel,
									ActiveEffort:    cur.ActiveEffort,
									SearchSig:       props.ModelSearchSig,
									ListScroll:      modelListScroll,
									Zh:              cur.Zh,
									OnRefreshAgents: props.OnRefreshAgents,
									OnSelectAgent:   props.OnSelectAgent,
									OnSelectModel:   props.OnSelectModel,
									OnSelectEffort:  props.OnSelectEffort,
								})
							})
						}, p)
					}

					renderComposerMachineChip(p, props, readSnap, snap, tier)

					modeBg, modeInk := style.Transparent, p.Faint
					if snap.PermissionMode == "" || snap.PermissionMode == "bypass" {
						modeLabel = design.PickLocale(snap.Zh, "全放行", "Auto-approve")
						modeInk = p.WarnInk
					}
					if snap.ModeMenuOpen {
						modeBg = p.Selected
					}
					modeBtn := myui.ButtonBase().
						Label("chat-permission-mode").
						Tooltip(PermissionTriggerTooltip(snap.PermissionMode, snap.Zh)).
						Style(
							style.Direction(style.Horizontal),
							style.Height(28),
							style.PaddingX(func() float32 {
								if tier() >= 3 {
									return 6
								}
								return 8
							}),
							style.Gap(4),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(6),
							style.Background(modeBg),
							style.Cursor(style.CursorPointer),
							style.Shrink(1),
							style.MinWidth(28),
							style.Overflow(style.Clip),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							if props.OnToggleModeMenu != nil {
								props.OnToggleModeMenu()
							}
						}).
						Children(func() {
							design.Icon(modeIcon, 12.5, modeInk)
							myui.Show(func() bool { return tier() < 3 }, func() {
								design.Ellipsis(modeLabel, design.RoleMuted, p, style.Shrink(1), style.MinWidth(0), style.TextColor(modeInk))
								modeChev := "chevronDown"
								if snap.ModeMenuOpen {
									modeChev = "chevronUp"
								}
								design.Icon(modeChev, 10, p.Faint)
							})
						})
					if props.ModeMenuSig != nil {
						design.Popover(modeBtn, props.ModeMenuSig, design.PopoverOptions{
							Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
						}, func() {
							myui.Dynamic(func() {
								cur := readSnap()
								PermissionPolicyMenu(p, cur.PermissionMode, !cur.UserQuestionsOff, cur.Zh, props.OnSelectPermMode, props.OnToggleUserQuestions)
							})
						}, p)
					}
				})
			})

			myui.Dynamic(func() {
				snap := readSnap()
				draft := props.DraftSig.Get()
				canSend := strings.TrimSpace(draft) != "" || len(snap.Attachments) > 0 || len(snap.PastedSnippets) > 0
				showStop := snap.Working && snap.SessionID != ""

				myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
					if (len([]rune(strings.TrimSpace(draft))) >= 20 || len(snap.PastedSnippets) > 0) && props.OnClearDraft != nil {
						design.CompactIconButton("delete", design.PickLocale(snap.Zh, "清空草稿（可撤销）", "Clear draft (undoable)"), design.CompactToneDefault, p).
							Label("chat-clear-draft").
							OnClick(props.OnClearDraft)
					}
					if snap.Swarm != nil && props.OnToggleSwarm != nil {
						swBg, dotCol := p.Side, p.Faint
						if snap.SwarmOpen {
							swBg = p.Selected
						}
						if snap.Swarm.WorkingCount > 0 {
							dotCol = p.Leaf
						}
						myui.ButtonBase().
							Label("chat-swarm-pill").
							Tooltip("Swarm").
							Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(6), style.Gap(4), style.Align(style.Center), style.Radius(6), style.Background(swBg), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(props.OnToggleSwarm).
							Children(func() {
								design.StatusDot(6, dotCol)
								myui.Textf("%d/%d", snap.Swarm.WorkingCount, max(snap.Swarm.ActiveCount, int64(len(snap.Swarm.Members)))).Style(design.FontMono(), style.FontSize(10.5), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink), style.SingleLine(true))
							})
					}
					micBg, micCol := style.Transparent, p.Muted
					if snap.VoiceRecording {
						micBg, micCol = p.BadSoft, p.Berry
					}
					myui.ButtonBase().
						Label("chat-voice-dictate").
						Tooltip(design.PickLocale(snap.Zh, "语音输入", "Voice dictate")).
						Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(micBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if props.OnToggleVoice != nil {
								props.OnToggleVoice()
							}
						}).
						Children(func() { design.Icon("mic", 14.5, micCol) })

					if showStop {
						myui.ButtonBase().
							Label("chat-stop").
							Tooltip(design.PickLocale(snap.Zh, "停止当前轮次", "Stop current turn")).
							Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(p.Berry), style.BorderWidth(1), style.BorderColor(p.Berry), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if props.OnStop != nil {
									props.OnStop()
								}
							}).
							Children(func() { design.Icon("stop", 12, p.Page) })
					}
					if !showStop || canSend {
						sendBg, sendBorder, sendIconCol, cursor := p.Hover, style.Transparent, p.Faint, style.CursorDefault
						if canSend {
							sendBg, sendBorder, sendIconCol, cursor = p.Accent, p.Accent, p.Page, style.CursorPointer
						}
						sendTip := design.PickLocale(snap.Zh, "发送 (Enter)", "Send (Enter)")
						if showStop && canSend {
							sendTip = design.PickLocale(snap.Zh, "加入待发队列 (Enter)", "Queue follow-up (Enter)")
						}
						sendBtn := myui.ButtonBase().
							Label("chat-send").
							Tooltip(sendTip).
							Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(sendBg), style.BorderWidth(1), style.BorderColor(sendBorder), style.Cursor(cursor))
						if !canSend {
							sendBtn.AccessDisabled(true)
						} else if props.OnSubmit != nil {
							sendBtn.OnClick(props.OnSubmit)
						}
						sendBtn.Children(func() { design.Icon("send", 14, sendIconCol) })
					}
				})
			})
		})
}

func watchComposerMenus(props PromptInputProps) {
	watchMenu := func(sig *myui.Signal[bool], fn func(bool)) {
		if sig == nil || fn == nil {
			return
		}
		first := true
		myui.Watch(sig.Get, func(open, _ bool) {
			if first {
				first = false
				return
			}
			fn(open)
		})
	}
	watchMenu(props.ModelMenuSig, props.OnModelMenuWatch)
	watchMenu(props.ModeMenuSig, props.OnModeMenuWatch)
	watchMenu(props.TelemetryOpenSig, props.OnTelemetryMenuWatch)
	watchMenu(props.QuotaOpenSig, props.OnQuotaMenuWatch)
}

func renderComposerFooter(
	p design.Palette,
	props ComposerProps,
	readSnap func() ComposerSnapshot,
	readTier func() uint8,
) {
	tier := func() uint8 {
		if readTier == nil {
			return 0
		}
		return readTier()
	}

	myui.Dynamic(func() {
		snap := readSnap()
		myui.Row().
			Label("chat-composer-footer").
			Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.PaddingX(4),
				style.Gap(8),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Overflow(style.Clip),
			).
			Children(func() {
				myui.Row().
					Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Align(style.Center), style.Gap(6)).
					Children(func() {
						BranchChip(p, snap.Branch, snap.BranchAdded, snap.BranchRemoved)
					})
				myui.Row().
					Style(style.Shrink(1), style.MinWidth(0), style.Overflow(style.Clip), style.Align(style.Center), style.Gap(6)).
					Children(func() {
						ShortcutHint(p, snap.Working, snap.SentCount, snap.ShortcutHintOpen, readTier, snap.Zh, props.OnToggleShortcutHint)

						verboseIcon := "collapseAll"
						verboseLbl := design.PickLocale(snap.Zh, "简洁", "Concise")
						verboseTip := design.PickLocale(snap.Zh, "切换过程详细度（简洁折叠 / 详细展开）", "Toggle detailed process view")
						verboseBg, verboseFg := style.Transparent, p.Faint
						if snap.VerboseProcess {
							verboseIcon = "expandAll"
							verboseLbl = design.PickLocale(snap.Zh, "详细", "Verbose")
							verboseBg, verboseFg = p.Selected, p.Ink
						}
						myui.ButtonBase().
							Label("chat-verbose-toggle").
							Tooltip(verboseTip).
							Style(
								style.Direction(style.Horizontal),
								style.Height(22),
								style.PaddingX(func() float32 {
									if tier() >= 3 {
										return 5
									}
									return 6
								}),
								style.Gap(4),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(5),
								style.Background(verboseBg),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnToggleVerbose != nil {
									props.OnToggleVerbose()
								}
							}).
							Children(func() {
								design.Icon(verboseIcon, 11, verboseFg)
								myui.Show(func() bool { return tier() < 3 }, func() {
									design.Text(verboseLbl, design.RoleCaption, p, style.TextColor(verboseFg), style.SingleLine(true))
								})
							})

						quotaBg := style.Transparent
						if snap.QuotaOpen {
							quotaBg = p.Selected
						}
						quotaCol := QuotaToneColor(snap.Quota, p)
						quotaText := QuotaTriggerText(snap.Quota, snap.Zh, tier() >= 3)
						quotaBtn := myui.ButtonBase().
							Label("chat-quota-toggle").
							Tooltip(design.PickLocale(snap.Zh, "最低剩余额度 ", "Lowest remaining quota ")+snap.Quota.PrimaryWindow+" "+quotaText).
							Style(
								style.Direction(style.Horizontal),
								style.Height(24),
								style.PaddingX(6),
								style.Gap(4),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(12),
								style.Background(quotaBg),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnToggleQuota != nil {
									props.OnToggleQuota()
								}
							}).
							Children(func() {
								design.Icon("bolt", 11.5, quotaCol)
								if quotaText != "" {
									myui.Text(quotaText).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(quotaCol), style.SingleLine(true))
								}
							})
						if props.QuotaOpenSig != nil {
							design.Popover(quotaBtn, props.QuotaOpenSig, design.PopoverOptions{
								Placement: &myui.Placement{Side: myui.SideTop, Align: style.End, Offset: 8},
							}, func() {
								myui.Dynamic(func() {
									cur := readSnap()
									QuotaPopover(p, cur.Quota, cur.Zh, props.OnRefreshQuota)
								})
							}, p)
						}

						pct := snap.Telemetry.ContextPct
						ringBg, ringCol := style.Transparent, p.Muted
						if snap.TelemetryOpen {
							ringBg = p.Selected
						}
						if pct >= 90 {
							ringCol = p.Berry
						} else if pct >= 75 {
							ringCol = p.Wheat
						}
						hasUsage := snap.Telemetry.Turns > 0 || snap.Telemetry.ContextUsed > 0
						cacheHitPct := snap.Telemetry.CacheHitPct
						zh := snap.Zh
						telBtn := myui.ButtonBase().
							Label("chat-telemetry-toggle").
							Tooltip(locales.ChatContextWindow()).
							Style(
								style.Direction(style.Horizontal),
								style.Height(24),
								style.PaddingX(6),
								style.Gap(5),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(12),
								style.Background(ringBg),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnToggleTelemetry != nil {
									props.OnToggleTelemetry()
								}
							}).
							Children(func() {
								myui.Box().Style(style.Width(14), style.Height(14)).Draw(func(painter *myui.Painter, r myui.Rect) {
									cx, cy := r.X+r.W/2, r.Y+r.H/2
									var bgRing myui.Path
									bgRing.Circle(cx, cy, 5)
									painter.StrokePath(&bgRing, 1.75, p.LineStrong)
									if pct > 0 {
										steps := max(1, int(math.Round(float64(pct)/100.0*14.0)))
										var arc myui.Path
										for i := range steps + 1 {
											ang := -math.Pi/2 + (2*math.Pi*float64(i))/14.0
											x := cx + float32(5*math.Cos(ang))
											y := cy + float32(5*math.Sin(ang))
											if i == 0 {
												arc.MoveTo(x, y)
											} else {
												arc.LineTo(x, y)
											}
										}
										painter.StrokePath(&arc, 1.75, ringCol)
									}
								})
								if hasUsage {
									myui.Text(func() string {
										if cacheHitPct > 0 && tier() < 3 {
											return design.PickLocale(zh, fmt.Sprintf("%d%% · 缓存 %d%%", pct, cacheHitPct), fmt.Sprintf("%d%% · %d%% hit", pct, cacheHitPct))
										}
										return fmt.Sprintf("%d%%", pct)
									}).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(ringCol), style.SingleLine(true))
								}
							})
						if props.TelemetryOpenSig != nil {
							design.Popover(telBtn, props.TelemetryOpenSig, design.PopoverOptions{
								Placement: &myui.Placement{Side: myui.SideTop, Align: style.End, Offset: 8},
							}, func() {
								myui.Dynamic(func() {
									cur := readSnap()
									TelemetryPopoverContent(p, cur.Telemetry, cur.LastTurnMs, cur.Zh, cur.SessionID != "", props.OnCompactContext)
								})
							}, p)
						}
					})
			})
	})
}

func renderComposerQueuedPrompts(p design.Palette, props PromptInputProps, readSnap func() ComposerSnapshot) {
	myui.Dynamic(func() {
		snap := readSnap()
		if len(snap.QueuedPrompts) == 0 {
			return
		}
		allPaused := true
		for _, q := range snap.QueuedPrompts {
			if !q.Paused {
				allPaused = false
				break
			}
		}
		statusTxt := design.PickLocale(snap.Zh, "本轮结束后自动发送", "Auto-sends when turn finishes")
		statusCol := p.OkInk
		if allPaused {
			statusTxt = design.PickLocale(snap.Zh, "重启恢复 · 需手动发送", "Paused after restart · send manually")
			statusCol = p.WarnInk
		}
		myui.Column().
			Label("chat-queued-prompts").
			Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Padding(7, 10, 7, 10), style.Gap(5), style.Radius(10), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
			Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
						design.Icon("clock", 11, statusCol)
						design.Text(
							design.PickLocale(snap.Zh, fmt.Sprintf("待发队列 (%d)", len(snap.QueuedPrompts)), fmt.Sprintf("Queued (%d)", len(snap.QueuedPrompts))),
							design.RoleCaption,
							p,
							style.TextColor(p.Ink),
							style.FontWeight(design.FontWeightMedium),
							style.SingleLine(true),
						)
					})
					design.Text(statusTxt, design.RoleCaption, p, style.TextColor(statusCol), style.SingleLine(true))
				})
				for qIdx, qItem := range snap.QueuedPrompts {
					i := qIdx
					it := qItem
					txt := strings.TrimSpace(strings.ReplaceAll(it.Text, "\n", " "))
					if txt == "" && len(it.AttachNames) > 0 {
						txt = it.AttachNames[0]
					}
					if txt == "" && len(it.Attachments) > 0 {
						txt = design.PickLocale(snap.Zh, fmt.Sprintf("%d 个附件", len(it.Attachments)), fmt.Sprintf("%d attachments", len(it.Attachments)))
					}
					sendTone := design.CompactToneDefault
					sendTip := design.PickLocale(snap.Zh, "立即发送", "Send now")
					if it.Paused {
						sendTone = design.CompactToneAccent
						sendTip = design.PickLocale(snap.Zh, "点击手动发送（重启恢复项默认不自动发）", "Click to send manually")
					} else if snap.Working {
						sendTip = design.PickLocale(snap.Zh, "中断当前轮并立即发送", "Interrupt current turn & send now")
					}
					myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
						myui.Textf("%d.", i+1).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint), style.NoShrink(true))
						if len(it.Attachments) > 0 {
							design.Icon("attach", 11, p.Muted)
						}
						design.Ellipsis(txt, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
						if props.OnEditQueued != nil {
							design.CompactIconButton("edit", design.PickLocale(snap.Zh, "退回草稿编辑", "Edit in composer"), design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-queue-edit-%d", i)).
								OnClick(func() {
									props.OnEditQueued(i)
								})
						}
						if props.OnTriggerQueued != nil {
							design.CompactIconButton("send", sendTip, sendTone, p).
								Label(fmt.Sprintf("chat-queue-send-%d", i)).
								OnClick(func() {
									props.OnTriggerQueued(i)
								})
						}
						design.CompactIconButton("close", locales.CommonCancel(), design.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-queue-remove-%d", i)).
							OnClick(func() {
								if props.OnRemoveQueued != nil {
									props.OnRemoveQueued(i)
								}
							})
					})
				}
			})
	})
}

// SetComposerText keeps the editor buffer, undo history and caret in sync when
// a menu or an earlier message hands control back to the composer.
func SetComposerText(input *myui.TextAreaElement, text string) {
	if input == nil || !input.Valid() {
		return
	}
	input.ReplaceText(0, math.MaxInt, text)
	pos := utf8.RuneCountInString(text)
	input.Focus()
	input.SetTextSelection(pos, pos)
}

// MachineChipProps configures the standalone execution-machine trigger chip.
type MachineChipProps struct {
	ActiveMachineID    string
	ActiveMachineLabel string
	Machines           []MachineOption
	Open               bool
	Compact            bool
	Zh                 bool
	OnToggle           func()
}

// MachinePickerMenuProps configures the standalone execution-machine picker menu
// so it can be mounted inside a Popover or rendered statically on a Story Flow Board.
type MachinePickerMenuProps struct {
	ActiveMachineID string
	Machines        []MachineOption
	CopiedHint      bool
	Zh              bool
	OnSelect        func(machineID string)
	OnCopyCommand   func(cmd string)
}

func activeMachineOnline(activeID string, machines []MachineOption) bool {
	if activeID == "" || activeID == "local" {
		return true
	}
	for _, m := range machines {
		if m.ID == activeID {
			return m.Online || m.Local
		}
	}
	return true
}

// MachineChip renders the execution-machine selector chip with device icon, status dot,
// remote/offline distinction, and proper chevron direction.
func MachineChip(p design.Palette, props MachineChipProps) myui.Element {
	isRemote := props.ActiveMachineID != "" && props.ActiveMachineID != "local"
	online := activeMachineOnline(props.ActiveMachineID, props.Machines)

	label := strings.TrimSpace(props.ActiveMachineLabel)
	if label == "" {
		label = design.PickLocale(props.Zh, "本机", "Local")
	}

	bg := style.Transparent
	border := style.Transparent
	ink := p.Muted
	dotColor := p.Leaf
	iconCol := p.Muted

	switch {
	case isRemote && !online:
		bg = p.BadSoft
		border = p.Berry.Alpha(0.45)
		ink = p.Berry
		dotColor = p.Berry
		iconCol = p.Berry
	case isRemote:
		bg = p.Selected
		border = p.Accent.Alpha(0.35)
		ink = p.Accent
		dotColor = p.Accent
		iconCol = p.Accent
	case props.Open:
		bg = p.Selected
		border = p.LineStrong
		ink = p.Ink
		iconCol = p.Ink
	}

	chev := "chevronDown"
	if props.Open {
		chev = "chevronUp"
	}

	return myui.ButtonBase().
		Label("chat-machine-select").
		Tooltip(design.PickLocale(props.Zh, "选择执行机器（输入 !cmd 可直接运行 bash）", "Execution machine (prefix !cmd for direct bash)")).
		Style(
			style.Direction(style.Horizontal),
			style.Height(28),
			style.PaddingX(8),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Cursor(style.CursorPointer),
			style.Shrink(1),
			style.MinWidth(0),
			style.Overflow(style.Clip),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if props.OnToggle != nil {
				props.OnToggle()
			}
		}).
		Children(func() {
			design.Icon("devices", 12.5, iconCol)
			design.StatusDot(5.5, dotColor)
			if !props.Compact || isRemote {
				design.Ellipsis(label, design.RoleMuted, p, style.TextColor(ink), style.Shrink(1), style.MinWidth(0), style.MaxWidth(116))
			}
			if isRemote && !online {
				design.Text(design.PickLocale(props.Zh, "离线", "Offline"), design.RoleCaption, p, style.TextColor(p.Berry), style.SingleLine(true))
			}
			design.Icon(chev, 10, p.Faint)
		})
}

// MachinePickerMenu renders the execution-machine selection panel with clear Local/Remote
// status badges, disabled offline hosts, and a copyable CLI onboarding strip.
func MachinePickerMenu(p design.Palette, props MachinePickerMenuProps) {
	const setupCmd = "vibevalley-cli machine up"

	myui.Column().
		Label("chat-machine-picker-menu").
		Style(
			style.Width(284),
			style.Padding(8, 8, 8, 8),
			style.Gap(4),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Header row: title + !cmd quick hint pill.
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Padding(2, 6, 4, 6),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Gap(8),
			).Children(func() {
				design.Text(design.PickLocale(props.Zh, "执行机器", "Execution Machine"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
				myui.Box().Style(
					style.Padding(1, 6, 1, 6),
					style.Radius(4),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					design.Text("!cmd bash", design.RoleCode, p, style.FontSize(10), style.TextColor(p.Faint), style.SingleLine(true))
				})
			})

			// Machine options.
			for _, m := range props.Machines {
				opt := m
				selected := opt.ID == props.ActiveMachineID || (props.ActiveMachineID == "" && opt.Local)
				offline := !opt.Online && !opt.Local

				rowBg := style.Transparent
				rowBorder := style.Transparent
				if selected {
					rowBg = p.Selected
					rowBorder = p.Accent.Alpha(0.35)
				}

				dotCol := p.Leaf
				statusLbl := design.PickLocale(props.Zh, "在线", "Online")
				statusCol := p.OkInk
				if opt.Local {
					statusLbl = design.PickLocale(props.Zh, "本机", "Local")
					statusCol = p.Muted
				} else if offline {
					dotCol = p.Faint
					statusLbl = design.PickLocale(props.Zh, "离线", "Offline")
					statusCol = p.Faint
				}

				meta := strings.TrimSpace(opt.Platform)
				if opt.Runtimes > 0 {
					if meta != "" {
						meta += " · "
					}
					meta += fmt.Sprintf("%d OAR", opt.Runtimes)
				}

				nameCol := p.Ink
				cursor := style.CursorPointer
				rowAttrs := []style.Attr{
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Padding(7, 8, 7, 8),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(design.DefaultRadii.MD),
					style.Background(rowBg),
					style.BorderWidth(1),
					style.BorderColor(rowBorder),
				}
				if offline {
					nameCol = p.Faint
					cursor = style.CursorDefault
					rowAttrs = append(rowAttrs, style.Opacity(0.68))
				} else {
					rowAttrs = append(rowAttrs, style.Hover(style.Background(p.Hover)))
				}
				rowAttrs = append(rowAttrs, style.Cursor(cursor))

				myui.ButtonBase().
					Label("chat-machine-option-" + opt.ID).
					Disabled(offline).
					Style(rowAttrs...).
					OnClick(func() {
						if offline || props.OnSelect == nil {
							return
						}
						props.OnSelect(opt.ID)
					}).
					Children(func() {
						myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
							myui.Box().Style(
								style.Width(26),
								style.Height(26),
								style.NoShrink(true),
								style.Radius(6),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Align(style.Center),
								style.Justify(style.Center),
							).Children(func() {
								design.Icon("devices", 13, nameCol)
							})
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(5), style.MinWidth(0)).Children(func() {
									design.StatusDot(5.5, dotCol)
									design.Ellipsis(opt.Name, design.RoleBody, p, style.FontSize(12.5), style.TextColor(nameCol), style.MinWidth(0))
								})
								if meta != "" {
									design.Ellipsis(meta, design.RoleCaption, p, style.TextColor(p.Faint), style.MinWidth(0))
								}
							})
						})

						myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
							design.Text(statusLbl, design.RoleCaption, p, style.TextColor(statusCol), style.SingleLine(true))
							if selected {
								design.Icon("check", 12, p.Accent)
							}
						})
					})
			}

			// Remote onboarding strip when no remote host is connected yet.
			if len(props.Machines) <= 1 {
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.MarginTop(4),
					style.Padding(8, 10, 8, 10),
					style.Gap(5),
					style.Radius(8),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					design.Text(
						design.PickLocale(props.Zh, "在远端主机运行以下命令即可接入：", "Connect a remote machine by running:"),
						design.RoleCaption,
						p,
						style.TextColor(p.Muted),
					)
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
						design.Ellipsis(setupCmd, design.RoleCode, p, style.FontSize(11), style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
						if props.OnCopyCommand != nil {
							ic := "copy"
							tone := design.CompactToneDefault
							if props.CopiedHint {
								ic = "check"
								tone = design.CompactToneAccent
							}
							design.CompactIconButton(ic, design.PickLocale(props.Zh, "复制命令", "Copy command"), tone, p).
								Label("chat-machine-copy-cmd").
								OnClick(func() { props.OnCopyCommand(setupCmd) })
						}
					})
				})
			}
		})
}

func renderComposerMachineChip(p design.Palette, props ComposerProps, readSnap func() ComposerSnapshot, snap ComposerSnapshot, tier func() uint8) {
	if props.OnSelectMachine == nil && len(snap.Machines) == 0 {
		return
	}
	btn := MachineChip(p, MachineChipProps{
		ActiveMachineID:    snap.ActiveMachineID,
		ActiveMachineLabel: snap.ActiveMachineLabel,
		Machines:           snap.Machines,
		Open:               snap.MachineMenuOpen,
		Compact:            tier() >= 2,
		Zh:                 snap.Zh,
		OnToggle:           props.OnToggleMachineMenu,
	})
	if props.MachineMenuSig == nil {
		return
	}
	design.Popover(btn, props.MachineMenuSig, design.PopoverOptions{
		Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
	}, func() {
		myui.Dynamic(func() {
			cur := readSnap()
			MachinePickerMenu(p, MachinePickerMenuProps{
				ActiveMachineID: cur.ActiveMachineID,
				Machines:        cur.Machines,
				Zh:              cur.Zh,
				OnSelect:        props.OnSelectMachine,
				OnCopyCommand:   props.OnCopyText,
			})
		})
	}, p)
}
