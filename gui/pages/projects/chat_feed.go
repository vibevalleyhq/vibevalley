package projects

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// ChatFeedOptions configures the ChatFeed view assembly.
var chatFeedRowStyle = style.Of(
	style.Radius(0),
	style.Width(style.Percent(100)),
)

type chatFeedOptions struct {
	SessionID         string
	Repo              *RepoEntry
	ActiveRuntime     string
	Events            []protocol.SessionEvent
	FeedEntries       []ChatFeedEntry
	EventsPhase       state.AsyncPhase
	ResolvedRequests  map[string]bool
	ExpandedKeys      map[string]bool
	CopiedKeys        map[string]bool
	DeniedToolSeqs    map[int64]bool
	ToolChildren      map[int64][]protocol.SessionEvent
	TurnDurations     map[int64]int64
	StepDurations     map[int64]int64
	ActiveChildConvID string
	ChildSteps        []protocol.SessionChildStep
	FollowTail        bool
	Working           bool
	HasTaskHud        bool
	VerboseProcess    bool
	HasMore           bool
	LoadingEarlier    bool
}

// ChatFeed renders the virtualized Agent conversation feed by assembling `gui/components/chat` rows.
func chatFeedImpl(p design.Palette, s *state.App, pg *Page) {
	readOpts := func() chatFeedOptions {
		if s != nil && s.Store != nil && s.Store.Sessions != nil {
			_ = s.Store.Sessions.Get()
		}
		if pg.domains != nil && pg.domains.FeedRev != nil {
			_ = pg.domains.FeedRev.Get()
		}
		return pg.snapshotChatFeedOptions(s)
	}

	feedMode := myui.NewMemo(func() chatFeedViewMode {
		opts := readOpts()
		entries := pg.cachedChatFeedEntries(opts)
		optMsgs := optimisticMessagesSnapshot(pg, opts.SessionID)
		if len(entries) > 0 || len(optMsgs) > 0 || opts.Working {
			return chatFeedModeList
		}
		if opts.SessionID != "" && opts.EventsPhase != state.AsyncReady {
			return chatFeedModeLoading
		}
		return chatFeedModeEmpty
	})

	feedSnapshot := myui.NewMemo(func() *chatFeedPayloadCache {
		opts := readOpts()
		entries := pg.cachedChatFeedEntries(opts)
		optMsgs := optimisticMessagesSnapshot(pg, opts.SessionID)
		if len(entries) == 0 && len(optMsgs) == 0 && !opts.Working {
			return nil
		}
		_, payload := buildChatFeedRows(s, opts, entries, optMsgs)
		setChatFeedPayload(pg, payload)
		return payload
	})

	feedRows := myui.NewMemoFunc(func() []chatFeedRowItem {
		snap := feedSnapshot.Get()
		if snap == nil {
			return nil
		}
		return snap.rows
	}, slices.Equal)

	wideFeedSig := myui.NewSignal(true)
	reserveSig := chatUXFor(pg).composerReserveSig

	myui.Box().
		Label("chat-feed").
		Style(
			style.Position(style.Relative),
			style.Grow(1),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.DynamicOn(feedMode.Get, func(mode chatFeedViewMode) {
				switch mode {
				case chatFeedModeLoading:
					design.ScrollContainer(p, func() {
						myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
							myui.Column().Style(style.Padding(16, 20, 20, 20), style.PaddingBottom(func() float32 { return max(120, reserveSig.Get()) }), style.Width(style.Percent(100)), style.MaxWidth(840)).Children(func() {
								chat.LoadingSkeleton(p, s != nil && s.Locale == protocol.LocaleZh)
							})
						})
					}).Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Grow(1), style.MinHeight(0))

				case chatFeedModeEmpty:
					design.ScrollContainer(p, func() {
						myui.Dynamic(func() {
							opts := readOpts()
							myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
								myui.Column().Style(style.Padding(16, 20, 20, 20), style.PaddingBottom(func() float32 { return max(120, reserveSig.Get()) }), style.Width(style.Percent(100)), style.MaxWidth(840)).Children(func() {
									renderChatFeedEmptyState(p, s, pg, opts.Repo, opts.ActiveRuntime)
								})
							})
						})
					}).Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Grow(1), style.MinHeight(0))

				default:
					list := myui.List(feedRows, func(it chatFeedRowItem) string { return it.Key }, func(it chatFeedRowItem, _ myui.ListRow) {
						renderChatFeedRow(p, s, pg, it, feedSnapshot)
					}).
						Label("chat-feed-list").
						EstimatedRowHeight(96).
						Overscan(4).
						FollowEnd().
						RowStyle(chatFeedRowStyle).
						OnWidth(func(w float32) {
							setChatFeedWidth(pg, w)
							wide := w <= 0 || w >= 480
							if wideFeedSig.Peek() != wide {
								wideFeedSig.Set(wide)
							}
						}).
						Style(
							style.Width(style.Percent(100)),
							style.Height(style.Percent(100)),
							style.Grow(1),
							style.MinHeight(0),
							style.PaddingTop(16),
							style.PaddingBottom(func() float32 { return max(120, reserveSig.Get()) }),
							style.Gap(0),
						)
					feedScroll := myui.NewScrollState()
					list.Element.TrackScroll(feedScroll)
					setChatFeedList(pg, list)
					myui.OnCleanup(func() {
						clearChatFeedList(pg, list)
					})
					myui.Effect(func() {
						rows := feedRows.Get()
						applyChatListSessionTransition(pg, list, rows)
					})

					chat.JumpToLatestButtonAt(p, "chat-jump-latest", func() float32 {
						return max(124, reserveSig.Get()+6)
					}, func() bool {
						if !list.Valid() || list.AtEnd() {
							return false
						}
						return chat.ShouldShowJumpToLatest(feedScroll.MaxY(), feedScroll.Y())
					}, s != nil && s.Locale == protocol.LocaleZh, func() {
						pg.jumpChatFeedToLatest()
					})
				}
			})

			myui.Show(wideFeedSig.Get, func() {
				myui.Dynamic(func() {
					if pg.domains != nil && pg.domains.FeedRev != nil {
						_ = pg.domains.FeedRev.Get()
					}
					opts := pg.snapshotChatFeedOptions(s)
					entries := pg.cachedChatFeedEntries(opts)
					turns := ExtractChatTurns(entries)
					chat.TurnNavigator(p, turns, len(entries), opts.HasTaskHud, func(t chat.TurnAnchor, _ float32) {
						scrollChatFeedToTurn(pg, opts.SessionID, t.Seq, t.EntryIndex)
					})
				})
			})

			myui.Dynamic(func() {
				if pg.domains != nil && pg.domains.FeedRev != nil {
					_ = pg.domains.FeedRev.Get()
				}
				renderChatSelectionToolbar(p, s, pg)
			})
		})
}

func (pg *Page) cachedChatFeedEntries(opts chatFeedOptions) []ChatFeedEntry {
	if opts.FeedEntries != nil {
		return opts.FeedEntries
	}
	if len(opts.Events) == 0 {
		return nil
	}
	sig := opts.SessionID + "|" + sessionEventsSignature(opts.Events)
	if pg.cachedFeedSig == sig && pg.cachedFeedEntries != nil {
		out := pg.cachedFeedEntries
		return out
	}

	entries := BuildChatFeedEntries(opts.Events)
	pg.cachedFeedSig = sig
	pg.cachedFeedEntries = entries
	return entries
}

func usableProjectRuntime(runtimes []protocol.RuntimeInfo, active string, hasProvider bool) bool {
	for _, rt := range runtimes {
		if !sameRuntimeID(rt.Id, active) || !rt.Settings.Enabled || rt.Installation.Status != protocol.InstallationStatusAvailable || rt.Stop != "" {
			continue
		}
		available := rt.Installation.Available
		return hasProvider || (available != nil && available.Via == protocol.ViaExecutable)
	}
	return false
}

func renderChatFeedEmptyState(p design.Palette, s *state.App, pg *Page, repo *RepoEntry, activeRuntime string) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	issues := append([]protocol.Issue(nil), pg.RepoIssues...)
	runtimes := pg.Runtimes
	if len(issues) == 0 && s != nil {
		issues = append(issues, boardSliceOf(s).Issues...)
	}
	var repoName, branch string
	if repo != nil {
		repoName = repo.Name
		branch = repo.Branch
	}
	hasProvider := s != nil && s.Store != nil && s.Store.Ops != nil && s.Store.Ops.Get().ChatProviderReady
	ready := usableProjectRuntime(runtimes, activeRuntime, hasProvider)
	starters := buildContextStarterPrompts(repo, issues, zh)
	chat.WelcomePrompts(p, chat.WelcomePromptsProps{
		RepoName:     repoName,
		Branch:       branch,
		RuntimeLabel: runtimeDisplayName(runtimes, activeRuntime),
		RuntimeReady: ready,
		NoRepository: hasNoRepository(repo),
		StarterCards: starters[:min(2, len(starters))],
		OnPickCard: func(prompt string) {
			pg.appendDraft(prompt)
			pg.bumpDomains(s, DomainComposer)
		},
		RenderExtra: func() {
			if !ready && !hasProvider {
				myui.Box().Label("no-provider-onboarding-banner").Style(style.Width(style.Percent(100))).Children(func() {
					design.NoticeStrip(
						"key",
						design.PickLocale(zh, "尚无可用于对话的模型服务，请配置 API Key 或启用本机 CLI。", "No chat provider is ready. Configure an API key or enable a local CLI."),
						design.PickLocale(zh, "配置 API Key", "Configure API Key"),
						design.TagToneWarn,
						func() {
							if s != nil {
								s.Navigate("/settings/providers")
							}
						},
						p,
					)
				})
			}
		},
	})
}

func renderChatFeedStep(
	p design.Palette,
	s *state.App,
	pg *Page,
	opts chatFeedOptions,
	ev protocol.SessionEvent,
	lastUserEv *protocol.SessionEvent,
	rowKey string,
	turnDurationMs int64,
	trailing bool,
	spine chat.TreeSpineProps,
	feedSnap *myui.Memo[*chatFeedPayloadCache],
) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage:
		renderChatUserBubble(p, s, pg, opts, ev)

	case protocol.SessionEventTypeSubagentReport:
		if ev.SubagentReport != nil {
			foldKey := fmt.Sprintf("subagent-report:%d", ev.Seq)
			chat.SubagentReportReceipt(p, chat.SubagentReportReceiptProps{
				Seq:      ev.Seq,
				Report:   *ev.SubagentReport,
				Expanded: opts.ExpandedKeys[foldKey],
				Zh:       zh,
				OnToggle: func() { pg.toggleChatExpandedKey(s, foldKey) },
			})
		}

	case protocol.SessionEventTypeAssistantMessage:
		renderChatAssistantMessage(p, s, pg, opts, ev, lastUserEv, rowKey, turnDurationMs, trailing && opts.Working, feedSnap)

	case protocol.SessionEventTypeAssistantThinking:
		renderThinkingBlock(p, s, pg, opts, ev, opts.StepDurations[ev.Seq], trailing, spine)

	case protocol.SessionEventTypeToolCall:
		activityWidgets(p, s, pg, opts, ev, opts.StepDurations[ev.Seq], false, spine)

	case protocol.SessionEventTypeContextCompacted:
		chat.CheckpointBar(chat.CheckpointBarProps{
			Kind:      chat.CheckpointBarCompacted,
			Title:     locales.ChatContextCompacted(),
			Summary:   ev.Text,
			TestLabel: "chat-compacted-marker",
		}, p)

	case protocol.SessionEventTypeMemoryRecalled:
		chat.NoticeRow(p, ev.Text)

	case protocol.SessionEventTypeRunError:
		renderEnhancedChatErrorBanner(p, s, pg, opts.Repo, opts.SessionID, ev, lastUserEv)

	case protocol.SessionEventTypeHookNotice:
		chat.NoticeRow(p, firstNonEmpty(ev.Text, locales.ChatHookNotice()))

	case protocol.SessionEventTypeSubagentActivity:
		if ev.SubagentActivity != nil {
			chat.NoticeRow(p, ev.SubagentActivity.Summary())
		}

	case protocol.SessionEventTypeLlmRetry:
		chat.NoticeRow(p, firstNonEmpty(ev.Text, locales.ChatLlmRetry()))

	case protocol.SessionEventTypePermissionResolved:
		approved := ev.Ok == nil || *ev.Ok
		if strings.EqualFold(strings.TrimSpace(ev.Text), string(protocol.SessionPermissionDecisionDeny)) {
			approved = false
		}
		detail := ""
		if ev.Permission != nil {
			switch {
			case ev.Permission.Tool != "" && ev.Permission.Summary != "":
				detail = ev.Permission.Tool + " · " + design.TruncateRunes(ev.Permission.Summary, 48)
			case ev.Permission.Tool != "":
				detail = ev.Permission.Tool
			case ev.Permission.Summary != "":
				detail = design.TruncateRunes(ev.Permission.Summary, 48)
			}
		}
		if ev.Output != nil && strings.TrimSpace(*ev.Output) != "" {
			note := design.TruncateRunes(strings.TrimSpace(*ev.Output), 64)
			if detail != "" {
				detail += " — " + note
			} else {
				detail = note
			}
		}
		chat.PermissionResolvedRow(p, ev.Seq, approved, detail, zh)

	case protocol.SessionEventTypeInteractionResolved:
		accepted := ev.Ok == nil || *ev.Ok
		choice := ""
		if ev.InteractionResolution != nil {
			accepted = ev.InteractionResolution.Accepted
			if ev.InteractionResolution.Choice != nil {
				choice = strings.TrimSpace(*ev.InteractionResolution.Choice)
			}
		}
		chat.InteractionResolvedRow(p, ev.Seq, accepted, choice, zh)

	case protocol.SessionEventTypeRunEnd:
		if ev.IsFailure() {
			renderEnhancedChatErrorBanner(p, s, pg, opts.Repo, opts.SessionID, ev, lastUserEv)
		}
	}
}

func renderChatUserBubble(p design.Palette, s *state.App, pg *Page, opts chatFeedOptions, ev protocol.SessionEvent) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	foldKey := fmt.Sprintf("user-fold:%d", ev.Seq)
	repo := opts.Repo
	copyKey := fmt.Sprintf("msg-copy:%d", ev.Seq)

	var attViews []chat.AttachmentView
	if ev.Attachments != nil {
		for aIdx, attID := range *ev.Attachments {
			av := chat.AttachmentView{
				ID:     attID,
				Name:   attID,
				Copied: opts.CopiedKeys[fmt.Sprintf("att-copy:%d:%d", ev.Seq, aIdx)],
			}
			if cached := pg.cachedAttachmentImage(attID); cached != nil {
				if cached.Name != "" {
					av.Name = cached.Name
				}
				av.Mime = cached.Mime
				av.Size = cached.Size
				av.IsDocument = cached.IsDoc || chat.IsDocumentFilename(av.Name)
				if cached.Source != nil {
					av.Image = cached.Source
					av.RawBytes = cached.Raw
				}
			}
			attViews = append(attViews, av)
		}
	}

	userRow := chat.MessageBubble(p, chat.MessageBubbleProps{
		Seq:          ev.Seq,
		TimeMs:       ev.Time,
		Text:         ev.Text,
		Attachments:  attViews,
		Expanded:     opts.ExpandedKeys[foldKey],
		Copied:       opts.CopiedKeys[copyKey],
		Zh:           zh,
		OnToggleFold: func() { pg.toggleChatExpandedKey(s, foldKey) },
		OnCopyText: func() {
			platform.ClipboardWrite(ev.Text)
			pg.flashCopied(s, copyKey)
		},
		OnCopyAttachment: func(idx int, att chat.AttachmentView) {
			_ = platform.ClipboardWriteImage(att.RawBytes)
			pg.flashCopied(s, fmt.Sprintf("att-copy:%d:%d", ev.Seq, idx))
		},
		OnOpenAttachment: func(_ int, att chat.AttachmentView) {
			if len(att.RawBytes) > 0 {
				pg.openMemoryImageInPrimarySource(s, repo, att.ID, att.Name, att.RawBytes)
				return
			}
			if att.ID != "" {
				openRepoFileTarget(s, pg, repo, att.ID)
			}
		},
		OnBindAttachImage: func(el myui.Element, att chat.AttachmentView) {
			pg.attachImageWatermarkShareMenu(el, s, att.RawBytes, att.Name, repoNameOf(repo), runtimeDisplayName(nil, opts.ActiveRuntime))
		},
		OnOpenFile: func(fp string) {
			openRepoFileTarget(s, pg, repo, fp)
		},
		OnRetry: func() {
			var atts []string
			if ev.Attachments != nil {
				atts = append(atts, (*ev.Attachments)...)
			}
			pg.sendSessionPromptToSessionRPC(s, repo, opts.SessionID, ev.Text, atts, false)
		},
		OnEdit: func() {
			ui := pg.activeUI()
			ui.EditingSeq = ev.Seq
			input := pg.ux.ComposerInputRef
			ui.EditingPreview = design.TruncateRunes(strings.ReplaceAll(strings.TrimSpace(ev.Text), "\n", " "), 56)
			chat.SetComposerText(input, ev.Text)
			pg.bumpDomains(s, DomainComposer)
		},
	})
	attachChatSelectionCapture(userRow, s, pg, opts, ev)
	pg.attachChatMessageShare(userRow, s, opts, ev)
}

func renderChatAssistantMessage(
	p design.Palette,
	s *state.App,
	pg *Page,
	opts chatFeedOptions,
	ev protocol.SessionEvent,
	lastUserEv *protocol.SessionEvent,
	rowKey string,
	turnDurationMs int64,
	streaming bool,
	feedSnap *myui.Memo[*chatFeedPayloadCache],
) {
	repo := opts.Repo
	copyKey := fmt.Sprintf("msg-copy:%d", ev.Seq)
	zh := s != nil && s.Locale == protocol.LocaleZh
	baseDir := ""
	if repo != nil {
		baseDir = repo.Path
	}

	var onRetry func()
	if lastUserEv != nil {
		retryEv := *lastUserEv
		onRetry = func() {
			var atts []string
			if retryEv.Attachments != nil {
				atts = append(atts, (*retryEv.Attachments)...)
			}
			pg.sendSessionPromptToSessionRPC(s, repo, opts.SessionID, retryEv.Text, atts, false)
		}
	}

	run := ""
	if ev.Run != nil {
		run = *ev.Run
	}
	key := fmt.Sprintf("chat:%s:%s:%d", opts.SessionID, run, ev.Seq)

	liveText := func() string {
		if feedSnap != nil {
			if snap := feedSnap.Get(); snap != nil {
				if entry, ok := snap.entryByKey[rowKey]; ok && entry.Step != nil {
					return entry.Step.Text
				}
			}
		}
		return ev.Text
	}
	liveStreaming := func() bool {
		if feedSnap != nil {
			if snap := feedSnap.Get(); snap != nil {
				return snap.assistantStreamingByKey[rowKey]
			}
		}
		return streaming
	}
	liveDuration := func() int64 {
		if feedSnap != nil {
			if snap := feedSnap.Get(); snap != nil {
				return snap.assistantDurationByKey[rowKey]
			}
		}
		return turnDurationMs
	}
	liveTime := func() int64 {
		if feedSnap != nil {
			if snap := feedSnap.Get(); snap != nil {
				if t := snap.assistantTimeByKey[rowKey]; t > 0 {
					return t
				}
			}
		}
		return ev.Time
	}
	latestEvent := func() protocol.SessionEvent {
		if feedSnap != nil {
			if snap := feedSnap.Peek(); snap != nil {
				if entry, ok := snap.entryByKey[rowKey]; ok && entry.Step != nil {
					return *entry.Step
				}
			}
		}
		return ev
	}

	msgEl := chat.StreamingReply(p, chat.StreamingReplyProps{
		Seq:              ev.Seq,
		TimeMs:           ev.Time,
		Text:             ev.Text,
		TurnDurationMs:   turnDurationMs,
		Streaming:        streaming,
		TextFunc:         liveText,
		StreamingFunc:    liveStreaming,
		TurnDurationFunc: liveDuration,
		TimeFunc:         liveTime,
		Copied:           opts.CopiedKeys[copyKey],
		HasWorkspace:     repo != nil,
		CanRetry:         lastUserEv != nil,
		Zh:               zh,
		ShareLabel:       shareMenuLabel(s),
		RenderMarkdown: func(_ string, _ bool) {
			rich.VvStreamingMarkdownFunc(p, liveText, liveStreaming, rich.VvMarkdownProps{
				Size:               rich.MarkdownSizeBase,
				BaseDir:            baseDir,
				Mentions:           true,
				AllowInteractiveUI: true,
				Selectable:         true,
				DisableCodeFold:    true,
				Width:              chatFeedMarkdownWidth(pg),
				StreamEngine:       pg.answers.Get(key, true, true),
				OnInsertSelection:  func(fields []rich.Selection) { pg.insertAnswerSelection(s, opts.SessionID, fields) },
				Highlight:          design.ShikiHighlight,
				OnCodeCopy:         func(code string) { platform.ClipboardWrite(code) },
				OnImageCopy:        func(raw []byte) { _ = platform.ClipboardWriteImage(raw) },
				OnImageShare: func(raw []byte, alt string) {
					pg.openMarkdownImageShare(s, raw, alt, repoNameOf(repo), runtimeDisplayName(nil, opts.ActiveRuntime))
				},
				OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
					pg.handleMarkdownLink(s, repo, linkEv.URL)
				},
				OnIssuePress: func(ev rich.VvIssuePressEvent) {
					if s != nil {
						s.OpenIssueNumber(ev.Number)
					}
				},
				OnNotePress: func(ev rich.VvNotePressEvent) {
					if s != nil {
						s.OpenTarget(state.RouteNotes, ev.ID)
					}
				},
			})
		},
		OnCopy: func() {
			platform.ClipboardWrite(latestEvent().Text)
			pg.flashCopied(s, copyKey)
		},
		OnForward: func() { pg.forwardAssistantMessageRPC(s, latestEvent().Text) },
		OnShare:   func() { pg.openShareCard(s, buildChatMessageShareRequest(opts, latestEvent(), "", nil, "")) },
		OnRetry:   onRetry,
		OnRunShellCode: func(code string) {
			if repo == nil {
				return
			}
			pg.openOrFocusRightTerminal(p, s, repo)
			pty := pg.PTYs[pg.activeUI().ActiveRightTermID]
			if pty != nil {
				_ = pty.WriteInput([]byte(strings.TrimSpace(code) + "\r"))
			}
		},
		OnCompareDiff: func() {
			if repo != nil {
				pg.switchRightHubTab(s, RightTabChanges, false)
				pg.scheduleRepoDiskRefresh(s, repo)
			}
		},
		OnOpenFile: func(fp string) {
			openRepoFileTarget(s, pg, repo, fp)
		},
	})
	attachChatSelectionCapture(msgEl, s, pg, opts, ev)
	pg.attachChatMessageShare(msgEl, s, opts, ev)
}

func renderThinkingBlock(
	p design.Palette,
	s *state.App,
	pg *Page,
	opts chatFeedOptions,
	ev protocol.SessionEvent,
	durationMs int64,
	trailing bool,
	spine chat.TreeSpineProps,
) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	streaming := trailing && opts.Working
	key := fmt.Sprintf("think:%d", ev.Seq)
	open, hasManual := opts.ExpandedKeys[key]
	if !hasManual {
		open = opts.VerboseProcess
	}
	copyKey := fmt.Sprintf("think-copy:%d", ev.Seq)
	chat.ThinkingBlock(p, chat.ThinkingBlockProps{
		Seq:        ev.Seq,
		Text:       ev.Text,
		DurationMs: durationMs,
		Streaming:  streaming,
		Open:       open,
		Copied:     opts.CopiedKeys[copyKey],
		Zh:         zh,
		Spine:      spine,
		OnToggle:   func() { pg.toggleChatExpandedKey(s, key) },
		OnCopy: func(body string) {
			platform.ClipboardWrite(body)
			pg.flashCopied(s, copyKey)
		},
	})
}

func openRepoFileTarget(s *state.App, pg *Page, repo *RepoEntry, rawTarget string) {
	if repo == nil || strings.TrimSpace(rawTarget) == "" {
		return
	}
	parsedPath, line := chat.ParseFileLineURL(rawTarget)
	rel := parsedPath
	if repo.Path != "" && filepath.IsAbs(rel) {
		if r, err := filepath.Rel(repo.Path, rel); err == nil && !strings.HasPrefix(r, "..") {
			rel = r
		}
	}
	if line > 0 {
		rel = fmt.Sprintf("%s:%d", rel, line)
	}
	pg.openFileInPrimarySource(s, repo, rel)
}
