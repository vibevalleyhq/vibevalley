package core

import "vibevalley.dev/vibevalley/internal/protocol"

// MergeSessionTelemetryUsage folds token usage and context window metrics from a single EventTokens record.
func MergeSessionTelemetryUsage(dst *protocol.SessionTelemetry, tok protocol.EventTokens) {
	input := max(tok.Input, 0)
	cacheRead := max(tok.CacheRead, 0)
	output := max(tok.Output, 0)
	dst.InputTokens += input
	dst.CacheReadTokens += cacheRead
	dst.OutputTokens += output
	if tok.CacheWrite != nil && *tok.CacheWrite > 0 {
		var cur int64
		if dst.CacheWriteTokens != nil {
			cur = *dst.CacheWriteTokens
		}
		v := cur + *tok.CacheWrite
		dst.CacheWriteTokens = &v
	}
	if tok.Reasoning != nil && *tok.Reasoning > 0 {
		var cur int64
		if dst.ReasoningTokens != nil {
			cur = *dst.ReasoningTokens
		}
		v := cur + *tok.Reasoning
		dst.ReasoningTokens = &v
	}
	if tok.ContextUsed != nil && *tok.ContextUsed > 0 {
		v := *tok.ContextUsed
		dst.ContextUsed = &v
	} else {
		fallback := max(input, cacheRead)
		if fallback > 0 {
			dst.ContextUsed = &fallback
		}
	}
	if tok.ContextWindow != nil && *tok.ContextWindow > 0 {
		v := *tok.ContextWindow
		dst.ContextWindow = &v
	}
}

// ApplySessionTelemetry applies one trajectory SessionEvent onto a SessionTelemetry accumulator.
func ApplySessionTelemetry(dst *protocol.SessionTelemetry, event protocol.SessionEvent) bool {
	touched := false
	switch event.Type {
	case protocol.SessionEventTypeLlmRetry:
		dst.LlmRetries++
		touched = true
	case protocol.SessionEventTypeRunError:
		dst.RunErrors++
		touched = true
	}
	if event.Tokens != nil {
		MergeSessionTelemetryUsage(dst, *event.Tokens)
		touched = true
	}
	return touched
}

// FoldSessionTelemetry aggregates token usage, context saturation, retries, and errors across ordered events.
func FoldSessionTelemetry(events []protocol.SessionEvent) *protocol.SessionTelemetry {
	var dst protocol.SessionTelemetry
	anyTouched := false
	for _, ev := range events {
		if ApplySessionTelemetry(&dst, ev) {
			anyTouched = true
		}
	}
	if !anyTouched {
		return nil
	}
	return &dst
}

// SettledSessionTelemetry returns a session's folded telemetry raised to what its phase already indicates.
func SettledSessionTelemetry(session protocol.Session) *protocol.SessionTelemetry {
	var retryFloor int64
	if session.Phase.Tag == protocol.PhaseKindWorking && session.Phase.Working != nil && session.Phase.Working.Retry != nil {
		retryFloor = max(session.Phase.Working.Retry.Attempt, 1)
	}
	failed := session.Phase.Tag == protocol.PhaseKindFailed ||
		(session.LastRun != nil && session.LastRun.Outcome == protocol.OutcomeFailed)
	var errorFloor int64
	if failed {
		errorFloor = 1
	}
	if retryFloor == 0 && errorFloor == 0 {
		if session.Telemetry == nil {
			return nil
		}
		cp := *session.Telemetry
		return &cp
	}
	var tel protocol.SessionTelemetry
	if session.Telemetry != nil {
		tel = *session.Telemetry
	}
	if retryFloor > tel.LlmRetries {
		tel.LlmRetries = retryFloor
	}
	if errorFloor > tel.RunErrors {
		tel.RunErrors = errorFloor
	}
	return &tel
}
