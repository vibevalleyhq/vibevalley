package projects

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	shell "vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func resolveChatFeedRowPadding(item chatFeedRowItem, payload *chatFeedPayloadCache) (float32, float32) {
	if item.SpineEnabled {
		padTop, padBottom := float32(6), float32(8)
		if item.SpineAbove {
			padTop = 0
		}
		if item.SpineBelow {
			padBottom = 0
		}
		return padTop, padBottom
	}
	if item.Kind == chatFeedRowStep && payload != nil {
		if entry, ok := payload.entryByKey[item.Key]; ok && entry.Step != nil {
			switch entry.Step.Type {
			case protocol.SessionEventTypeToolCall:
				return 0, 1
			case protocol.SessionEventTypeAssistantThinking:
				return 2, 2
			}
		}
	}
	return 5, 5
}

func chatFeedRowSpineProps(item chatFeedRowItem) chat.TreeSpineProps {
	return chat.TreeSpineProps{
		Enabled:      item.SpineEnabled,
		ConnectAbove: item.SpineAbove,
		ConnectBelow: item.SpineBelow,
		ActiveBranch: item.SpineActive,
	}
}

func renderChatFeedRowBody(p design.Palette, s *shell.Shell, pg *Page, item chatFeedRowItem, payload *chatFeedPayloadCache) {
	switch item.Kind {
	case chatFeedRowLoadEarlier:
		renderChatFeedLoadEarlierRow(p, s, pg, item)
	case chatFeedRowStep:
		renderChatFeedStepRow(p, s, pg, item, payload)
	case chatFeedRowEditGroup:
		if payload != nil {
			if groupEntries := payload.editGroupsByKey[item.Key]; len(groupEntries) > 0 {
				renderChatEditGroupRow(p, s, pg, payload.opts, item, groupEntries)
			}
		}
	case chatFeedRowProcessHeader:
		chat.ProcessStepHeader(p, chat.ProcessStepHeaderProps{
			Seq:     item.Seq,
			Icon:    item.HeaderIcon,
			Heading: item.HeaderLabel,
			Working: item.Working,
			Spine:   chatFeedRowSpineProps(item),
		})
	case chatFeedRowNextSteps:
		renderChatFeedNextStepsRow(p, s, pg, item, payload)
	case chatFeedRowOptimisticMsg:
		if payload != nil {
			if m, ok := payload.optByID[item.LocalID]; ok {
				renderOptimisticUserBubble(p, s, pg, payload.opts, m)
			}
		}
	case chatFeedRowSubagentTranscript:
		if payload != nil && len(payload.opts.ChildSteps) > 0 {
			renderSubagentTranscriptCard(p, s, pg, item.LocalID, payload.opts.ChildSteps)
		}
	case chatFeedRowWorking:
		chat.WorkingIndicator(p, item.WorkStartMs)
	}
}

func renderChatFeedLoadEarlierRow(p design.Palette, s *shell.Shell, pg *Page, item chatFeedRowItem) {
	// Virtualized myui.List only mounts row 0 when the user scrolls within overscan
	// of the top of the feed; auto-load earlier history seamlessly while holding scroll place.
	myui.Effect(func() {
		maybeAutoLoadEarlierChatMessages(s, pg, item.SessionID)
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
}

func maybeAutoLoadEarlierChatMessages(s *shell.Shell, pg *Page, sid string) {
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
	if list == nil || !list.Valid() {
		return
	}
	if !list.AtEnd() || rowCount <= 16 {
		holdChatFeedPlace(pg)
		pg.loadEarlierSessionEventsAsync(s, sid)
	}
}

func renderChatFeedStepRow(p design.Palette, s *shell.Shell, pg *Page, item chatFeedRowItem, payload *chatFeedPayloadCache) {
	if payload == nil {
		return
	}
	entry, ok := payload.entryByKey[item.Key]
	if !ok || entry.Step == nil {
		return
	}
	ev := *entry.Step
	lastUserEv := payload.lastUserBySeq[ev.Seq]
	renderChatFeedStep(p, s, pg, payload.opts, ev, lastUserEv, item.DurationMs, item.Trailing, chatFeedRowSpineProps(item))
}

func renderChatFeedNextStepsRow(p design.Palette, s *shell.Shell, pg *Page, item chatFeedRowItem, payload *chatFeedPayloadCache) {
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
			handleChatNextStepSuggestion(s, pg, opts, c)
		},
	})
}

func handleChatNextStepSuggestion(s *shell.Shell, pg *Page, opts ChatFeedOptions, c NextStepSuggestion) {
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
}
