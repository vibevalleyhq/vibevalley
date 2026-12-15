package core

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// NativePermissionsPolicy leaves a runtime's own permission and sandbox configuration in charge
// instead of injecting OAR's default YOLO bypass flags.
type NativePermissionsPolicy string

const (
	NativePermissionsInherit NativePermissionsPolicy = "inherit"
)

// UserQuestionsPolicy opts a session into host-answered interactive questions (`userQuestions: "host"`).
// When empty, questions are declined immediately so unattended sessions and Crew subagents never hang.
type UserQuestionsPolicy string

const (
	UserQuestionsHost UserQuestionsPolicy = "host"
)

type (
	UserQuestionOption = sessionmodel.QuestionOption
	UserQuestionItem   = sessionmodel.QuestionItem
	UserQuestionPrompt = sessionmodel.QuestionPrompt
	QuestionItemAnswer = sessionmodel.QuestionItemAnswer
	UserQuestionAnswer = sessionmodel.QuestionAnswer
)

// CloneQuestionPrompt returns a deep copy of prompt.
func CloneQuestionPrompt(p UserQuestionPrompt) UserQuestionPrompt {
	return sessionmodel.CloneQuestionPrompt(p)
}

// RedactQuestionAnswer returns a copy of ans with any Secret question's free-text value replaced by "[REDACTED]".
func RedactQuestionAnswer(prompt *UserQuestionPrompt, ans UserQuestionAnswer) UserQuestionAnswer {
	return sessionmodel.RedactQuestionAnswer(prompt, ans)
}

// AnswerQuestion forwards an answer for a pending UserQuestionPrompt on sess.
func AnswerQuestion(ctx context.Context, sess Session, requestID string, answer UserQuestionAnswer) error {
	if sess == nil {
		return Rejected(RejectionDisposed, "session is nil")
	}
	return sess.AnswerQuestion(ctx, requestID, answer)
}

// NewQuestionRequestedEvent builds an EventInteractionRequested carrying both the full multi-question
// UserQuestionPrompt and first-question convenience fields for single-question consumers.
func NewQuestionRequestedEvent(prompt UserQuestionPrompt) EventKind {
	cp := CloneQuestionPrompt(prompt)
	ev := EventKind{
		Type:           EventInteractionRequested,
		RequestID:      cp.RequestID,
		QuestionPrompt: &cp,
	}
	if len(cp.Questions) > 0 {
		q0 := cp.Questions[0]
		ev.QuestionText = q0.Question
		ev.Header = q0.Header
		ev.MultiSelect = q0.MultiSelect
		ev.AllowCustom = q0.AllowOther || len(q0.Options) == 0
		opts := make([]InteractionOption, 0, len(q0.Options))
		for _, o := range q0.Options {
			opts = append(opts, InteractionOption{
				ID:          o.ID,
				Label:       o.Label,
				Description: o.Description,
				Warning:     o.Warning,
			})
		}
		ev.Options = opts
	}
	return ev
}

// FormatQuestionItemValues validates selected option IDs against q.Options and returns resolved option labels + custom text.
func FormatQuestionItemValues(q UserQuestionItem, ans QuestionItemAnswer) ([]string, error) {
	var vals []string
	for _, sel := range ans.Selected {
		if len(q.Options) == 0 {
			vals = append(vals, sel)
			continue
		}
		idx := slices.IndexFunc(q.Options, func(o UserQuestionOption) bool {
			return o.ID == sel || o.Label == sel
		})
		if idx < 0 {
			return nil, Rejected(RejectionUnsupported, fmt.Sprintf("question %q has no option %q", q.ID, sel))
		}
		vals = append(vals, q.Options[idx].Label)
	}
	if ans.Text != "" {
		if len(q.Options) > 0 && !q.AllowOther {
			return nil, Rejected(RejectionUnsupported, fmt.Sprintf("question %q does not accept custom free-text replies", q.ID))
		}
		vals = append(vals, ans.Text)
	}
	return vals, nil
}

// FormatQuestionItemText formats one QuestionItemAnswer into a single string (comma-joining multi-select choices).
func FormatQuestionItemText(q UserQuestionItem, ans QuestionItemAnswer) (string, error) {
	vals, err := FormatQuestionItemValues(q, ans)
	if err != nil {
		return "", err
	}
	return strings.Join(vals, ", "), nil
}

// InteractionDecisionToQuestionAnswer converts a single-question InteractionDecision into a UserQuestionAnswer.
func InteractionDecisionToQuestionAnswer(dec InteractionDecision) UserQuestionAnswer {
	switch dec.Kind {
	case InteractionSelect:
		return UserQuestionAnswer{
			Answers: map[string]QuestionItemAnswer{"": {Selected: []string{dec.OptionID}}},
		}
	case InteractionSelectMany:
		return UserQuestionAnswer{
			Answers: map[string]QuestionItemAnswer{"": {Selected: slices.Clone(dec.OptionIDs)}},
		}
	case InteractionCustom:
		return UserQuestionAnswer{
			Answers: map[string]QuestionItemAnswer{"": {Text: dec.Text}},
		}
	default:
		return UserQuestionAnswer{Declined: true}
	}
}

// QuestionAnswerToInteractionDecision projects a UserQuestionAnswer into a single-question InteractionDecision.
func QuestionAnswerToInteractionDecision(prompt *UserQuestionPrompt, ans UserQuestionAnswer) InteractionDecision {
	if ans.Declined || len(ans.Answers) == 0 {
		return InteractionDecision{Kind: InteractionCancel}
	}
	var item QuestionItemAnswer
	found := false
	if prompt != nil && len(prompt.Questions) > 0 {
		if v, ok := ans.Answers[prompt.Questions[0].ID]; ok {
			item, found = v, true
		}
	}
	if !found {
		for _, k := range slices.Sorted(maps.Keys(ans.Answers)) {
			item = ans.Answers[k]
			break
		}
	}
	switch {
	case len(item.Selected) > 1:
		return InteractionDecision{Kind: InteractionSelectMany, OptionIDs: slices.Clone(item.Selected)}
	case len(item.Selected) == 1 && item.Text == "":
		return InteractionDecision{Kind: InteractionSelect, OptionID: item.Selected[0]}
	case item.Text != "":
		return InteractionDecision{Kind: InteractionCustom, Text: item.Text}
	default:
		return InteractionDecision{Kind: InteractionCancel}
	}
}

// RemoteDispatchMeta carries structured metadata for remote machine dispatch.
type RemoteDispatchMeta struct {
	SessionID       *string
	RepoRef         *string
	Branch          *string
	BaseRef         *string
	McpSessionToken *string
}

func (m RemoteDispatchMeta) String() string {
	tok := "<nil>"
	if m.McpSessionToken != nil {
		tok = "[REDACTED]"
	}
	return fmt.Sprintf("RemoteDispatchMeta{SessionID:%v RepoRef:%v Branch:%v BaseRef:%v McpSessionToken:%s}",
		m.SessionID, m.RepoRef, m.Branch, m.BaseRef, tok)
}

func (m RemoteDispatchMeta) LogValue() slog.Value {
	tok := ""
	if m.McpSessionToken != nil {
		tok = "[REDACTED]"
	}
	return slog.GroupValue(
		slog.String("session_id", derefStr(m.SessionID)),
		slog.String("repo_ref", derefStr(m.RepoRef)),
		slog.String("branch", derefStr(m.Branch)),
		slog.String("base_ref", derefStr(m.BaseRef)),
		slog.String("mcp_session_token", tok),
	)
}
