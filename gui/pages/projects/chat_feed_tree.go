package projects

import (
	"fmt"
	"strconv"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func isGroupableEditEntry(entry ChatFeedEntry, opts ChatFeedOptions) bool {
	if entry.Step == nil || entry.Step.Type != protocol.SessionEventTypeToolCall {
		return false
	}
	ev := *entry.Step
	if opts.ToolChildren != nil {
		if len(opts.ToolChildren[ev.Seq]) > 0 {
			return false
		}
	}
	pv := BuildToolPreview(ev)
	return pv.Kind == ToolPreviewEdit && !pv.IsWrite && !pv.IsDelete
}

func buildChatEditGroupRowItem(
	sid string,
	repoID string,
	zh bool,
	opts ChatFeedOptions,
	groupEntries []ChatFeedEntry,
	rowIndex int,
	payload *chatFeedPayloadCache,
	isTrailing bool,
) chatFeedRowItem {
	firstSeq := groupEntries[0].Step.Seq
	key := sid + "|edit-group:" + strconv.FormatInt(firstSeq, 10)
	payload.editGroupsByKey[key] = groupEntries

	collapseKey := fmt.Sprintf("edit-group-collapsed:%d", firstSeq)
	allKey := fmt.Sprintf("edit-group-all:%d", firstSeq)
	groupOpen := !opts.ExpandedKeys[collapseKey]
	showAll := opts.ExpandedKeys[allKey] || opts.VerboseProcess

	var h uint64 = 14695981039346656037
	var anyWorking bool
	for _, entry := range groupEntries {
		ev := *entry.Step
		payload.rowIndexBySeq[ev.Seq] = rowIndex
		h = fnvMix64(h, chatEventContentSig(ev))
		itemOpen, hasManual := opts.ExpandedKeys[fmt.Sprintf("tool:%d", ev.Seq)]
		if !hasManual {
			itemOpen = opts.VerboseProcess
		}
		itemWorking := ev.Ok == nil && opts.Working
		if itemWorking {
			anyWorking = true
		}
		var flags uint64
		if itemOpen {
			flags |= 1 << 0
		}
		if opts.DeniedToolSeqs[ev.Seq] {
			flags |= 1 << 1
		}
		if opts.CopiedKeys[fmt.Sprintf("tool-copy:%d", ev.Seq)] {
			flags |= 1 << 2
		}
		if itemWorking {
			flags |= 1 << 3
		}
		h = fnvMix64(h, flags)
	}
	if groupOpen {
		h = fnvMix64(h, 11)
	}
	if showAll {
		h = fnvMix64(h, 13)
	}

	return chatFeedRowItem{
		Key:            key,
		SessionID:      sid,
		Kind:           chatFeedRowEditGroup,
		Seq:            firstSeq,
		ContentSig:     h,
		Expanded:       groupOpen,
		OutputExpanded: showAll,
		Trailing:       isTrailing,
		Working:        anyWorking,
		HasTaskHud:     opts.HasTaskHud,
		Verbose:        opts.VerboseProcess,
		Zh:             zh,
		ActiveRuntime:  opts.ActiveRuntime,
		RepoID:         repoID,
	}
}

func isSpineProcessRow(item chatFeedRowItem, payload *chatFeedPayloadCache) bool {
	if item.Kind == chatFeedRowEditGroup {
		return true
	}
	if item.Kind != chatFeedRowStep || payload == nil {
		return false
	}
	entry, ok := payload.entryByKey[item.Key]
	if !ok || entry.Step == nil {
		return false
	}
	switch entry.Step.Type {
	case protocol.SessionEventTypeAssistantThinking, protocol.SessionEventTypeToolCall:
		return true
	default:
		return false
	}
}

func assignChatFeedSpineLinks(rows []chatFeedRowItem, payload *chatFeedPayloadCache) {
	i := 0
	for i < len(rows) {
		if !isSpineProcessRow(rows[i], payload) {
			i++
			continue
		}
		start := i
		for i < len(rows) && isSpineProcessRow(rows[i], payload) {
			i++
		}
		end := i - 1

		lastWorkingIdx := -1
		for k := start; k <= end; k++ {
			if rows[k].Working || rows[k].Streaming {
				lastWorkingIdx = k
			}
		}

		for k := start; k <= end; k++ {
			rows[k].SpineEnabled = true
			rows[k].SpineAbove = k > start
			rows[k].SpineBelow = k < end
			rows[k].SpineActive = lastWorkingIdx >= 0 && k <= lastWorkingIdx
		}
	}
}

func renderChatEditGroupRow(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	opts ChatFeedOptions,
	item chatFeedRowItem,
	groupEntries []ChatFeedEntry,
) {
	if len(groupEntries) == 0 {
		return
	}
	firstSeq := groupEntries[0].Step.Seq
	collapseKey := fmt.Sprintf("edit-group-collapsed:%d", firstSeq)
	allKey := fmt.Sprintf("edit-group-all:%d", firstSeq)
	groupOpen := !opts.ExpandedKeys[collapseKey]
	showAll := opts.ExpandedKeys[allKey] || opts.VerboseProcess

	items := make([]chat.FileChangeTreeItem, 0, len(groupEntries))
	for _, entry := range groupEntries {
		if entry.Step == nil {
			continue
		}
		ev := *entry.Step
		actText := ""
		if ev.ActionText != nil {
			actText = *ev.ActionText
		}
		itemKey := fmt.Sprintf("tool:%d", ev.Seq)
		open, hasManual := opts.ExpandedKeys[itemKey]
		if !hasManual {
			open = opts.VerboseProcess
		}
		items = append(items, chat.FileChangeTreeItem{
			Seq:        ev.Seq,
			ActionText: actText,
			Preview:    BuildToolPreview(ev),
			DurationMs: opts.StepDurations[ev.Seq],
			Running:    ev.Ok == nil && opts.Working,
			Denied:     opts.DeniedToolSeqs[ev.Seq],
			Open:       open,
		})
	}

	wsRoot := ""
	if opts.Repo != nil {
		wsRoot = opts.Repo.Path
	}
	chat.FileChangeTree(p, chat.FileChangeTreeProps{
		FirstSeq:      firstSeq,
		Items:         items,
		WorkspaceRoot: wsRoot,
		HasWorkspace:  opts.Repo != nil,
		Spine: chat.TreeSpineProps{
			Enabled:      item.SpineEnabled,
			ConnectAbove: item.SpineAbove,
			ConnectBelow: item.SpineBelow,
			ActiveBranch: item.SpineActive,
		},
		Open:          groupOpen,
		ShowAll:       showAll,
		Zh:            s != nil && s.Locale == protocol.LocaleZh,
		OnToggleGroup: func() { pg.toggleChatExpandedKey(s, collapseKey) },
		OnToggleAll:   func() { pg.toggleChatExpandedKey(s, allKey) },
		OnToggleItem: func(seq int64) {
			pg.toggleChatExpandedKey(s, fmt.Sprintf("tool:%d", seq))
		},
		OnCopyText: func(txt string) { platform.ClipboardWrite(txt) },
		OnOpenFile: func(fp string) {
			openRepoFileTarget(s, pg, opts.Repo, fp)
		},
		OnOpenDiff: func(fp string) {
			if opts.Repo != nil {
				pg.openDiffInRightHub(s, opts.Repo, fp)
			}
		},
	})
}
