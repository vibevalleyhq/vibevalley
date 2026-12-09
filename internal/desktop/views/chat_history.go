package views

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// MergeSessionToolResults merges separate persisted `tool/result` events back onto their matching
// `tool/call` events (populating Ok and Output without mutating the caller's slice) while preserving
// all events in order so duration, telemetry, and prompt helpers keep full fidelity.
func MergeSessionToolResults(events []protocol.SessionEvent) []protocol.SessionEvent {
	if len(events) == 0 {
		return events
	}
	var resultsByCall map[int64]protocol.SessionEvent
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeToolResult && ev.Call != nil && *ev.Call > 0 {
			if resultsByCall == nil {
				resultsByCall = make(map[int64]protocol.SessionEvent)
			}
			resultsByCall[*ev.Call] = ev
		}
	}
	if len(resultsByCall) == 0 {
		return events
	}
	out := make([]protocol.SessionEvent, len(events))
	copy(out, events)
	for i := range out {
		ev := &out[i]
		if ev.Type != protocol.SessionEventTypeToolCall || ev.Seq <= 0 {
			continue
		}
		res, ok := resultsByCall[ev.Seq]
		if !ok {
			continue
		}
		if ev.Ok == nil {
			if res.Ok != nil {
				v := *res.Ok
				ev.Ok = &v
			} else {
				v := true
				ev.Ok = &v
			}
		}
		if ev.Output == nil || *ev.Output == "" {
			if res.Output != nil && *res.Output != "" {
				v := *res.Output
				ev.Output = &v
			} else if res.Text != "" {
				v := res.Text
				ev.Output = &v
			}
		}
	}
	return out
}

func isRenderableChatFeedStep(ev protocol.SessionEvent) bool {
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage,
		protocol.SessionEventTypeAssistantMessage,
		protocol.SessionEventTypeAssistantThinking,
		protocol.SessionEventTypeToolCall,
		protocol.SessionEventTypeContextCompacted,
		protocol.SessionEventTypeMemoryRecalled,
		protocol.SessionEventTypeRunError,
		protocol.SessionEventTypeHookNotice,
		protocol.SessionEventTypeLlmRetry,
		protocol.SessionEventTypePermissionResolved,
		protocol.SessionEventTypeInteractionResolved:
		return true
	case protocol.SessionEventTypeRunEnd:
		return ev.IsFailure()
	default:
		return false
	}
}

// BuildChatFeedEntries projects raw SessionEvents into DeepSeek Harness-style ChatFeedEntries:
//   - Merges separate tool/result rows onto their matching tool/call and skips non-renderable bookkeeping events.
//   - Standalone leading thinking blocks remain independent collapsible narratives.
//   - Consecutive tool calls (>=2) and any interleaved mid-turn thinking+tool chains
//     (e.g. Tool -> Thinking -> Tool -> ...) fold into a unified TurnProcess ChatActivityGroup.
func BuildChatFeedEntries(events []protocol.SessionEvent) []ChatFeedEntry {
	normalized := MergeSessionToolResults(events)
	presentToolSeqs := make(map[int64]bool)
	for _, ev := range normalized {
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Seq > 0 {
			presentToolSeqs[ev.Seq] = true
		}
	}
	var out []ChatFeedEntry
	var run []protocol.SessionEvent
	var lastRunEndTime int64

	flush := func(nextTime int64) {
		if len(run) == 0 {
			lastRunEndTime = 0
			return
		}
		if len(run) == 1 {
			cp := run[0]
			out = append(out, ChatFeedEntry{Step: &cp})
			run = nil
			lastRunEndTime = 0
			return
		}
		g := &ChatActivityGroup{
			Key:   fmt.Sprintf("act:%d", run[0].Seq),
			Steps: append([]protocol.SessionEvent(nil), run...),
		}
		for _, ev := range run {
			if ev.Type == protocol.SessionEventTypeAssistantThinking {
				g.ThinkingCount++
				continue
			}
			pv := BuildToolPreview(ev)
			switch pv.Kind {
			case ToolPreviewRead:
				g.ReadCount++
			case ToolPreviewSearch:
				g.SearchCount++
			case ToolPreviewEdit:
				g.EditCount++
			case ToolPreviewBash:
				g.CommandCount++
			case ToolPreviewWeb:
				g.WebCount++
			case ToolPreviewSubagent:
				g.SubagentCount++
			case ToolPreviewTodo:
				g.TodoCount++
			default:
				g.OtherCount++
			}
		}
		endTime := max(run[len(run)-1].Time, max(lastRunEndTime, nextTime))
		if endTime >= run[0].Time {
			g.DurationMs = endTime - run[0].Time
		}
		out = append(out, ChatFeedEntry{Group: g})
		run = nil
		lastRunEndTime = 0
	}

	for i, ev := range normalized {
		if !isRenderableChatFeedStep(ev) {
			if len(run) > 0 && ev.Time > lastRunEndTime {
				lastRunEndTime = ev.Time
			}
			continue
		}
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Under != nil && presentToolSeqs[*ev.Under] {
			continue
		}
		if ev.Type == protocol.SessionEventTypeToolCall {
			run = append(run, ev)
			continue
		}
		if ev.Type == protocol.SessionEventTypeAssistantThinking && len(run) > 0 {
			hasMoreProcess := false
			for j := i + 1; j < len(normalized); j++ {
				t := normalized[j].Type
				if t == protocol.SessionEventTypeToolCall || t == protocol.SessionEventTypeAssistantThinking {
					hasMoreProcess = true
					break
				}
				if t == protocol.SessionEventTypeUserMessage || t == protocol.SessionEventTypeAssistantMessage || t == protocol.SessionEventTypeRunEnd {
					break
				}
			}
			if hasMoreProcess {
				run = append(run, ev)
				continue
			}
		}
		nextTime := int64(0)
		if ev.Type != protocol.SessionEventTypeUserMessage {
			nextTime = ev.Time
		}
		flush(nextTime)
		cp := ev
		out = append(out, ChatFeedEntry{Step: &cp})
	}
	flush(0)
	return out
}

func (st *projectsViewState) markSessionEventsLoadedLocked(sessionID string) bool {
	if st.SessionEventsLoaded == nil {
		st.SessionEventsLoaded = make(map[string]bool)
	}
	firstLoad := !st.SessionEventsLoaded[sessionID]
	st.SessionEventsLoaded[sessionID] = true
	return firstLoad
}

func (st *projectsViewState) loadSessionEventsRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:    sessionID,
		Limit: &limit,
	})
	if err != nil {
		return
	}
	if len(reply.Payload) == 0 {
		st.mu.Lock()
		st.markSessionEventsLoadedLocked(sessionID)
		st.mu.Unlock()
		return
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil {
		return
	}
	st.mu.Lock()
	st.markSessionEventsLoadedLocked(sessionID)
	if len(page.Events) > 0 {
		st.SessionEvents[sessionID] = page.Events
		st.SessionHasMore[sessionID] = page.HasMore
		if page.OldestSeq != nil && *page.OldestSeq > 0 {
			st.SessionOldestSeq[sessionID] = *page.OldestSeq
		} else {
			st.SessionOldestSeq[sessionID] = page.Events[0].Seq
		}
	}
	st.mu.Unlock()
	reconcileOptimisticMessages(st, sessionID, page.Events)
}

func (st *projectsViewState) loadEarlierSessionEventsRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	st.mu.Lock()
	oldest := st.SessionOldestSeq[sessionID]
	if oldest <= 0 {
		if existing := st.SessionEvents[sessionID]; len(existing) > 0 {
			oldest = existing[0].Seq
		}
	}
	st.mu.Unlock()
	if oldest <= 1 {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:        sessionID,
		BeforeSeq: &oldest,
		Limit:     &limit,
	})
	if err != nil || len(reply.Payload) == 0 {
		return
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil {
		return
	}
	st.mu.Lock()
	if len(page.Events) > 0 {
		existing := st.SessionEvents[sessionID]
		seen := make(map[int64]bool, len(page.Events)+len(existing))
		merged := make([]protocol.SessionEvent, 0, len(page.Events)+len(existing))
		for _, ev := range page.Events {
			if !seen[ev.Seq] {
				seen[ev.Seq] = true
				merged = append(merged, ev)
			}
		}
		for _, ev := range existing {
			if !seen[ev.Seq] {
				seen[ev.Seq] = true
				merged = append(merged, ev)
			}
		}
		st.SessionEvents[sessionID] = merged
		st.SessionOldestSeq[sessionID] = merged[0].Seq
	}
	st.SessionHasMore[sessionID] = page.HasMore
	if page.OldestSeq != nil && *page.OldestSeq > 0 {
		st.SessionOldestSeq[sessionID] = *page.OldestSeq
	}
	st.mu.Unlock()
	st.bump(s)
}

// InjectProjectsChatStateForTest seeds session events and swarm state into a headless test Workbench.
func InjectProjectsChatStateForTest(
	w *Workbench,
	s *shell.Shell,
	sessionID string,
	events []protocol.SessionEvent,
	swarm *protocol.SessionSwarmState,
	slashCmds []protocol.SessionSlashCommand,
) {
	st := projectsStateFor(w)
	st.mu.Lock()
	if repo := st.activeRepoLocked(); repo != nil {
		repo.Layout.EnsureSession(repo.Path)
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sessionID != "" {
			sw.Chat.Kind.SessionID = sessionID
		}
	}
	if sessionID != "" && events != nil {
		st.SessionEvents[sessionID] = append([]protocol.SessionEvent(nil), events...)
		st.markSessionEventsLoadedLocked(sessionID)
	}
	if swarm != nil {
		st.SessionSwarms[sessionID] = swarm
	}
	if slashCmds != nil {
		st.SlashCommands = append([]protocol.SessionSlashCommand(nil), slashCmds...)
	}
	st.mu.Unlock()
	st.bump(s)
}

func chatPickLoc(zh bool, cn, en string) string {
	if zh {
		return cn
	}
	return en
}

// BuildActivityGroupSemanticSummary extracts key verbs, touched filenames, and test outcomes (#004).
func BuildActivityGroupSemanticSummary(g ChatActivityGroup, zh bool) string {
	var readFiles, writeFiles, editFiles, deleteFiles []string
	readSeen, writeSeen, editSeen, deleteSeen := make(map[string]bool), make(map[string]bool), make(map[string]bool), make(map[string]bool)
	var testStatus string
	otherCmds := 0
	for _, ev := range g.Steps {
		if ev.Type == protocol.SessionEventTypeAssistantThinking {
			continue
		}
		pv := BuildToolPreview(ev)
		switch pv.Kind {
		case ToolPreviewRead:
			if pv.FilePath != "" {
				if b := filepath.Base(pv.FilePath); !readSeen[b] {
					readSeen[b] = true
					readFiles = append(readFiles, b)
				}
			}
		case ToolPreviewEdit:
			if pv.FilePath != "" {
				b := filepath.Base(pv.FilePath)
				switch {
				case pv.IsDelete:
					if !deleteSeen[b] {
						deleteSeen[b] = true
						deleteFiles = append(deleteFiles, b)
					}
				case pv.IsWrite:
					if !writeSeen[b] {
						writeSeen[b] = true
						writeFiles = append(writeFiles, b)
					}
				default:
					if !editSeen[b] {
						editSeen[b] = true
						editFiles = append(editFiles, b)
					}
				}
			}
		case ToolPreviewBash:
			low := strings.ToLower(pv.Command)
			if strings.Contains(low, "test") || strings.Contains(low, "just check") || strings.Contains(low, "pytest") || strings.Contains(low, "vitest") {
				if pv.Failed {
					testStatus = "fail"
				} else if ev.Ok != nil && *ev.Ok && testStatus != "fail" {
					testStatus = "pass"
				}
			} else {
				otherCmds++
			}
		}
	}
	var parts []string
	if g.ReadCount > 0 {
		if len(readFiles) == 1 && g.ReadCount == 1 {
			parts = append(parts, chatPickLoc(zh, "读 "+readFiles[0], "Read "+readFiles[0]))
		} else {
			parts = append(parts, chatPickLoc(zh, fmt.Sprintf("读 %d 个文件", g.ReadCount), fmt.Sprintf("Read %d files", g.ReadCount)))
		}
	}
	if g.SearchCount > 0 {
		parts = append(parts, chatPickLoc(zh, fmt.Sprintf("搜索 %d 次", g.SearchCount), fmt.Sprintf("%d searches", g.SearchCount)))
	}
	appendFileVerb := func(files []string, zhVerb, enVerb string) {
		switch len(files) {
		case 0:
		case 1:
			parts = append(parts, chatPickLoc(zh, zhVerb+" "+files[0], enVerb+" "+files[0]))
		default:
			parts = append(parts, chatPickLoc(zh, fmt.Sprintf("%s %s 等 %d 个文件", zhVerb, files[0], len(files)), fmt.Sprintf("%s %s +%d", enVerb, files[0], len(files)-1)))
		}
	}
	if g.EditCount > 0 && len(writeFiles) == 0 && len(editFiles) == 0 && len(deleteFiles) == 0 {
		parts = append(parts, chatPickLoc(zh, fmt.Sprintf("改 %d 处", g.EditCount), fmt.Sprintf("%d edits", g.EditCount)))
	} else {
		appendFileVerb(writeFiles, "写", "Write")
		appendFileVerb(editFiles, "改", "Edit")
		appendFileVerb(deleteFiles, "删", "Delete")
	}
	if testStatus == "pass" {
		parts = append(parts, chatPickLoc(zh, "跑测试通过", "Tests passed"))
	} else if testStatus == "fail" {
		parts = append(parts, chatPickLoc(zh, "跑测试失败", "Tests failed"))
	}
	if otherCmds > 0 {
		parts = append(parts, chatPickLoc(zh, fmt.Sprintf("执行 %d 条命令", otherCmds), fmt.Sprintf("%d cmds", otherCmds)))
	}
	if g.WebCount > 0 {
		parts = append(parts, chatPickLoc(zh, fmt.Sprintf("联网 %d 次", g.WebCount), fmt.Sprintf("%d web", g.WebCount)))
	}
	if g.SubagentCount > 0 {
		parts = append(parts, chatPickLoc(zh, fmt.Sprintf("子代理 %d 个", g.SubagentCount), fmt.Sprintf("%d subagents", g.SubagentCount)))
	}
	if len(parts) == 0 {
		return g.SummaryLabel(zh)
	}
	return strings.Join(parts, " · ")
}

// FormatToolNaturalSummary formats a single-line verb (`读`/`写`/`改`/`删`) + target path/summary for collapsed tool cards (#013).
func FormatToolNaturalSummary(ev protocol.SessionEvent, pv ToolPreviewData, zh bool) (string, string) {
	verb := ToolOperationVerb(ev, pv, zh)
	switch pv.Kind {
	case ToolPreviewRead:
		base := pv.Title
		if pv.FilePath != "" {
			base = MiddleTruncatePath(pv.FilePath, 56)
		}
		return verb, deduplicateToolHeadline(verb, base)
	case ToolPreviewEdit:
		base := pv.Title
		if pv.FilePath != "" {
			base = MiddleTruncatePath(pv.FilePath, 56)
		}
		return verb, deduplicateToolHeadline(verb, base)
	case ToolPreviewSearch:
		head := projectsTruncateRunes(pv.Title, 44)
		if pv.SearchDir != "" {
			head = fmt.Sprintf("%s (%s)", head, filepath.Base(pv.SearchDir))
		}
		return chatPickLoc(zh, "搜索", "Search"), head
	case ToolPreviewBash:
		if pv.Description != "" {
			return verb, deduplicateToolHeadline(verb, projectsTruncateRunes(pv.Description, 60))
		}
		cmd := strings.TrimSpace(pv.Command)
		low := strings.ToLower(cmd)
		if strings.HasPrefix(low, "go test") || strings.HasPrefix(low, "pytest") || strings.HasPrefix(low, "npm test") || strings.HasPrefix(low, "just check") {
			return chatPickLoc(zh, "运行测试", "Test"), projectsTruncateRunes(cmd, 56)
		}
		if strings.HasPrefix(low, "git ") {
			return chatPickLoc(zh, "执行 Git", "Git"), projectsTruncateRunes(cmd, 56)
		}
		return "", "$ " + projectsTruncateRunes(cmd, 64)
	case ToolPreviewMCP, ToolPreviewOther:
		head := pv.Title
		if strings.HasPrefix(strings.TrimSpace(head), "{") {
			if len(pv.Params) > 0 {
				head = fmt.Sprintf("%s=%s", pv.Params[0].Key, projectsTruncateRunes(pv.Params[0].Value, 36))
			} else {
				head = pv.ToolName
			}
		}
		return verb, deduplicateToolHeadline(verb, projectsTruncateRunes(head, 56))
	default:
		return verb, deduplicateToolHeadline(verb, projectsTruncateRunes(pv.Title, 64))
	}
}

// TailThinkingLines extracts up to maxLines trailing non-empty lines for live streaming thinking (#014).
func TailThinkingLines(text string, maxLines int) (string, bool) {
	if maxLines <= 0 {
		maxLines = 4
	}
	var nonEmpty []string
	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		if strings.TrimSpace(line) != "" {
			nonEmpty = append(nonEmpty, strings.TrimRight(line, " \r\t"))
		}
	}
	if len(nonEmpty) <= maxLines {
		return strings.Join(nonEmpty, "\n"), false
	}
	return strings.Join(nonEmpty[len(nonEmpty)-maxLines:], "\n"), true
}

// FormatThinkingDuration formats reasoning duration with decimal seconds for settled pills (#014).
func FormatThinkingDuration(ms int64, zh bool) string {
	if ms < 100 {
		return ""
	}
	if ms < 60_000 {
		return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
	}
	return FormatChatDurationLocale(ms, zh)
}

// PrepareSafeDisplayText safely wraps unbroken tokens >72 runes and folds plain text over maxLines (#074).
func PrepareSafeDisplayText(raw string, maxLines int, expanded bool) (string, int, bool) {
	rawLines := strings.Split(raw, "\n")
	wrapped := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		wrapped = append(wrapped, wrapUnbrokenTokens(ln, 72))
	}
	allLines := strings.Split(strings.Join(wrapped, "\n"), "\n")
	total := len(allLines)
	if maxLines > 0 && total > maxLines && !expanded {
		return strings.Join(allLines[:maxLines], "\n"), total, true
	}
	return strings.Join(allLines, "\n"), total, false
}

func wrapUnbrokenTokens(line string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(line) <= limit {
		return line
	}
	var out strings.Builder
	out.Grow(len(line) + 8)
	i := 0
	for i < len(line) {
		if line[i] == ' ' || line[i] == '\t' {
			out.WriteByte(line[i])
			i++
			continue
		}
		tokEnd := scanMarkdownSafeTokenEnd(line, i)
		tok := line[i:tokEnd]
		if isProtectedMarkdownToken(tok) || utf8.RuneCountInString(tok) <= limit {
			out.WriteString(tok)
		} else {
			run := 0
			for _, r := range tok {
				if run >= limit {
					out.WriteByte('\n')
					run = 0
				}
				out.WriteRune(r)
				run++
			}
		}
		i = tokEnd
	}
	return out.String()
}

// DetectedCodeBlock represents a fenced code block inside an assistant message (#088).
type DetectedCodeBlock struct {
	Index        int
	Lang         string
	Code         string
	FilePathHint string
}

var (
	reHeaderFilePath = regexp.MustCompile(`^(?://|#|/\*|--)\s*([a-zA-Z0-9._-]+(?:/[a-zA-Z0-9._-]+)+\.[a-zA-Z0-9]+)`)
	reOutputFileLoc  = regexp.MustCompile(`([a-zA-Z0-9._-]+(?:/[a-zA-Z0-9._-]+)*\.(?:go|ts|tsx|js|jsx|py|rs|swift|md|json|yaml|yml|sql|css|html|c|cpp|h|java|rb|sh)):(\d+)`)
)

// ExtractAssistantCodeBlocks scans Markdown fenced code blocks for shell/diff/file-path actions (#088).
func ExtractAssistantCodeBlocks(md string) []DetectedCodeBlock {
	if !strings.Contains(md, "```") {
		return nil
	}
	var out []DetectedCodeBlock
	inFence := false
	var lang, pathHint string
	var buf []string
	for line := range strings.SplitSeq(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if rest, ok := strings.CutPrefix(trimmed, "```"); ok {
				inFence, lang, pathHint, buf = true, "", "", nil
				if fields := strings.Fields(strings.TrimSpace(rest)); len(fields) > 0 {
					if l, fp, ok := strings.Cut(fields[0], ":"); ok && strings.Contains(fp, ".") {
						lang, pathHint = strings.ToLower(l), fp
					} else {
						lang = strings.ToLower(fields[0])
					}
					if len(fields) > 1 && pathHint == "" && strings.Contains(fields[1], "/") {
						pathHint = strings.Trim(fields[1], "`'\"()")
					}
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			code := strings.TrimSpace(strings.Join(buf, "\n"))
			if pathHint == "" && len(buf) > 0 {
				if m := reHeaderFilePath.FindStringSubmatch(strings.TrimSpace(buf[0])); len(m) == 2 {
					pathHint = m[1]
				}
			}
			isShell := lang == "bash" || lang == "sh" || lang == "zsh" || lang == "shell"
			isDiff := lang == "diff" || lang == "patch"
			if code != "" && (isShell || isDiff || pathHint != "") {
				out = append(out, DetectedCodeBlock{Index: len(out), Lang: lang, Code: code, FilePathHint: pathHint})
				if len(out) >= 4 {
					break
				}
			}
			inFence = false
			continue
		}
		buf = append(buf, line)
	}
	return out
}

// OutputFileLocation is a clickable file:line reference parsed from test/compiler output (#104).
type OutputFileLocation struct {
	Path  string
	Line  int
	Label string
}

// ExtractOutputFileLocations extracts deduplicated `path/to/file.ext:line` references from tool output (#104).
func ExtractOutputFileLocations(output string, limit int) []OutputFileLocation {
	if limit <= 0 {
		limit = 6
	}
	matches := reOutputFileLoc.FindAllStringSubmatch(output, 32)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]OutputFileLocation, 0, min(limit, len(matches)))
	for _, m := range matches {
		if len(m) != 3 {
			continue
		}
		p := strings.TrimPrefix(m[1], "./")
		ln, err := strconv.Atoi(m[2])
		if err != nil || ln <= 0 {
			continue
		}
		key := fmt.Sprintf("%s:%d", p, ln)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, OutputFileLocation{Path: p, Line: ln, Label: fmt.Sprintf("%s:%d", filepath.Base(p), ln)})
		if len(out) >= limit {
			break
		}
	}
	return out
}

// NextStepSuggestion is a lightweight follow-up intent pill shown after a settled assistant turn (#097).
type NextStepSuggestion struct {
	ID, Icon, Label, Action, Prompt string
}

// SuggestNextStepActions derives 1-2 contextual next-step pills from the trailing assistant turn (#097).
func SuggestNextStepActions(entries []ChatFeedEntry, lastAssistant protocol.SessionEvent, repo *projectRepoEntry, zh bool) []NextStepSuggestion {
	edited, failed, startIdx := false, false, 0
	for i, e := range slices.Backward(entries) {
		if e.Step != nil && e.Step.Type == protocol.SessionEventTypeUserMessage {
			startIdx = i + 1
			break
		}
	}
	for i := startIdx; i < len(entries); i++ {
		if g := entries[i].Group; g != nil {
			if g.EditCount > 0 {
				edited = true
			}
			for _, stp := range g.Steps {
				if stp.Ok != nil && !*stp.Ok {
					failed = true
				}
			}
		} else if stp := entries[i].Step; stp != nil && stp.Type == protocol.SessionEventTypeToolCall {
			pv := BuildToolPreview(*stp)
			edited = edited || pv.Kind == ToolPreviewEdit
			failed = failed || pv.Failed
		}
	}
	if edited {
		return []NextStepSuggestion{
			{ID: "run-tests", Icon: "check", Label: chatPickLoc(zh, "运行测试并验证", "Run tests & verify"), Action: "send", Prompt: chatPickLoc(zh, "请运行相关测试并验证本次改动", "Run the relevant tests and verify these changes")},
			{ID: "view-diff", Icon: "diff", Label: chatPickLoc(zh, "查看 Git Diff", "Inspect Git Diff"), Action: "diff"},
		}
	}
	if failed {
		return []NextStepSuggestion{
			{ID: "fix-failure", Icon: "bug", Label: chatPickLoc(zh, "继续排查并修复", "Investigate & fix"), Action: "send", Prompt: chatPickLoc(zh, "请继续分析上述失败原因并完成修复", "Investigate the failure above and apply a fix")},
			{ID: "view-diff", Icon: "diff", Label: chatPickLoc(zh, "查看变更", "View Changes"), Action: "diff"},
		}
	}
	txt := lastAssistant.Text
	low := strings.ToLower(txt)
	if (strings.Contains(txt, "方案") || strings.Contains(txt, "步骤") || strings.Contains(low, "plan") || strings.Contains(low, "steps")) && strings.Contains(txt, "1.") && strings.Contains(txt, "2.") {
		return []NextStepSuggestion{
			{ID: "implement-plan", Icon: "play", Label: chatPickLoc(zh, "按方案开始实现", "Implement this plan"), Action: "send", Prompt: chatPickLoc(zh, "请按上述方案开始实现并运行测试验证", "Implement the plan above and verify with tests")},
			{ID: "check-risks", Icon: "warn", Label: chatPickLoc(zh, "检查边界风险", "Check edge cases"), Action: "draft", Prompt: chatPickLoc(zh, "请补充检查这个方案的边界条件和潜在风险", "Review edge cases and potential risks in this plan")},
		}
	}
	if repo != nil && len(repo.Changes) > 0 {
		return []NextStepSuggestion{{ID: "view-diff", Icon: "diff", Label: chatPickLoc(zh, "查看当前 Git Diff", "View Git Diff"), Action: "diff"}}
	}
	return nil
}

// ContextStarterCard is one context-aware empty-conversation starter card (#108).
type ContextStarterCard struct {
	Icon, Title, Prompt string
}

// BuildContextStarterPrompts generates 3 workspace-aware starter intent cards (#108).
func BuildContextStarterPrompts(repo *projectRepoEntry, issues []protocol.Issue, zh bool) []ContextStarterCard {
	var cards []ContextStarterCard
	if repo != nil && len(repo.Changes) > 0 {
		top := filepath.Base(repo.Changes[0].Path)
		cards = append(cards, ContextStarterCard{
			Icon:   "diff",
			Title:  chatPickLoc(zh, fmt.Sprintf("审查 %d 个改动（%s）", len(repo.Changes), projectsTruncateRunes(top, 18)), fmt.Sprintf("Review %d changes (%s)", len(repo.Changes), projectsTruncateRunes(top, 18))),
			Prompt: chatPickLoc(zh, fmt.Sprintf("请审查当前工作区 %d 个未提交改动（重点看 @%s），指出潜在风险并运行相关测试。", len(repo.Changes), repo.Changes[0].Path), fmt.Sprintf("Review the %d uncommitted changes (starting with @%s) and flag any risks.", len(repo.Changes), repo.Changes[0].Path)),
		})
	}
	for _, iss := range issues {
		if iss.Status == protocol.IssueStatusDone || iss.Status == protocol.IssueStatusCanceled {
			continue
		}
		cards = append(cards, ContextStarterCard{
			Icon:   "issues",
			Title:  chatPickLoc(zh, fmt.Sprintf("推进 #%d %s", iss.Number, projectsTruncateRunes(iss.Title, 18)), fmt.Sprintf("Work on #%d %s", iss.Number, projectsTruncateRunes(iss.Title, 18))),
			Prompt: chatPickLoc(zh, fmt.Sprintf("请结合当前仓库代码分析工单 #%d（%s），给出实现方案并开工。", iss.Number, iss.Title), fmt.Sprintf("Analyze issue #%d (%s) against the codebase and propose a plan.", iss.Number, iss.Title)),
		})
		break
	}
	if repo != nil && len(repo.CommitsList) > 0 && strings.TrimSpace(repo.CommitsList[0].Subject) != "" {
		subj := strings.TrimSpace(repo.CommitsList[0].Subject)
		cards = append(cards, ContextStarterCard{
			Icon:   "branch",
			Title:  chatPickLoc(zh, "跟进提交："+projectsTruncateRunes(subj, 18), "Follow up: "+projectsTruncateRunes(subj, 18)),
			Prompt: chatPickLoc(zh, fmt.Sprintf("基于最近提交「%s」，检查是否还有遗漏的测试、文档或边界问题。", subj), fmt.Sprintf("Check the latest commit (%q) for missing tests or edge cases.", subj)),
		})
	}
	for _, fb := range []ContextStarterCard{
		{Icon: "repos", Title: locales.ChatSummarizeThisRepositoryS(), Prompt: locales.ChatSummarizeThisRepositoryS()},
		{Icon: "diff", Title: locales.ChatReviewUncommittedGitChanges(), Prompt: locales.ChatReviewUncommittedGitChanges()},
		{Icon: "check", Title: locales.ChatRunTheTestSuite(), Prompt: locales.ChatRunTheTestSuite()},
	} {
		if len(cards) >= 3 {
			break
		}
		cards = append(cards, fb)
	}
	return cards[:min(3, len(cards))]
}
