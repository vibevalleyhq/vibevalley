// Package eval provides read-only trajectory analysis, compact timelines, HTML
// trace export, code/trajectory/model-based graders, isolated workspace eval
// suites, prefix-slice replay, and unbiased pass@k / pass^k pairwise statistics.
package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
)

// TraceMetrics summarizes trajectory, usage, task-graph, and phase telemetry for one conversation.
type TraceMetrics struct {
	ConversationID        string           `json:"conversationId"`
	EntryCount            int              `json:"entryCount"`
	Turns                 int              `json:"turns"`
	UserMessages          int              `json:"userMessages"`
	Compactions           int              `json:"compactions"`
	ToolCallsTotal        int              `json:"toolCallsTotal"`
	ToolCallsByName       map[string]int   `json:"toolCallsByName"`
	ToolErrorsTotal       int              `json:"toolErrorsTotal"`
	ToolErrorRate         float64          `json:"toolErrorRate"`
	RepeatedToolLoops     int              `json:"repeatedToolLoops"`
	Usage                 core.UsageTotals `json:"usage"`
	CostUSD               float64          `json:"costUsd"`
	TaskTotal             int              `json:"taskTotal"`
	TaskCompleted         int              `json:"taskCompleted"`
	TaskFailed            int              `json:"taskFailed"`
	TaskAborted           int              `json:"taskAborted"`
	MaxRestartCount       uint32           `json:"maxRestartCount"`
	SubagentConversations int              `json:"subagentConversations"`
	RubricVerdicts        int              `json:"rubricVerdicts"`
	FinalRubricSatisfied  *bool            `json:"finalRubricSatisfied"`
	DurationMS            int64            `json:"durationMs"`
	PhaseCounts           map[string]int   `json:"phaseCounts"`
	PhaseDurationMS       map[string]int64 `json:"phaseDurationMs"`
}

// ResolveRootConversation selects an explicit conversation ID, or the first top-level
// non-grader conversation stored in store.
func ResolveRootConversation(ctx context.Context, store *durable.Store, convID string) (string, error) {
	var resolved string
	err := store.Read(ctx, func(r *durable.Read) error {
		if convID != "" {
			if _, err := r.Conversation(convID); err != nil {
				return err
			}
			resolved = convID
			return nil
		}
		convs, err := r.Conversations()
		if err != nil {
			return err
		}
		for _, c := range convs {
			if c.OwnerTaskID == "" && !strings.Contains(c.ID, ":grader:") {
				resolved = c.ID
				return nil
			}
		}
		if len(convs) > 0 {
			resolved = convs[0].ID
			return nil
		}
		return durable.NewError(durable.ErrMissing, "no conversations found")
	})
	return resolved, err
}

type assistantEntryPayload struct {
	Text      string                 `json:"text"`
	ToolCalls []assistantCallPayload `json:"toolCalls"`
}

type assistantCallPayload struct {
	ToolName     string          `json:"toolName"`
	RawArguments *string         `json:"rawArguments"`
	ArgsJSON     json.RawMessage `json:"argsJson"`
}

type toolResultEntryPayload struct {
	ToolName string          `json:"toolName"`
	OK       *bool           `json:"ok"`
	Output   json.RawMessage `json:"output"`
	Error    string          `json:"error"`
}

type textEntryPayload struct {
	Text string `json:"text"`
}

type compactionEntryPayload struct {
	CutSeq     int64 `json:"cutSeq"`
	TokenCount int64 `json:"tokenCount"`
}

// AnalyzeStore computes trajectory, usage, task-graph, and telemetry metrics from an open Store.
func AnalyzeStore(ctx context.Context, store *durable.Store, convID string, telemetry []durable.TelemetryEvent) (TraceMetrics, error) {
	entries, err := collectFullEntries(ctx, store, convID)
	if err != nil {
		return TraceMetrics{}, err
	}
	graph, err := store.TaskGraph(ctx, convID)
	if err != nil {
		return TraceMetrics{}, err
	}

	convIDs := map[string]struct{}{convID: {}}
	subagentConvs := make(map[string]struct{})
	taskIDs := make(map[string]struct{})
	var taskCompleted, taskFailed, taskAborted int
	var maxRestartCount uint32

	for _, node := range graph.Nodes {
		taskIDs[node.ID] = struct{}{}
		convIDs[node.ConversationID] = struct{}{}
		if node.ConversationID != convID {
			subagentConvs[node.ConversationID] = struct{}{}
		}
		for _, owned := range node.OwnedConversations {
			convIDs[owned] = struct{}{}
			if owned != convID {
				subagentConvs[owned] = struct{}{}
			}
		}
		if node.RestartCount > maxRestartCount {
			maxRestartCount = node.RestartCount
		}
		if node.Aborted {
			taskAborted++
		} else if node.Status == durable.TaskTerminal {
			if node.TerminalReason == "completed" {
				taskCompleted++
			} else {
				taskFailed++
			}
		}
	}

	var totalUsage core.UsageTotals
	var gov core.GovernanceState
	if err := store.Read(ctx, func(r *durable.Read) error {
		for cid := range convIDs {
			u, err := core.ReadDoc(r, core.UsageDoc, core.ConversationScope, cid)
			if err != nil {
				return err
			}
			totalUsage.Add(u)
		}
		for tid := range taskIDs {
			u, err := core.ReadDoc(r, core.UsageDoc, core.TaskScope, tid)
			if err != nil {
				return err
			}
			totalUsage.Add(u)
		}
		var err error
		gov, err = core.ReadDoc(r, core.GovernanceDoc, core.ConversationScope, convID)
		return err
	}); err != nil {
		return TraceMetrics{}, err
	}

	var turns, userMessages, compactions, toolCallsTotal, toolErrorsTotal, repeatedToolLoops int
	toolCallsByName := make(map[string]int)
	type callSig struct {
		name string
		args string
	}
	var hasPrev bool
	var prevCall callSig
	var hasMinTS, hasMaxTS bool
	var minTS, maxTS int64

	for _, entry := range entries {
		if entry.CreatedAtMS > 0 {
			if !hasMinTS || entry.CreatedAtMS < minTS {
				minTS = entry.CreatedAtMS
				hasMinTS = true
			}
			if !hasMaxTS || entry.CreatedAtMS > maxTS {
				maxTS = entry.CreatedAtMS
				hasMaxTS = true
			}
		}
		switch entry.Kind {
		case "pi.user":
			userMessages++
		case "pi.compaction":
			compactions++
		case "pi.assistant":
			turns++
			var p assistantEntryPayload
			if err := json.Unmarshal(entry.Payload, &p); err == nil {
				for _, call := range p.ToolCalls {
					name := call.ToolName
					if name == "" {
						name = "unknown"
					}
					toolCallsTotal++
					toolCallsByName[name]++
					sig := callSig{name: name, args: canonicalCallArgs(call)}
					if hasPrev && prevCall == sig {
						repeatedToolLoops++
					}
					prevCall = sig
					hasPrev = true
				}
			}
		case "pi.tool_result":
			var p toolResultEntryPayload
			if err := json.Unmarshal(entry.Payload, &p); err == nil && p.OK != nil && !*p.OK {
				toolErrorsTotal++
			}
		}
	}

	for _, node := range graph.Nodes {
		if node.CreatedAtMS > 0 {
			if !hasMinTS || node.CreatedAtMS < minTS {
				minTS = node.CreatedAtMS
				hasMinTS = true
			}
		}
		if node.UpdatedAtMS > 0 {
			if !hasMaxTS || node.UpdatedAtMS > maxTS {
				maxTS = node.UpdatedAtMS
				hasMaxTS = true
			}
		}
	}

	phaseCounts := make(map[string]int)
	phaseDurationMS := make(map[string]int64)
	var hasTelMin, hasTelMax bool
	var telMin, telMax int64

	for _, ev := range telemetry {
		var matches bool
		switch ev.Event {
		case durable.TelemetryEventSubmit, durable.TelemetryEventSubmission, durable.TelemetryEventEntry:
			_, matches = convIDs[ev.ConversationID]
		case durable.TelemetryEventCheckpoint:
			_, matches = taskIDs[ev.TaskID]
		case durable.TelemetryEventPhase:
			_, inConv := convIDs[ev.ConversationID]
			_, inTask := taskIDs[ev.TaskID]
			matches = inConv || inTask
			if matches {
				phaseCounts[ev.Phase]++
				phaseDurationMS[ev.Phase] += ev.DurationMS
			}
		}
		if matches && ev.AtMS > 0 {
			if !hasTelMin || ev.AtMS < telMin {
				telMin = ev.AtMS
				hasTelMin = true
			}
			if !hasTelMax || ev.AtMS > telMax {
				telMax = ev.AtMS
				hasTelMax = true
			}
		}
	}

	var durationMS int64
	if hasMinTS && hasMaxTS && hasTelMin && hasTelMax {
		d1 := maxTS - minTS
		d2 := telMax - telMin
		if d2 > d1 {
			d1 = d2
		}
		if d1 > 0 {
			durationMS = d1
		}
	} else if hasTelMin && hasTelMax {
		if d := telMax - telMin; d > 0 {
			durationMS = d
		}
	} else if hasMinTS && hasMaxTS {
		if d := maxTS - minTS; d > 0 {
			durationMS = d
		}
	}

	var toolErrorRate float64
	if toolCallsTotal > 0 {
		toolErrorRate = float64(toolErrorsTotal) / float64(toolCallsTotal)
	}
	var costUSD float64
	if totalUsage.CostMicros != nil {
		costUSD = float64(*totalUsage.CostMicros) / 1_000_000.0
	}
	var finalSatisfied *bool
	if gov.LastRubricVerdict != nil {
		v := gov.LastRubricVerdict.Satisfied
		finalSatisfied = &v
	} else if len(gov.RubricHistory) > 0 {
		v := gov.RubricHistory[len(gov.RubricHistory)-1].Satisfied
		finalSatisfied = &v
	}

	return TraceMetrics{
		ConversationID:        convID,
		EntryCount:            len(entries),
		Turns:                 turns,
		UserMessages:          userMessages,
		Compactions:           compactions,
		ToolCallsTotal:        toolCallsTotal,
		ToolCallsByName:       toolCallsByName,
		ToolErrorsTotal:       toolErrorsTotal,
		ToolErrorRate:         toolErrorRate,
		RepeatedToolLoops:     repeatedToolLoops,
		Usage:                 totalUsage,
		CostUSD:               costUSD,
		TaskTotal:             len(graph.Nodes),
		TaskCompleted:         taskCompleted,
		TaskFailed:            taskFailed,
		TaskAborted:           taskAborted,
		MaxRestartCount:       maxRestartCount,
		SubagentConversations: len(subagentConvs),
		RubricVerdicts:        len(gov.RubricHistory),
		FinalRubricSatisfied:  finalSatisfied,
		DurationMS:            durationMS,
		PhaseCounts:           phaseCounts,
		PhaseDurationMS:       phaseDurationMS,
	}, nil
}

// AnalyzePath opens any SQLite database file or JSONL directory in read-only mode and analyzes it.
func AnalyzePath(ctx context.Context, path, convID string) (TraceMetrics, error) {
	store, err := durable.OpenAnyReadOnlyStore(ctx, path)
	if err != nil {
		return TraceMetrics{}, err
	}
	defer func() { _ = store.Close(ctx) }()

	conv, err := ResolveRootConversation(ctx, store, convID)
	if err != nil {
		return TraceMetrics{}, err
	}
	var telemetry []durable.TelemetryEvent
	if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
		telemetry, err = durable.ReadTelemetryJSONL(filepath.Join(path, "telemetry.jsonl"))
		if err != nil {
			return TraceMetrics{}, err
		}
	}
	return AnalyzeStore(ctx, store, conv, telemetry)
}

// RenderTimeline renders a compact terminal-friendly line-by-line timeline for human inspection.
func RenderTimeline(ctx context.Context, store *durable.Store, convID string) (string, error) {
	entries, err := collectFullEntries(ctx, store, convID)
	if err != nil {
		return "", err
	}
	graph, err := store.TaskGraph(ctx, convID)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Conversation: %s (%d entries, %d tasks)\n", convID, len(entries), len(graph.Nodes))
	for _, entry := range entries {
		switch entry.Kind {
		case "pi.system":
			var p textEntryPayload
			_ = json.Unmarshal(entry.Payload, &p)
			fmt.Fprintf(&out, "  #%-3d [system] %s\n", entry.Seq, previewText(p.Text, 80))
		case "pi.user":
			var rawStr string
			if err := json.Unmarshal(entry.Payload, &rawStr); err != nil {
				var p textEntryPayload
				_ = json.Unmarshal(entry.Payload, &p)
				rawStr = p.Text
			}
			fmt.Fprintf(&out, "  #%-3d [user] %s\n", entry.Seq, previewText(rawStr, 100))
		case "pi.compaction":
			var p compactionEntryPayload
			_ = json.Unmarshal(entry.Payload, &p)
			fmt.Fprintf(&out, "  #%-3d [compaction] cutSeq=%d tokens=%d\n", entry.Seq, p.CutSeq, p.TokenCount)
		case "pi.assistant":
			var p assistantEntryPayload
			_ = json.Unmarshal(entry.Payload, &p)
			text := previewText(p.Text, 80)
			calls := make([]string, 0, len(p.ToolCalls))
			for _, c := range p.ToolCalls {
				name := c.ToolName
				if name == "" {
					name = "?"
				}
				calls = append(calls, fmt.Sprintf("%s(%s)", name, previewText(canonicalCallArgs(c), 50)))
			}
			if len(calls) == 0 {
				fmt.Fprintf(&out, "  #%-3d [assistant] %s\n", entry.Seq, text)
			} else if text == "" {
				fmt.Fprintf(&out, "  #%-3d [assistant] calls=[%s]\n", entry.Seq, strings.Join(calls, ", "))
			} else {
				fmt.Fprintf(&out, "  #%-3d [assistant] %s calls=[%s]\n", entry.Seq, text, strings.Join(calls, ", "))
			}
		case "pi.tool_result":
			var p toolResultEntryPayload
			_ = json.Unmarshal(entry.Payload, &p)
			name := p.ToolName
			if name == "" {
				name = "?"
			}
			ok := p.OK == nil || *p.OK
			var body string
			if ok {
				if err := json.Unmarshal(p.Output, &body); err != nil {
					body = string(p.Output)
				}
			} else {
				body = p.Error
			}
			status := "ok"
			if !ok {
				status = "ERR"
			}
			fmt.Fprintf(&out, "  #%-3d [tool:%s] %s -> %s\n", entry.Seq, status, name, previewText(body, 90))
		default:
			fmt.Fprintf(&out, "  #%-3d [%s] %s\n", entry.Seq, entry.Kind, previewText(string(entry.Payload), 90))
		}
	}
	if len(graph.Nodes) > 0 {
		out.WriteString("Tasks:\n")
		for _, node := range graph.Nodes {
			reason := node.TerminalReason
			if reason == "" {
				reason = "-"
			}
			fmt.Fprintf(&out, "  %s kind=%s phase=%s status=%s reason=%s restarts=%d\n",
				node.ID, node.Kind, node.Phase, string(node.Status), reason, node.RestartCount)
		}
	}
	return out.String(), nil
}

// ExportHTML generates a self-contained offline HTML inspection report.
func ExportHTML(ctx context.Context, store *durable.Store, convID string, telemetry []durable.TelemetryEvent) (string, error) {
	entries, err := collectFullEntries(ctx, store, convID)
	if err != nil {
		return "", err
	}
	graph, err := store.TaskGraph(ctx, convID)
	if err != nil {
		return "", err
	}
	metrics, err := AnalyzeStore(ctx, store, convID, telemetry)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.Grow(4096)
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">`)
	fmt.Fprintf(&b, "<title>VibeValley Trace - %s</title>", html.EscapeString(convID))
	b.WriteString(`<style>body{font-family:-apple-system,BlinkMacSystemFont,Segoe UI,Helvetica,Arial,sans-serif;background:#faf8f4;color:#222;margin:24px auto;max-width:980px;padding:0 16px;line-height:1.5}h1,h2{margin:0 0 12px}h2{margin-top:24px;font-size:16px;border-bottom:1px solid #e2ddd3;padding-bottom:6px}.cards{display:grid;grid-template-columns:repeat(auto-fit,minmax(140px,1fr));gap:10px;margin:14px 0}.card{background:#fff;border:1px solid #e2ddd3;border-radius:8px;padding:10px 12px}.label{font-size:12px;color:#666}.val{font-size:18px;font-weight:600;margin-top:2px}details{background:#fff;border:1px solid #e2ddd3;border-radius:8px;margin-bottom:8px;padding:8px 12px}summary{cursor:pointer;font-weight:500}pre{white-space:pre-wrap;word-break:break-word;background:#f5f2eb;padding:10px;border-radius:6px;font-size:12px;overflow:auto}table{width:100%;border-collapse:collapse;background:#fff;border:1px solid #e2ddd3;font-size:13px}th,td{text-align:left;padding:7px 10px;border-bottom:1px solid #eee}.err{color:#b42318;font-weight:600}</style></head><body>`)

	fmt.Fprintf(&b, "<h1>Conversation Trace: <code>%s</code></h1>", html.EscapeString(convID))
	b.WriteString(`<div class="cards">`)
	pushCard(&b, "Turns", fmt.Sprintf("%d", metrics.Turns))
	pushCard(&b, "Entries", fmt.Sprintf("%d", metrics.EntryCount))
	pushCard(&b, "Tool Calls / Errors", fmt.Sprintf("%d / %d", metrics.ToolCallsTotal, metrics.ToolErrorsTotal))
	pushCard(&b, "Repeated Loops", fmt.Sprintf("%d", metrics.RepeatedToolLoops))
	pushCard(&b, "Compactions", fmt.Sprintf("%d", metrics.Compactions))
	pushCard(&b, "Cost (USD)", fmt.Sprintf("$%.6f", metrics.CostUSD))
	pushCard(&b, "Duration", fmt.Sprintf("%d ms", metrics.DurationMS))
	pushCard(&b, "Subagents", fmt.Sprintf("%d", metrics.SubagentConversations))
	b.WriteString(`</div>`)

	b.WriteString(`<h2>Transcript Entries</h2>`)
	for _, entry := range entries {
		var isErr bool
		if entry.Kind == "pi.tool_result" {
			var p toolResultEntryPayload
			if err := json.Unmarshal(entry.Payload, &p); err == nil && p.OK != nil && !*p.OK {
				isErr = true
			}
		}
		title := fmt.Sprintf("#%d %s", entry.Seq, entry.Kind)
		if isErr {
			title += " (ERROR)"
		}
		pretty := prettyJSON(entry.Payload)
		cls := ""
		if isErr {
			cls = ` class="err"`
		}
		fmt.Fprintf(&b, "<details><summary%s>%s</summary><pre>%s</pre></details>",
			cls, html.EscapeString(title), html.EscapeString(pretty))
	}

	if len(graph.Nodes) > 0 {
		b.WriteString(`<h2>Task Graph</h2><table><thead><tr><th>Task</th><th>Kind</th><th>Phase</th><th>Status</th><th>Reason</th><th>Restarts</th></tr></thead><tbody>`)
		for _, node := range graph.Nodes {
			fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%d</td></tr>",
				html.EscapeString(node.ID),
				html.EscapeString(node.Kind),
				html.EscapeString(node.Phase),
				html.EscapeString(string(node.Status)),
				html.EscapeString(node.TerminalReason),
				node.RestartCount)
		}
		b.WriteString(`</tbody></table>`)
	}

	if len(metrics.PhaseCounts) > 0 {
		phases := make([]string, 0, len(metrics.PhaseCounts))
		for ph := range metrics.PhaseCounts {
			phases = append(phases, ph)
		}
		sort.Strings(phases)
		b.WriteString(`<h2>Durable Phase Telemetry</h2><table><thead><tr><th>Phase</th><th>Invocations</th><th>Total Duration (ms)</th></tr></thead><tbody>`)
		for _, ph := range phases {
			fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td>%d</td><td>%d</td></tr>",
				html.EscapeString(ph), metrics.PhaseCounts[ph], metrics.PhaseDurationMS[ph])
		}
		b.WriteString(`</tbody></table>`)
	}

	b.WriteString(`</body></html>`)
	return b.String(), nil
}

func pushCard(b *strings.Builder, label, value string) {
	fmt.Fprintf(b, `<div class="card"><div class="label">%s</div><div class="val">%s</div></div>`,
		html.EscapeString(label), html.EscapeString(value))
}

func collectFullEntries(ctx context.Context, store *durable.Store, convID string) ([]durable.Entry, error) {
	var out []durable.Entry
	err := store.Read(ctx, func(r *durable.Read) error {
		cur, err := r.Conversation(convID)
		if err != nil {
			return err
		}
		limit := cur.NextSeq - 1
		var segments [][]durable.Entry
		seen := make(map[string]struct{})
		for {
			if _, dup := seen[cur.ID]; dup {
				return durable.NewError(durable.ErrInvalid, "conversation fork cycle")
			}
			seen[cur.ID] = struct{}{}
			var seg []durable.Entry
			if limit >= 1 {
				all, err := r.Entries(cur.ID, 1)
				if err != nil {
					return err
				}
				for _, e := range all {
					if e.Seq <= limit {
						seg = append(seg, e)
					}
				}
			}
			segments = append(segments, seg)
			if cur.ParentID == "" {
				break
			}
			if cur.ForkEntrySeq < limit {
				limit = cur.ForkEntrySeq
			}
			cur, err = r.Conversation(cur.ParentID)
			if err != nil {
				return err
			}
		}
		for _, segment := range slices.Backward(segments) {
			out = append(out, segment...)
		}
		return nil
	})
	return out, err
}

func canonicalCallArgs(call assistantCallPayload) string {
	if call.RawArguments != nil {
		raw := []byte(*call.RawArguments)
		if canon, ok := canonicalizeJSON(raw); ok {
			return canon
		}
		return *call.RawArguments
	}
	if len(call.ArgsJSON) > 0 {
		if canon, ok := canonicalizeJSON(call.ArgsJSON); ok {
			return canon
		}
		return string(call.ArgsJSON)
	}
	return "null"
}

func canonicalizeJSON(raw []byte) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return "", false
	}
	switch trimmed[0] {
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return "", false
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			b.Write(kb)
			b.WriteByte(':')
			v, ok := canonicalizeJSON(obj[k])
			if !ok {
				b.Write(bytes.TrimSpace(obj[k]))
			} else {
				b.WriteString(v)
			}
		}
		b.WriteByte('}')
		return b.String(), true
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return "", false
		}
		var b strings.Builder
		b.WriteByte('[')
		for i, elem := range arr {
			if i > 0 {
				b.WriteByte(',')
			}
			v, ok := canonicalizeJSON(elem)
			if !ok {
				b.Write(bytes.TrimSpace(elem))
			} else {
				b.WriteString(v)
			}
		}
		b.WriteByte(']')
		return b.String(), true
	default:
		var buf bytes.Buffer
		if err := json.Compact(&buf, trimmed); err != nil {
			return string(trimmed), true
		}
		return buf.String(), true
	}
}

func prettyJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return string(raw)
	}
	return buf.String()
}

func previewText(s string, maxRunes int) string {
	flat := strings.Join(strings.Fields(s), " ")
	runes := []rune(flat)
	if len(runes) <= maxRunes {
		return flat
	}
	return string(runes[:maxRunes]) + "..."
}
