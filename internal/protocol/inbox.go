package protocol

import (
	"encoding/json"
	"fmt"
)

type InboxKind string

const (
	InboxKindReview        InboxKind = "review"
	InboxKindAsk           InboxKind = "ask"
	InboxKindFix           InboxKind = "fix"
	InboxKindInterrupted   InboxKind = "interrupted"
	InboxKindConflict      InboxKind = "conflict"
	InboxKindQuiet         InboxKind = "quiet"
	InboxKindMention       InboxKind = "mention"
	InboxKindCronAsk       InboxKind = "cron-ask"
	InboxKindBudgetReached InboxKind = "budget_reached"
)

var AllInboxKinds = []InboxKind{
	InboxKindReview,
	InboxKindAsk,
	InboxKindFix,
	InboxKindInterrupted,
	InboxKindConflict,
	InboxKindQuiet,
	InboxKindMention,
	InboxKindCronAsk,
	InboxKindBudgetReached,
}

func ParseInboxKind(s string) (InboxKind, bool) {
	switch InboxKind(s) {
	case InboxKindReview, InboxKindAsk, InboxKindFix, InboxKindInterrupted,
		InboxKindConflict, InboxKindQuiet, InboxKindMention, InboxKindCronAsk, InboxKindBudgetReached:
		return InboxKind(s), true
	default:
		return "", false
	}
}

func (k *InboxKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "InboxKind", ParseInboxKind, k)
}

type InboxFromSession struct {
	Id    SessionId `json:"id"`
	Name  string    `json:"name"`
	Agent string    `json:"agent"`
}

type InboxFromOrchestrator struct{}
type InboxFromRuntime struct{}

type InboxFromKind string

const (
	InboxFromKindSession      InboxFromKind = "session"
	InboxFromKindOrchestrator InboxFromKind = "orchestrator"
	InboxFromKindRuntime      InboxFromKind = "runtime"
)

type InboxFrom struct {
	Kind         InboxFromKind          `json:"kind"`
	Session      *InboxFromSession      `json:"-"`
	Orchestrator *InboxFromOrchestrator `json:"-"`
	Runtime      *InboxFromRuntime      `json:"-"`
}

func NewInboxFromSession(s InboxFromSession) InboxFrom {
	return InboxFrom{Kind: InboxFromKindSession, Session: &s}
}

func NewInboxFromOrchestrator() InboxFrom {
	return InboxFrom{Kind: InboxFromKindOrchestrator, Orchestrator: &InboxFromOrchestrator{}}
}

func NewInboxFromRuntime() InboxFrom {
	return InboxFrom{Kind: InboxFromKindRuntime, Runtime: &InboxFromRuntime{}}
}

func (f InboxFrom) MarshalJSON() ([]byte, error) {
	switch f.Kind {
	case InboxFromKindSession:
		if f.Session == nil {
			return nil, fmt.Errorf("InboxFrom(session): nil payload")
		}
		return json.Marshal(struct {
			Kind InboxFromKind `json:"kind"`
			*InboxFromSession
		}{f.Kind, f.Session})
	case InboxFromKindOrchestrator:
		return json.Marshal(struct {
			Kind InboxFromKind `json:"kind"`
		}{f.Kind})
	case InboxFromKindRuntime:
		return json.Marshal(struct {
			Kind InboxFromKind `json:"kind"`
		}{f.Kind})
	default:
		return nil, fmt.Errorf("InboxFrom: unknown kind %q", f.Kind)
	}
}

func (f *InboxFrom) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind InboxFromKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*f = InboxFrom{Kind: tag.Kind}
	switch tag.Kind {
	case InboxFromKindSession:
		var v InboxFromSession
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		f.Session = &v
	case InboxFromKindOrchestrator:
		f.Orchestrator = &InboxFromOrchestrator{}
	case InboxFromKindRuntime:
		f.Runtime = &InboxFromRuntime{}
	default:
		return fmt.Errorf("InboxFrom: unknown kind %q", tag.Kind)
	}
	return nil
}

type InboxTargetSession struct {
	Id SessionId `json:"id"`
}

type InboxTargetIssue struct {
	Id IssueId `json:"id"`
}

type InboxTargetChat struct {
	Channel string `json:"channel"`
}

type InboxTargetRuntime struct {
	TaskId    string     `json:"taskId"`
	SessionId *SessionId `json:"sessionId,omitempty"`
}

type InboxTargetKind string

const (
	InboxTargetKindSession InboxTargetKind = "session"
	InboxTargetKindIssue   InboxTargetKind = "issue"
	InboxTargetKindChat    InboxTargetKind = "chat"
	InboxTargetKindRuntime InboxTargetKind = "runtime"
)

type InboxTarget struct {
	Kind    InboxTargetKind     `json:"kind"`
	Session *InboxTargetSession `json:"-"`
	Issue   *InboxTargetIssue   `json:"-"`
	Chat    *InboxTargetChat    `json:"-"`
	Runtime *InboxTargetRuntime `json:"-"`
}

func NewInboxTargetSession(id SessionId) InboxTarget {
	return InboxTarget{Kind: InboxTargetKindSession, Session: &InboxTargetSession{Id: id}}
}

func NewInboxTargetIssue(id IssueId) InboxTarget {
	return InboxTarget{Kind: InboxTargetKindIssue, Issue: &InboxTargetIssue{Id: id}}
}

func NewInboxTargetChat(channel string) InboxTarget {
	return InboxTarget{Kind: InboxTargetKindChat, Chat: &InboxTargetChat{Channel: channel}}
}

func NewInboxTargetRuntime(taskId string, sessionId *SessionId) InboxTarget {
	return InboxTarget{Kind: InboxTargetKindRuntime, Runtime: &InboxTargetRuntime{TaskId: taskId, SessionId: sessionId}}
}

func (t InboxTarget) MarshalJSON() ([]byte, error) {
	switch t.Kind {
	case InboxTargetKindSession:
		return json.Marshal(struct {
			Kind InboxTargetKind `json:"kind"`
			*InboxTargetSession
		}{t.Kind, t.Session})
	case InboxTargetKindIssue:
		return json.Marshal(struct {
			Kind InboxTargetKind `json:"kind"`
			*InboxTargetIssue
		}{t.Kind, t.Issue})
	case InboxTargetKindChat:
		return json.Marshal(struct {
			Kind InboxTargetKind `json:"kind"`
			*InboxTargetChat
		}{t.Kind, t.Chat})
	case InboxTargetKindRuntime:
		return json.Marshal(struct {
			Kind InboxTargetKind `json:"kind"`
			*InboxTargetRuntime
		}{t.Kind, t.Runtime})
	default:
		return nil, fmt.Errorf("InboxTarget: unknown kind %q", t.Kind)
	}
}

func (t *InboxTarget) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind InboxTargetKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*t = InboxTarget{Kind: tag.Kind}
	switch tag.Kind {
	case InboxTargetKindSession:
		var v InboxTargetSession
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		t.Session = &v
	case InboxTargetKindIssue:
		var v InboxTargetIssue
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		t.Issue = &v
	case InboxTargetKindChat:
		var v InboxTargetChat
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		t.Chat = &v
	case InboxTargetKindRuntime:
		var v InboxTargetRuntime
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		t.Runtime = &v
	default:
		return fmt.Errorf("InboxTarget: unknown kind %q", tag.Kind)
	}
	return nil
}

type InboxWords struct {
	Label string `json:"label"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Tray  string `json:"tray"`
}

type InboxItem struct {
	Id     string      `json:"id"`
	Kind   InboxKind   `json:"kind"`
	From   InboxFrom   `json:"from"`
	Who    string      `json:"who"`
	Text   string      `json:"text"`
	At     int64       `json:"at"`
	Target InboxTarget `json:"target"`
	Words  InboxWords  `json:"words"`
}

type FactRuntimeInboxChanged struct {
	At    int64       `json:"at"`
	Items []InboxItem `json:"items"`
}

func (f FactRuntimeInboxChanged) MarshalJSON() ([]byte, error) {
	type alias FactRuntimeInboxChanged
	cp := alias(f)
	cp.Items = NonNilSlice(cp.Items)
	return json.Marshal(cp)
}
