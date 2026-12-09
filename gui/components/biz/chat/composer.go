package chat

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// ComposerSnapshot carries the reactive per-render state for Composer's Dynamic regions.
type ComposerSnapshot struct {
	SessionID             string
	RuntimeDisplayName    string
	ModelTriggerLabel     string
	ActiveAgentID         string
	ActiveRuntime         string
	ActiveModel           string
	ActiveEffort          string
	PermissionMode        string
	Agents                []AgentOption
	Models                []ModelOption
	EffortLevels          []string
	SlashCommands         []SlashCommandInput
	MentionFiles          []MentionFileItem
	MentionGitStatus      map[string]string
	HashRefs              []HashRefItem
	Attachments           []AttachmentView
	PastedSnippets        []PastedSnippet
	QueuedPrompts         []string
	Telemetry             TelemetrySummary
	LastTurnMs            int64
	TelemetryOpen         bool
	ModelMenuOpen         bool
	ModeMenuOpen          bool
	SwarmOpen             bool
	Swarm                 *SwarmView
	VoiceRecording        bool
	Working               bool
	EscStopArmed          bool
	EditingSeq            int64
	EditingPreview        string
	VerboseProcess        bool
	AutocompleteIdx       int
	AutocompleteDismissed string
	Branch                string
	BranchAdded           int
	BranchRemoved         int
	SentCount             int
	ShortcutHintOpen      bool
	Zh                    bool
}

// ComposerProps configures the persistent multi-line ChatUI Composer card and footer.
type ComposerProps struct {
	DraftSig             *myui.Signal[string]
	FocusedSig           *myui.Signal[bool]
	ModelMenuSig         *myui.Signal[bool]
	ModeMenuSig          *myui.Signal[bool]
	ModelSearchSig       *myui.Signal[string]
	ReadSnapshot         func() ComposerSnapshot
	PeekSnapshot         func() ComposerSnapshot
	OnBindInput          func(el myui.Element)
	OnFocusInput         func()
	IsInputFocused       func() bool
	OnFocusChange        func(focused bool)
	OnDraftChange        func(draft string)
	OnPaste              func(pastedText string) bool
	OnHistoryKey         func(inp *myui.TextAreaElement, ev myui.TextKey, draft string) bool
	OnSubmit             func()
	OnExecuteSlash       func(SlashItem)
	OnStepAutocomplete   func(delta, total int)
	OnResetAutocomplete  func()
	OnDismissMenu        func(draft string)
	OnRemoveQueued       func(idx int)
	OnCancelEditing      func()
	OnRemoveAttachment   func(idx int)
	OnToggleSnippet      func(idx int)
	OnRemoveSnippet      func(idx int)
	OnAttachFile         func()
	OnToggleModelMenu    func()
	OnModelMenuWatch     func(open bool)
	OnToggleModeMenu     func()
	OnModeMenuWatch      func(open bool)
	OnRefreshAgents      func()
	OnSelectAgent        func(agentID, runtimeID string)
	OnSelectModel        func(modelID string)
	OnSelectEffort       func(effort string)
	OnSelectPermMode     func(mode string)
	OnClearDraft         func()
	OnToggleSwarm        func()
	OnToggleVoice        func()
	OnStop               func()
	OnToggleVerbose      func()
	OnToggleTelemetry    func()
	OnCompactContext     func()
	OnToggleShortcutHint func()
	OnClosePopovers      func() bool
	OnEscapeStop         func() bool
	OnCyclePermMode      func()
	OnCycleSession       func(delta int)
	OnNewSession         func()
	OnArchiveSession     func()
	RenderFooterLeftSlot func()
}

// Composer renders the unified rounded-xl floating composer card + footer row.
// TextAreaBase stays mounted outside Dynamic blocks so typing, caret, undo, and IME survive updates.
func Composer(p components.Palette, props ComposerProps) {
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
		OnShortcut(0, myui.KeyEscape, func() {
			if props.OnEscapeStop != nil {
				props.OnEscapeStop()
			}
		})
	guiui.OnKeyOutsideTextIf(col, 0, myui.KeySlash, props.IsInputFocused, props.OnFocusInput).
		Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(6, 12, 10, 12), style.Background(p.Page)).
		Children(func() {
			myui.Column().
				Style(style.Width(style.Percent(100)), style.MaxWidth(800), style.Gap(6)).
				Children(func() {
					// 1. Contextual /, @, # autocomplete popovers
					myui.Dynamic(func() {
						snap := readSnap()
						draft := props.DraftSig.Get()
						if snap.AutocompleteDismissed != "" && snap.AutocompleteDismissed == draft {
							return
						}
						if sq, ok := SlashQuery(draft); ok {
							SlashMenu(p, SlashItems(snap.SlashCommands, sq), snap.AutocompleteIdx, func(item SlashItem) {
								if props.OnExecuteSlash != nil {
									props.OnExecuteSlash(item)
								}
							})
						} else if mq, ok := MentionQuery(draft); ok {
							MentionMenu(p, FilterMentionFiles(snap.MentionFiles, mq, 8), snap.MentionGitStatus, snap.AutocompleteIdx, func(item MentionFileItem) {
								props.DraftSig.Set(ApplyMention(props.DraftSig.Get(), item.Path))
								if props.OnResetAutocomplete != nil {
									props.OnResetAutocomplete()
								}
							})
						} else if hq, ok := HashQuery(draft); ok {
							HashRefMenu(p, FilterHashRefs(snap.HashRefs, hq, 8), snap.AutocompleteIdx, func(item HashRefItem) {
								props.DraftSig.Set(ApplyHashReference(props.DraftSig.Get(), item.Token))
								if props.OnResetAutocomplete != nil {
									props.OnResetAutocomplete()
								}
							})
						}
					})

					// 2. Queued follow-up messages strip while agent turn is running
					myui.Dynamic(func() {
						snap := readSnap()
						if len(snap.QueuedPrompts) == 0 {
							return
						}
						myui.Column().
							Label("chat-queued-prompts").
							Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Padding(6, 10, 6, 10), style.Gap(4), style.Radius(10), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
							Children(func() {
								for qIdx, qText := range snap.QueuedPrompts {
									i := qIdx
									txt := strings.ReplaceAll(qText, "\n", " ")
									myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
										components.Icon("clock", 11, p.Muted)
										components.EllipsisText(txt, style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
										components.CompactIconButton("close", locales.CommonCancel(), components.CompactToneDefault, p).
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

					myui.Dynamic(func() {
						snap := readSnap()
						if snap.TelemetryOpen {
							TelemetryDrawer(p, snap.Telemetry, snap.LastTurnMs, snap.Zh, snap.SessionID != "", props.OnCompactContext)
						}
					})

					// 3. Unified elevated floating composer card
					myui.Column().
						Label("chat-composer-card").
						Style(
							style.Width(style.Percent(100)),
							style.Radius(14),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(func() style.Color {
								if props.FocusedSig != nil && props.FocusedSig.Get() {
									return p.Focus
								}
								return p.LineStrong
							}),
							style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 10, Color: p.Raise}),
							style.Overflow(style.Clip),
						).
						Children(func() {
							// Editing message banner
							myui.Dynamic(func() {
								snap := readSnap()
								if snap.EditingSeq <= 0 {
									return
								}
								lbl := pickLoc(snap.Zh, "正在编辑历史消息", "Editing message")
								if snap.EditingPreview != "" {
									lbl += " · " + snap.EditingPreview
								}
								myui.Row().
									Label("chat-editing-banner").
									Style(style.Width(style.Percent(100)), style.Padding(5, 10, 5, 12), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
									Children(func() {
										myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(5)).Children(func() {
											components.Icon("edit", 11.5, p.Accent)
											myui.Text(lbl).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
										})
										if props.OnCancelEditing != nil {
											components.CompactIconButton("close", locales.CommonCancel(), components.CompactToneDefault, p).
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
									msg := pickLoc(snap.Zh, "再按一次 Esc 停止当前轮次", "Press Esc again to stop current turn")
									myui.Row().Label("chat-esc-stop-hint").Style(style.Width(style.Percent(100)), style.Padding(4, 12, 4, 12), style.Gap(6), style.Align(style.Center), style.Background(p.WarnSoft), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
										components.Icon("stop", 11, p.WarnInk)
										myui.Text(msg).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.WarnInk))
									})
								}
							})

							// Persistent multi-line TextAreaBase
							inp := myui.TextAreaBase(props.DraftSig)
							if props.OnBindInput != nil {
								props.OnBindInput(inp.Element)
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
								style.MinHeight(48),
								style.Padding(10, 12, 4, 12),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(14),
								style.LineHeight(1.45),
								style.TextColor(p.Ink),
								style.Background(style.Transparent),
								style.BorderWidth(0),
							)

							renderComposerToolbar(p, props, readSnap)
						})

					renderComposerFooter(p, props, readSnap)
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
			items := SlashItems(snap.SlashCommands, sq)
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
				props.DraftSig.Set(ApplyMention(draft, filtered[idx].Path))
			}) {
				return true
			}
		} else if hq, ok := HashQuery(draft); ok {
			items := FilterHashRefs(snap.HashRefs, hq, 8)
			if stepMenu(len(items), func(idx int) {
				props.DraftSig.Set(ApplyHashReference(draft, items[idx].Token))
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

func renderComposerToolbar(p components.Palette, props ComposerProps, readSnap func() ComposerSnapshot) {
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
						Tooltip(pickLoc(snap.Zh, "附加当前文件", "Attach active file")).
						Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.NoShrink(true)).
						OnClick(func() {
							if props.OnAttachFile != nil {
								props.OnAttachFile()
							}
						}).
						Children(func() { components.Icon("attach", 15, p.Muted) })

					modelBg := style.Transparent
					if snap.ModelMenuOpen {
						modelBg = p.Selected
					}
					modelBtn := myui.ButtonBase().
						Label("chat-model-select").
						Tooltip(ModelTriggerTooltip(snap.ModelTriggerLabel, snap.ActiveEffort, snap.Zh)).
						Style(style.Direction(style.Horizontal), style.Height(28), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(modelBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if props.OnToggleModelMenu != nil {
								props.OnToggleModelMenu()
							}
						}).
						Children(func() {
							components.EllipsisText(snap.ModelTriggerLabel, style.MaxWidth(160), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Muted))
							myui.Row().Label("chat-thought-level").Style(style.Align(style.Center), style.Gap(2), style.Padding(2, 4, 2, 4), style.Radius(4), style.Background(p.Hover)).Children(func() {
								components.Icon("idea", 10, p.Faint)
								myui.Text(thoughtLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted), style.SingleLine(true))
							})
							components.Icon("expand", 9, p.Faint)
						})
					if props.ModelMenuSig != nil {
						components.Popover(modelBtn, props.ModelMenuSig, components.PopoverOptions{
							Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
						}, func() {
							myui.Dynamic(func() {
								cur := readSnap()
								ModelPopover(p, ModelPopoverProps{
									Agents:          cur.Agents,
									Models:          cur.Models,
									EffortLevels:    cur.EffortLevels,
									ActiveAgentID:   cur.ActiveAgentID,
									ActiveRuntime:   cur.ActiveRuntime,
									ActiveModel:     cur.ActiveModel,
									ActiveEffort:    cur.ActiveEffort,
									SearchSig:       props.ModelSearchSig,
									Zh:              cur.Zh,
									OnRefreshAgents: props.OnRefreshAgents,
									OnSelectAgent:   props.OnSelectAgent,
									OnSelectModel:   props.OnSelectModel,
									OnSelectEffort:  props.OnSelectEffort,
								})
							})
						}, p)
					}

					modeBg := style.Transparent
					if snap.ModeMenuOpen {
						modeBg = p.Selected
					}
					modeBtn := myui.ButtonBase().
						Label("chat-permission-mode").
						Tooltip(PermissionTriggerTooltip(snap.PermissionMode, snap.Zh)).
						Style(style.Direction(style.Horizontal), style.Height(28), style.PaddingX(8), style.Gap(4), style.Align(style.Center), style.Radius(6), style.Background(modeBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.NoShrink(true)).
						OnClick(func() {
							if props.OnToggleModeMenu != nil {
								props.OnToggleModeMenu()
							}
						}).
						Children(func() {
							components.Icon(modeIcon, 12, p.Faint)
							components.EllipsisText(modeLabel, style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Muted))
							components.Icon("expand", 9, p.Faint)
						})
					if props.ModeMenuSig != nil {
						components.Popover(modeBtn, props.ModeMenuSig, components.PopoverOptions{
							Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
						}, func() {
							myui.Dynamic(func() {
								cur := readSnap()
								PermissionModeMenu(p, cur.PermissionMode, cur.Zh, props.OnSelectPermMode)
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
						components.CompactIconButton("delete", pickLoc(snap.Zh, "清空草稿（可撤销）", "Clear draft (undoable)"), components.CompactToneDefault, p).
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
								components.StatusDot(6, dotCol)
								myui.Textf("%d/%d", snap.Swarm.WorkingCount, max(snap.Swarm.ActiveCount, int64(len(snap.Swarm.Members)))).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
							})
					}
					micBg, micCol := style.Transparent, p.Muted
					if snap.VoiceRecording {
						micBg, micCol = p.BadSoft, p.Berry
					}
					myui.ButtonBase().
						Label("chat-voice-dictate").
						Tooltip(pickLoc(snap.Zh, "语音输入", "Voice dictate")).
						Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(micBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if props.OnToggleVoice != nil {
								props.OnToggleVoice()
							}
						}).
						Children(func() { components.Icon("record", 14.5, micCol) })

					if showStop {
						myui.ButtonBase().
							Label("chat-stop").
							Tooltip(pickLoc(snap.Zh, "停止当前轮次", "Stop current turn")).
							Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(p.Berry), style.BorderWidth(1), style.BorderColor(p.Berry), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if props.OnStop != nil {
									props.OnStop()
								}
							}).
							Children(func() { components.Icon("stop", 12, p.Page) })
					}
					if !showStop || canSend {
						sendBg, sendBorder, sendIconCol, cursor := p.Hover, style.Transparent, p.Faint, style.CursorDefault
						if canSend {
							sendBg, sendBorder, sendIconCol, cursor = p.Accent, p.Accent, p.Page, style.CursorPointer
						}
						sendTip := pickLoc(snap.Zh, "发送 (Enter)", "Send (Enter)")
						if showStop && canSend {
							sendTip = pickLoc(snap.Zh, "加入待发队列 (Enter)", "Queue follow-up (Enter)")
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
						sendBtn.Children(func() { components.Icon("send", 14, sendIconCol) })
					}
				})
			})
		})
}

func renderComposerFooter(p components.Palette, props ComposerProps, readSnap func() ComposerSnapshot) {
	myui.Dynamic(func() {
		snap := readSnap()
		myui.Row().
			Label("chat-composer-footer").
			Style(style.Width(style.Percent(100)), style.PaddingX(4), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).
			Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
					BranchChip(p, snap.Branch, snap.BranchAdded, snap.BranchRemoved)
					if props.RenderFooterLeftSlot != nil {
						props.RenderFooterLeftSlot()
					}
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
					ShortcutHint(p, snap.Working, snap.SentCount, snap.ShortcutHintOpen, snap.Zh, props.OnToggleShortcutHint)

					verboseIcon := "collapseAll"
					verboseLbl := pickLoc(snap.Zh, "简洁", "Concise")
					verboseTip := pickLoc(snap.Zh, "切换过程详细度（简洁折叠 / 详细展开）", "Toggle detailed process view")
					verboseBg, verboseFg := style.Transparent, p.Faint
					if snap.VerboseProcess {
						verboseIcon = "expandAll"
						verboseLbl = pickLoc(snap.Zh, "详细", "Verbose")
						verboseBg, verboseFg = p.Selected, p.Ink
					}
					myui.ButtonBase().
						Label("chat-verbose-toggle").
						Tooltip(verboseTip).
						Style(style.Direction(style.Horizontal), style.Height(22), style.PaddingX(6), style.Gap(4), style.Align(style.Center), style.Radius(5), style.Background(verboseBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if props.OnToggleVerbose != nil {
								props.OnToggleVerbose()
							}
						}).
						Children(func() {
							components.Icon(verboseIcon, 11, verboseFg)
							myui.Text(verboseLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(verboseFg), style.SingleLine(true))
						})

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
					var compactUsage string
					if snap.Telemetry.Turns > 0 || snap.Telemetry.ContextUsed > 0 {
						if snap.Telemetry.CacheHitPct > 0 {
							compactUsage = pickLoc(snap.Zh, fmt.Sprintf("%d%% · 缓存 %d%%", pct, snap.Telemetry.CacheHitPct), fmt.Sprintf("%d%% · %d%% hit", pct, snap.Telemetry.CacheHitPct))
						} else {
							compactUsage = fmt.Sprintf("%d%%", pct)
						}
					}
					myui.ButtonBase().
						Label("chat-telemetry-toggle").
						Tooltip(locales.ChatContextWindow()).
						Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(6), style.Gap(5), style.Align(style.Center), style.Justify(style.Center), style.Radius(12), style.Background(ringBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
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
							if compactUsage != "" {
								myui.Text(compactUsage).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(ringCol), style.SingleLine(true))
							}
						})
				})
			})
	})
}
