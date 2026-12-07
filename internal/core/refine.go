package core

import (
	"bytes"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// Draft is a refinement draft as the drafting session writes it.
type Draft struct {
	Title      string
	Why        string
	Todo       []string
	Acceptance []string
	NotDoing   []string
	Files      []string
}

type refineLines []string

func (l *refineLines) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = []string{}
		return nil
	}
	var one string
	if err := json.Unmarshal(trimmed, &one); err == nil {
		*l = []string{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(trimmed, &many); err != nil {
		return err
	}
	if many == nil {
		many = []string{}
	}
	*l = many
	return nil
}

type refineBlock struct {
	Title         *string     `json:"title"`
	Why           *string     `json:"why"`
	Todo          refineLines `json:"todo"`
	Acceptance    refineLines `json:"acceptance"`
	NotDoing      refineLines `json:"notDoing"`
	NotDoingSnake refineLines `json:"not_doing"`
	Files         refineLines `json:"files"`
}

// Kept returns non-empty lines, trimmed.
func Kept(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if s := strings.TrimSpace(l); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// OpenQuestions returns questions with non-empty text.
func OpenQuestions(questions []protocol.Question) []protocol.Question {
	out := make([]protocol.Question, 0, len(questions))
	for _, q := range questions {
		if strings.TrimSpace(q.Question) != "" {
			out = append(out, q)
		}
	}
	return out
}

// RefinementParseErrorKind discriminates refinement draft parsing failures.
type RefinementParseErrorKind int

const (
	RefinementParseErrMissingBlock RefinementParseErrorKind = iota
	RefinementParseErrUnreadable
	RefinementParseErrMissingTitle
)

// RefinementParseError is the typed failure returned when no valid refinement draft block can be parsed.
type RefinementParseError struct {
	Kind   RefinementParseErrorKind
	Reason string
}

func (e *RefinementParseError) Error() string {
	switch e.Kind {
	case RefinementParseErrMissingBlock:
		return "no ```json block with the draft"
	case RefinementParseErrUnreadable:
		return "the draft block cannot be read: " + e.Reason
	case RefinementParseErrMissingTitle:
		return "the draft has no title"
	default:
		return "invalid refinement draft"
	}
}

// ParseRefinement returns the last fenced JSON block that reads as a draft with a title;
// the error says why none did.
func ParseRefinement(text string) (Draft, *RefinementParseError) {
	b, prob := lastJSONBlock(text, func(b *refineBlock) (string, bool) {
		title := ""
		if b.Title != nil {
			title = *b.Title
		}
		if Clip(title, 80) == "" {
			return "the draft has no title", true
		}
		return "", false
	})
	if prob != nil {
		switch prob.kind {
		case blockProblemNone:
			return Draft{}, &RefinementParseError{Kind: RefinementParseErrMissingBlock}
		case blockProblemUnreadable:
			return Draft{}, &RefinementParseError{Kind: RefinementParseErrUnreadable, Reason: prob.reason}
		case blockProblemRefused:
			return Draft{}, &RefinementParseError{Kind: RefinementParseErrMissingTitle}
		}
	}
	title := ""
	if b.Title != nil {
		title = *b.Title
	}
	why := ""
	if b.Why != nil {
		why = *b.Why
	}
	notDoing := []string(b.NotDoing)
	if len(notDoing) == 0 && len(b.NotDoingSnake) > 0 {
		notDoing = []string(b.NotDoingSnake)
	}
	return Draft{
		Title:      Clip(title, 80),
		Why:        why,
		Todo:       protocol.NonNilSlice([]string(b.Todo)),
		Acceptance: protocol.NonNilSlice([]string(b.Acceptance)),
		NotDoing:   protocol.NonNilSlice(notDoing),
		Files:      protocol.NonNilSlice([]string(b.Files)),
	}, nil
}

// RefinementDescription formats the issue's description written from a draft.
func RefinementDescription(d Draft) string {
	var parts []string
	if why := strings.TrimSpace(d.Why); why != "" {
		parts = append(parts, "Why\n"+why)
	}
	sections := []struct {
		head  string
		lines []string
	}{
		{"To do", Kept(d.Todo)},
		{"Not doing", Kept(d.NotDoing)},
		{"Files", Kept(d.Files)},
	}
	for _, sec := range sections {
		if len(sec.lines) > 0 {
			parts = append(parts, sec.head+"\n- "+strings.Join(sec.lines, "\n- "))
		}
	}
	return strings.Join(parts, "\n\n")
}

// RefinementBrief builds the drafting session's prompt.
func RefinementBrief(
	title string,
	description string,
	standards []string,
	questions []protocol.Question,
	word string,
	repo *string,
	discussion string,
) string {
	r := ""
	if repo != nil {
		r = *repo
	}
	return refinementBrief(title, description, standards, questions, word, r, discussion)
}
