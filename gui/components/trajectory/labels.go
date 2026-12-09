package trajectory

import (
	"fmt"

	"vibevalley.dev/vibevalley/locales"
)

// Labels. Existing locale catalog keys are reused where one fits; everything else is a plain
// English fallback kept in this single file so a later i18n pass can swap it in one place.

func lblAll() string     { return locales.CommonAll() }
func lblCancel() string  { return locales.CommonCancel() }
func lblClose() string   { return locales.CommonClose() }
func lblSave() string    { return locales.CommonSave() }
func lblCopy() string    { return locales.ChatCopy() }
func lblCopied() string  { return locales.WebBaseRichCopied() }
func lblRunning() string { return locales.ChatRunning() }
func lblRetry() string   { return locales.ChatRetry() }
func lblInput() string   { return locales.ChatInput() }
func lblOutput() string  { return locales.ChatOutput() }

func lblKindError() string   { return "Error" }
func lblKindAsked() string   { return "Asked" }
func lblKindReply() string   { return "Reply" }
func lblKindThought() string { return "Thought" }
func lblKindTool() string    { return "Tool" }
func lblKindStatus() string  { return "Status" }
func lblKindTurn() string    { return "Turn" }

func lblTokensInOut(in, out string) string { return fmt.Sprintf("%s in / %s out", in, out) }
func lblRunsN(n int64) string {
	if n == 1 {
		return "1 run"
	}
	return fmt.Sprintf("%d runs", n)
}
func lblStepsN(n int64) string {
	if n == 1 {
		return "1 step"
	}
	return fmt.Sprintf("%d steps", n)
}
func lblModelTime(took string) string { return "model " + took }
func lblToolTime(took string) string  { return "tools " + took }
func lblCacheHit(pct int) string      { return fmt.Sprintf("%d%% cache hit", pct) }
func lblRunN(n int) string            { return fmt.Sprintf("Run %d", n) }
func lblEarlier() string              { return "Earlier" }
func lblPayload() string              { return "Payload" }
func lblResult() string               { return "Result" }
func lblSummary() string              { return "Summary" }
func lblSubagentRoot() string         { return "Root" }

func lblFilter(f StepFilter) string {
	switch f {
	case StepFilterTools:
		return "Tools"
	case StepFilterThoughts:
		return "Thoughts"
	case StepFilterMessages:
		return "Messages"
	case StepFilterErrors:
		return "Errors"
	}
	return lblAll()
}

func lblScale(s SwimlaneScale) string {
	if s == ScaleWall {
		return "Wall-clock"
	}
	return "Duration"
}

func lblLane(l string) string {
	switch l {
	case "asked":
		return "Input"
	case "model":
		return "Model"
	}
	return "Tools"
}

func lblInspectorTab(t InspectorTab) string {
	switch t {
	case InspectorPayload:
		return lblPayload()
	case InspectorResult:
		return lblResult()
	}
	return lblSummary()
}
