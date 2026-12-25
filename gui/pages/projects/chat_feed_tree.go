package projects

import (
	"fmt"
	"strconv"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func isGroupableEditEntry(entry ChatFeedEntry, opts chatFeedOptions) bool {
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
	opts chatFeedOptions,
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

func isThinkingSpineRow(item chatFeedRowItem, payload *chatFeedPayloadCache) bool {
	if item.Kind != chatFeedRowStep || payload == nil {
		return false
	}
	entry, ok := payload.entryByKey[item.Key]
	return ok && entry.Step != nil && entry.Step.Type == protocol.SessionEventTypeAssistantThinking
}

func summarizeLeadingToolBatch(batch []chatFeedRowItem, payload *chatFeedPayloadCache, zh bool) (icon, heading string, working bool) {
	var total int
	var commonKind chat.ToolPreviewKind
	mixed := false

	addKind := func(k chat.ToolPreviewKind) {
		total++
		if total == 1 {
			commonKind = k
		} else if commonKind != k {
			mixed = true
		}
	}

	for _, row := range batch {
		if row.Working || row.Streaming {
			working = true
		}
		if row.Kind == chatFeedRowEditGroup {
			entries := payload.editGroupsByKey[row.Key]
			for range entries {
				addKind(ToolPreviewEdit)
			}
			continue
		}
		if entry, ok := payload.entryByKey[row.Key]; ok && entry.Step != nil {
			addKind(BuildToolPreview(*entry.Step).Kind)
		}
	}

	if total <= 0 {
		total = len(batch)
	}
	if mixed {
		icon = "bolt"
		if working {
			return icon, design.PickLocale(zh, "正在执行步骤…", "Running steps…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "执行步骤", "Ran 1 step"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("执行了 %d 个步骤", total), fmt.Sprintf("Ran %d steps", total)), false
	}
	switch commonKind {
	case ToolPreviewRead:
		icon = "file"
		if working {
			return icon, design.PickLocale(zh, "正在读取文件…", "Reading files…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "读取了 1 个文件", "Read 1 file"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("读取了 %d 个文件", total), fmt.Sprintf("Read %d files", total)), false
	case ToolPreviewSearch:
		icon = "search"
		if working {
			return icon, design.PickLocale(zh, "正在搜索代码…", "Searching codebase…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "执行了 1 次搜索", "Ran 1 search"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("执行了 %d 次搜索", total), fmt.Sprintf("Ran %d searches", total)), false
	case ToolPreviewBash:
		icon = "terminal"
		if working {
			return icon, design.PickLocale(zh, "正在执行命令…", "Running commands…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "执行了 1 条命令", "Ran 1 command"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("执行了 %d 条命令", total), fmt.Sprintf("Ran %d commands", total)), false
	case ToolPreviewEdit:
		icon = "edit"
		if working {
			return icon, design.PickLocale(zh, "正在修改文件…", "Editing files…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "修改了 1 个文件", "Edited 1 file"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("修改了 %d 处文件", total), fmt.Sprintf("Edited %d files", total)), false
	case ToolPreviewTodo:
		icon = "listOrdered"
		if working {
			return icon, design.PickLocale(zh, "正在更新计划…", "Updating plan…"), true
		}
		return icon, design.PickLocale(zh, "更新了计划", "Updated plan"), false
	case ToolPreviewWeb:
		icon = "web"
		if working {
			return icon, design.PickLocale(zh, "正在联网检索…", "Fetching web…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "联网检索了 1 次", "Ran 1 web lookup"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("联网检索了 %d 次", total), fmt.Sprintf("Ran %d web lookups", total)), false
	case ToolPreviewSubagent:
		icon = "agents"
		if working {
			return icon, design.PickLocale(zh, "正在调用子代理…", "Running subagent…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "调用了 1 个子代理", "Ran 1 subagent"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("调用了 %d 个子代理", total), fmt.Sprintf("Ran %d subagents", total)), false
	case ToolPreviewMCP:
		icon = "plug"
		if working {
			return icon, design.PickLocale(zh, "正在调用外部工具…", "Running MCP tool…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "调用了 1 个外部工具", "Ran 1 MCP tool"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("调用了 %d 个外部工具", total), fmt.Sprintf("Ran %d MCP tools", total)), false
	default:
		icon = "bolt"
		if working {
			return icon, design.PickLocale(zh, "正在执行步骤…", "Running steps…"), true
		}
		if total == 1 {
			return icon, design.PickLocale(zh, "执行了 1 个步骤", "Ran 1 step"), false
		}
		return icon, design.PickLocale(zh, fmt.Sprintf("执行了 %d 个步骤", total), fmt.Sprintf("Ran %d steps", total)), false
	}
}

func assignChatFeedSpineLinks(rows []chatFeedRowItem, payload *chatFeedPayloadCache, sid string, zh bool, repoID string) []chatFeedRowItem {
	out := make([]chatFeedRowItem, 0, len(rows)+4)
	if payload != nil {
		clear(payload.rowIndexBySeq)
	}
	recordRow := func(r chatFeedRowItem) {
		idx := len(out)
		out = append(out, r)
		if payload == nil {
			return
		}
		switch r.Kind {
		case chatFeedRowStep:
			payload.rowIndexBySeq[r.Seq] = idx
		case chatFeedRowEditGroup:
			for _, e := range payload.editGroupsByKey[r.Key] {
				if e.Step != nil {
					payload.rowIndexBySeq[e.Step.Seq] = idx
				}
			}
		}
	}

	i := 0
	for i < len(rows) {
		if !isSpineProcessRow(rows[i], payload) {
			recordRow(rows[i])
			i++
			continue
		}
		start := i
		for i < len(rows) && isSpineProcessRow(rows[i], payload) {
			i++
		}
		run := rows[start:i]

		// When a contiguous process run starts with tool calls instead of a Thinking block,
		// synthesize a trunk-aligned root header slot so the first tool branch never hangs off empty space.
		group := make([]chatFeedRowItem, 0, len(run)+1)
		if !isThinkingSpineRow(run[0], payload) {
			leadEnd := 1
			for leadEnd < len(run) && !isThinkingSpineRow(run[leadEnd], payload) {
				leadEnd++
			}
			icon, heading, working := summarizeLeadingToolBatch(run[:leadEnd], payload, zh)
			group = append(group, chatFeedRowItem{
				Key:         sid + "|step-hdr:" + strconv.FormatInt(run[0].Seq, 10),
				SessionID:   sid,
				Kind:        chatFeedRowProcessHeader,
				Seq:         run[0].Seq,
				Working:     working,
				HasTaskHud:  run[0].HasTaskHud,
				Zh:          zh,
				RepoID:      repoID,
				HeaderIcon:  icon,
				HeaderLabel: heading,
			})
		}
		group = append(group, run...)

		lastWorkingIdx := -1
		for k := range group {
			if group[k].Working || group[k].Streaming {
				lastWorkingIdx = k
			}
		}
		for k := range group {
			group[k].SpineEnabled = true
			group[k].SpineAbove = k > 0
			group[k].SpineBelow = k < len(group)-1
			group[k].SpineActive = lastWorkingIdx >= 0 && k == lastWorkingIdx
			recordRow(group[k])
		}
	}
	return out
}

func renderChatEditGroupRow(
	p design.Palette,
	s *state.App,
	pg *Page,
	opts chatFeedOptions,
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
