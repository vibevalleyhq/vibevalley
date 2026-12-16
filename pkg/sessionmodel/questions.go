// Package sessionmodel defines zero-IO, cross-layer value contracts shared by
// pkg/oar, internal/protocol, internal/server/runtimebridge, and gui/components/chat
// without mirror-DTO copy loops.
package sessionmodel

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// QuestionOption is one selectable choice in a QuestionItem.
type QuestionOption struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Description *string `json:"description,omitempty"`
	Warning     *string `json:"warning,omitempty"`
}

// DescriptionText returns Description or "" when nil.
func (o QuestionOption) DescriptionText() string {
	if o.Description == nil {
		return ""
	}
	return *o.Description
}

// WarningText returns Warning or "" when nil.
func (o QuestionOption) WarningText() string {
	if o.Warning == nil {
		return ""
	}
	return *o.Warning
}

// QuestionItem describes one question in a single- or multi-question interactive prompt.
type QuestionItem struct {
	ID          string           `json:"id"`
	Question    string           `json:"question"`
	Header      *string          `json:"header,omitempty"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multiSelect"`
	AllowOther  bool             `json:"allowOther,omitempty"`
	Secret      bool             `json:"secret,omitempty"`
}

// HeaderText returns Header or "" when nil.
func (q QuestionItem) HeaderText() string {
	if q.Header == nil {
		return ""
	}
	return *q.Header
}

// MarshalJSON guarantees Options encodes as `[]` rather than `null` on the wire.
func (q QuestionItem) MarshalJSON() ([]byte, error) {
	type alias QuestionItem
	cp := alias(q)
	if cp.Options == nil {
		cp.Options = []QuestionOption{}
	}
	return json.Marshal(cp)
}

// QuestionPrompt carries one or more interactive questions asked under a single RequestID.
type QuestionPrompt struct {
	RequestID string         `json:"requestId"`
	Questions []QuestionItem `json:"questions"`
}

// CloneQuestionPrompt returns a deep copy of p.
func CloneQuestionPrompt(p QuestionPrompt) QuestionPrompt {
	out := QuestionPrompt{
		RequestID: p.RequestID,
		Questions: make([]QuestionItem, len(p.Questions)),
	}
	for i, q := range p.Questions {
		item := q
		if q.Header != nil {
			h := *q.Header
			item.Header = &h
		}
		if len(q.Options) > 0 {
			item.Options = make([]QuestionOption, len(q.Options))
			for j, o := range q.Options {
				opt := o
				if o.Description != nil {
					d := *o.Description
					opt.Description = &d
				}
				if o.Warning != nil {
					w := *o.Warning
					opt.Warning = &w
				}
				item.Options[j] = opt
			}
		}
		out.Questions[i] = item
	}
	return out
}

// QuestionItemAnswer holds the selected option IDs and/or free-text reply for one QuestionItem.
type QuestionItemAnswer struct {
	Selected []string `json:"selected,omitempty"`
	Text     string   `json:"text,omitempty"`
}

// IsEmpty reports whether neither options nor non-whitespace custom text were supplied.
func (a QuestionItemAnswer) IsEmpty() bool {
	return len(a.Selected) == 0 && strings.TrimSpace(a.Text) == ""
}

// QuestionAnswer answers or declines a pending QuestionPrompt.
type QuestionAnswer struct {
	Declined bool                          `json:"declined,omitempty"`
	Reason   string                        `json:"reason,omitempty"`
	Answers  map[string]QuestionItemAnswer `json:"answers,omitempty"`
}

// LookupItemAnswer locates the QuestionItemAnswer for q in ans, supporting "" fallback on 1-question prompts.
func (p QuestionPrompt) LookupItemAnswer(q QuestionItem) func(QuestionAnswer) (QuestionItemAnswer, bool) {
	return func(ans QuestionAnswer) (QuestionItemAnswer, bool) {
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

// RedactQuestionAnswer returns a copy of ans with any Secret question's free-text value replaced by "[REDACTED]".
func RedactQuestionAnswer(prompt *QuestionPrompt, ans QuestionAnswer) QuestionAnswer {
	out := QuestionAnswer{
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

// CleanQuestionAnswers trims custom text, clones selected option slices, and drops empty entries.
func CleanQuestionAnswers(in map[string]QuestionItemAnswer) map[string]QuestionItemAnswer {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]QuestionItemAnswer, len(in))
	for k, v := range maps.All(in) {
		trimmed := strings.TrimSpace(v.Text)
		if len(v.Selected) == 0 && trimmed == "" {
			continue
		}
		out[k] = QuestionItemAnswer{
			Selected: slices.Clone(v.Selected),
			Text:     trimmed,
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
