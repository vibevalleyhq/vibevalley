package projects

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// ChatFeedOptions configures the ChatFeed view assembly.
var chatFeedRowStyle = style.Of(
	style.Radius(0),
	style.Width(style.Percent(100)),
)

type ChatFeedOptions struct {
	SessionID         string
	Repo              *RepoEntry
	ActiveRuntime     string
	Events            []protocol.SessionEvent
	FeedEntries       []ChatFeedEntry
	EventsLoaded      bool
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
func ChatFeed(p design.Palette, s *shell.Shell, pg *Page) {
	readOpts := func() ChatFeedOptions {
		if s != nil {
			shell.TrackSeqSig(s.SessionsSeq)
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
		if opts.SessionID != "" && !opts.EventsLoaded {
			return chatFeedModeLoading
		}
		return chatFeedModeEmpty
	})

	feedRows := myui.NewMemoFunc(func() []chatFeedRowItem {
		opts := readOpts()
		entries := pg.cachedChatFeedEntries(opts)
		optMsgs := optimisticMessagesSnapshot(pg, opts.SessionID)
		if len(entries) == 0 && len(optMsgs) == 0 && !opts.Working {
			return nil
		}
		rows, payload := buildChatFeedRows(s, opts, entries, optMsgs)
		setChatFeedPayload(pg, payload)
		return rows
	}, slices.Equal)

	wideFeedSig := myui.NewSignal(true)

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
							myui.Column().Style(style.Padding(16, 20, 20, 20), style.Width(style.Percent(100)), style.MaxWidth(840)).Children(func() {
								chat.LoadingSkeleton(p, s != nil && s.Locale == protocol.LocaleZh)
							})
						})
					}).Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Grow(1), style.MinHeight(0))

				case chatFeedModeEmpty:
					design.ScrollContainer(p, func() {
						myui.Dynamic(func() {
							opts := readOpts()
							myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
								myui.Column().Style(style.Padding(16, 20, 20, 20), style.Width(style.Percent(100)), style.MaxWidth(840)).Children(func() {
									renderChatFeedEmptyState(p, s, pg, opts.Repo, opts.ActiveRuntime)
								})
							})
						})
					}).Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Grow(1), style.MinHeight(0))

				default:
					list := myui.List(feedRows, func(it chatFeedRowItem) string { return it.Key }, func(it chatFeedRowItem, _ myui.ListRow) {
						renderChatFeedRow(p, s, pg, it)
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
							style.Padding(16, 0, 20, 0),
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

					chat.JumpToLatestPill(p, func() bool {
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
					chat.TurnNavigator(p, turns, len(entries), opts.HasTaskHud, func(t ChatTurnAnchor, _ float32) {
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

func (pg *Page) cachedChatFeedEntries(opts ChatFeedOptions) []ChatFeedEntry {
	if opts.FeedEntries != nil {
		return opts.FeedEntries
	}
	if len(opts.Events) == 0 {
		return nil
	}
	sig := opts.SessionID + "|" + sessionEventsSignature(opts.Events)
	pg.mu.Lock()
	if pg.cachedFeedSig == sig && pg.cachedFeedEntries != nil {
		out := pg.cachedFeedEntries
		pg.mu.Unlock()
		return out
	}
	pg.mu.Unlock()

	entries := BuildChatFeedEntries(opts.Events)
	pg.mu.Lock()
	pg.cachedFeedSig = sig
	pg.cachedFeedEntries = entries
	pg.mu.Unlock()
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

func renderChatFeedEmptyState(p design.Palette, s *shell.Shell, pg *Page, repo *RepoEntry, activeRuntime string) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	pg.mu.Lock()
	issues := append([]protocol.Issue(nil), pg.RepoIssues...)
	runtimes := pg.Runtimes
	pg.mu.Unlock()
	if len(issues) == 0 && s != nil && s.Bridge != nil {
		issues = append(issues, s.Bridge.Board().Issues...)
	}
	var repoName, branch string
	if repo != nil {
		repoName = repo.Name
		branch = repo.Branch
	}
	hasProvider := pg.HasConfiguredProvider != nil && pg.HasConfiguredProvider(s)
	ready := usableProjectRuntime(runtimes, activeRuntime, hasProvider)
	starters := BuildContextStarterPrompts(repo, issues, zh)
	chat.WelcomePrompts(p, chat.WelcomePromptsProps{
		RepoName:     repoName,
		Branch:       branch,
		RuntimeLabel: RuntimeDisplayName(runtimes, activeRuntime),
		RuntimeReady: ready,
		NoRepository: hasNoRepository(repo),
		StarterCards: starters[:min(2, len(starters))],
		OnPickCard: func(prompt string) {
			pg.appendDraft(prompt)
			pg.bumpDomains(s, DomainComposer)
		},
		RenderExtra: func() {
			if !ready && !hasProvider && pg.RenderNoProviderBanner != nil {
				pg.RenderNoProviderBanner(s, p)
			}
		},
	})
}

func renderChatFeedStep(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	lastUserEv *protocol.SessionEvent,
	turnDurationMs int64,
	trailing bool,
	spine chat.TreeSpineProps,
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
		renderChatAssistantMessage(p, s, pg, opts, ev, lastUserEv, turnDurationMs, trailing && opts.Working)

	case protocol.SessionEventTypeAssistantThinking:
		renderThinkingBlock(p, s, pg, opts, ev, opts.StepDurations[ev.Seq], trailing, spine)

	case protocol.SessionEventTypeToolCall:
		ActivityWidgets(p, s, pg, opts, ev, opts.StepDurations[ev.Seq], false, spine)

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

func renderChatUserBubble(p design.Palette, s *shell.Shell, pg *Page, opts ChatFeedOptions, ev protocol.SessionEvent) {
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
			pg.attachImageWatermarkShareMenu(el, s, att.RawBytes, att.Name, repoNameOf(repo), RuntimeDisplayName(nil, opts.ActiveRuntime))
		},
		OnOpenFile: func(fp string) {
			openRepoFileTarget(s, pg, repo, fp)
		},
		OnRetry: func() {
			var atts []string
			if ev.Attachments != nil {
				atts = append(atts, (*ev.Attachments)...)
			}
			pg.sendSessionPromptToSession(s, repo, opts.SessionID, ev.Text, atts, false)
		},
		OnEdit: func() {
			pg.mu.Lock()
			pg.EditingSeq = ev.Seq
			input := pg.ux.ComposerInputRef
			pg.EditingPreview = design.TruncateRunes(strings.ReplaceAll(strings.TrimSpace(ev.Text), "\n", " "), 56)
			pg.mu.Unlock()
			chat.SetComposerText(input, ev.Text)
			pg.bumpDomains(s, DomainComposer)
		},
	})
	attachChatSelectionCapture(userRow, s, pg, opts, ev)
	pg.attachChatMessageShare(userRow, s, opts, ev)
}

func renderChatAssistantMessage(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	lastUserEv *protocol.SessionEvent,
	turnDurationMs int64,
	streaming bool,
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
			pg.sendSessionPromptToSession(s, repo, opts.SessionID, retryEv.Text, atts, false)
		}
	}

	msgEl := chat.StreamingReply(p, chat.StreamingReplyProps{
		Seq:            ev.Seq,
		TimeMs:         ev.Time,
		Text:           ev.Text,
		TurnDurationMs: turnDurationMs,
		Streaming:      streaming,
		Copied:         opts.CopiedKeys[copyKey],
		HasWorkspace:   repo != nil,
		CanRetry:       lastUserEv != nil,
		Zh:             zh,
		ShareLabel:     shareMenuLabel(s),
		RenderMarkdown: func(source string, isStreaming bool) {
			rich.VvMarkdown(p, rich.VvMarkdownProps{
				Source:          source,
				Size:            rich.MarkdownSizeBase,
				BaseDir:         baseDir,
				Mentions:        true,
				Streaming:       isStreaming,
				AllowGenUI:      true,
				AllowWidget:     true,
				Selectable:      true,
				DisableCodeFold: true,
				Width:           chatFeedMarkdownWidth(pg),
				StreamEngine:    rich.CachedStreamEngine(fmt.Sprintf("chat:%s:%d", opts.SessionID, ev.Seq), true, true),
				Highlight:       syntax.ShikiHighlight,
				OnCodeCopy:      func(code string) { platform.ClipboardWrite(code) },
				OnImageCopy:     func(raw []byte) { _ = platform.ClipboardWriteImage(raw) },
				OnImageShare: func(raw []byte, alt string) {
					pg.openMarkdownImageShare(s, raw, alt, repoNameOf(repo), RuntimeDisplayName(nil, opts.ActiveRuntime))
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
						s.OpenTarget(shell.RouteNotes, ev.ID)
					}
				},
			})
		},
		OnCopy: func() {
			platform.ClipboardWrite(ev.Text)
			pg.flashCopied(s, copyKey)
		},
		OnForward: func() { pg.forwardAssistantMessage(s, ev.Text) },
		OnShare:   func() { pg.openShareCard(s, buildChatMessageShareRequest(opts, ev, "", nil, "")) },
		OnRetry:   onRetry,
		OnRunShellCode: func(code string) {
			if repo == nil {
				return
			}
			pg.openOrFocusRightTerminal(p, s, repo)
			pg.mu.Lock()
			pty := pg.PTYs[pg.ActiveRightTermID]
			pg.mu.Unlock()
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
	s *shell.Shell,
	pg *Page,
	opts ChatFeedOptions,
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

func openRepoFileTarget(s *shell.Shell, pg *Page, repo *RepoEntry, rawTarget string) {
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

func toChatChildSteps(steps []protocol.SessionChildStep) []chat.ChildStep {
	if len(steps) == 0 {
		return nil
	}
	out := make([]chat.ChildStep, 0, len(steps))
	for _, cs := range steps {
		item := chat.ChildStep{
			StepIndex: cs.StepIndex,
			Kind:      string(cs.Kind),
			HasTokens: cs.InputTokens != nil || cs.OutputTokens != nil,
		}
		if cs.Content != nil {
			item.Content = *cs.Content
		}
		if cs.Error != nil {
			item.Error = *cs.Error
		}
		if cs.InputTokens != nil {
			item.InputTokens = *cs.InputTokens
		}
		if cs.OutputTokens != nil {
			item.OutputTokens = *cs.OutputTokens
		}
		out = append(out, item)
	}
	return out
}

// ActivityWidgets renders a calm single-line parameter-aware ToolCallRow via gui/components/chat.
func ActivityWidgets(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	durationMs int64,
	embedded bool,
	spine chat.TreeSpineProps,
) {
	pv := BuildToolPreview(ev)
	key := fmt.Sprintf("tool:%d", ev.Seq)
	open, hasManual := opts.ExpandedKeys[key]
	if !hasManual {
		open = opts.VerboseProcess
	}
	outExpandKey := fmt.Sprintf("tool-out:%d", ev.Seq)
	outCopyKey := fmt.Sprintf("tool-out-copy:%d", ev.Seq)
	actText, threadID := "", ""
	if ev.ActionText != nil {
		actText = *ev.ActionText
	}
	if ev.ThreadId != nil {
		threadID = *ev.ThreadId
	}
	var childCalls []protocol.SessionEvent
	if opts.ToolChildren != nil {
		childCalls = opts.ToolChildren[ev.Seq]
	} else {
		childCalls = BuildToolCallChildren(opts.Events)[ev.Seq]
	}
	var renderChildren func()
	if len(childCalls) > 0 {
		renderChildren = func() {
			for i, childEv := range childCalls {
				childSpine := chat.TreeSpineProps{ConnectBelow: i < len(childCalls)-1}
				ActivityWidgets(p, s, pg, opts, childEv, opts.StepDurations[childEv.Seq], true, childSpine)
			}
		}
	}

	wsRoot := ""
	if opts.Repo != nil {
		wsRoot = opts.Repo.Path
	}

	chat.ToolUseBar(p, chat.ToolUseBarProps{
		Seq:               ev.Seq,
		ActionText:        actText,
		Preview:           pv,
		DurationMs:        durationMs,
		Running:           ev.Ok == nil && opts.Working,
		Denied:            opts.DeniedToolSeqs[ev.Seq],
		Embedded:          embedded,
		HasWorkspace:      opts.Repo != nil,
		WorkspaceRoot:     wsRoot,
		Spine:             spine,
		ThreadID:          threadID,
		ActiveChildConvID: opts.ActiveChildConvID,
		ChildSteps:        toChatChildSteps(opts.ChildSteps),
		Open:              open,
		OutputExpanded:    opts.ExpandedKeys[outExpandKey],
		OutputCopied:      opts.CopiedKeys[outCopyKey],
		Zh:                s != nil && s.Locale == protocol.LocaleZh,
		OnToggle:          func() { pg.toggleChatExpandedKey(s, key) },
		OnToggleOutput:    func() { pg.toggleChatExpandedKey(s, outExpandKey) },
		OnCopyText:        func(txt string) { platform.ClipboardWrite(txt) },
		OnCopyOutput: func(txt string) {
			platform.ClipboardWrite(txt)
			pg.flashCopied(s, outCopyKey)
		},
		OnOpenFile: func(fp string) {
			openRepoFileTarget(s, pg, opts.Repo, fp)
		},
		OnOpenDiff: func(fp string) {
			if opts.Repo != nil {
				pg.openDiffInRightHub(s, opts.Repo, fp)
			}
		},
		OnOpenURL: func(rawURL string) {
			if c := myui.Current(); c != nil && rawURL != "" {
				c.OpenURL(rawURL)
			}
		},
		OnOpenSubagent: func(convID string) {
			pg.loadChildTranscript(s, opts.SessionID, convID)
		},
		RenderChildToolRows: renderChildren,
	})
}

func renderToolHeaderChips(p design.Palette, pv ToolPreviewData, zh bool) {
	chat.RenderToolHeaderChips(p, pv, zh)
}

func renderSubagentTranscriptCard(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	convID string,
	steps []protocol.SessionChildStep,
) {
	chat.SubagentTraceCard(p, chat.SubagentTraceCardProps{
		ConversationID: convID,
		Steps:          toChatChildSteps(steps),
		Zh:             s != nil && s.Locale == protocol.LocaleZh,
		OnClose: func() {
			pg.mu.Lock()
			pg.ActiveChildConvID = ""
			if activeKey := pg.ActiveSessionUIKey; !activeKey.IsEmpty() {
				if ui := pg.SessionUI[activeKey]; ui != nil {
					ui.ActiveChildConvID = ""
				}
			}
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainFeed)
		},
	})
}

func toChatPermissionPrompt(req protocol.SessionPermissionRequest, fallbackText string) chat.PermissionPrompt {
	out := chat.PermissionPrompt{
		RequestID:    req.RequestId,
		Tool:         req.Tool,
		Summary:      req.Summary,
		FallbackText: fallbackText,
	}
	if req.Input != nil {
		out.Input = *req.Input
	}
	if req.Plan != nil {
		out.Plan = *req.Plan
	}
	return out
}

func toChatInteractionPrompt(req protocol.SessionInteractionRequest) chat.InteractionPrompt {
	out := chat.InteractionPrompt{
		RequestID: req.RequestId,
		Questions: chat.PromptQuestionsFromModel(req.Questions),
	}
	if len(out.Questions) > 0 {
		q0 := out.Questions[0]
		out.Question = q0.Question
		out.Header = q0.Header
		out.MultiSelect = q0.MultiSelect
		out.AllowCustom = q0.AllowOther
		out.Secret = q0.Secret
		out.Options = q0.Options
	}
	return out
}

// ChatPromptDock renders pending Plan, Permission, and Ask-User cards via gui/components/chat.
func ChatPromptDock(p design.Palette, s *shell.Shell, pg *Page) {
	myui.Dynamic(func() {
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		if pg.domains != nil && pg.domains.FeedRev != nil {
			_ = pg.domains.FeedRev.Get()
		}
		opts := pg.snapshotChatFeedOptions(s)
		rawPrompts, nonPlanPerms := CollectPendingPrompts(opts.Events, opts.ResolvedRequests)
		safePerms, _ := PartitionBatchPermissions(nonPlanPerms)
		optNotices := collectOptimisticPermNotices(pg, opts)

		permByID := make(map[string]protocol.SessionPermissionRequest, len(rawPrompts))
		interByID := make(map[string]protocol.SessionInteractionRequest, len(rawPrompts))
		prompts := make([]chat.PendingPrompt, 0, len(rawPrompts))
		for _, rp := range rawPrompts {
			item := chat.PendingPrompt{RequestID: rp.RequestID}
			if rp.Permission != nil {
				permByID[rp.RequestID] = *rp.Permission
				cp := toChatPermissionPrompt(*rp.Permission, rp.FallbackText)
				item.Permission = &cp
			}
			if rp.Interaction != nil {
				interByID[rp.RequestID] = *rp.Interaction
				ci := toChatInteractionPrompt(*rp.Interaction)
				item.Interaction = &ci
			}
			prompts = append(prompts, item)
		}

		pg.mu.Lock()
		idx := max(0, pg.ActivePromptIndex)
		if len(prompts) > 0 && idx >= len(prompts) {
			idx = len(prompts) - 1
			pg.ActivePromptIndex = idx
		}
		pg.mu.Unlock()

		chat.PromptDock(p, chat.PromptDockProps{
			Runtime:               opts.ActiveRuntime,
			Prompts:               prompts,
			NonPlanPermCount:      len(nonPlanPerms),
			SafePermCount:         len(safePerms),
			ActiveIndex:           idx,
			OptimisticNotices:     optNotices,
			Zh:                    s != nil && s.Locale == protocol.LocaleZh,
			RegisterPermShortcuts: true,
			OnSetActiveIndex: func(next int) {
				pg.mu.Lock()
				pg.ActivePromptIndex = next
				pg.mu.Unlock()
				pg.bumpDomains(s, DomainFeed)
			},
			OnAllowSafeBatch: func() {
				pg.respondPermissionBatchAsync(s, opts.SessionID, safePerms, protocol.SessionPermissionDecisionAllowOnce)
			},
			OnDenyAllBatch: func() {
				pg.respondPermissionBatchAsync(s, opts.SessionID, nonPlanPerms, protocol.SessionPermissionDecisionDeny)
			},
			PromptInputSignal: func(key chat.PromptSignalKey) *myui.Signal[string] {
				return pg.promptInputSignal(key)
			},
			PromptError: func(requestID string) string {
				pg.mu.Lock()
				defer pg.mu.Unlock()
				return pg.PromptErrors[requestID]
			},
			IsDetailExpanded: func(requestID string) bool {
				pg.mu.Lock()
				defer pg.mu.Unlock()
				return pg.ChatExpandedKeys["perm-detail:"+requestID]
			},
			IsDetailCopied: func(requestID string) bool {
				pg.mu.Lock()
				defer pg.mu.Unlock()
				return pg.CopiedKeys["perm-copy:"+requestID]
			},
			OnToggleDetailExpand: func(requestID string) {
				pg.toggleChatExpandedKey(s, "perm-detail:"+requestID)
			},
			OnCopyDetail: func(requestID, detail string) {
				platform.ClipboardWrite(detail)
				pg.flashCopied(s, "perm-copy:"+requestID)
			},
			OnRespondPermission: func(req chat.PermissionPrompt, decision chat.PermissionDecision, reason string) bool {
				rawReq, ok := permByID[req.RequestID]
				if !ok {
					rawReq = protocol.SessionPermissionRequest{RequestId: req.RequestID, Tool: req.Tool, Summary: req.Summary}
				}
				return pg.respondPermissionOptimistic(s, opts.SessionID, rawReq, toProtocolPermissionDecision(decision), reason)
			},
			OnRespondPlan: func(req chat.PermissionPrompt, approve bool, revision string) bool {
				dec := protocol.SessionPermissionDecisionDeny
				if approve {
					dec = protocol.SessionPermissionDecisionAllowOnce
				}
				return pg.respondPermission(s, opts.SessionID, req.RequestID, dec, revision)
			},
			InteractionChoices: func(requestID string) map[string]bool {
				pg.mu.Lock()
				defer pg.mu.Unlock()
				if pg.InteractionChoices[requestID] == nil {
					return nil
				}
				out := make(map[string]bool, len(pg.InteractionChoices[requestID]))
				for k, v := range pg.InteractionChoices[requestID] {
					if v {
						out[k] = true
					}
				}
				return out
			},
			OnToggleOption: func(req chat.InteractionPrompt, optionID string) {
				pg.toggleInteractionOption(s, req.RequestID, optionID, req.MultiSelect, req.AllowCustom)
			},
			OnSubmitInteraction: func(req chat.InteractionPrompt, picked map[string]bool) bool {
				if rawReq, ok := interByID[req.RequestID]; ok {
					return pg.submitInteractionResponse(s, opts.SessionID, rawReq, picked)
				}
				return false
			},
			OnSubmitQuestionAnswers: func(req chat.InteractionPrompt, answers map[string]chat.PromptItemAnswer) bool {
				if rawReq, ok := interByID[req.RequestID]; ok {
					return pg.submitMultiQuestionResponse(s, opts.SessionID, rawReq, answers)
				}
				return false
			},
			OnCancelInteraction: func(req chat.InteractionPrompt) bool {
				return pg.respondInteraction(s, opts.SessionID, req.RequestID, "", true)
			},
			RenderPlanMarkdown: func(requestID, planMarkdown string) {
				rich.VvMarkdown(p, rich.VvMarkdownProps{
					Source:          planMarkdown,
					Size:            rich.MarkdownSizeSm,
					Mentions:        true,
					AllowGenUI:      true,
					AllowWidget:     true,
					Selectable:      true,
					DisableCodeFold: true,
					Width:           min(float32(720), chatFeedMarkdownWidth(pg)),
					StreamEngine:    rich.CachedStreamEngine("chat-plan:"+requestID, true, true),
					Highlight:       syntax.ShikiHighlight,
					OnCodeCopy:      func(code string) { platform.ClipboardWrite(code) },
					OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
						pg.handleMarkdownLink(s, nil, linkEv.URL)
					},
				})
			},
		})
	})
}

type chatFeedViewMode uint8

const (
	chatFeedModeLoading chatFeedViewMode = iota
	chatFeedModeEmpty
	chatFeedModeList
)

func fnvMix64(h, v uint64) uint64 {
	h ^= v
	return h * 1099511628211
}

func chatEventContentSig(ev protocol.SessionEvent) uint64 {
	var h uint64 = 14695981039346656037
	h = fnvMix64(h, uint64(ev.Seq))
	h = fnvMix64(h, uint64(ev.Revision))
	h = fnvMixStr(h, string(ev.Type))
	h = fnvMix64(h, uint64(len(ev.Text)))
	if len(ev.Text) > 0 {
		h = fnvMix64(h, uint64(ev.Text[0])|(uint64(ev.Text[len(ev.Text)-1])<<8))
	}
	if ev.Tool != nil {
		h = fnvMixStr(h, *ev.Tool)
	}
	if ev.Input != nil {
		h = fnvMix64(h, uint64(len(*ev.Input))+1)
	}
	if ev.Output != nil {
		h = fnvMix64(h, uint64(len(*ev.Output))+1)
	}
	if ev.Ok != nil {
		if *ev.Ok {
			h = fnvMix64(h, 2)
		} else {
			h = fnvMix64(h, 1)
		}
	}
	if ev.Attachments != nil {
		h = fnvMix64(h, uint64(len(*ev.Attachments)))
	}
	return h
}

func buildChatFeedRows(
	s *shell.Shell,
	opts ChatFeedOptions,
	entries []ChatFeedEntry,
	optMsgs []optimisticUserMsg,
) ([]chatFeedRowItem, *chatFeedPayloadCache) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	repoID := ""
	if opts.Repo != nil {
		repoID = opts.Repo.ID
	}
	sid := opts.SessionID
	capHint := len(entries) + len(optMsgs) + 4
	rows := make([]chatFeedRowItem, 0, capHint)
	payload := &chatFeedPayloadCache{
		opts:            opts,
		entries:         entries,
		entryByKey:      make(map[string]ChatFeedEntry, len(entries)),
		editGroupsByKey: make(map[string][]ChatFeedEntry),
		lastUserBySeq:   make(map[int64]*protocol.SessionEvent),
		optByID:         make(map[string]optimisticUserMsg, len(optMsgs)),
		rowIndexBySeq:   make(map[int64]int, len(entries)),
	}

	if opts.HasMore {
		rows = append(rows, chatFeedRowItem{
			Key:            sid + "|load-earlier",
			SessionID:      sid,
			Kind:           chatFeedRowLoadEarlier,
			HasTaskHud:     opts.HasTaskHud,
			LoadingEarlier: opts.LoadingEarlier,
			Zh:             zh,
		})
	}

	var lastTurnDuration int64
	var lastUserEv *protocol.SessionEvent
	for idx := 0; idx < len(entries); idx++ {
		entry := entries[idx]
		if entry.Step == nil {
			continue
		}
		// Group 2+ consecutive top-level file-edit steps into a 2-level Edit subtree branch.
		if isGroupableEditEntry(entry, opts) && idx+1 < len(entries) && isGroupableEditEntry(entries[idx+1], opts) {
			endIdx := idx + 1
			for endIdx+1 < len(entries) && isGroupableEditEntry(entries[endIdx+1], opts) {
				endIdx++
			}
			groupEntries := entries[idx : endIdx+1]
			isTrailing := endIdx == len(entries)-1
			rows = append(rows, buildChatEditGroupRowItem(sid, repoID, zh, opts, groupEntries, len(rows), payload, isTrailing))
			idx = endIdx
			continue
		}
		isTrailing := idx == len(entries)-1
		ev := *entry.Step
		if ev.Type == protocol.SessionEventTypeUserMessage {
			cp := ev
			lastUserEv = &cp
		}
		if d, ok := opts.TurnDurations[ev.Seq]; ok && d > 0 {
			lastTurnDuration = d
		}
		key := sid + "|step:" + strconv.FormatInt(ev.Seq, 10)
		payload.entryByKey[key] = entry
		if lastUserEv != nil {
			payload.lastUserBySeq[ev.Seq] = lastUserEv
		}
		payload.rowIndexBySeq[ev.Seq] = len(rows)

		var expanded, outExpanded, copied, outCopied, denied bool
		var dur int64
		var streaming, rowWorking bool
		switch ev.Type {
		case protocol.SessionEventTypeUserMessage:
			expanded = opts.ExpandedKeys[fmt.Sprintf("user-fold:%d", ev.Seq)]
			copied = opts.CopiedKeys[fmt.Sprintf("msg-copy:%d", ev.Seq)]
			if ev.Attachments != nil {
				for aIdx := range *ev.Attachments {
					if opts.CopiedKeys[fmt.Sprintf("att-copy:%d:%d", ev.Seq, aIdx)] {
						copied = true
					}
				}
			}
		case protocol.SessionEventTypeAssistantMessage:
			copied = opts.CopiedKeys[fmt.Sprintf("msg-copy:%d", ev.Seq)]
			dur = lastTurnDuration
			streaming = isTrailing && opts.Working
			rowWorking = streaming
		case protocol.SessionEventTypeAssistantThinking:
			tk := fmt.Sprintf("think:%d", ev.Seq)
			open, hasManual := opts.ExpandedKeys[tk]
			streaming = isTrailing && opts.Working
			if !hasManual {
				open = opts.VerboseProcess
			}
			expanded = open
			copied = opts.CopiedKeys[fmt.Sprintf("think-copy:%d", ev.Seq)]
			dur = opts.StepDurations[ev.Seq]
			rowWorking = streaming
		case protocol.SessionEventTypeToolCall:
			tk := fmt.Sprintf("tool:%d", ev.Seq)
			open, hasManual := opts.ExpandedKeys[tk]
			if !hasManual {
				open = opts.VerboseProcess
			}
			expanded = open
			outExpanded = opts.ExpandedKeys[fmt.Sprintf("tool-out:%d", ev.Seq)]
			denied = opts.DeniedToolSeqs[ev.Seq]
			copied = opts.CopiedKeys[fmt.Sprintf("tool-copy:%d", ev.Seq)]
			outCopied = opts.CopiedKeys[fmt.Sprintf("tool-out-copy:%d", ev.Seq)]
			dur = opts.StepDurations[ev.Seq]
			rowWorking = ev.Ok == nil && opts.Working
		case protocol.SessionEventTypeRunError, protocol.SessionEventTypeRunEnd:
			expanded = opts.ExpandedKeys[fmt.Sprintf("err-detail:%d", ev.Seq)]
			dur = opts.StepDurations[ev.Seq]
		default:
			dur = opts.StepDurations[ev.Seq]
		}

		rows = append(rows, chatFeedRowItem{
			Key:            key,
			SessionID:      sid,
			Kind:           chatFeedRowStep,
			Seq:            ev.Seq,
			ContentSig:     chatEventContentSig(ev),
			Expanded:       expanded,
			OutputExpanded: outExpanded,
			Copied:         copied,
			OutputCopied:   outCopied,
			Denied:         denied,
			DurationMs:     dur,
			Trailing:       isTrailing,
			Streaming:      streaming,
			Working:        rowWorking,
			HasTaskHud:     opts.HasTaskHud,
			Verbose:        opts.VerboseProcess,
			Zh:             zh,
			ActiveRuntime:  opts.ActiveRuntime,
			RepoID:         repoID,
		})

		if isTrailing && !opts.Working && ev.Type == protocol.SessionEventTypeAssistantMessage {
			nextKey := sid + "|next:" + strconv.FormatInt(ev.Seq, 10)
			payload.entryByKey[nextKey] = entry
			var changeCount uint64
			if opts.Repo != nil {
				changeCount = uint64(len(opts.Repo.Changes))
			}
			rows = append(rows, chatFeedRowItem{
				Key:        nextKey,
				SessionID:  sid,
				Kind:       chatFeedRowNextSteps,
				Seq:        ev.Seq,
				ContentSig: fnvMix64(chatEventContentSig(ev), changeCount),
				HasTaskHud: opts.HasTaskHud,
				Zh:         zh,
				RepoID:     repoID,
			})
		}
	}

	for _, m := range optMsgs {
		payload.optByID[m.localID] = m
		var h uint64 = 14695981039346656037
		h = fnvMixStr(h, m.text)
		h = fnvMixStr(h, m.status)
		h = fnvMixStr(h, m.errMsg)
		rows = append(rows, chatFeedRowItem{
			Key:        sid + "|opt:" + m.localID,
			SessionID:  sid,
			Kind:       chatFeedRowOptimisticMsg,
			LocalID:    m.localID,
			ContentSig: h,
			HasTaskHud: opts.HasTaskHud,
			Zh:         zh,
			RepoID:     repoID,
		})
	}

	if opts.ActiveChildConvID != "" && len(opts.ChildSteps) > 0 {
		var h uint64 = 14695981039346656037
		h = fnvMixStr(h, opts.ActiveChildConvID)
		h = fnvMix64(h, uint64(len(opts.ChildSteps)))
		for _, cs := range opts.ChildSteps {
			h = fnvMix64(h, uint64(cs.StepIndex))
			h = fnvMixStr(h, string(cs.Kind))
			h = fnvMix64(h, uint64(len(cs.ToolCalls)))
			if cs.Content != nil {
				h = fnvMixStr(h, *cs.Content)
			}
		}
		rows = append(rows, chatFeedRowItem{
			Key:        sid + "|subagent:" + opts.ActiveChildConvID,
			SessionID:  sid,
			Kind:       chatFeedRowSubagentTranscript,
			LocalID:    opts.ActiveChildConvID,
			ContentSig: h,
			HasTaskHud: opts.HasTaskHud,
			Zh:         zh,
			RepoID:     repoID,
		})
	}

	if opts.Working && len(opts.Events) > 0 {
		workSummary := SummarizeActiveWork(opts.Events, zh, 0)
		if workSummary == "" {
			workSummary = locales.ChatThinkingStreamingResponse()
		}
		var turnStartMs int64
		for _, ev := range slices.Backward(opts.Events) {
			if ev.Time > 0 && (turnStartMs == 0 || ev.Time < turnStartMs) {
				turnStartMs = ev.Time
			}
			if ev.Type == protocol.SessionEventTypeUserMessage {
				if ev.Time > 0 {
					turnStartMs = ev.Time
				}
				break
			}
		}
		if turnStartMs <= 0 {
			turnStartMs = time.Now().UnixMilli()
		}
		rows = append(rows, chatFeedRowItem{
			Key:             sid + "|working",
			SessionID:       sid,
			Kind:            chatFeedRowWorking,
			Working:         true,
			HasTaskHud:      opts.HasTaskHud,
			Zh:              zh,
			WorkSummaryText: workSummary,
			WorkStartMs:     turnStartMs,
		})
	}

	rows = assignChatFeedSpineLinks(rows, payload, sid, zh, repoID)
	payload.rows = rows
	return rows, payload
}

func renderChatFeedRow(p design.Palette, s *shell.Shell, pg *Page, item chatFeedRowItem) {
	payload := getChatFeedPayload(pg)
	padTop, padBottom := float32(5), float32(5)
	if item.SpineEnabled {
		if item.SpineAbove {
			padTop = 0
		} else {
			padTop = 6
		}
		if item.SpineBelow {
			padBottom = 0
		} else {
			padBottom = 8
		}
	} else if item.Kind == chatFeedRowStep && payload != nil {
		if entry, ok := payload.entryByKey[item.Key]; ok && entry.Step != nil {
			switch entry.Step.Type {
			case protocol.SessionEventTypeToolCall:
				padTop, padBottom = 0, 1
			case protocol.SessionEventTypeAssistantThinking:
				padTop, padBottom = 2, 2
			}
		}
	}
	myui.Column().
		Style(style.Width(style.Percent(100)), style.Align(style.Center)).
		Children(func() {
			myui.Column().
				Style(style.Padding(padTop, 20, padBottom, 20), style.Width(style.Percent(100)), style.MaxWidth(840)).
				Children(func() {
					switch item.Kind {
					case chatFeedRowLoadEarlier:
						// Virtualized myui.List only mounts row 0 when the user scrolls within overscan
						// of the top of the feed; auto-load earlier history seamlessly while holding scroll place.
						myui.Effect(func() {
							sid := item.SessionID
							if sid == "" || pg.isSessionLoadingEarlier(sid) {
								return
							}
							ux := chatUXFor(pg)
							ux.mu.Lock()
							list := ux.chatList
							rowCount := 0
							if ux.payload != nil {
								rowCount = len(ux.payload.rows)
							}
							ux.mu.Unlock()
							if list != nil && list.Valid() {
								if !list.AtEnd() || rowCount <= 16 {
									holdChatFeedPlace(pg)
									pg.loadEarlierSessionEventsAsync(s, sid)
								}
							}
						})
						myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
							labelText := locales.ChatLoadEarlierMessages()
							if item.LoadingEarlier {
								labelText = design.PickLocale(item.Zh, "正在加载更早消息…", "Loading earlier messages…")
							}
							design.ActionButtonWithIcon("moveUp", labelText, design.ButtonGhost, p).
								Label("chat-load-earlier").
								Disabled(item.LoadingEarlier).
								Style(style.Height(24), style.PaddingX(10)).
								OnClick(func() {
									holdChatFeedPlace(pg)
									pg.loadEarlierSessionEventsAsync(s, item.SessionID)
								})
						})

					case chatFeedRowStep:
						if payload == nil {
							return
						}
						entry, ok := payload.entryByKey[item.Key]
						if !ok || entry.Step == nil {
							return
						}
						ev := *entry.Step
						lastUserEv := payload.lastUserBySeq[ev.Seq]
						spine := chat.TreeSpineProps{
							Enabled:      item.SpineEnabled,
							ConnectAbove: item.SpineAbove,
							ConnectBelow: item.SpineBelow,
							ActiveBranch: item.SpineActive,
						}
						renderChatFeedStep(p, s, pg, payload.opts, ev, lastUserEv, item.DurationMs, item.Trailing, spine)

					case chatFeedRowEditGroup:
						if payload == nil {
							return
						}
						groupEntries := payload.editGroupsByKey[item.Key]
						if len(groupEntries) == 0 {
							return
						}
						renderChatEditGroupRow(p, s, pg, payload.opts, item, groupEntries)

					case chatFeedRowProcessHeader:
						chat.ProcessStepHeader(p, chat.ProcessStepHeaderProps{
							Seq:     item.Seq,
							Icon:    item.HeaderIcon,
							Heading: item.HeaderLabel,
							Working: item.Working,
							Spine: chat.TreeSpineProps{
								Enabled:      item.SpineEnabled,
								ConnectAbove: item.SpineAbove,
								ConnectBelow: item.SpineBelow,
								ActiveBranch: item.SpineActive,
							},
						})

					case chatFeedRowNextSteps:
						if payload == nil {
							return
						}
						entry, ok := payload.entryByKey[item.Key]
						if !ok || entry.Step == nil {
							return
						}
						opts := payload.opts
						zh := s != nil && s.Locale == protocol.LocaleZh
						chips := SuggestNextStepActions(payload.entries, *entry.Step, opts.Repo, zh)
						chat.FollowUpList(p, chat.FollowUpListProps{
							Items: chips,
							OnSelect: func(c NextStepSuggestion) {
								switch c.Action {
								case "diff":
									if opts.Repo != nil {
										pg.switchRightHubTab(s, RightTabChanges, false)
										pg.scheduleRepoDiskRefresh(s, opts.Repo)
									}
								case "draft":
									pg.appendDraft(c.Prompt)
									pg.bumpDomains(s, DomainComposer)
								default:
									pg.sendSessionPromptToSession(s, opts.Repo, opts.SessionID, c.Prompt, nil, false)
								}
							},
						})

					case chatFeedRowOptimisticMsg:
						if payload == nil {
							return
						}
						if m, ok := payload.optByID[item.LocalID]; ok {
							renderOptimisticUserBubble(p, s, pg, payload.opts, m)
						}

					case chatFeedRowSubagentTranscript:
						if payload == nil || len(payload.opts.ChildSteps) == 0 {
							return
						}
						renderSubagentTranscriptCard(p, s, pg, item.LocalID, payload.opts.ChildSteps)

					case chatFeedRowWorking:
						chat.WorkingIndicator(p, item.WorkStartMs)
					}
				})
		})
}
