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
	return ParseWireEnum(s, AllInboxKinds)
}

func (k *InboxKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "InboxKind", ParseInboxKind, k)
}

type InboxFromSession struct {
	Id    SessionId `json:"id"`
	Name  string    `json:"name"`
	Agent string    `json:"agent"`
}

type InboxFromUser struct {
	Id   string `json:"id"`
	Name string `json:"name"`
}

type InboxFromBot struct {
	Id   string `json:"id"`
	Name string `json:"name"`
}

type InboxFromRuntime struct{}

type InboxFromKind string

const (
	InboxFromKindSession InboxFromKind = "session"
	InboxFromKindUser    InboxFromKind = "user"
	InboxFromKindBot     InboxFromKind = "bot"
	InboxFromKindRuntime InboxFromKind = "runtime"
)

type InboxFrom struct {
	Kind    InboxFromKind     `json:"kind"`
	Session *InboxFromSession `json:"-"`
	User    *InboxFromUser    `json:"-"`
	Bot     *InboxFromBot     `json:"-"`
	Runtime *InboxFromRuntime `json:"-"`
}

func NewInboxFromSession(s InboxFromSession) InboxFrom {
	return InboxFrom{Kind: InboxFromKindSession, Session: &s}
}

func NewInboxFromUser(u InboxFromUser) InboxFrom {
	return InboxFrom{Kind: InboxFromKindUser, User: &u}
}

func NewInboxFromBot(b InboxFromBot) InboxFrom {
	return InboxFrom{Kind: InboxFromKindBot, Bot: &b}
}

func (f InboxFrom) MarshalJSON() ([]byte, error) {
	switch f.Kind {
	case InboxFromKindSession:
		return MarshalTagged("InboxFrom", "kind", f.Kind, f.Session)
	case InboxFromKindUser:
		return MarshalTagged("InboxFrom", "kind", f.Kind, f.User)
	case InboxFromKindBot:
		return MarshalTagged("InboxFrom", "kind", f.Kind, f.Bot)
	case InboxFromKindRuntime:
		return MarshalTagOnly("kind", f.Kind)
	default:
		return nil, fmt.Errorf("InboxFrom: unknown kind %q", f.Kind)
	}
}

func (f *InboxFrom) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalKindTag[InboxFromKind](data)
	if err != nil {
		return err
	}
	*f = InboxFrom{Kind: t}
	switch t {
	case InboxFromKindSession:
		return UnmarshalTagged(data, &f.Session)
	case InboxFromKindUser:
		return UnmarshalTagged(data, &f.User)
	case InboxFromKindBot:
		return UnmarshalTagged(data, &f.Bot)
	case InboxFromKindRuntime:
		f.Runtime = &InboxFromRuntime{}
	default:
		return fmt.Errorf("InboxFrom: unknown kind %q", t)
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

func (t InboxTarget) MarshalJSON() ([]byte, error) {
	switch t.Kind {
	case InboxTargetKindSession:
		return MarshalTaggedOpt("kind", t.Kind, t.Session)
	case InboxTargetKindIssue:
		return MarshalTaggedOpt("kind", t.Kind, t.Issue)
	case InboxTargetKindChat:
		return MarshalTaggedOpt("kind", t.Kind, t.Chat)
	case InboxTargetKindRuntime:
		return MarshalTaggedOpt("kind", t.Kind, t.Runtime)
	default:
		return nil, fmt.Errorf("InboxTarget: unknown kind %q", t.Kind)
	}
}

func (t *InboxTarget) UnmarshalJSON(data []byte) error {
	k, err := UnmarshalKindTag[InboxTargetKind](data)
	if err != nil {
		return err
	}
	*t = InboxTarget{Kind: k}
	switch k {
	case InboxTargetKindSession:
		return UnmarshalTagged(data, &t.Session)
	case InboxTargetKindIssue:
		return UnmarshalTagged(data, &t.Issue)
	case InboxTargetKindChat:
		return UnmarshalTagged(data, &t.Chat)
	case InboxTargetKindRuntime:
		return UnmarshalTagged(data, &t.Runtime)
	default:
		return fmt.Errorf("InboxTarget: unknown kind %q", k)
	}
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
