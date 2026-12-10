package trajectory

import (
	"encoding/json"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	waterfallRatioThreshold = 8.0
	waterfallMinRunShare    = 0.08
	// modelWaitLimitMs: a model turn that starts longer than this after it was asked was queued or paused;
	// the wait is not model time.
	modelWaitLimitMs int64 = 30 * 60_000
)

type trajectoryScaffoldAsset struct {
	PromptScaffoldingRe string   `json:"prompt_scaffolding_re"`
	ChatBlockRe         string   `json:"chat_block_re"`
	EventBlockRe        string   `json:"event_block_re"`
	SourceHeadRe        string   `json:"source_head_re"`
	ParentheticalHintRe string   `json:"parenthetical_hint_re"`
	EnvelopeLineRe      string   `json:"envelope_line_re"`
	UserSaidMarker      string   `json:"user_said_marker"`
	NowPrefix           string   `json:"now_prefix"`
	ScaffoldBlockStarts []string `json:"scaffold_block_starts"`
	SituationPrefixes   []string `json:"situation_prefixes"`
	IgnoredSourceKinds  []string `json:"ignored_source_kinds"`
}

type compiledTrajectoryScaffold struct {
	asset               trajectoryScaffoldAsset
	promptScaffoldingRe *regexp.Regexp
	chatBlockRe         *regexp.Regexp
	eventBlockRe        *regexp.Regexp
	sourceHeadRe        *regexp.Regexp
	parentheticalHintRe *regexp.Regexp
	envelopeLineRe      *regexp.Regexp
}

var (
	trajectoryScaffoldOnce   sync.Once
	trajectoryScaffoldLoaded compiledTrajectoryScaffold

	trajectoryWhitespaceRe = regexp.MustCompile(`\s+`)
	boardTokenRe           = regexp.MustCompile(`(@[a-zA-Z0-9_-]+|#[0-9]+|\[(?:done|stall)\])`)
)

func getTrajectoryScaffold() *compiledTrajectoryScaffold {
	trajectoryScaffoldOnce.Do(func() {
		var a trajectoryScaffoldAsset
		if err := json.Unmarshal(assets.MustReadServerFile("seeds/trajectory_scaffold.json"), &a); err != nil {
			panic("invalid trajectory_scaffold.json: " + err.Error())
		}
		trajectoryScaffoldLoaded = compiledTrajectoryScaffold{
			asset:               a,
			promptScaffoldingRe: regexp.MustCompile(a.PromptScaffoldingRe),
			chatBlockRe:         regexp.MustCompile(a.ChatBlockRe),
			eventBlockRe:        regexp.MustCompile(a.EventBlockRe),
			sourceHeadRe:        regexp.MustCompile(a.SourceHeadRe),
			parentheticalHintRe: regexp.MustCompile(a.ParentheticalHintRe),
			envelopeLineRe:      regexp.MustCompile(a.EnvelopeLineRe),
		}
	})
	return &trajectoryScaffoldLoaded
}

func collapseWhitespace(s string) string {
	return trajectoryWhitespaceRe.ReplaceAllString(s, " ")
}

// StepDurationsOf computes per-step duration in milliseconds: pairs tool/call with tool/result
// (or endMs while running) and measures other steps until the next event in their run.
func StepDurationsOf(log []protocol.SessionEvent, endMs int64) []protocol.TrajectoryStepDuration {
	durations := make(map[int64]int64)
	views := RunsOf(ShownEvents(log))

	for idx := range views {
		all := allEventsOfRun(&views[idx])
		lastTime := endMs
		if len(all) > 0 {
			lastTime = all[len(all)-1].Time
		}
		runEnd := lastTime
		if idx+1 == len(views) && endMs > lastTime {
			runEnd = endMs
		}
		for i, step := range all {
			if step.Type == protocol.SessionEventTypeLlmUsage ||
				step.Type == protocol.SessionEventTypeRunError ||
				step.Type == protocol.SessionEventTypeToolCall {
				continue
			}
			until := runEnd
			if i+1 < len(all) {
				until = all[i+1].Time
			}
			durations[step.Seq] = max(until-step.Time, 0)
		}
	}

	type openCall struct {
		callTime int64
		runKey   optStrKey
	}
	openCalls := make(map[int64]openCall)
	runEnds := make(map[optStrKey]int64)
	for i := range log {
		e := &log[i]
		if e.Type == protocol.SessionEventTypeRunStart || e.Type == protocol.SessionEventTypeRunEnd {
			continue
		}
		rk := makeOptStrKey(e.Run)
		if cur, exists := runEnds[rk]; !exists || e.Time > cur {
			runEnds[rk] = e.Time
		}
		if e.Type == protocol.SessionEventTypeToolCall {
			openCalls[e.Seq] = openCall{callTime: e.Time, runKey: rk}
		} else if callSeq, ok := eventCall(e); ok {
			if oc, exists := openCalls[callSeq]; exists {
				delete(openCalls, callSeq)
				durations[callSeq] = max(e.Time-oc.callTime, 0)
			}
		}
	}

	var lastRun optStrKey
	if len(views) > 0 {
		lastRun = makeOptStrKey(views[len(views)-1].Run)
	}
	for seq, oc := range openCalls {
		observedEnd, exists := runEnds[oc.runKey]
		if !exists {
			observedEnd = oc.callTime
		}
		fallbackEnd := observedEnd
		if oc.runKey == lastRun && endMs > observedEnd {
			fallbackEnd = endMs
		}
		durations[seq] = max(fallbackEnd-oc.callTime, 0)
	}

	keys := slices.Sorted(maps.Keys(durations))
	out := make([]protocol.TrajectoryStepDuration, len(keys))
	for i, k := range keys {
		out[i] = protocol.TrajectoryStepDuration{Seq: k, DurationMs: durations[k]}
	}
	return out
}

// WaterfallShares computes each run's fraction of the waterfall track (summing to 1),
// dampening extreme duration ratios so short runs remain legible.
func WaterfallShares(durations []float64) []float64 {
	if len(durations) == 0 {
		return []float64{}
	}
	n := float64(len(durations))
	safe := make([]float64, len(durations))
	total := 0.0
	positiveCount := 0
	minPos := math.Inf(1)
	maxPos := 0.0
	for i, d := range durations {
		if !math.IsNaN(d) && !math.IsInf(d, 0) && d > 0 {
			safe[i] = d
			total += d
			positiveCount++
			minPos = min(minPos, d)
			maxPos = max(maxPos, d)
		}
	}
	out := make([]float64, len(safe))
	if total <= 0 {
		share := 1.0 / n
		for i := range out {
			out[i] = share
		}
		return out
	}
	if maxPos/minPos <= waterfallRatioThreshold {
		for i, d := range safe {
			out[i] = d / total
		}
		return out
	}

	minShare := min(waterfallMinRunShare, 1.0/n)
	extra := 1.0 - float64(positiveCount)*minShare
	weights := make([]float64, len(safe))
	weightTotal := 0.0
	for i, d := range safe {
		if d > 0 {
			w := math.Sqrt(d)
			weights[i] = w
			weightTotal += w
		}
	}
	for i, d := range safe {
		if d > 0 {
			out[i] = minShare + (extra*weights[i])/weightTotal
		}
	}
	return out
}

// WaterfallOf builds waterfall run intervals and lane spans from log.
func WaterfallOf(log []protocol.SessionEvent, endMs int64) protocol.TrajectoryWaterfall {
	top := make([]protocol.SessionEvent, 0, len(log))
	for i := range log {
		e := &log[i]
		if e.Under == nil && e.Type != protocol.SessionEventTypeRunStart && e.Type != protocol.SessionEventTypeRunEnd {
			top = append(top, *e)
		}
	}
	views := RunsOf(top)
	ranges := make([][2]int64, 0, len(views))
	spans := make([]protocol.TrajectoryLaneSpan, 0)

	for g := range views {
		steps := allEventsOfRun(&views[g])
		if len(steps) == 0 {
			continue
		}
		from := steps[0].Time
		to := steps[len(steps)-1].Time
		if g+1 == len(views) && endMs > to {
			to = endMs
		}
		ranges = append(ranges, [2]int64{from, to})

		calls := make(map[int64]int64)
		waiting := from
		hasOpen := false
		var openStart, openSeq int64
		prev := from

		closeOpen := func(at int64) {
			if !hasOpen {
				return
			}
			spans = append(spans, protocol.TrajectoryLaneSpan{
				Lane:  protocol.TrajectoryWaterfallLaneModel,
				Start: openStart,
				End:   max(at, openStart),
				Seq:   openSeq,
			})
			hasOpen = false
		}

		for i, e := range steps {
			switch e.Type {
			case protocol.SessionEventTypeUserMessage:
				closeOpen(prev)
				end := to
				if i+1 < len(steps) {
					end = steps[i+1].Time
				}
				spans = append(spans, protocol.TrajectoryLaneSpan{
					Lane:  protocol.TrajectoryWaterfallLaneAsked,
					Start: e.Time,
					End:   end,
					Seq:   e.Seq,
				})
				waiting = e.Time
			case protocol.SessionEventTypeAssistantThinking, protocol.SessionEventTypeAssistantMessage, protocol.SessionEventTypeToolCall:
				if !hasOpen {
					start := waiting
					if e.Time-waiting > modelWaitLimitMs {
						start = e.Time
					}
					openStart = start
					openSeq = e.Seq
					hasOpen = true
				}
				if e.Type == protocol.SessionEventTypeToolCall {
					calls[e.Seq] = e.Time
				}
			case protocol.SessionEventTypeLlmUsage, protocol.SessionEventTypeRunError:
				closeOpen(e.Time)
				waiting = e.Time
			case protocol.SessionEventTypeToolResult:
				closeOpen(prev)
				if callSeq, ok := eventCall(e); ok {
					if start, exists := calls[callSeq]; exists {
						delete(calls, callSeq)
						spans = append(spans, protocol.TrajectoryLaneSpan{
							Lane:  protocol.TrajectoryWaterfallLaneTool,
							Start: start,
							End:   e.Time,
							Seq:   callSeq,
						})
					}
				}
				waiting = e.Time
			case protocol.SessionEventTypeMemoryRecalled:
				if !hasOpen {
					waiting = e.Time
				}
			}
			prev = e.Time
		}
		closeOpen(to)
		for _, seq := range slices.Sorted(maps.Keys(calls)) {
			spans = append(spans, protocol.TrajectoryLaneSpan{
				Lane:  protocol.TrajectoryWaterfallLaneTool,
				Start: calls[seq],
				End:   to,
				Seq:   seq,
			})
		}
	}

	took := make([]float64, len(ranges))
	for i, r := range ranges {
		took[i] = float64(r[1] - r[0])
	}
	shares := WaterfallShares(took)
	runs := make([]protocol.TrajectoryWaterfallRun, len(ranges))
	for i, r := range ranges {
		runs[i] = protocol.TrajectoryWaterfallRun{Start: r[0], End: r[1], Share: shares[i]}
	}
	return protocol.TrajectoryWaterfall{Runs: runs, Spans: spans}
}

// TrajectorySummaryOf computes trajectory footer summary metrics (runs, visible non-usage steps, lane ms, token sums).
func TrajectorySummaryOf(log []protocol.SessionEvent, endMs int64) protocol.TrajectorySummary {
	shown := ShownEvents(log)
	fall := WaterfallOf(log, endMs)
	var modelMs, toolMs int64
	for _, s := range fall.Spans {
		switch s.Lane {
		case protocol.TrajectoryWaterfallLaneModel:
			modelMs += s.End - s.Start
		case protocol.TrajectoryWaterfallLaneTool:
			toolMs += s.End - s.Start
		}
	}
	var input, cacheRead, output int64
	for i := range log {
		if tok := eventTokens(&log[i]); tok != nil {
			input += tok.Input
			cacheRead += tok.CacheRead
			output += tok.Output
		}
	}
	var stepCount int64
	for i := range shown {
		if shown[i].Type != protocol.SessionEventTypeLlmUsage {
			stepCount++
		}
	}
	return protocol.TrajectorySummary{
		Runs:      int64(len(RunsOf(shown))),
		Steps:     stepCount,
		ModelMs:   modelMs,
		ToolMs:    toolMs,
		Input:     input,
		CacheRead: cacheRead,
		Output:    output,
	}
}

// ReadableInput formats a tool/call's input: `$ <command>` when it has a JSON command/CommandLine/cmd field,
// pretty-printed JSON for objects, otherwise raw trimmed text.
func ReadableInput(step *protocol.SessionEvent) string {
	inp := eventInput(step)
	if inp == nil {
		return ""
	}
	raw := strings.TrimSpace(*inp)
	if raw == "" {
		return ""
	}
	if obj, ok := parseJSONObject(raw); ok {
		if cmd, hasCmd := obj.trimmedString("command", "CommandLine", "cmd"); hasCmd {
			return "$ " + cmd
		}
		if arr, isArr := obj.array("command"); isArr {
			parts := make([]string, 0, len(arr))
			for _, item := range arr {
				if s, isStr := jsonStringValue(item); isStr {
					parts = append(parts, s)
				}
			}
			if len(parts) > 0 {
				return "$ " + strings.Join(parts, " ")
			}
		}
		if pretty, ok := obj.pretty(); ok {
			return pretty
		}
	}
	return raw
}

func cleanEnvelopeLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if m := getTrajectoryScaffold().envelopeLineRe.FindStringSubmatch(trimmed); len(m) == 3 {
		from := strings.TrimSpace(m[1])
		text := strings.TrimSpace(m[2])
		if from != "" && text != "" {
			return from + ": " + text
		}
		if text != "" {
			return text
		}
		return from
	}
	return trimmed
}

func firstPayloadLine(block string) string {
	for raw := range strings.SplitSeq(block, "\n") {
		l := strings.TrimSpace(raw)
		if l != "" && !strings.HasPrefix(l, "│") {
			return cleanEnvelopeLine(l)
		}
	}
	return ""
}

func isScaffoldBlockStart(line string) bool {
	for _, p := range getTrajectoryScaffold().asset.ScaffoldBlockStarts {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

func isSituationLine(line string) bool {
	for _, p := range getTrajectoryScaffold().asset.SituationPrefixes {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return strings.HasPrefix(line, "- ") ||
		strings.HasPrefix(line, "+ ") ||
		strings.HasPrefix(line, "− ") ||
		strings.HasPrefix(line, "[target=") ||
		strings.HasPrefix(line, "│")
}

func stripMarkdownSummary(body string) string {
	if !strings.Contains(body, "```") {
		return core.RulesPlainText(body)
	}
	lines := splitLines(body)
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimLeft(line, " \t\r\n"), "```") {
			kept = append(kept, line)
		}
	}
	withoutFences := strings.Join(kept, "\n")
	if plain := core.RulesPlainText(withoutFences); plain != "" {
		return plain
	}
	return strings.TrimSpace(collapseWhitespace(withoutFences))
}

// CollapsedStepSummaryRaw strips internal orchestrator prompt-injection scaffolding for collapsed trajectory rows.
// Returns empty string when only scaffolding was present so callers can localize a context-update label.
func CollapsedStepSummaryRaw(stepType protocol.SessionEventType, body string) string {
	sc := getTrajectoryScaffold()
	if stepType != protocol.SessionEventTypeUserMessage || !sc.promptScaffoldingRe.MatchString(body) {
		return stripMarkdownSummary(body)
	}
	if pos := strings.LastIndex(body, sc.asset.UserSaidMarker); pos >= 0 {
		if said := stripMarkdownSummary(body[pos+len(sc.asset.UserSaidMarker):]); said != "" {
			return said
		}
	}
	if m := sc.chatBlockRe.FindStringSubmatch(body); len(m) == 3 {
		target := strings.TrimSpace(m[1])
		if first := firstPayloadLine(m[2]); first != "" {
			if one := stripMarkdownSummary(first); one != "" {
				if target == "" {
					return one
				}
				return target + " · " + one
			}
		}
	}
	if m := sc.eventBlockRe.FindStringSubmatch(body); len(m) == 2 {
		if first := firstPayloadLine(m[1]); first != "" {
			if one := stripMarkdownSummary(first); one != "" {
				return one
			}
		}
	}

	sourceLabel := ""
	var kept []string
	skippingBlock := false
	for rawLine := range strings.SplitSeq(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			skippingBlock = false
			continue
		}
		if strings.HasPrefix(line, sc.asset.NowPrefix) {
			continue
		}
		if isScaffoldBlockStart(line) {
			skippingBlock = true
			continue
		}
		if m := sc.sourceHeadRe.FindStringSubmatch(line); len(m) == 2 {
			skippingBlock = false
			kind := strings.TrimSpace(m[1])
			if kind != "" && !slices.Contains(sc.asset.IgnoredSourceKinds, kind) {
				sourceLabel = kind
			}
			continue
		}
		if skippingBlock {
			if isSituationLine(line) || strings.HasPrefix(rawLine, "  ") {
				continue
			}
			skippingBlock = false
		}
		if sc.parentheticalHintRe.MatchString(line) {
			continue
		}
		kept = append(kept, cleanEnvelopeLine(line))
	}

	if summary := stripMarkdownSummary(strings.Join(kept, " ")); summary != "" {
		if sourceLabel == "" {
			return summary
		}
		return sourceLabel + " · " + summary
	}
	return sourceLabel
}

func withRunSummaries(views []protocol.TrajectoryRunView, events []protocol.SessionEvent, endMs int64) []protocol.TrajectoryRunView {
	viewOf := make(map[int64]int)
	for i := range views {
		if views[i].Asked != nil {
			viewOf[views[i].Asked.Seq] = i
		}
		for j := range views[i].Steps {
			viewOf[views[i].Steps[j].Seq] = i
		}
	}
	raw := make([][]protocol.SessionEvent, len(views))
	for i := range events {
		e := &events[i]
		key := e.Seq
		if callSeq, ok := eventCall(e); ok {
			key = callSeq
		}
		if idx, exists := viewOf[key]; exists {
			raw[idx] = append(raw[idx], *e)
		}
	}
	last := len(views) - 1
	for i := range views {
		var runEnd int64
		if i == last {
			runEnd = endMs
		}
		views[i].Summary = TrajectorySummaryOf(raw[i], runEnd)
	}
	return views
}

// ProjectTrajectory projects the full trajectory payload (Shown, Runs, Waterfall, Summary, StepDurations, StepMeta, Telemetry).
func ProjectTrajectory(events []protocol.SessionEvent, endMs int64) protocol.SessionTrajectoryProjection {
	shown := ShownEvents(events)
	runs := withRunSummaries(RunsOf(shown), events, endMs)
	waterfall := WaterfallOf(events, endMs)
	summary := TrajectorySummaryOf(events, endMs)
	stepDurations := StepDurationsOf(events, endMs)
	durationMap := make(map[int64]int64, len(stepDurations))
	for _, d := range stepDurations {
		durationMap[d.Seq] = d.DurationMs
	}
	stepMeta := make([]protocol.TrajectoryStepMeta, len(shown))
	for i := range shown {
		s := &shown[i]
		var readablePtr *string
		if readable := ReadableInput(s); readable != "" {
			readablePtr = &readable
		}
		var collapsed *string
		switch s.Type {
		case protocol.SessionEventTypeUserMessage,
			protocol.SessionEventTypeAssistantMessage,
			protocol.SessionEventTypeAssistantThinking,
			protocol.SessionEventTypeRunError:
			collapsed = new(CollapsedStepSummaryRaw(s.Type, s.Text))
		}
		toolName, argSummary, resultSummary := SummarizeToolStep(s)
		var target *protocol.ToolTarget
		if s.Type == protocol.SessionEventTypeToolCall {
			target = ExtractToolTarget(eventAction(s), eventTool(s), eventInput(s), s.Text)
		}
		stepMeta[i] = protocol.TrajectoryStepMeta{
			Seq:              s.Seq,
			DurationMs:       durationMap[s.Seq],
			ReadableInput:    readablePtr,
			CollapsedSummary: collapsed,
			ToolName:         toolName,
			ArgSummary:       argSummary,
			ResultSummary:    resultSummary,
			Target:           target,
		}
	}
	var telemetry protocol.SessionTelemetry
	if t := core.FoldSessionTelemetry(events); t != nil {
		telemetry = *t
	}
	return protocol.SessionTrajectoryProjection{
		Shown:         shown,
		Runs:          runs,
		Waterfall:     waterfall,
		Summary:       summary,
		StepDurations: stepDurations,
		StepMeta:      stepMeta,
		Telemetry:     telemetry,
	}
}
