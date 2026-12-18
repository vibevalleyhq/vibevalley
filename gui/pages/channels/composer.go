package channels

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderChannelComposer(s *shell.Shell, p design.Palette, ex *channelUIState) {
	// Persistent TextAreaBase survives draft edits & background pg.markViewDirty(s) refreshes.
	pg.extraMu.Lock()
	composerPanelSig := getChannelUXLocked(ex).rightPanelOpenSig
	pg.extraMu.Unlock()
	ready := func(tl TimelineSnapshot) bool {
		// An unavailable runtime still permits messages between teammates.
		if s.Bridge == nil || tl.ActiveID == "" || tl.ActiveCh == nil || tl.ActiveCh.Id != tl.ActiveID || tl.ActiveCh.Archived != nil {
			return false
		}
		pg.extraMu.Lock()
		defer pg.extraMu.Unlock()
		return !ex.sending && !ex.uploading
	}

	myui.Column().
		Label("channel-composer").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingTop(8),
			style.PaddingBottom(18),
			style.PaddingX(func() float32 {
				if composerPanelSig != nil && composerPanelSig.Get() {
					return 12
				}
				return 20
			}),
			style.Background(p.Page),
		).
		Children(func() {
			pg.RenderComposerAutocomplete(s, p)
			myui.Dynamic(func() {
				pg.track(s)
				trackChannelTimeline(s, ex.timelineRev)
				pg.mu.RLock()
				curChID := pg.SelectedChannelID
				pg.mu.RUnlock()
				var chanSessions []protocol.SessionView
				if s != nil && s.Bridge != nil {
					if ss := s.Bridge.Sessions(); ss != nil {
						chanSessions = FilterSessionsForChannel(ss.Sessions, curChID)
						pg.renderChannelLiveActivityBar(s, p, curChID, chanSessions)
					}
				}
				pg.renderChannelUnaddressedHintBar(s, p, ex, pg.snapshotChannelTimeline(s), chanSessions)
				pg.RenderChannelReplyingBanner(s, p)
				pg.extraMu.Lock()
				notice := ex.deliveryError
				pg.extraMu.Unlock()
				if notice != "" {
					myui.Row().Label("channel-delivery-error").Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center), style.Padding(6), style.Background(p.BadSoft)).Children(func() {
						design.Text(notice, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Berry))
						design.ActionButton(locales.CommonRefresh(), design.ButtonSecondary, p).Label("channel-delivery-refresh").OnClick(func() {
							tl := pg.snapshotChannelTimeline(s)
							if tl.ActiveCh == nil || tl.Collab == nil {
								return
							}
							latest := *tl.ActiveCh
							latest.LastNumber = nil
							pg.extraMu.Lock()
							delete(ex.channelMessagesFetched, tl.ActiveID)
							pg.extraMu.Unlock()
							pg.ensureChannelMessagesLoaded(s, tl.ActiveID, &latest, tl.Collab.Seq)
						})
						design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("channel-delivery-retry").Disabled(func() bool {
							body := pg.ChannelDraft.Get()
							pg.extraMu.Lock()
							defer pg.extraMu.Unlock()
							return ex.sending || ex.uploading || ex.intent(body, ex.pendingNoteCardID) != ex.retry
						}).OnClick(func() {
							tl := pg.snapshotChannelTimeline(s)
							if ready(tl) {
								pg.SendChannelMessage(s, tl.ActiveID, pg.ChannelDraft.Peek(), tl.PendingNote)
							}
						})
					})
				}
			})

			myui.Column().
				Label("channel-composer-card").
				Style(
					style.Width(style.Percent(100)),
					style.MinWidth(0),
					style.Radius(13),
					style.Background(p.Elevated),
					style.Shadow(style.BoxShadow{Y: 2, Blur: 10, Color: p.Raise}),
					style.BorderWidth(1),
					style.BorderColor(func() style.Color {
						if ex.composerFocusedSig != nil && ex.composerFocusedSig.Get() {
							return p.Focus
						}
						return p.LineStrong
					}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					// Flush soft-rose readiness strip & Pending NoteCard/Attachment strip
					myui.Dynamic(func() {
						pg.track(s)
						tl := pg.snapshotChannelTimeline(s)
						if tl.Unavailable {
							myui.Box().Label("channel-readiness-alert").Style(style.Width(style.Fill)).Children(func() {
								if pg.RenderNoProviderBanner != nil {
									pg.RenderNoProviderBanner(s, p)
									return
								}
								design.ActionButton(locales.ChannelsCanTReplyYet(), design.ButtonSecondary, p).OnClick(func() { s.Navigate("/settings/providers") })
							})
						}

						if tl.PendingNote != "" || tl.PendingAttach != "" {
							myui.Row().Style(style.Padding(8, 12, 0, 12), style.Gap(6), style.Align(style.Center)).Children(func() {
								if tl.PendingNote != "" {
									design.TagWithIcon("notes", tl.PendingNote, design.TagToneInfo, p)
									design.IconButton("close", locales.ChannelsRemoveNotecard(), false, p).OnClick(func() {
										pg.SetPendingChannelNoteCard(s, "")
									})
								}
								if tl.PendingAttach != "" {
									if tl.PendingAttachImg != nil {
										imgSrc := tl.PendingAttachImg
										myui.Box().
											Label("channel-att-thumb").
											Tooltip(tl.PendingAttach).
											Style(
												style.Position(style.Relative),
												style.Width(48),
												style.Height(48),
												style.Radius(8),
												style.Background(p.Page),
												style.BorderWidth(1),
												style.BorderColor(p.Line),
												style.Overflow(style.Clip),
												style.NoShrink(true),
											).
											Children(func() {
												myui.Image(func() myui.ImageSource { return imgSrc }).
													Fit(myui.Cover).
													Style(style.Width(48), style.Height(48))
												myui.Box().
													Style(style.Position(style.Absolute), style.Top(2), style.Right(2), style.ZIndex(5)).
													Children(func() {
														myui.ButtonBase().
															Label("channel-remove-att").
															Style(
																style.Width(16),
																style.Height(16),
																style.Align(style.Center),
																style.Justify(style.Center),
																style.Radius(8),
																style.Background(p.Elevated.Alpha(0.9)),
																style.BorderWidth(1),
																style.BorderColor(p.Line),
																style.Cursor(style.CursorPointer),
																style.Hover(style.Background(p.Hover)),
															).
															OnClick(func() {
																pg.extraMu.Lock()
																ex.pendingAttachment = ""
																ex.pendingAttachID = ""
																ex.pendingAttachImg = nil
																pg.extraMu.Unlock()
																pg.markViewDirty(s)
															}).
															Children(func() {
																design.Icon("close", 9, p.Ink)
															})
													})
											})
									} else {
										design.TagWithIcon("attach", tl.PendingAttach, design.TagToneNeutral, p)
										design.IconButton("close", locales.CommonClose(), false, p).OnClick(func() {
											pg.extraMu.Lock()
											ex.pendingAttachment = ""
											ex.pendingAttachID = ""
											ex.pendingAttachImg = nil
											pg.extraMu.Unlock()
											pg.markViewDirty(s)
										})
									}
								}
							})
						}
					})

					// Row 1: Persistent borderless multi-line TextArea directly on bg-page
					sendCurrentChannelDraft := func() {
						if pg.ChannelDraft == nil {
							return
						}
						tl := pg.snapshotChannelTimeline(s)
						if !ready(tl) {
							return
						}
						pg.SendChannelMessage(s, tl.ActiveID, pg.ChannelDraft.Get(), tl.PendingNote)
					}

					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(12, 14, 4, 14)).Children(func() {
						inp := design.HeadlessTextArea(pg.ChannelDraft)
						ex.composerInput = inp
						inp.Lines(1, 6)
						inp.Label("channel-composer-input")
						inp.OnPaste(func(pastedText string) bool {
							if !ready(pg.snapshotChannelTimeline(s)) {
								return false
							}
							if files := platform.ClipboardReadPastedFiles(pastedText); len(files) > 0 {
								const maxInlineBytes int64 = 10 << 20
								var pathRefs []string
								for _, fp := range files {
									info, err := os.Stat(fp)
									if err != nil || info.IsDir() || info.Size() > maxInlineBytes || isChannelVideoExt(fp) {
										pathRefs = append(pathRefs, fp)
										continue
									}
									raw, readErr := os.ReadFile(fp)
									if readErr != nil || len(raw) == 0 {
										pathRefs = append(pathRefs, fp)
										continue
									}
									mt := http.DetectContentType(raw)
									_ = pg.UploadChannelAttachment(s, filepath.Base(fp), mt, raw)
								}
								if len(pathRefs) > 0 {
									cur := strings.TrimSpace(pg.ChannelDraft.Peek())
									joined := strings.Join(pathRefs, " ")
									if cur != "" {
										pg.ChannelDraft.Set(cur + " " + joined)
									} else {
										pg.ChannelDraft.Set(joined)
									}
								}
								return true
							}
							imgs := platform.ClipboardReadPastedImages(pastedText)
							if len(imgs) == 0 {
								return false
							}
							const maxInlineBytes int64 = 10 << 20
							for _, img := range imgs {
								if int64(len(img.Data)) > maxInlineBytes {
									if saved, err := platform.SaveClipboardTempImage(img.Name, img.Data); err == nil {
										cur := strings.TrimSpace(pg.ChannelDraft.Peek())
										if cur != "" {
											pg.ChannelDraft.Set(cur + " " + saved)
										} else {
											pg.ChannelDraft.Set(saved)
										}
									}
									continue
								}
								_ = pg.UploadChannelAttachment(s, img.Name, img.Mime, img.Data)
							}
							return true
						})
						inp.OnChange(func() {
							draft := pg.ChannelDraft.Peek()
							_, end := inp.TextSelection()
							caret := channelCaretBytes(draft, end)
							pg.extraMu.Lock()
							ex.composerCaret = caret
							if ex.autocompleteDismissed != "" && ex.autocompleteDismissed != draft {
								ex.autocompleteDismissed = ""
							}
							pg.extraMu.Unlock()
						})
						inp.OnFocus(func(in bool) {
							if ex.composerFocusedSig != nil {
								ex.composerFocusedSig.Set(in)
							}
						})
						inp.OnSubmit(func() {
							if inp.Composing() {
								return
							}
							sendCurrentChannelDraft()
						})
						inp.OnTextKey(func(ev myui.TextKey) bool {
							if inp.Composing() {
								return false
							}
							draft := pg.ChannelDraft.Peek()
							startSel, endSel := inp.TextSelection()
							caret := channelCaretBytes(draft, endSel)
							pg.extraMu.Lock()
							savedCaret := ex.composerCaret
							dismissed := ex.autocompleteDismissed
							acIdx := ex.autocompleteIdx
							pg.extraMu.Unlock()
							if startSel == 0 && endSel == 0 && len(draft) > 0 {
								if savedCaret > 0 && savedCaret <= len(draft) {
									caret = savedCaret
								} else {
									caret = len(draft)
								}
							}
							caret = max(0, min(caret, len(draft)))

							if dismissed != draft {
								if match, ok := ParseTypedChannelTrigger(draft, caret); ok {
									cands := pg.channelAutocompleteCandidates(s, match)
									if len(cands) > 0 {
										switch ev.Key {
										case myui.KeyDown:
											pg.extraMu.Lock()
											ex.autocompleteIdx = (acIdx + 1) % len(cands)
											pg.extraMu.Unlock()
											pg.markViewDirty(s)
											return true
										case myui.KeyUp:
											pg.extraMu.Lock()
											ex.autocompleteIdx = (acIdx - 1 + len(cands)) % len(cands)
											pg.extraMu.Unlock()
											pg.markViewDirty(s)
											return true
										case myui.KeyTab, myui.KeyEnter:
											if ev.Mods == 0 {
												chosen := cands[acIdx%len(cands)]
												pg.applyChannelAutocompleteCandidate(s, draft, caret, match.Start, chosen)
												return true
											}
										case myui.KeyEscape:
											pg.extraMu.Lock()
											ex.autocompleteDismissed = draft
											pg.extraMu.Unlock()
											pg.markViewDirty(s)
											return true
										}
									}
								}
							}
							if ev.Key == myui.KeyEnter && ev.Mods == 0 {
								sendCurrentChannelDraft()
								return true
							}
							return false
						})
						inp.Style(
							style.Width(style.Percent(100)),
							style.MinHeight(36),
							style.Padding(0),
							style.Background(style.Transparent),
							style.BorderWidth(0),
							style.TextColor(p.Ink),
							design.FontSans(),
							style.FontSize(13.5),
							style.LineHeight(1.45),
						)
						inp.Placeholder(func() string {
							pg.track(s)
							return buildChannelComposerPlaceholder(s, pg.snapshotChannelTimeline(s))
						})
					})

					// Row 2: Bottom 36px toolbar INSIDE the unified card (Composer.tsx:645-754)
					myui.Row().Style(style.Height(40), style.Width(style.Percent(100)), style.Padding(0, 10, 8, 10), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						// Left: @ mention + / command
						myui.Dynamic(func() {
							pg.track(s)
							tl := pg.snapshotChannelTimeline(s)
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								if tl.ActiveCh == nil || tl.ActiveCh.Type != protocol.ChannelTypeDirect {
									design.IconButton("mention", locales.ChannelsMention(), false, p).Label("channel-composer-mention").OnClick(func() {
										if pg.ChannelDraft != nil {
											cur := pg.ChannelDraft.Peek()
											if cur != "" && !strings.HasSuffix(cur, " ") && !strings.HasSuffix(cur, "\n") {
												cur += " "
											}
											pg.setChannelComposerText(cur+"@", len(cur)+1)
										}
										pg.markViewDirty(s)
									})
								}
								menu := design.Menu(nil, p)
								menu.Trigger.Label("channel-composer-command").Tooltip(locales.ChannelsSlashCommand()).Style(style.Padding(6), style.Cursor(style.CursorPointer)).Children(func() { design.Icon("command", 16, p.Muted) })
								menu.Popup(design.MenuWidthWide, func() {
									zh := isChannelZh(s)
									menu.Item("terminal", design.PickLocale(zh, "Bot 状态 (/status)", "Bot Status (/status)"), "", false, func() { _ = pg.SendChannelBotCommand(s, tl.ActiveID, "/status") })
									menu.Item("settings", design.PickLocale(zh, "切换编辑模式 (/mode edits)", "Edits Mode (/mode edits)"), "", false, func() { _ = pg.SendChannelBotCommand(s, tl.ActiveID, "/mode edits") })
									menu.Item("notes", design.PickLocale(zh, "切换规划模式 (/mode plan)", "Plan Mode (/mode plan)"), "", false, func() { _ = pg.SendChannelBotCommand(s, tl.ActiveID, "/mode plan") })
									menu.Item("refresh", design.PickLocale(zh, "重置会话 (/reset)", "Reset Session (/reset)"), "", false, func() { _ = pg.SendChannelBotCommand(s, tl.ActiveID, "/reset") })
									menu.Item("search", locales.ChannelsSearchChannel(), "", false, func() { pg.OpenChannelPanel(s, ChannelPanelSearch, nil) })
									menu.Item("pin", locales.ChannelsPinnedMessages(), "", false, func() { pg.OpenChannelPanel(s, ChannelPanelPins, nil); _ = pg.LoadChannelPins(s, tl.ActiveID) })
									menu.Item("react", locales.ChannelsEmoji(), "", false, func() { pg.OpenEmojiPicker(s, "") })
								})
							})
						})

						// Right: dictation, file, emoji and send/stop.
						myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
							myui.Dynamic(func() {
								pg.track(s)
								tl := pg.snapshotChannelTimeline(s)
								voiceActive := s.Voice.Snapshot().Active
								design.IconButton("mic", locales.ChannelsVoiceDictation(), voiceActive, p).Label("channel-composer-dictate").OnClick(func() {
									if voiceActive {
										s.Voice.StopCall()
									} else {
										s.Voice.StartCall("dictate-" + tl.ActiveID)
									}
									pg.markViewDirty(s)
								})
								design.IconButton("attach", locales.ChannelsAttachFile(), tl.PendingAttach != "", p).Label("channel-attach-upload").Disabled(!ready(tl)).OnClick(func() {
									if tl.PendingAttach == "" {
										if s.PickFilesAsync(locales.ChannelsAttachFile2(), false, func(paths []string) {
											if len(paths) == 0 {
												return
											}
											if raw, err := os.ReadFile(paths[0]); err == nil {
												mimeType := http.DetectContentType(raw)
												_ = pg.uploadChannelAttachmentFor(s, tl.ActiveID, filepath.Base(paths[0]), mimeType, raw)
											}
										}) {
											return
										}
										s.NotifyError(locales.ChannelPickerUnavailable(), nil)
									} else {
										pg.extraMu.Lock()
										ex.pendingAttachment = ""
										ex.pendingAttachID = ""
										ex.pendingAttachImg = nil
										pg.extraMu.Unlock()
										pg.markViewDirty(s)
									}
								})
							})
							emojiBtn := design.IconButton("react", locales.ChannelsEmoji(), false, p).Label("channel-composer-emoji").OnClick(func() {
								pg.OpenEmojiPicker(s, "")
							})
							emojiPlace := myui.Placement{Side: myui.SideTop, Align: style.End}
							design.Popover(emojiBtn, ex.emojiPickerSig, design.PopoverOptions{Width: 312, Placement: &emojiPlace}, func() {
								pg.RenderEmojiPicker(s, p)
							}, p)

							myui.Dynamic(func() {
								pg.track(s)
								tl := pg.snapshotChannelTimeline(s)
								hasDraft := (pg.ChannelDraft != nil && strings.TrimSpace(pg.ChannelDraft.Get()) != "") || tl.PendingNote != "" || tl.PendingAttach != ""
								available := ready(tl)
								canSend := available && hasDraft && (pg.ChannelDraft == nil || strings.TrimSpace(pg.ChannelDraft.Get()) != "/")
								workingSessID := ""
								if available && !tl.Unavailable && !hasDraft {
									if ss := s.Bridge.Sessions(); ss != nil {
										for _, sess := range FilterSessionsForChannel(ss.Sessions, tl.ActiveCh.Id) {
											if sess.Phase.Tag == protocol.PhaseKindWorking {
												workingSessID = string(sess.Id)
												break
											}
										}
									}
								}
								if workingSessID != "" {
									stopID := workingSessID
									myui.ButtonBase().
										Label("channel-composer-stop").
										Tooltip(locales.ChannelsStopReply()).
										Style(
											style.Width(28),
											style.Height(28),
											style.NoShrink(true),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(design.DefaultRadii.MD),
											style.Background(p.Berry),
											style.BorderWidth(1),
											style.BorderColor(p.Berry),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											_ = pg.StopChannelSession(s, stopID)
										}).
										Children(func() {
											design.Icon("stop", 12, p.OnAccent)
										})
								} else {
									sendBg := p.Hover
									sendFg := p.Faint
									sendBorder := p.Line
									sendOpacity := float32(0.85)
									if canSend {
										sendBg = p.Accent
										sendFg = p.OnAccent
										sendBorder = p.Accent
										sendOpacity = 1.0
									}
									myui.ButtonBase().
										Label("Send").
										Disabled(!canSend).
										Tooltip(locales.ChannelsSend()).
										Style(
											style.Width(28),
											style.Height(28),
											style.NoShrink(true),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(9),
											style.Background(sendBg),
											style.BorderWidth(1),
											style.BorderColor(sendBorder),
											style.Opacity(sendOpacity),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											sendCurrentChannelDraft()
										}).
										Children(func() {
											design.Icon("send", 14, sendFg)
										})
								}
							})
						})
					})
				})
		})
}

func (pg *Page) channelAutocompleteCandidates(s *shell.Shell, match ChannelTriggerMatch) []ChannelNameable {
	switch match.Trigger {
	case '/':
		return FilterChannelNameables(BuildChannelSlashCommandCandidates(isChannelZh(s)), match.Query)
	case '@':
		ex := pg.channelState()
		pg.ensureChannelBindingMetaLoaded(s, ex)
		var memberIDs []string
		if tl := pg.snapshotChannelTimeline(s); tl.ActiveCh != nil && tl.ActiveCh.Members != nil {
			memberIDs = *tl.ActiveCh.Members
		}
		return FilterChannelNameables(BuildChannelAgentMentionCandidates(pg.availableChannelAgents(ex), memberIDs), match.Query)
	default:
		var issues []protocol.Issue
		if s != nil && s.Bridge != nil {
			if b := s.Bridge.Board(); b != nil {
				issues = b.Issues
			}
		}
		return FilterChannelNameables(BuildChannelHashRefCandidates(issues), match.Query)
	}
}

// TextSelection uses rune offsets. Trigger parsing and replacement slice UTF-8 bytes.
func channelCaretBytes(text string, pos int) int {
	for i := range text {
		if pos == 0 {
			return i
		}
		pos--
	}
	return len(text)
}

func (pg *Page) setChannelComposerText(text string, caret int) {
	ex := pg.channelState()
	pg.extraMu.Lock()
	ex.autocompleteIdx = 0
	ex.autocompleteDismissed = ""
	ex.composerCaret = caret
	pg.extraMu.Unlock()
	if in := ex.composerInput; in != nil && in.Valid() {
		in.ReplaceText(0, math.MaxInt, text)
		pos := utf8.RuneCountInString(text[:caret])
		in.Focus()
		in.SetTextSelection(pos, pos)
	} else {
		pg.ChannelDraft.Set(text)
	}
}

func (pg *Page) applyChannelAutocompleteCandidate(s *shell.Shell, draft string, caret, matchStart int, cur ChannelNameable) {
	insertTok := cur.Token
	if cur.Shown != "" {
		insertTok = cur.Shown
	}
	nextText, nextCaret := InsertChannelToken(draft, caret, matchStart, insertTok)
	pg.setChannelComposerText(nextText, nextCaret)
	ex := pg.channelState()
	pg.extraMu.Lock()
	if cur.Shown != "" && cur.Shown != cur.Token {
		ex.pickedNames = append(ex.pickedNames, PickedChannelName{Shown: cur.Shown, Token: cur.Token})
	}
	pg.extraMu.Unlock()
	if s != nil {
		pg.markViewDirty(s)
	}
}

// RenderComposerAutocomplete renders @mention or #issue autocomplete menu above the channel composer when triggered.
func (pg *Page) RenderComposerAutocomplete(s *shell.Shell, p design.Palette) {
	if pg.ChannelDraft == nil {
		return
	}
	ex := pg.channelState()
	myui.Dynamic(func() {
		pg.track(s)
		draft := pg.ChannelDraft.Get()
		pg.extraMu.Lock()
		savedCaret := ex.composerCaret
		dismissed := ex.autocompleteDismissed
		acIdx := ex.autocompleteIdx
		pg.extraMu.Unlock()
		if dismissed != "" && dismissed == draft {
			return
		}
		caret := len(draft)
		if savedCaret > 0 && savedCaret <= len(draft) {
			caret = savedCaret
		}
		match, ok := ParseTypedChannelTrigger(draft, caret)
		if !ok {
			return
		}
		cands := pg.channelAutocompleteCandidates(s, match)
		if len(cands) == 0 {
			return
		}
		activeIdx := acIdx % len(cands)

		myui.Column().
			Label("channel-composer-autocomplete").
			Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.Padding(6),
				style.Gap(2),
				style.Radius(design.DefaultRadii.MD),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.LineStrong),
			).
			Children(func() {
				for i, cand := range cands {
					cur := cand
					insertTok := cur.Token
					if cur.Shown != "" {
						insertTok = cur.Shown
					}
					rowBg := style.Transparent
					if i == activeIdx {
						rowBg = p.Selected
					}
					myui.ButtonBase().
						Label(fmt.Sprintf("composer-ac-%d", i)).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(5, 8, 5, 8),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(design.DefaultRadii.SM),
							style.Background(rowBg),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							pg.applyChannelAutocompleteCandidate(s, draft, caret, match.Start, cur)
						}).
						Children(func() {
							myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
								design.Text(insertTok, design.RoleCode, p, style.TextColor(p.Accent), style.NoShrink(true))
								design.Ellipsis(cur.Name, design.RoleMuted, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
							})
							if cur.Note != "" {
								design.Text(cur.Note, design.RoleCaption, p, style.NoShrink(true))
							}
						})
				}
			})
	})
}

// RenderChannelPresenceStrip renders the live typing / agent-working presence bar above the composer.
func RenderChannelPresenceStrip(p design.Palette, sessions []protocol.SessionView) {
	presences := ActiveChannelPresences(sessions)
	if len(presences) == 0 {
		return
	}
	myui.Row().
		Label("channel-presence-strip").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.PaddingBottom(4), style.Gap(8), style.Align(style.Center)).
		Children(func() {
			for _, pr := range presences {
				dot := p.Leaf
				if !pr.Active {
					dot = p.Wheat
				}
				design.StatusDot(6, dot)
				design.Text(pr.Name+" "+pr.Status, design.RoleMuted, p, style.SingleLine(true))
			}
		})
}

// RenderChannelReplyingBanner renders the quote-reply strip above the composer card matching Composer.tsx:471-491.
func (pg *Page) RenderChannelReplyingBanner(s *shell.Shell, p design.Palette) {
	ex := pg.channelState()
	pg.extraMu.Lock()
	rep := ex.replyingMsg
	pg.extraMu.Unlock()
	if rep == nil {
		return
	}
	who := rep.Name
	if who == "" {
		who = locales.ChannelsMember()
	}
	myui.Row().
		Label("channel-replying-banner").
		Style(
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.MarginBottom(6),
			style.Padding(5, 8, 5, 10),
			style.Gap(8),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Icon("reply", 12, p.Muted)
			design.Ellipsis(fmt.Sprintf("%s %s：%s", locales.ChannelsReplyingTo(), who, rep.Text), design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
			myui.ButtonBase().
				Label("channel-cancel-reply").
				Tooltip(locales.ChannelsCancelReply()).
				Style(
					style.Width(20),
					style.Height(20),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(4),
					style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					pg.SetChannelReplyingMessage(s, nil)
				}).
				Children(func() {
					design.Icon("close", 11, p.Muted)
				})
		})
}

func isChannelVideoExt(fp string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(fp))) {
	case ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi", ".wmv", ".flv":
		return true
	default:
		return false
	}
}
