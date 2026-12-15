package oar

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// SideQuestionOptions configures a discarded forked one-shot inquiry on a saved session.
type SideQuestionOptions struct {
	SessionID string
	Question  string
	Cwd       string
	Model     *string
	Effort    *string
}

// AskSideQuestion forks a saved session ephemerally in read-only Plan mode, asks one question,
// disposes the fork immediately, and returns the answer without mutating the original conversation.
func AskSideQuestion(ctx context.Context, rt core.Runtime, opts SideQuestionOptions) (core.TurnResult, error) {
	if rt == nil {
		return core.TurnResult{}, core.UnknownRuntimeError("")
	}
	sid := strings.TrimSpace(opts.SessionID)
	if sid == "" {
		return core.TurnResult{}, core.UnsupportedError("session_id", "side question requires a non-empty saved session id")
	}
	q := strings.TrimSpace(opts.Question)
	if q == "" {
		return core.TurnResult{}, core.Rejected(core.RejectionUnsupported, "side question cannot be empty")
	}
	sessOpts := core.SessionOptions{
		Cwd:            opts.Cwd,
		Model:          opts.Model,
		Effort:         opts.Effort,
		Fork:           &core.SessionFork{SessionID: sid},
		Ephemeral:      true,
		PermissionMode: core.PermissionPlan,
	}
	sess, err := rt.Open(ctx, sessOpts)
	if err != nil {
		return core.TurnResult{}, err
	}
	defer sess.Dispose(context.Background())

	origin := core.InputOrigin{Kind: core.OriginSystem, Source: "side_question"}
	return core.PromptAndWait(ctx, sess, []core.ContentBlock{core.TextBlock(q)}, core.TurnOptions{Origin: &origin})
}
