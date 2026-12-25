package agent

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

const (
	defaultSessionHandoffMaxBytes = 12 * 1024
	handoffRecentDetailedTurns    = 4
	handoffMaxTurnMessageRunes    = 2000
	handoffMaxOlderSummaryRunes   = 180
	handoffMaxFailureOutputRunes  = 240
)

type handoffTurnRecord struct {
	userText      string
	assistantText string
	toolActions   []string
	runError      string
	notices       []string
}

// BuildSessionHandoff folds persisted canonical session events into a bounded
// `<session_handoff>` prelude when a multi-turn VibeValley session starts a fresh
// native process (after an in-session runtime/machine switch or expired native resume).
//
// Events whose Seq >= beforeSeq (when beforeSeq > 0, e.g. the current in-flight user turn)
// are excluded so the current prompt is never duplicated.
func buildSessionHandoff(targetRuntime string, events []protocol.SessionEvent, beforeSeq int64, maxBytes int) string {
	if len(events) == 0 {
		return ""
	}
	if maxBytes <= 0 {
		maxBytes = defaultSessionHandoffMaxBytes
	}

	filtered := events
	if beforeSeq > 0 {
		cut := len(filtered)
		for i, ev := range filtered {
			if ev.Seq >= beforeSeq {
				cut = i
				break
			}
		}
		filtered = filtered[:cut]
	}
	if len(filtered) == 0 {
		return ""
	}

	var compactedSummary string
	startIdx := 0
	for i, ev := range slices.Backward(filtered) {
		if ev.Type == protocol.SessionEventTypeContextCompacted {
			compactedSummary = strings.TrimSpace(ev.Text)
			startIdx = i + 1
			break
		}
	}

	turns := groupHandoffTurns(filtered[startIdx:])
	if compactedSummary == "" && len(turns) == 0 {
		return ""
	}

	rtLabel := strings.TrimSpace(targetRuntime)
	if rtLabel == "" {
		rtLabel = "agent"
	}

	header := fmt.Sprintf(
		"<session_handoff runtime=%q>\n"+
			"You are continuing an ongoing VibeValley workspace session. "+
			"The working directory on disk already reflects all prior file modifications—inspect current files on disk before editing rather than relying on historical line numbers.\n",
		rtLabel,
	)
	footer := "</session_handoff>"

	var sections []string
	if compactedSummary != "" {
		sections = append(sections, "### Prior Compacted Summary\n"+truncateHandoffRunes(compactedSummary, 2400))
	}

	detailedStart := max(0, len(turns)-handoffRecentDetailedTurns)
	older := turns[:detailedStart]
	recent := turns[detailedStart:]

	var recentBlocks []string
	for idx, tr := range recent {
		turnNum := detailedStart + idx + 1
		if block := formatDetailedHandoffTurn(turnNum, tr); block != "" {
			recentBlocks = append(recentBlocks, block)
		}
	}

	var olderLines []string
	for idx, tr := range older {
		if line := formatCompactHandoffTurn(idx+1, tr); line != "" {
			olderLines = append(olderLines, line)
		}
	}

	budget := max(512, maxBytes-len(header)-len(footer)-64)

	body := assembleBoundedHandoffBody(sections, olderLines, recentBlocks, budget)
	if strings.TrimSpace(body) == "" {
		return ""
	}
	return header + "\n" + body + "\n" + footer
}

func groupHandoffTurns(events []protocol.SessionEvent) []handoffTurnRecord {
	var turns []handoffTurnRecord
	var cur *handoffTurnRecord

	ensureTurn := func() *handoffTurnRecord {
		if cur == nil {
			turns = append(turns, handoffTurnRecord{})
			cur = &turns[len(turns)-1]
		}
		return cur
	}

	for _, ev := range events {
		switch ev.Type {
		case protocol.SessionEventTypeUserMessage:
			txt := strings.TrimSpace(ev.Text)
			if txt == "" && (ev.Attachments == nil || len(*ev.Attachments) == 0) {
				continue
			}
			if txt == "" {
				txt = "[attached files]"
			}
			turns = append(turns, handoffTurnRecord{userText: txt})
			cur = &turns[len(turns)-1]

		case protocol.SessionEventTypeSubagentReport:
			rep := strings.TrimSpace(ev.Text)
			if ev.SubagentReport != nil && strings.TrimSpace(ev.SubagentReport.Body) != "" {
				rep = fmt.Sprintf("[Subagent %s (%s)]: %s", ev.SubagentReport.Name, ev.SubagentReport.Runtime, strings.TrimSpace(ev.SubagentReport.Body))
			}
			if rep != "" {
				turns = append(turns, handoffTurnRecord{userText: rep})
				cur = &turns[len(turns)-1]
			}

		case protocol.SessionEventTypeAssistantMessage:
			txt := strings.TrimSpace(ev.Text)
			if txt == "" {
				continue
			}
			t := ensureTurn()
			if t.assistantText == "" {
				t.assistantText = txt
			} else {
				t.assistantText += "\n\n" + txt
			}

		case protocol.SessionEventTypeToolCall:
			if summary := summarizeHandoffToolCall(ev); summary != "" {
				t := ensureTurn()
				if !slices.Contains(t.toolActions, summary) {
					t.toolActions = append(t.toolActions, summary)
				}
			}

		case protocol.SessionEventTypeRunError:
			if msg := strings.TrimSpace(ev.Text); msg != "" {
				t := ensureTurn()
				t.runError = msg
			}

		case protocol.SessionEventTypeHookNotice:
			if msg := strings.TrimSpace(ev.Text); msg != "" {
				t := ensureTurn()
				t.notices = append(t.notices, msg)
			}
		}
	}
	return turns
}

func summarizeHandoffToolCall(ev protocol.SessionEvent) string {
	ok := ev.Ok == nil || *ev.Ok
	meta := ev.ToolMeta
	toolName := ""
	if ev.Tool != nil {
		toolName = strings.TrimSpace(*ev.Tool)
	}

	if meta != nil {
		switch meta.Kind {
		case sessionmodel.ToolMetaFile:
			path := strings.TrimSpace(meta.FilePath)
			if path == "" {
				path = strings.TrimSpace(meta.Summary)
			}
			switch meta.FileOp {
			case sessionmodel.FileOpWrite, sessionmodel.FileOpEdit, sessionmodel.FileOpDelete:
				op := string(meta.FileOp)
				return formatToolActionOutcome(fmt.Sprintf("%s %s", op, path), ok, ev.Output)
			case sessionmodel.FileOpRead:
				// Omit successful read-only file inspections so the incoming runtime reads fresh disk state.
				if !ok {
					return formatToolActionOutcome("read "+path, false, ev.Output)
				}
				return ""
			}
		case sessionmodel.ToolMetaCommand:
			cmd := collapseSingleLine(meta.Command, 120)
			if cmd == "" {
				cmd = collapseSingleLine(meta.Summary, 120)
			}
			if cmd == "" {
				cmd = toolName
			}
			label := fmt.Sprintf("command `%s`", cmd)
			if meta.ExitCode != nil && *meta.ExitCode != 0 {
				return formatToolActionOutcome(fmt.Sprintf("%s (exit %d)", label, *meta.ExitCode), false, ev.Output)
			}
			return formatToolActionOutcome(label, ok, ev.Output)
		case sessionmodel.ToolMetaSearch, sessionmodel.ToolMetaTodo:
			if !ok {
				return formatToolActionOutcome(firstNonEmptyString(meta.Summary, toolName), false, ev.Output)
			}
			return ""
		case sessionmodel.ToolMetaMcp:
			name := firstNonEmptyString(meta.McpTool, meta.Summary, toolName)
			return formatToolActionOutcome("mcp "+name, ok, ev.Output)
		case sessionmodel.ToolMetaSubagent:
			role := firstNonEmptyString(meta.SubagentRole, meta.Summary, toolName)
			return formatToolActionOutcome("subagent "+role, ok, ev.Output)
		}
		if s := collapseSingleLine(meta.Summary, 120); s != "" {
			return formatToolActionOutcome(s, ok, ev.Output)
		}
	}

	if toolName == "" {
		return ""
	}
	low := strings.ToLower(toolName)
	if ok && (strings.Contains(low, "read") || strings.Contains(low, "grep") || strings.Contains(low, "glob") || strings.Contains(low, "list")) {
		return ""
	}
	return formatToolActionOutcome(toolName, ok, ev.Output)
}

func formatToolActionOutcome(action string, ok bool, output *string) string {
	action = strings.TrimSpace(action)
	if action == "" {
		return ""
	}
	if ok {
		return action
	}
	if output != nil {
		if snippet := collapseSingleLine(*output, handoffMaxFailureOutputRunes); snippet != "" {
			return fmt.Sprintf("%s [FAILED: %s]", action, snippet)
		}
	}
	return action + " [FAILED]"
}

func formatDetailedHandoffTurn(turnNum int, tr handoffTurnRecord) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### Turn %d\n", turnNum)
	if tr.userText != "" {
		b.WriteString("User: ")
		b.WriteString(truncateHandoffRunes(tr.userText, handoffMaxTurnMessageRunes))
		b.WriteByte('\n')
	}
	if len(tr.toolActions) > 0 {
		limit := min(len(tr.toolActions), 12)
		b.WriteString("Actions:\n")
		for _, act := range tr.toolActions[:limit] {
			b.WriteString("- ")
			b.WriteString(act)
			b.WriteByte('\n')
		}
		if extra := len(tr.toolActions) - limit; extra > 0 {
			fmt.Fprintf(&b, "- ... (+%d more actions)\n", extra)
		}
	}
	if tr.assistantText != "" {
		b.WriteString("Assistant: ")
		b.WriteString(truncateHandoffRunes(tr.assistantText, handoffMaxTurnMessageRunes))
		b.WriteByte('\n')
	}
	if tr.runError != "" {
		b.WriteString("Error: ")
		b.WriteString(collapseSingleLine(tr.runError, handoffMaxFailureOutputRunes))
		b.WriteByte('\n')
	}
	for _, n := range tr.notices {
		b.WriteString("Notice: ")
		b.WriteString(collapseSingleLine(n, 160))
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

func formatCompactHandoffTurn(turnNum int, tr handoffTurnRecord) string {
	var parts []string
	if tr.userText != "" {
		parts = append(parts, "User: "+collapseSingleLine(tr.userText, handoffMaxOlderSummaryRunes))
	}
	if len(tr.toolActions) > 0 {
		limit := min(len(tr.toolActions), 4)
		acts := strings.Join(tr.toolActions[:limit], "; ")
		if len(tr.toolActions) > limit {
			acts += fmt.Sprintf(" (+%d)", len(tr.toolActions)-limit)
		}
		parts = append(parts, "Actions: "+collapseSingleLine(acts, handoffMaxOlderSummaryRunes))
	}
	if tr.assistantText != "" {
		parts = append(parts, "Assistant: "+collapseSingleLine(tr.assistantText, handoffMaxOlderSummaryRunes))
	} else if tr.runError != "" {
		parts = append(parts, "Error: "+collapseSingleLine(tr.runError, 120))
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("- Turn %d: %s", turnNum, strings.Join(parts, " | "))
}

func assembleBoundedHandoffBody(baseSections, olderLines, recentBlocks []string, budget int) string {
	var parts []string
	used := 0

	for _, sec := range baseSections {
		if sec == "" {
			continue
		}
		parts = append(parts, sec)
		used += len(sec) + 2
	}

	// Prioritize the most recent detailed turns first so immediate continuity is never lost.
	var keptRecent []string
	for _, blk := range slices.Backward(recentBlocks) {
		if len(keptRecent) > 0 && used+len(blk)+2 > budget {
			break
		}
		if len(keptRecent) == 0 && used+len(blk) > budget {
			blk = truncateHandoffBytes(blk, max(256, budget-used))
		}
		keptRecent = append(keptRecent, blk)
		used += len(blk) + 2
	}
	slices.Reverse(keptRecent)

	// Fill remaining budget with older compact turn summaries from newest to oldest.
	var keptOlder []string
	const olderHeader = "### Earlier Turns\n"
	if len(olderLines) > 0 && used+len(olderHeader)+64 < budget {
		rem := budget - used - len(olderHeader) - 32
		skipped := 0
		for i, line := range slices.Backward(olderLines) {
			if len(line)+1 > rem {
				skipped = i + 1
				break
			}
			keptOlder = append(keptOlder, line)
			rem -= len(line) + 1
		}
		slices.Reverse(keptOlder)
		if skipped > 0 {
			keptOlder = append([]string{fmt.Sprintf("- ... (%d earlier turns omitted)", skipped)}, keptOlder...)
		}
	}

	if len(keptOlder) > 0 {
		parts = append(parts, strings.TrimSpace(olderHeader+strings.Join(keptOlder, "\n")))
	}
	parts = append(parts, keptRecent...)
	return strings.Join(parts, "\n\n")
}

func collapseSingleLine(s string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	return truncateHandoffRunes(collapsed, maxRunes)
}

func truncateHandoffRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if maxRunes <= 1 {
		return string(runes[:maxRunes])
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

func truncateHandoffBytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 4 {
		return ""
	}
	cut := maxBytes - 3
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut]) + "..."
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
