package core

import (
	"slices"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func issueMovesEqual(a, b []protocol.IssueMoveOption) bool {
	return slices.Equal(a, b)
}

func issueStageEqual(a, b protocol.IssueStage) bool {
	if a.State != b.State || !ptrEqual(a.Since, b.Since) {
		return false
	}
	if (a.Stuck == nil) != (b.Stuck == nil) || (a.Stuck != nil && *a.Stuck != *b.Stuck) {
		return false
	}
	if (a.Lead == nil) != (b.Lead == nil) || (a.Lead != nil && *a.Lead != *b.Lead) {
		return false
	}
	if (a.Prompt == nil) != (b.Prompt == nil) || (a.Prompt != nil && *a.Prompt != *b.Prompt) {
		return false
	}
	if len(a.Acts) != len(b.Acts) {
		return false
	}
	for i := range a.Acts {
		aa, ba := a.Acts[i], b.Acts[i]
		if aa.Does != ba.Does || aa.Act != ba.Act {
			return false
		}
		if (aa.Status == nil) != (ba.Status == nil) || (aa.Status != nil && *aa.Status != *ba.Status) {
			return false
		}
		if (aa.Words == nil) != (ba.Words == nil) || (aa.Words != nil && *aa.Words != *ba.Words) {
			return false
		}
	}
	return true
}
