package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

const summarizeSystem = `You summarize an agent conversation for lossless continuation.
Produce a concise, factual Markdown summary with exactly these sections:
## Goal
## Decisions
## Progress
## Remaining
## User Constraints
Keep file paths, symbol names, command outcomes, and unresolved items exact. Do not invent facts.`

const (
	defaultSummarizerContextTokens = 128_000
	maxSingleEntryChars            = 8_000
	minSummarizerCharBudget        = 16_000
)

// Summarizer produces a Markdown continuation summary for a compacted slice of entries.
type intSummarizer interface {
	Summarize(ctx context.Context, level Level, entries []durable.Entry, fileOps *intFileOps) (string, error)
}

// LlmSummarizer summarizes compacted entries using a ModelClient, with automatic budget halving
// and deterministic fallback on ContextOverflow.
type llmSummarizer struct {
	Client ai.ModelClient
	Model  string
}

func summarizerCharBudget(model string) int {
	window := defaultSummarizerContextTokens
	if spec, ok := ai.FindModel(model); ok && spec.ContextWindow > 0 {
		window = spec.ContextWindow
	}
	budget := max((window*3)/2, minSummarizerCharBudget)
	return budget
}

func formatBoundedEntry(entry durable.Entry, maxChars int) string {
	raw := fmt.Sprintf("[#%d] %s: %s\n", entry.Seq, entry.Kind, string(entry.Payload))
	runes := []rune(raw)
	if len(runes) <= maxChars {
		return raw
	}
	keep := max(maxChars-32, 0)
	return string(runes[:keep]) + "...[truncated]\n"
}

func buildBoundedTranscript(level Level, entries []durable.Entry, charBudget int) string {
	header := fmt.Sprintf("Compaction level: %s\n\n", level.Name())
	remaining := max(charBudget-len([]rune(header)), 0)
	var keptTail []string
	omitted := 0
	for _, entrie := range slices.Backward(entries) {
		capChars := maxSingleEntryChars
		remFloor := max(remaining, 256)
		if remFloor < capChars {
			capChars = remFloor
		}
		line := formatBoundedEntry(entrie, capChars)
		lineLen := len([]rune(line))
		if lineLen <= remaining {
			remaining -= lineLen
			keptTail = append(keptTail, line)
		} else {
			omitted++
		}
	}
	var b strings.Builder
	b.WriteString(header)
	if omitted > 0 {
		fmt.Fprintf(&b, "[... %d earlier entries omitted to stay within context budget ...]\n\n", omitted)
	}
	for _, k := range slices.Backward(keptTail) {
		b.WriteString(k)
	}
	return b.String()
}

func fallbackSummary(level Level, entries []durable.Entry, fileOps *intFileOps) string {
	var first, last int64
	if len(entries) > 0 {
		first = entries[0].Seq
		last = entries[len(entries)-1].Seq
	}
	summary := fmt.Sprintf(
		"Conversation compacted (%s, %d entries, seq %d..%d) after context overflow.",
		level.Name(), len(entries), first, last,
	)
	if opsBlock := renderFileOps(fileOps); opsBlock != "" {
		summary += "\n\n" + opsBlock
	}
	return summary
}

// Summarize calls the backing LLM to summarize entries, retrying once with half the budget
// on ContextOverflow before falling back to a deterministic structural summary.
func (s *llmSummarizer) Summarize(ctx context.Context, level Level, entries []durable.Entry, fileOps *intFileOps) (string, error) {
	budget := summarizerCharBudget(s.Model)
	var lastErr error
	for attempt := range 2 {
		transcript := buildBoundedTranscript(level, entries, budget)
		req := &ai.ChatRequest{
			Model: s.Model,
			Messages: []ai.Message{
				ai.SystemMessage(summarizeSystem),
				ai.UserMessage(transcript),
			},
		}
		resp, err := s.Client.Complete(ctx, req, func(ai.Delta) {})
		if err == nil {
			summary := strings.TrimSpace(resp.Message.ContentText())
			if opsBlock := renderFileOps(fileOps); opsBlock != "" {
				if summary != "" {
					summary += "\n\n"
				}
				summary += opsBlock
			}
			return summary, nil
		}
		if ai.IsKind(err, ai.ErrContextOverflow) {
			if attempt == 0 {
				budget = max(budget/2, minSummarizerCharBudget)
				continue
			}
			return fallbackSummary(level, entries, fileOps), nil
		}
		lastErr = err
		break
	}
	msg := "unknown error"
	if lastErr != nil {
		msg = lastErr.Error()
	}
	return "", durable.NewError(durable.ErrInvalid, "compaction summarization failed: "+msg)
}

// DeterministicSummarizer is an offline summarizer for tests without a ModelClient.
type deterministicSummarizer struct{}

// Summarize formats entries deterministically with appended file_ops metadata.
func (deterministicSummarizer) Summarize(_ context.Context, level Level, entries []durable.Entry, fileOps *intFileOps) (string, error) {
	var first, last int64
	if len(entries) > 0 {
		first = entries[0].Seq
		last = entries[len(entries)-1].Seq
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[compaction:%s seq=%d..%d]", level.Name(), first, last)
	for _, e := range entries {
		payloadStr := string(e.Payload)
		if payloadStr == "" {
			payloadStr = "null"
		}
		var compacted json.RawMessage
		if json.Unmarshal(e.Payload, &compacted) == nil {
			payloadStr = string(compacted)
		}
		fmt.Fprintf(&b, "\n%d:%s=%s", e.Seq, e.Kind, payloadStr)
	}
	if opsBlock := renderFileOps(fileOps); opsBlock != "" {
		b.WriteString("\n\n")
		b.WriteString(opsBlock)
	}
	return b.String(), nil
}
