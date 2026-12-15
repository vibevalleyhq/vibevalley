package core

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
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

// UserQuestionOption is one selectable choice in a UserQuestionItem.
type UserQuestionOption struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Description *string `json:"description,omitempty"`
}

// UserQuestionItem is one question within a single- or multi-question UserQuestionPrompt.
type UserQuestionItem struct {
	ID          string               `json:"id"`
	Question    string               `json:"question"`
	Header      *string              `json:"header,omitempty"`
	Options     []UserQuestionOption `json:"options,omitempty"`
	MultiSelect bool                 `json:"multiSelect,omitempty"`
	AllowOther  bool                 `json:"allowOther,omitempty"`
	Secret      bool                 `json:"secret,omitempty"`
}

// UserQuestionPrompt carries one or more interactive questions asked by a runtime under one RequestID.
type UserQuestionPrompt struct {
	RequestID string             `json:"requestId"`
	Questions []UserQuestionItem `json:"questions"`
}

// QuestionItemAnswer carries the user's selected option IDs and/or free-text input for one UserQuestionItem.
type QuestionItemAnswer struct {
	Selected []string `json:"selected,omitempty"`
	Text     string   `json:"text,omitempty"`
}

// UserQuestionAnswer answers or declines a pending UserQuestionPrompt.
type UserQuestionAnswer struct {
	Declined bool                          `json:"declined,omitempty"`
	Reason   string                        `json:"reason,omitempty"`
	Answers  map[string]QuestionItemAnswer `json:"answers,omitempty"`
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
			})
		}
		ev.Options = opts
	}
	return ev
}

// CloneQuestionPrompt returns a deep copy of prompt.
func CloneQuestionPrompt(p UserQuestionPrompt) UserQuestionPrompt {
	out := UserQuestionPrompt{
		RequestID: p.RequestID,
		Questions: make([]UserQuestionItem, len(p.Questions)),
	}
	for i, q := range p.Questions {
		item := q
		if q.Header != nil {
			h := *q.Header
			item.Header = &h
		}
		if len(q.Options) > 0 {
			item.Options = make([]UserQuestionOption, len(q.Options))
			for j, o := range q.Options {
				opt := o
				if o.Description != nil {
					d := *o.Description
					opt.Description = &d
				}
				item.Options[j] = opt
			}
		}
		out.Questions[i] = item
	}
	return out
}

// RedactQuestionAnswer returns a copy of ans with any Secret question's free-text value replaced by "[REDACTED]".
func RedactQuestionAnswer(prompt *UserQuestionPrompt, ans UserQuestionAnswer) UserQuestionAnswer {
	out := UserQuestionAnswer{
		Declined: ans.Declined,
		Reason:   ans.Reason,
	}
	if len(ans.Answers) == 0 {
		return out
	}
	out.Answers = make(map[string]QuestionItemAnswer, len(ans.Answers))
	for k, v := range ans.Answers {
		out.Answers[k] = QuestionItemAnswer{
			Selected: slices.Clone(v.Selected),
			Text:     v.Text,
		}
	}
	if prompt == nil {
		return out
	}
	allSecret := len(prompt.Questions) == 1 && prompt.Questions[0].Secret
	for _, q := range prompt.Questions {
		if !q.Secret {
			continue
		}
		if item, ok := out.Answers[q.ID]; ok && item.Text != "" {
			item.Text = "[REDACTED]"
			out.Answers[q.ID] = item
		}
	}
	if allSecret {
		if item, ok := out.Answers[""]; ok && item.Text != "" {
			item.Text = "[REDACTED]"
			out.Answers[""] = item
		}
	}
	return out
}

// LookupItemAnswer locates the QuestionItemAnswer for q in ans, supporting "" fallback on 1-question prompts.
func (p UserQuestionPrompt) LookupItemAnswer(q UserQuestionItem) func(UserQuestionAnswer) (QuestionItemAnswer, bool) {
	return func(ans UserQuestionAnswer) (QuestionItemAnswer, bool) {
		if len(ans.Answers) == 0 {
			return QuestionItemAnswer{}, false
		}
		if v, ok := ans.Answers[q.ID]; ok {
			return v, true
		}
		if len(p.Questions) == 1 {
			if v, ok := ans.Answers[""]; ok {
				return v, true
			}
		}
		return QuestionItemAnswer{}, false
	}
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
