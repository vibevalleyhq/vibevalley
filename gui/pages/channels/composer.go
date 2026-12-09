package channels

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderChannelComposer(s *shell.Shell, p components.Palette, ex *channelComposerExtra) {
	// Bottom Composer Area matching Composer.tsx (max-w-3xl, 2-row unified rounded-xl card on bg-page)
	// Persistent TextAreaBase survives draft edits & background s.Bump() refreshes.
	pg.extraMu.Lock()
	composerPanelSig := getChannelUXLocked(ex).rightPanelOpenSig
	pg.extraMu.Unlock()

	myui.Column().
		Label("channel-composer").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingTop(10),
			style.PaddingBottom(14),
			style.PaddingX(func() float32 {
				if composerPanelSig != nil && composerPanelSig.Get() {
					return 6
				}
				return 16
			}),
			style.Align(style.Center),
			style.Background(p.Page),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			pg.RenderComposerAutocomplete(s, p)
			myui.Dynamic(func() {
				s.TrackRev()
				pg.mu.RLock()
				curChID := pg.SelectedChannelID
				pg.mu.RUnlock()
				if s != nil && s.Bridge != nil {
					if ss := s.Bridge.Sessions(); ss != nil {
						RenderChannelPresenceStrip(p, FilterSessionsForChannel(ss.Sessions, curChID))
					}
				}
				pg.RenderChannelReplyingBanner(s, p)
			})

			myui.Column().
				Label("channel-composer-card").
				Style(
					style.Width(style.Percent(100)),
					style.MaxWidth(768),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(func() style.Color {
						if ex.composerFocusedSig != nil && ex.composerFocusedSig.Get() {
							return p.Focus
						}
						return p.Line
					}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					// Flush soft-rose readiness strip & Pending NoteCard/Attachment strip
					myui.Dynamic(func() {
						s.TrackRev()
						tl := pg.snapshotChannelTimeline(s)
						if tl.Unavailable {
							myui.Row().
								Label("channel-readiness-alert").
								Style(
									style.Width(style.Percent(100)),
									style.Padding(4, 4, 4, 12),
									style.Gap(8),
									style.Align(style.Center),
									style.Justify(style.SpaceBetween),
									style.Background(p.BadSoft),
								).
								Children(func() {
									myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
										components.Icon("warn", 14, p.Berry)
										myui.Text(locales.ChannelsCanTReplyYet()).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(500),
											style.TextColor(p.Berry),
											style.SingleLine(true),
										)
									})
									myui.ButtonBase().Label(locales.ChannelsSettings()).Style(
										style.Height(24),
										style.PaddingX(8),
										style.NoShrink(true),
										style.Align(style.Center),
										style.Justify(style.Center),
										style.Radius(components.DefaultRadii.MD),
										style.Background(p.Page),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
										style.Cursor(style.CursorPointer),
									).OnClick(func() {
										s.Navigate("/settings/providers")
									}).Children(func() {
										myui.Text(locales.ChannelsSettings()).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(500),
											style.TextColor(p.Berry),
											style.SingleLine(true),
										)
									})
								})
						}

						if tl.PendingNote != "" || tl.PendingAttach != "" {
							myui.Row().Style(style.Padding(8, 12, 0, 12), style.Gap(6), style.Align(style.Center)).Children(func() {
								if tl.PendingNote != "" {
									ui.SoftChip("NoteCard: "+tl.PendingNote, p.InfoSoft, p.Water.Alpha(0.25), p.InfoInk, "notes", p.InfoInk)
									components.IconButton("close", locales.ChannelsRemoveNotecard(), false, p).OnClick(func() {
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
																s.Bump()
															}).
															Children(func() {
																components.Icon("close", 9, p.Ink)
															})
													})
											})
									} else {
										ui.SoftChip(tl.PendingAttach, p.Side, p.Line, p.Muted, "attach", p.Muted)
										components.IconButton("close", locales.CommonClose(), false, p).OnClick(func() {
											pg.extraMu.Lock()
											ex.pendingAttachment = ""
											ex.pendingAttachID = ""
											ex.pendingAttachImg = nil
											pg.extraMu.Unlock()
											s.Bump()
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
						targetCh := tl.ActiveID
						if targetCh == "" {
							targetCh = "general"
						}
						pg.extraMu.Lock()
						noteCard := ex.pendingNoteCardID
						pg.extraMu.Unlock()
						pg.SendChannelMessage(s, targetCh, pg.ChannelDraft.Get(), noteCard)
					}

					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 4, 12)).Children(func() {
						inp := myui.TextAreaBase(pg.ChannelDraft)
						inp.Lines(1, 6)
						inp.Label("channel-composer-input")
						inp.OnPaste(func(pastedText string) bool {
							imgs := platform.ClipboardReadPastedImages(pastedText)
							if len(imgs) == 0 {
								return false
							}
							for _, img := range imgs {
								_ = pg.UploadChannelAttachment(s, img.Name, img.Mime, img.Data)
							}
							return true
						})
						inp.OnChange(func() {
							draft := pg.ChannelDraft.Peek()
							_, caret := inp.TextSelection()
							if caret < 0 || caret > len(draft) {
								caret = len(draft)
							}
							tl := pg.snapshotChannelTimeline(s)
							pg.extraMu.Lock()
							ex.composerCaret = caret
							if ex.draftByChannel == nil {
								ex.draftByChannel = make(map[string]string)
							}
							if tl.ActiveID != "" {
								ex.draftByChannel[tl.ActiveID] = draft
							}
							if ex.autocompleteDismissed != "" && ex.autocompleteDismissed != draft {
								ex.autocompleteDismissed = ""
							}
							pg.extraMu.Unlock()
						})
						inp.OnFocus(func(in bool) {
							pg.extraMu.Lock()
							ex.composerFocused = in
							pg.extraMu.Unlock()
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
							caret := endSel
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
											s.Bump()
											return true
										case myui.KeyUp:
											pg.extraMu.Lock()
											ex.autocompleteIdx = (acIdx - 1 + len(cands)) % len(cands)
											pg.extraMu.Unlock()
											s.Bump()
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
											s.Bump()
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
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13.5),
							style.LineHeight(1.45),
						)
						inp.Placeholder(func() string {
							s.TrackRev()
							return buildChannelComposerPlaceholder(s, pg.snapshotChannelTimeline(s))
						})
					})

					// Row 2: Bottom 36px toolbar INSIDE the unified card (Composer.tsx:645-754)
					myui.Row().Style(style.Height(36), style.Width(style.Percent(100)), style.Padding(0, 8, 6, 8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						// Left: @ mention + / command
						myui.Dynamic(func() {
							s.TrackRev()
							tl := pg.snapshotChannelTimeline(s)
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								if tl.ActiveCh == nil || tl.ActiveCh.Type != protocol.ChannelTypeDirect {
									components.IconButton("mention", locales.ChannelsMention(), false, p).Label("channel-composer-mention").OnClick(func() {
										if pg.ChannelDraft != nil {
											cur := pg.ChannelDraft.Get()
											if cur == "" || strings.HasSuffix(cur, " ") || strings.HasSuffix(cur, "\n") {
												pg.ChannelDraft.Set(cur + "@")
											} else {
												pg.ChannelDraft.Set(cur + " @")
											}
										}
										s.Bump()
									})
								}
								components.IconButton("command", locales.ChannelsSlashCommand(), false, p).Label("channel-composer-command").OnClick(func() {
									if pg.ChannelDraft != nil {
										cur := pg.ChannelDraft.Get()
										if !strings.HasPrefix(cur, "/") {
											pg.ChannelDraft.Set("/" + cur)
										}
									}
									s.Bump()
								})
							})
						})

						// Right: Mic (record) + Paperclip (attach) + Compare/NoteCard (diff ±) + Smiley (react) + 28x28 Send/Stop
						myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
							myui.Dynamic(func() {
								s.TrackRev()
								tl := pg.snapshotChannelTimeline(s)
								voiceActive := s.Voice.Snapshot().Active
								components.IconButton("record", locales.ChannelsVoiceDictation(), voiceActive, p).Label("channel-composer-dictate").OnClick(func() {
									if voiceActive {
										s.Voice.StopCall()
									} else {
										s.Voice.StartCall("dictate-" + tl.ActiveID)
									}
									s.Bump()
								})
								components.IconButton("attach", locales.ChannelsAttachFile(), tl.PendingAttach != "", p).Label("channel-attach-upload").OnClick(func() {
									if tl.PendingAttach == "" {
										if s.PickFilesAsync(locales.ChannelsAttachFile2(), false, func(paths []string) {
											if len(paths) == 0 {
												return
											}
											if raw, err := os.ReadFile(paths[0]); err == nil {
												mimeType := http.DetectContentType(raw)
												_ = pg.UploadChannelAttachment(s, filepath.Base(paths[0]), mimeType, raw)
											}
										}) {
											return
										}
										_ = pg.UploadChannelAttachment(s, "channel-note.md", "text/markdown", []byte("# Channel Attachment\n"))
									} else {
										pg.extraMu.Lock()
										ex.pendingAttachment = ""
										ex.pendingAttachID = ""
										ex.pendingAttachImg = nil
										pg.extraMu.Unlock()
										s.Bump()
									}
								})
								components.IconButton("diff", locales.ChannelsAttachCompareNoteCard(), tl.PendingNote != "", p).Label("channel-composer-card").OnClick(func() {
									if tl.PendingNote == "" {
										pg.SetPendingChannelNoteCard(s, "note-spec-1")
									} else {
										pg.SetPendingChannelNoteCard(s, "")
									}
								})
								components.IconButton("react", locales.ChannelsEmoji(), false, p).Label("channel-composer-emoji").OnClick(func() {
									pg.OpenEmojiPicker(s, "")
								})
							})

							myui.Dynamic(func() {
								s.TrackRev()
								tl := pg.snapshotChannelTimeline(s)
								canSend := (pg.ChannelDraft != nil && strings.TrimSpace(pg.ChannelDraft.Get()) != "") || tl.PendingNote != "" || tl.PendingAttach != ""
								workingSessID := ""
								if !tl.Unavailable && tl.ActiveCh != nil && !canSend {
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
											style.Radius(components.DefaultRadii.MD),
											style.Background(p.Berry),
											style.BorderWidth(1),
											style.BorderColor(p.Berry),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											_ = pg.StopChannelSession(s, stopID)
										}).
										Children(func() {
											components.Icon("stop", 12, p.OnAccent)
										})
								} else {
									sendBg := p.Hover
									sendFg := p.Muted
									sendBorder := style.Transparent
									sendOpacity := float32(0.5)
									if canSend {
										sendBg = p.Accent
										sendFg = p.OnAccent
										sendBorder = p.Accent
										sendOpacity = 1.0
									}
									myui.ButtonBase().
										Label("Send").
										Tooltip(locales.ChannelsSend()).
										Style(
											style.Width(28),
											style.Height(28),
											style.NoShrink(true),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(components.DefaultRadii.MD),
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
											components.Icon("send", 14, sendFg)
										})
								}
							})
						})
					})
				})
		})
}

func (pg *Page) channelAutocompleteCandidates(s *shell.Shell, match ChannelTriggerMatch) []ChannelNameable {
	if match.Trigger == '@' {
		var sessions []protocol.SessionView
		if s != nil && s.Bridge != nil {
			if ss := s.Bridge.Sessions(); ss != nil {
				sessions = ss.Sessions
			}
		}
		return FilterChannelNameables(BuildChannelMentionCandidates(sessions), match.Query)
	}
	var issues []protocol.Issue
	if s != nil && s.Bridge != nil {
		if b := s.Bridge.Board(); b != nil {
			issues = b.Issues
		}
	}
	return FilterChannelNameables(BuildChannelHashRefCandidates(issues), match.Query)
}

func (pg *Page) applyChannelAutocompleteCandidate(s *shell.Shell, draft string, caret, matchStart int, cur ChannelNameable) {
	insertTok := cur.Token
	if cur.Shown != "" {
		insertTok = cur.Shown
	}
	nextText, nextCaret := InsertChannelToken(draft, caret, matchStart, insertTok)
	if pg.ChannelDraft != nil {
		pg.ChannelDraft.Set(nextText)
	}
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ex.autocompleteIdx = 0
	ex.autocompleteDismissed = ""
	ex.composerCaret = nextCaret
	if cur.Shown != "" && cur.Shown != cur.Token {
		ex.pickedNames = append(ex.pickedNames, PickedChannelName{Shown: cur.Shown, Token: cur.Token})
	}
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// RenderComposerAutocomplete renders @mention or #issue autocomplete menu above the channel composer when triggered.
func (pg *Page) RenderComposerAutocomplete(s *shell.Shell, p components.Palette) {
	if pg.ChannelDraft == nil {
		return
	}
	ex := pg.getExtra()
	myui.Dynamic(func() {
		s.TrackRev()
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
				style.MaxWidth(768),
				style.Padding(6),
				style.Gap(2),
				style.Radius(components.DefaultRadii.MD),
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
							style.Radius(components.DefaultRadii.SM),
							style.Background(rowBg),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							pg.applyChannelAutocompleteCandidate(s, draft, caret, match.Start, cur)
						}).
						Children(func() {
							myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
								myui.Text(insertTok).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Accent))
								components.EllipsisText(cur.Name, style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
							})
							if cur.Note != "" {
								myui.Text(cur.Note).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
							}
						})
				}
			})
	})
}

// RenderChannelPresenceStrip renders the live typing / agent-working presence bar above the composer.
func RenderChannelPresenceStrip(p components.Palette, sessions []protocol.SessionView) {
	presences := ActiveChannelPresences(sessions)
	if len(presences) == 0 {
		return
	}
	myui.Row().
		Label("channel-presence-strip").
		Style(style.Width(style.Percent(100)), style.MaxWidth(768), style.PaddingBottom(4), style.Gap(8), style.Align(style.Center)).
		Children(func() {
			for _, pr := range presences {
				dot := p.Leaf
				if !pr.Active {
					dot = p.Wheat
				}
				components.StatusDot(6, dot)
				myui.Text(pr.Name+" "+pr.Status).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			}
		})
}

// RenderChannelReplyingBanner renders the quote-reply strip above the composer card matching Composer.tsx:471-491.
func (pg *Page) RenderChannelReplyingBanner(s *shell.Shell, p components.Palette) {
	ex := pg.getExtra()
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
			style.MaxWidth(768),
			style.MinWidth(0),
			style.MarginBottom(6),
			style.Padding(5, 8, 5, 10),
			style.Gap(8),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon("reply", 12, p.Muted)
			components.EllipsisText(fmt.Sprintf("%s %s：%s", locales.ChannelsReplyingTo(), who, rep.Text),
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)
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
					components.Icon("close", 11, p.Muted)
				})
		})
}
