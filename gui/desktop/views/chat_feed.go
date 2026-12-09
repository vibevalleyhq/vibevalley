package views

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/chat"
	"vibevalley.dev/vibevalley/gui/components/biz/rich"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// ChatFeedOptions configures the ChatFeed view assembly.
type ChatFeedOptions struct {
	SessionID         string
	Repo              *projectRepoEntry
	ActiveRuntime     string
	Events            []protocol.SessionEvent
	FeedEntries       []ChatFeedEntry
	EventsLoaded      bool
	ResolvedRequests  map[string]bool
	ExpandedKeys      map[string]bool
	CopiedKeys        map[string]bool
	DeniedToolSeqs    map[int64]bool
	TurnDurations     map[int64]int64
	StepDurations     map[int64]int64
	ActiveChildConvID string
	ChildSteps        []protocol.SessionChildStep
	FollowTail        bool
	Working           bool
	HasTaskHud        bool
	VerboseProcess    bool
	HasMore           bool
}

// ChatFeed renders the virtualized Agent conversation feed by assembling `kit/ui/components/chat` rows.
func ChatFeed(p components.Palette, s *shell.Shell, st *projectsViewState) {
	readOpts := func() ChatFeedOptions {
		if s != nil {
			trackSeqSig(s.SessionsSeq)
		}
		if st.feedRev != nil {
			_ = st.feedRev.Get()
		}
		return st.snapshotChatFeedOptions(s)
	}

	feedMode := myui.NewMemo(func() chatFeedViewMode {
		opts := readOpts()
		entries := st.cachedChatFeedEntries(opts)
		optMsgs := optimisticMessagesSnapshot(st, opts.SessionID)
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
		entries := st.cachedChatFeedEntries(opts)
		optMsgs := optimisticMessagesSnapshot(st, opts.SessionID)
		if len(entries) == 0 && len(optMsgs) == 0 && !opts.Working {
			return nil
		}
		rows, payload := buildChatFeedRows(s, opts, entries, optMsgs)
		setChatFeedPayload(st, payload)
		return rows
	}, slices.Equal)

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
					components.ScrollContainer(p, func() {
						myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
							myui.Column().Style(style.Padding(16, 20, 20, 20), style.Width(style.Percent(100)), style.MaxWidth(840)).Children(func() {
								chat.LoadingSkeleton(p, s != nil && s.Locale == protocol.LocaleZh)
							})
						})
					}).Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Grow(1), style.MinHeight(0))

				case chatFeedModeEmpty:
					components.ScrollContainer(p, func() {
						myui.Dynamic(func() {
							opts := readOpts()
							myui.Column().Style(style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
								myui.Column().Style(style.Padding(16, 20, 20, 20), style.Width(style.Percent(100)), style.MaxWidth(840)).Children(func() {
									renderChatFeedEmptyState(p, s, st, opts.Repo, opts.ActiveRuntime)
								})
							})
						})
					}).Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Grow(1), style.MinHeight(0))

				default:
					list := myui.List(feedRows, func(it chatFeedRowItem) string { return it.Key }, func(it chatFeedRowItem, _ myui.ListRow) {
						renderChatFeedRow(p, s, st, it)
					}).
						Label("chat-feed-list").
						EstimatedRowHeight(96).
						Overscan(4).
						FollowEnd().
						RowStyle(style.Radius(0)).
						Style(
							style.Width(style.Percent(100)),
							style.Height(style.Percent(100)),
							style.Grow(1),
							style.MinHeight(0),
							style.Padding(16, 0, 20, 0),
							style.Gap(10),
						)
					setChatFeedList(st, list)
					myui.OnCleanup(func() {
						clearChatFeedList(st, list)
					})
					myui.Effect(func() {
						rows := feedRows.Get()
						applyChatListSessionTransition(st, list, rows)
					})

					chat.JumpToLatestPill(p, func() bool {
						return list.Valid() && !list.AtEnd()
					}, s != nil && s.Locale == protocol.LocaleZh, func() {
						st.jumpChatFeedToLatest()
					})
				}
			})

			myui.Dynamic(func() {
				if st.feedRev != nil {
					_ = st.feedRev.Get()
				}
				opts := st.snapshotChatFeedOptions(s)
				entries := st.cachedChatFeedEntries(opts)
				turns := ExtractChatTurns(entries)
				chat.TurnNavigator(p, turns, len(entries), opts.HasTaskHud, func(t ChatTurnAnchor, _ float32) {
					scrollChatFeedToTurn(st, opts.SessionID, t.Seq, t.EntryIndex)
				})
			})

			myui.Dynamic(func() {
				if st.feedRev != nil {
					_ = st.feedRev.Get()
				}
				renderChatSelectionToolbar(p, s, st)
			})
		})
}

func chatFeedTailSignature(sessionID string, events []protocol.SessionEvent, pendingCount int, working bool) string {
	n := len(events)
	var lastSeq int64
	var lastLen int
	if n > 0 {
		last := events[n-1]
		lastSeq = last.Seq
		lastLen = len(last.Text)
	}
	return fmt.Sprintf("%s|%d|%d|%d|%d|%t", sessionID, n, lastSeq, lastLen, pendingCount, working)
}

func (st *projectsViewState) cachedChatFeedEntries(opts ChatFeedOptions) []ChatFeedEntry {
	if opts.FeedEntries != nil {
		return opts.FeedEntries
	}
	if len(opts.Events) == 0 {
		return nil
	}
	sig := opts.SessionID + "|" + sessionEventsSignature(opts.Events)
	st.mu.Lock()
	if st.cachedFeedSig == sig && st.cachedFeedEntries != nil {
		out := st.cachedFeedEntries
		st.mu.Unlock()
		return out
	}
	st.mu.Unlock()

	entries := BuildChatFeedEntries(opts.Events)
	st.mu.Lock()
	st.cachedFeedSig = sig
	st.cachedFeedEntries = entries
	st.mu.Unlock()
	return entries
}

func renderChatFeedEmptyState(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry, activeRuntime string) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	st.mu.Lock()
	issues := append([]protocol.Issue(nil), st.RepoIssues...)
	st.mu.Unlock()
	if len(issues) == 0 && s != nil && s.Bridge != nil {
		issues = append(issues, s.Bridge.Board().Issues...)
	}
	var repoName, branch string
	if repo != nil {
		repoName = repo.Name
		branch = repo.Branch
	}
	chat.EmptyState(p, chat.EmptyStateProps{
		RepoName:     repoName,
		Branch:       branch,
		RuntimeLabel: activeRuntime,
		StarterCards: BuildContextStarterPrompts(repo, issues, zh),
		OnPickCard: func(prompt string) {
			st.ChatDraft.Set(prompt)
			st.bumpDomains(s, projDomainComposer)
		},
		RenderExtra: func() {
			if st.workbench != nil && st.workbench.Settings != nil {
				st.workbench.Settings.RenderNoProviderOnboardingBanner(s, p)
			}
		},
	})
}

func renderChatFeedStep(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	lastUserEv *protocol.SessionEvent,
	turnDurationMs int64,
	trailing bool,
) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage:
		renderChatUserBubble(p, s, st, opts, ev)

	case protocol.SessionEventTypeAssistantMessage:
		renderChatAssistantMessage(p, s, st, opts, ev, lastUserEv, turnDurationMs, trailing && opts.Working)

	case protocol.SessionEventTypeAssistantThinking:
		renderThinkingBlock(p, s, st, opts, ev, opts.StepDurations[ev.Seq], trailing)

	case protocol.SessionEventTypeToolCall:
		ActivityWidgets(p, s, st, opts, ev, opts.StepDurations[ev.Seq], false)

	case protocol.SessionEventTypeContextCompacted:
		chat.CompactedMarker(p, ev.Text)

	case protocol.SessionEventTypeMemoryRecalled:
		chat.NoticeRow(p, ev.Text)

	case protocol.SessionEventTypeRunError:
		renderEnhancedChatErrorBanner(p, s, st, opts.Repo, opts.SessionID, ev, lastUserEv)

	case protocol.SessionEventTypeHookNotice:
		chat.NoticeRow(p, firstNonEmpty(ev.Text, locales.ChatHookNotice()))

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
				detail = ev.Permission.Tool + " · " + projectsTruncateRunes(ev.Permission.Summary, 48)
			case ev.Permission.Tool != "":
				detail = ev.Permission.Tool
			case ev.Permission.Summary != "":
				detail = projectsTruncateRunes(ev.Permission.Summary, 48)
			}
		}
		if ev.Output != nil && strings.TrimSpace(*ev.Output) != "" {
			note := projectsTruncateRunes(strings.TrimSpace(*ev.Output), 64)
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
			renderEnhancedChatErrorBanner(p, s, st, opts.Repo, opts.SessionID, ev, lastUserEv)
		}
	}
}

func renderChatUserBubble(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions, ev protocol.SessionEvent) {
	repo := opts.Repo
	zh := s != nil && s.Locale == protocol.LocaleZh
	foldKey := fmt.Sprintf("user-fold:%d", ev.Seq)
	copyKey := fmt.Sprintf("msg-copy:%d", ev.Seq)

	var attViews []chat.AttachmentView
	if ev.Attachments != nil {
		for aIdx, attID := range *ev.Attachments {
			av := chat.AttachmentView{
				ID:     attID,
				Name:   attID,
				Copied: opts.CopiedKeys[fmt.Sprintf("att-copy:%d:%d", ev.Seq, aIdx)],
			}
			if cached := st.cachedAttachmentImage(attID); cached != nil && cached.Source != nil {
				av.Name = cached.Name
				av.Image = cached.Source
				av.RawBytes = cached.Raw
			}
			attViews = append(attViews, av)
		}
	}

	userRow := chat.UserBubble(p, chat.UserBubbleProps{
		Seq:          ev.Seq,
		TimeMs:       ev.Time,
		Text:         ev.Text,
		Attachments:  attViews,
		Expanded:     opts.ExpandedKeys[foldKey],
		Copied:       opts.CopiedKeys[copyKey],
		Zh:           zh,
		OnToggleFold: func() { st.toggleChatExpandedKey(s, foldKey) },
		OnCopyText: func() {
			platform.ClipboardWrite(ev.Text)
			st.flashCopied(s, copyKey)
		},
		OnCopyAttachment: func(idx int, att chat.AttachmentView) {
			_ = platform.ClipboardWriteImage(att.RawBytes)
			st.flashCopied(s, fmt.Sprintf("att-copy:%d:%d", ev.Seq, idx))
		},
		OnBindAttachImage: func(el myui.Element, att chat.AttachmentView) {
			attachImageWatermarkShareMenu(el, s, att.RawBytes, att.Name, repoNameOf(repo), RuntimeDisplayName(nil, opts.ActiveRuntime))
		},
		OnRetry: func() {
			var atts []string
			if ev.Attachments != nil {
				atts = append(atts, (*ev.Attachments)...)
			}
			st.sendSessionPromptToSessionRPC(s, repo, opts.SessionID, ev.Text, atts, false)
		},
		OnEdit: func() {
			st.mu.Lock()
			st.EditingSeq = ev.Seq
			st.EditingPreview = projectsTruncateRunes(strings.ReplaceAll(strings.TrimSpace(ev.Text), "\n", " "), 56)
			st.mu.Unlock()
			st.ChatDraft.Set(ev.Text)
			st.bumpDomains(s, projDomainComposer)
		},
	})
	attachChatSelectionCapture(userRow, s, st, opts, ev)
	attachChatMessageShare(userRow, s, st, opts, ev)
}

func renderChatAssistantMessage(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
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
			st.sendSessionPromptToSessionRPC(s, repo, opts.SessionID, retryEv.Text, atts, false)
		}
	}

	msgEl := chat.AssistantMessage(p, chat.AssistantMessageProps{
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
				Width:           760,
				StreamEngine:    rich.CachedStreamEngine(fmt.Sprintf("chat:%s:%d", opts.SessionID, ev.Seq), true, true),
				Highlight:       widgets.ShikiHighlight,
				OnCodeCopy:      func(code string) { platform.ClipboardWrite(code) },
				OnImageCopy:     func(raw []byte) { _ = platform.ClipboardWriteImage(raw) },
				OnImageShare: func(raw []byte, alt string) {
					openMarkdownImageShare(s, raw, alt, repoNameOf(repo), RuntimeDisplayName(nil, opts.ActiveRuntime))
				},
				OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
					handleDesktopMarkdownLink(s, st, repo, linkEv.URL)
				},
				OnIssuePress: func(_ rich.VvIssuePressEvent) {
					if s != nil {
						s.Navigate(string(shell.RouteBoard))
					}
				},
				OnNotePress: func(_ rich.VvNotePressEvent) {
					if s != nil {
						s.Navigate(string(shell.RouteNotes))
					}
				},
			})
		},
		OnCopy: func() {
			platform.ClipboardWrite(ev.Text)
			st.flashCopied(s, copyKey)
		},
		OnForward: func() { st.forwardAssistantMessageRPC(s, ev.Text) },
		OnShare:   func() { openShareCardStudio(s, buildChatMessageShareConfig(opts, ev, "", nil, "")) },
		OnRetry:   onRetry,
		OnRunShellCode: func(code string) {
			if repo == nil {
				return
			}
			st.openOrFocusRightTerminal(p, s, repo)
			st.mu.Lock()
			pty := st.PTYs[st.ActiveRightTermID]
			st.mu.Unlock()
			if pty != nil {
				_ = pty.WriteInput([]byte(strings.TrimSpace(code) + "\r"))
			}
		},
		OnCompareDiff: func() {
			if repo != nil {
				st.refreshRepoDiskState(repo)
				st.switchRightHubTab(s, rightTabChanges, false)
			}
		},
		OnOpenFile: func(fp string) {
			openRepoFileTarget(s, st, repo, fp)
		},
	})
	attachChatSelectionCapture(msgEl, s, st, opts, ev)
	attachChatMessageShare(msgEl, s, st, opts, ev)
}

func renderThinkingBlock(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	durationMs int64,
	trailing bool,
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
		OnToggle:   func() { st.toggleChatExpandedKey(s, key) },
		OnCopy: func(body string) {
			platform.ClipboardWrite(body)
			st.flashCopied(s, copyKey)
		},
	})
}

func openRepoFileTarget(s *shell.Shell, st *projectsViewState, repo *projectRepoEntry, rawTarget string) {
	if repo == nil || strings.TrimSpace(rawTarget) == "" {
		return
	}
	parsedPath, line := ParseFileLineURL(rawTarget)
	rel := parsedPath
	if repo.Path != "" && filepath.IsAbs(rel) {
		if r, err := filepath.Rel(repo.Path, rel); err == nil && !strings.HasPrefix(r, "..") {
			rel = r
		}
	}
	if line > 0 {
		rel = fmt.Sprintf("%s:%d", rel, line)
	}
	st.openFileInPrimarySource(s, repo, rel)
}

func toChatChildSteps(steps []protocol.SessionChildStep) []chat.ChildStep {
	if len(steps) == 0 {
		return nil
	}
	out := make([]chat.ChildStep, 0, len(steps))
	for _, cs := range steps {
		item := chat.ChildStep{
			StepIndex: cs.StepIndex,
			Kind:      cs.Kind,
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

// ActivityWidgets renders a calm single-line parameter-aware ToolCallRow via kit/ui/components/chat.
func ActivityWidgets(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	opts ChatFeedOptions,
	ev protocol.SessionEvent,
	durationMs int64,
	embedded bool,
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
	childCalls := BuildToolCallChildren(opts.Events)[ev.Seq]
	var renderChildren func()
	if len(childCalls) > 0 {
		renderChildren = func() {
			for _, childEv := range childCalls {
				ActivityWidgets(p, s, st, opts, childEv, opts.StepDurations[childEv.Seq], true)
			}
		}
	}

	chat.ToolCallRow(p, chat.ToolCallRowProps{
		Seq:               ev.Seq,
		ActionText:        actText,
		Preview:           pv,
		DurationMs:        durationMs,
		Running:           ev.Ok == nil && opts.Working,
		Denied:            opts.DeniedToolSeqs[ev.Seq],
		Embedded:          embedded,
		HasWorkspace:      opts.Repo != nil,
		ThreadID:          threadID,
		ActiveChildConvID: opts.ActiveChildConvID,
		ChildSteps:        toChatChildSteps(opts.ChildSteps),
		Open:              open,
		OutputExpanded:    opts.ExpandedKeys[outExpandKey],
		OutputCopied:      opts.CopiedKeys[outCopyKey],
		Zh:                s != nil && s.Locale == protocol.LocaleZh,
		OnToggle:          func() { st.toggleChatExpandedKey(s, key) },
		OnToggleOutput:    func() { st.toggleChatExpandedKey(s, outExpandKey) },
		OnCopyText:        func(txt string) { platform.ClipboardWrite(txt) },
		OnCopyOutput: func(txt string) {
			platform.ClipboardWrite(txt)
			st.flashCopied(s, outCopyKey)
		},
		OnOpenFile: func(fp string) {
			openRepoFileTarget(s, st, opts.Repo, fp)
		},
		OnOpenDiff: func(fp string) {
			if opts.Repo != nil {
				st.openDiffInRightHub(s, opts.Repo, fp)
			}
		},
		OnOpenURL: func(rawURL string) {
			if c := myui.Current(); c != nil && rawURL != "" {
				c.OpenURL(rawURL)
			}
		},
		OnOpenSubagent: func(convID string) {
			st.loadChildTranscriptRPC(s, opts.SessionID, convID)
		},
		RenderChildToolRows: renderChildren,
	})
}

func renderToolHeaderChips(p components.Palette, pv ToolPreviewData, zh bool) {
	chat.RenderToolHeaderChips(p, pv, zh)
}

func renderSubagentTranscriptCard(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	convID string,
	steps []protocol.SessionChildStep,
) {
	chat.SubagentTranscriptCard(p, convID, toChatChildSteps(steps), func() {
		st.mu.Lock()
		st.ActiveChildConvID = ""
		if activeKey := st.ActiveSessionUIKey; activeKey != "" {
			if ui := st.SessionUI[activeKey]; ui != nil {
				ui.ActiveChildConvID = ""
			}
		}
		st.mu.Unlock()
		st.bumpDomains(s, projDomainFeed)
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
		RequestID:   req.RequestId,
		Question:    req.Question,
		MultiSelect: req.MultiSelect,
		AllowCustom: req.AllowCustom,
		Options:     make([]chat.PromptOption, 0, len(req.Options)),
	}
	if req.Header != nil {
		out.Header = *req.Header
	}
	for _, opt := range req.Options {
		po := chat.PromptOption{ID: opt.Id, Label: opt.Label}
		if opt.Description != nil {
			po.Description = *opt.Description
		}
		if opt.Warning != nil {
			po.Warning = *opt.Warning
		}
		out.Options = append(out.Options, po)
	}
	return out
}

// ChatPromptDock renders pending Plan, Permission, and Ask-User cards via kit/ui/components/chat.
func ChatPromptDock(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Dynamic(func() {
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		if st.feedRev != nil {
			_ = st.feedRev.Get()
		}
		opts := st.snapshotChatFeedOptions(s)
		rawPrompts, nonPlanPerms := CollectPendingPrompts(opts.Events, opts.ResolvedRequests)
		safePerms, _ := PartitionBatchPermissions(nonPlanPerms)
		optNotices := collectOptimisticPermNotices(st, opts)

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

		st.mu.Lock()
		idx := max(0, st.ActivePromptIndex)
		if len(prompts) > 0 && idx >= len(prompts) {
			idx = len(prompts) - 1
			st.ActivePromptIndex = idx
		}
		st.mu.Unlock()

		chat.PromptDock(p, chat.PromptDockProps{
			Prompts:               prompts,
			NonPlanPermCount:      len(nonPlanPerms),
			SafePermCount:         len(safePerms),
			ActiveIndex:           idx,
			OptimisticNotices:     optNotices,
			Zh:                    s != nil && s.Locale == protocol.LocaleZh,
			RegisterPermShortcuts: true,
			OnSetActiveIndex: func(next int) {
				st.mu.Lock()
				st.ActivePromptIndex = next
				st.mu.Unlock()
				st.bumpDomains(s, projDomainFeed)
			},
			OnAllowSafeBatch: func() {
				st.respondPermissionBatchAsync(s, opts.SessionID, safePerms, protocol.SessionPermissionDecisionAllowOnce)
			},
			OnDenyAllBatch: func() {
				st.respondPermissionBatchAsync(s, opts.SessionID, nonPlanPerms, protocol.SessionPermissionDecisionDeny)
			},
			PromptInputSignal: func(kind, requestID string) *myui.Signal[string] {
				return st.promptInputSignal(kind, requestID)
			},
			PromptError: func(requestID string) string {
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.PromptErrors[requestID]
			},
			IsDetailExpanded: func(requestID string) bool {
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.ChatExpandedKeys["perm-detail:"+requestID]
			},
			IsDetailCopied: func(requestID string) bool {
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.CopiedKeys["perm-copy:"+requestID]
			},
			OnToggleDetailExpand: func(requestID string) {
				st.toggleChatExpandedKey(s, "perm-detail:"+requestID)
			},
			OnCopyDetail: func(requestID, detail string) {
				platform.ClipboardWrite(detail)
				st.flashCopied(s, "perm-copy:"+requestID)
			},
			OnRespondPermission: func(req chat.PermissionPrompt, decision string, reason string) bool {
				rawReq, ok := permByID[req.RequestID]
				if !ok {
					rawReq = protocol.SessionPermissionRequest{RequestId: req.RequestID, Tool: req.Tool, Summary: req.Summary}
				}
				return st.respondPermissionOptimistic(s, opts.SessionID, rawReq, protocol.SessionPermissionDecision(decision), reason)
			},
			OnRespondPlan: func(req chat.PermissionPrompt, approve bool, revision string) bool {
				dec := protocol.SessionPermissionDecisionDeny
				if approve {
					dec = protocol.SessionPermissionDecisionAllowOnce
				}
				return st.respondPermissionRPC(s, opts.SessionID, req.RequestID, dec, revision)
			},
			InteractionChoices: func(requestID string) map[string]bool {
				st.mu.Lock()
				defer st.mu.Unlock()
				if st.InteractionChoices[requestID] == nil {
					return nil
				}
				out := make(map[string]bool, len(st.InteractionChoices[requestID]))
				for k, v := range st.InteractionChoices[requestID] {
					if v {
						out[k] = true
					}
				}
				return out
			},
			OnToggleOption: func(req chat.InteractionPrompt, optionID string) {
				st.toggleInteractionOption(s, req.RequestID, optionID, req.MultiSelect, req.AllowCustom)
			},
			OnSubmitInteraction: func(req chat.InteractionPrompt, picked map[string]bool) bool {
				if rawReq, ok := interByID[req.RequestID]; ok {
					return st.submitInteractionResponse(s, opts.SessionID, rawReq, picked)
				}
				return false
			},
			OnCancelInteraction: func(req chat.InteractionPrompt) bool {
				return st.respondInteractionRPC(s, opts.SessionID, req.RequestID, "", true)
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
					Width:           720,
					StreamEngine:    rich.CachedStreamEngine("chat-plan:"+requestID, true, true),
					Highlight:       widgets.ShikiHighlight,
					OnCodeCopy:      func(code string) { platform.ClipboardWrite(code) },
					OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
						handleDesktopMarkdownLink(s, st, nil, linkEv.URL)
					},
				})
			},
		})
	})
}
