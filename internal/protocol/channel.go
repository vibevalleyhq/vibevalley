package protocol

import (
	"encoding/json"
	"fmt"
)

type MessageKind string

const (
	MessageKindChat     MessageKind = "chat"
	MessageKindDispatch MessageKind = "dispatch"
	MessageKindReport   MessageKind = "report"
	MessageKindNotice   MessageKind = "notice"
)

var AllMessageKinds = []MessageKind{
	MessageKindChat,
	MessageKindDispatch,
	MessageKindReport,
	MessageKindNotice,
}

func ParseMessageKind(s string) (MessageKind, bool) {
	switch MessageKind(s) {
	case MessageKindChat, MessageKindDispatch, MessageKindReport, MessageKindNotice:
		return MessageKind(s), true
	default:
		return "", false
	}
}

func (k *MessageKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MessageKind", ParseMessageKind, k)
}

type Notify string

const (
	NotifyAll      Notify = "all"
	NotifyMentions Notify = "mentions"
	NotifyNone     Notify = "none"
)

var AllNotifies = []Notify{
	NotifyAll,
	NotifyMentions,
	NotifyNone,
}

func ParseNotify(s string) (Notify, bool) {
	switch Notify(s) {
	case NotifyAll, NotifyMentions, NotifyNone:
		return Notify(s), true
	default:
		return "", false
	}
}

func (n *Notify) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Notify", ParseNotify, n)
}

type Embed struct {
	Url         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Site        string `json:"site"`
	Image       string `json:"image"`
}

type Reaction struct {
	Emoji string   `json:"emoji"`
	By    []string `json:"by"`
}

func (r Reaction) MarshalJSON() ([]byte, error) {
	type alias Reaction
	cp := alias(r)
	cp.By = NonNilSlice(cp.By)
	return json.Marshal(cp)
}

type ChatMessage struct {
	Id          MessageId        `json:"id"`
	Number      int64            `json:"number"`
	Channel     string           `json:"channel"`
	From        string           `json:"from"`
	Actor       Actor            `json:"actor"`
	Name        string           `json:"name"`
	Agent       *string          `json:"agent,omitempty"`
	Kind        MessageKind      `json:"kind"`
	Text        string           `json:"text"`
	Mentions    []string         `json:"mentions"`
	Session     *SessionId       `json:"session,omitempty"`
	Run         *string          `json:"run,omitempty"`
	Outcome     *Outcome         `json:"outcome"`
	Spent       *Spent           `json:"spent,omitempty"`
	Spoken      bool             `json:"spoken"`
	SendKey     *string          `json:"sendKey,omitempty"`
	At          int64            `json:"at"`
	Revision    int64            `json:"revision"`
	ReplyTo     *int64           `json:"replyTo,omitempty"`
	Edited      *int64           `json:"edited,omitempty"`
	Deleted     *int64           `json:"deleted,omitempty"`
	Pinned      *int64           `json:"pinned,omitempty"`
	Reactions   []Reaction       `json:"reactions"`
	Attachments []Attachment     `json:"attachments"`
	Embeds      []Embed          `json:"embeds"`
	Note        *NoteCard        `json:"note,omitempty"`
	ViewContext *NoteViewContext `json:"viewContext,omitempty"`
}

func (m ChatMessage) MarshalJSON() ([]byte, error) {
	type alias ChatMessage
	cp := alias(m)
	cp.Mentions = NonNilSlice(cp.Mentions)
	cp.Reactions = NonNilSlice(cp.Reactions)
	cp.Attachments = NonNilSlice(cp.Attachments)
	cp.Embeds = NonNilSlice(cp.Embeds)
	return json.Marshal(cp)
}

type ChannelType string

const (
	ChannelTypeChannel ChannelType = "channel"
	ChannelTypeDirect  ChannelType = "direct"
	ChannelTypeThread  ChannelType = "thread"
)

var AllChannelTypes = []ChannelType{
	ChannelTypeChannel,
	ChannelTypeDirect,
	ChannelTypeThread,
}

func ParseChannelType(s string) (ChannelType, bool) {
	switch ChannelType(s) {
	case ChannelTypeChannel, ChannelTypeDirect, ChannelTypeThread:
		return ChannelType(s), true
	default:
		return "", false
	}
}

func (t *ChannelType) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ChannelType", ParseChannelType, t)
}

type SubjectKind string

const (
	SubjectKindIssue SubjectKind = "issue"
	SubjectKindTalk  SubjectKind = "talk"
)

var AllSubjectKinds = []SubjectKind{
	SubjectKindIssue,
	SubjectKindTalk,
}

func ParseSubjectKind(s string) (SubjectKind, bool) {
	switch SubjectKind(s) {
	case SubjectKindIssue, SubjectKindTalk:
		return SubjectKind(s), true
	default:
		return "", false
	}
}

func (k *SubjectKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SubjectKind", ParseSubjectKind, k)
}

type ChannelLast struct {
	From string `json:"from"`
	Name string `json:"name"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

type Channel struct {
	Id           string             `json:"id"`
	Type         ChannelType        `json:"type"`
	Visibility   *ChannelVisibility `json:"visibility,omitempty"`
	Default      bool               `json:"default"`
	Peer         *string            `json:"peer,omitempty"`
	Orchestrator *string            `json:"orchestrator,omitempty"`
	Members      *[]string          `json:"members,omitempty"`
	Parent       *string            `json:"parent,omitempty"`
	Category     string             `json:"category"`
	Position     *int64             `json:"position,omitempty"`
	Archived     *int64             `json:"archived,omitempty"`
	Notify       Notify             `json:"notify"`
	Root         *MessageId         `json:"root,omitempty"`
	RootNumber   *int64             `json:"rootNumber,omitempty"`
	Name         *string            `json:"name,omitempty"`
	Description  string             `json:"description"`
	Repo         *string            `json:"repo,omitempty"`
	SubjectKind  *SubjectKind       `json:"subjectKind"`
	SubjectId    *string            `json:"subjectId,omitempty"`
	LastNumber   *int64             `json:"lastNumber,omitempty"`
	Replies      int64              `json:"replies"`
	Read         *int64             `json:"read,omitempty"`
	Unread       *int64             `json:"unread,omitempty"`
	Title        string             `json:"title"`
	Last         *ChannelLast       `json:"last,omitempty"`
	At           int64              `json:"at"`
}

func (c Channel) MarshalJSON() ([]byte, error) {
	type alias Channel
	cp := alias(c)
	cp.Members = nonNilSlicePtr(cp.Members)
	return json.Marshal(cp)
}

type UserMention struct {
	Message ChatMessage `json:"message"`
	Channel string      `json:"channel"`
	Address string      `json:"address"`
}

type Chat struct {
	Channels     []Channel     `json:"channels"`
	UserMentions []UserMention `json:"userMentions"`
}

func (c Chat) MarshalJSON() ([]byte, error) {
	type alias Chat
	cp := alias(c)
	cp.Channels = NonNilSlice(cp.Channels)
	cp.UserMentions = NonNilSlice(cp.UserMentions)
	return json.Marshal(cp)
}

type ChannelEventTag string

const (
	ChannelEventTagMessage ChannelEventTag = "Message"
	ChannelEventTagDelta   ChannelEventTag = "Delta"
	ChannelEventTagReset   ChannelEventTag = "Reset"
)

// ChannelEvent is internally tagged by "_tag": Message | Delta | Reset.
type ChannelEvent struct {
	Tag       ChannelEventTag `json:"_tag"`
	Message   *ChatMessage    `json:"message,omitempty"`
	MessageId string          `json:"messageId,omitempty"`
	Chunk     string          `json:"chunk,omitempty"`
}

func NewChannelEventMessage(msg ChatMessage) ChannelEvent {
	return ChannelEvent{Tag: ChannelEventTagMessage, Message: &msg}
}

func NewChannelEventDelta(messageId, chunk string) ChannelEvent {
	return ChannelEvent{Tag: ChannelEventTagDelta, MessageId: messageId, Chunk: chunk}
}

func NewChannelEventReset() ChannelEvent {
	return ChannelEvent{Tag: ChannelEventTagReset}
}

func (e ChannelEvent) MarshalJSON() ([]byte, error) {
	switch e.Tag {
	case ChannelEventTagMessage:
		if e.Message == nil {
			return nil, fmt.Errorf("ChannelEvent(Message): nil message")
		}
		return json.Marshal(struct {
			Tag     ChannelEventTag `json:"_tag"`
			Message ChatMessage     `json:"message"`
		}{e.Tag, *e.Message})
	case ChannelEventTagDelta:
		return json.Marshal(struct {
			Tag       ChannelEventTag `json:"_tag"`
			MessageId string          `json:"messageId"`
			Chunk     string          `json:"chunk"`
		}{e.Tag, e.MessageId, e.Chunk})
	case ChannelEventTagReset:
		return json.Marshal(struct {
			Tag ChannelEventTag `json:"_tag"`
		}{e.Tag})
	default:
		return nil, fmt.Errorf("ChannelEvent: unknown _tag %q", e.Tag)
	}
}

func (e *ChannelEvent) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag ChannelEventTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case ChannelEventTagMessage:
		var v struct {
			Message ChatMessage `json:"message"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*e = ChannelEvent{Tag: tag.Tag, Message: &v.Message}
		return nil
	case ChannelEventTagDelta:
		var v struct {
			MessageId string `json:"messageId"`
			Chunk     string `json:"chunk"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*e = ChannelEvent{Tag: tag.Tag, MessageId: v.MessageId, Chunk: v.Chunk}
		return nil
	case ChannelEventTagReset:
		*e = ChannelEvent{Tag: tag.Tag}
		return nil
	default:
		return fmt.Errorf("ChannelEvent: unknown _tag %q", tag.Tag)
	}
}

// ChannelCommand is a structured slash-command invocation sent with a channel message.
type ChannelCommand struct {
	Name string `json:"name"`
	Args string `json:"args"`
}

type SayRequest struct {
	Id          string           `json:"id"`
	Text        string           `json:"text"`
	From        *ParticipantId   `json:"from,omitempty"`
	FromName    *string          `json:"fromName,omitempty"`
	ViewContext *NoteViewContext `json:"viewContext,omitempty"`
	ReplyTo     *int64           `json:"replyTo,omitempty"`
	Attachments *[]string        `json:"attachments,omitempty"`
	Station     *int64           `json:"station,omitempty"`
	Agent       *string          `json:"agent,omitempty"`
	Repo        *string          `json:"repo,omitempty"`
	SendKey     *string          `json:"sendKey,omitempty"`
	To          *string          `json:"to,omitempty"`
	Command     *ChannelCommand  `json:"command,omitempty"`
}

type ChannelUpdate struct {
	Description *string   `json:"description,omitempty"`
	Repo        *string   `json:"repo,omitempty"`
	Name        *string   `json:"name,omitempty"`
	Category    *string   `json:"category,omitempty"`
	Before      *string   `json:"before,omitempty"`
	Members     *[]string `json:"members,omitempty"`
}

type ChannelRequest struct {
	Name        string             `json:"name"`
	Description *string            `json:"description,omitempty"`
	Repo        *string            `json:"repo,omitempty"`
	Visibility  *ChannelVisibility `json:"visibility,omitempty"`
	Members     []string           `json:"members,omitempty"`
}

type ChatReadRequest struct {
	Number int64 `json:"number"`
}

type MessageEdit struct {
	Id          MessageId      `json:"id"`
	Text        string         `json:"text"`
	From        *ParticipantId `json:"from,omitempty"`
	Attachments *[]string      `json:"attachments,omitempty"`
}

type NotifyRequest struct {
	Id     string `json:"id"`
	Notify Notify `json:"notify"`
}

type ReactionSet struct {
	Id    MessageId      `json:"id"`
	Emoji string         `json:"emoji"`
	On    bool           `json:"on"`
	From  *ParticipantId `json:"from,omitempty"`
}

type OnSet struct {
	Id string `json:"id"`
	On bool   `json:"on"`
}

type MessageSearch struct {
	Text    string  `json:"text"`
	Channel *string `json:"channel,omitempty"`
}

type ChannelUnread struct {
	Channel     string  `json:"channel"`
	Unread      int64   `json:"unread"`
	MentionsYou bool    `json:"mentionsYou"`
	Latest      *string `json:"latest,omitempty"`
}

type MessageHit struct {
	Message ChatMessage `json:"message"`
	Channel string      `json:"channel"`
	Address string      `json:"address"`
}

type FactMessageChanged struct {
	At      int64       `json:"at"`
	Message ChatMessage `json:"message"`
	Thread  *string     `json:"thread,omitempty"`
	Answers *SessionId  `json:"answers,omitempty"`
}

type FactChannelChanged struct {
	At      int64   `json:"at"`
	Channel Channel `json:"channel"`
}

type FactChannelRemoved struct {
	At int64  `json:"at"`
	Id string `json:"id"`
}

type FactUserMentionsChanged struct {
	At       int64         `json:"at"`
	Mentions []UserMention `json:"mentions"`
}

func (f FactUserMentionsChanged) MarshalJSON() ([]byte, error) {
	type alias FactUserMentionsChanged
	cp := alias(f)
	cp.Mentions = NonNilSlice(cp.Mentions)
	return json.Marshal(cp)
}

type ChannelUpdateInput struct {
	Id          string    `json:"id"`
	Description *string   `json:"description,omitempty"`
	Repo        *string   `json:"repo,omitempty"`
	Name        *string   `json:"name,omitempty"`
	Category    *string   `json:"category,omitempty"`
	Before      *string   `json:"before,omitempty"`
	Members     *[]string `json:"members,omitempty"`
}

type ChannelDefaultSetInput struct {
	Id string `json:"id"`
}

type ChannelMessageListInput struct {
	Id     string `json:"id"`
	Before *int64 `json:"before,omitempty"`
	Limit  *int64 `json:"limit,omitempty"`
}

type ChannelMarkReadInput struct {
	Id     string         `json:"id"`
	Number int64          `json:"number"`
	From   *ParticipantId `json:"from,omitempty"`
}

type ChannelMessageDeleteInput struct {
	Id MessageId `json:"id"`
}

type ChannelPinSetInput struct {
	Id MessageId `json:"id"`
	On bool      `json:"on"`
}

type ChannelPinListInput struct {
	Id string `json:"id"`
}

type ChannelThreadCreateInput struct {
	Id         MessageId `json:"id"`
	RequestKey *string   `json:"requestKey,omitempty"`
}

type ChannelDirectCreateInput struct {
	Agent string         `json:"agent,omitempty"`
	Peer  *string        `json:"peer,omitempty"`
	From  *ParticipantId `json:"from,omitempty"`
}

type ChannelMarkUnreadInput struct {
	Id     string         `json:"id"`
	Number int64          `json:"number"`
	From   *ParticipantId `json:"from,omitempty"`
}

type ChannelSummary struct {
	UnreadTotal int64            `json:"unreadTotal"`
	UnreadUnder map[string]int64 `json:"unreadUnder"`
}

func (s ChannelSummary) MarshalJSON() ([]byte, error) {
	type alias ChannelSummary
	cp := alias(s)
	cp.UnreadUnder = NonNilMap(cp.UnreadUnder)
	return json.Marshal(cp)
}

// FeedFoldEntry is one message as the channel feed folder needs it.
type FeedFoldEntry struct {
	Sender       string `json:"sender"`
	At           int64  `json:"at"`
	DayKey       string `json:"dayKey"`
	IsReply      bool   `json:"isReply"`
	HasReactions bool   `json:"hasReactions"`
	StartsThread bool   `json:"startsThread"`
}

// FeedFoldRow describes how the feed draws one message.
type FeedFoldRow struct {
	Continues bool `json:"continues"`
	NewDay    bool `json:"newDay"`
}

// SwitchTargetKind identifies what a quick-switcher row leads to.
type SwitchTargetKind string

const (
	SwitchTargetKindChannel SwitchTargetKind = "channel"
	SwitchTargetKindDirect  SwitchTargetKind = "direct"
	SwitchTargetKindThread  SwitchTargetKind = "thread"
	SwitchTargetKindProfile SwitchTargetKind = "profile"
)

var AllSwitchTargetKinds = []SwitchTargetKind{
	SwitchTargetKindChannel,
	SwitchTargetKindDirect,
	SwitchTargetKindThread,
	SwitchTargetKindProfile,
}

func ParseSwitchTargetKind(s string) (SwitchTargetKind, bool) {
	switch SwitchTargetKind(s) {
	case SwitchTargetKindChannel, SwitchTargetKindDirect, SwitchTargetKindThread, SwitchTargetKindProfile:
		return SwitchTargetKind(s), true
	default:
		return "", false
	}
}

func (k *SwitchTargetKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SwitchTargetKind", ParseSwitchTargetKind, k)
}

// SwitchTarget is one quick-switcher row.
type SwitchTarget struct {
	Kind   SwitchTargetKind `json:"kind"`
	Id     string           `json:"id"`
	Label  string           `json:"label"`
	Hint   string           `json:"hint"`
	Unread int64            `json:"unread"`
	At     int64            `json:"at"`
}
