package projects

import (
	"fmt"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
			pg.loadChildTranscriptRPC(s, opts.SessionID, convID)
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
			if activeKey := pg.ActiveSessionUIKey; activeKey != "" {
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
		RequestID:   req.RequestId,
		Question:    req.Question,
		MultiSelect: req.MultiSelect,
		AllowCustom: req.AllowCustom,
		Secret:      req.Secret,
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
	if len(req.Questions) > 0 {
		out.Questions = make([]chat.PromptQuestionItem, 0, len(req.Questions))
		for _, qi := range req.Questions {
			item := chat.PromptQuestionItem{
				ID:          qi.Id,
				Question:    qi.Question,
				MultiSelect: qi.MultiSelect,
				AllowOther:  qi.AllowOther,
				Secret:      qi.Secret,
				Options:     make([]chat.PromptOption, 0, len(qi.Options)),
			}
			if qi.Header != nil {
				item.Header = *qi.Header
			}
			for _, qo := range qi.Options {
				po := chat.PromptOption{ID: qo.Id, Label: qo.Label}
				if qo.Description != nil {
					po.Description = *qo.Description
				}
				if qo.Warning != nil {
					po.Warning = *qo.Warning
				}
				item.Options = append(item.Options, po)
			}
			out.Questions = append(out.Questions, item)
		}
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
			PromptInputSignal: func(kind, requestID string) *myui.Signal[string] {
				return pg.promptInputSignal(kind, requestID)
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
				return pg.respondPermissionRPC(s, opts.SessionID, req.RequestID, dec, revision)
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
				return pg.respondInteractionRPC(s, opts.SessionID, req.RequestID, "", true)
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
					Highlight:       widgets.ShikiHighlight,
					OnCodeCopy:      func(code string) { platform.ClipboardWrite(code) },
					OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
						pg.handleMarkdownLink(s, nil, linkEv.URL)
					},
				})
			},
		})
	})
}
