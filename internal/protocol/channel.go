package protocol

import (
	"encoding/json"
	"errors"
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
	return ParseWireEnum(s, AllMessageKinds)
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
	return ParseWireEnum(s, AllNotifies)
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
	return ParseWireEnum(s, AllChannelTypes)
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
	return ParseWireEnum(s, AllSubjectKinds)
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
	Id          string             `json:"id"`
	Type        ChannelType        `json:"type"`
	Visibility  *ChannelVisibility `json:"visibility,omitempty"`
	Default     bool               `json:"default"`
	Peer        *string            `json:"peer,omitempty"`
	Members     *[]string          `json:"members,omitempty"`
	Parent      *string            `json:"parent,omitempty"`
	Category    string             `json:"category"`
	Position    *int64             `json:"position,omitempty"`
	Archived    *int64             `json:"archived,omitempty"`
	Notify      Notify             `json:"notify"`
	Root        *MessageId         `json:"root,omitempty"`
	RootNumber  *int64             `json:"rootNumber,omitempty"`
	Name        *string            `json:"name,omitempty"`
	Description string             `json:"description"`
	Repo        *string            `json:"repo,omitempty"`
	MachineId   *string            `json:"machineId,omitempty"`
	SubjectKind *SubjectKind       `json:"subjectKind"`
	SubjectId   *string            `json:"subjectId,omitempty"`
	LastNumber  *int64             `json:"lastNumber,omitempty"`
	Replies     int64              `json:"replies"`
	Read        *int64             `json:"read,omitempty"`
	Unread      *int64             `json:"unread,omitempty"`
	Title       string             `json:"title"`
	Last        *ChannelLast       `json:"last,omitempty"`
	At          int64              `json:"at"`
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
			return nil, errors.New("ChannelEvent(Message): nil message")
		}
		return MarshalTaggedValue("_tag", e.Tag, struct {
			Message ChatMessage `json:"message"`
		}{*e.Message})
	case ChannelEventTagDelta:
		return MarshalTaggedValue("_tag", e.Tag, struct {
			MessageId string `json:"messageId"`
			Chunk     string `json:"chunk"`
		}{e.MessageId, e.Chunk})
	case ChannelEventTagReset:
		return MarshalTagOnly("_tag", e.Tag)
	default:
		return nil, fmt.Errorf("ChannelEvent: unknown _tag %q", e.Tag)
	}
}

func (e *ChannelEvent) UnmarshalJSON(data []byte) error {
	type alias ChannelEvent
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Tag {
	case ChannelEventTagMessage:
		msg := ChatMessage{}
		if raw.Message != nil {
			msg = *raw.Message
		}
		*e = ChannelEvent{Tag: raw.Tag, Message: &msg}
	case ChannelEventTagDelta:
		*e = ChannelEvent{Tag: raw.Tag, MessageId: raw.MessageId, Chunk: raw.Chunk}
	case ChannelEventTagReset:
		*e = ChannelEvent{Tag: raw.Tag}
	default:
		return fmt.Errorf("ChannelEvent: unknown _tag %q", raw.Tag)
	}
	return nil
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
	MachineId   *string   `json:"machineId,omitempty"`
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
	MachineId   *string   `json:"machineId,omitempty"`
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
		return MarshalTagged("InboxFrom", "kind", f.Kind, f.Session)
	case InboxFromKindOrchestrator, InboxFromKindRuntime:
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
	case InboxFromKindOrchestrator:
		f.Orchestrator = &InboxFromOrchestrator{}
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

func NewInboxTargetRuntime(taskId string, sessionId *SessionId) InboxTarget {
	return InboxTarget{Kind: InboxTargetKindRuntime, Runtime: &InboxTargetRuntime{TaskId: taskId, SessionId: sessionId}}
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

type ConnectorID string

const (
	ConnectorIDWeixin ConnectorID = "weixin"
	ConnectorIDFeishu ConnectorID = "feishu"
	ConnectorIDQq     ConnectorID = "qq"
)

var AllConnectorIDs = []ConnectorID{
	ConnectorIDWeixin,
	ConnectorIDFeishu,
	ConnectorIDQq,
}

func ParseConnectorID(s string) (ConnectorID, bool) {
	return ParseWireEnum(s, AllConnectorIDs)
}

func (c *ConnectorID) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ConnectorID", ParseConnectorID, c)
}

type ConnectorState string

const (
	ConnectorStateOff       ConnectorState = "off"
	ConnectorStateWaiting   ConnectorState = "waiting"
	ConnectorStateScanned   ConnectorState = "scanned"
	ConnectorStateVerify    ConnectorState = "verify"
	ConnectorStatePairing   ConnectorState = "pairing"
	ConnectorStateConnected ConnectorState = "connected"
	ConnectorStatePaused    ConnectorState = "paused"
)

var AllConnectorStates = []ConnectorState{
	ConnectorStateOff,
	ConnectorStateWaiting,
	ConnectorStateScanned,
	ConnectorStateVerify,
	ConnectorStatePairing,
	ConnectorStateConnected,
	ConnectorStatePaused,
}

func ParseConnectorState(s string) (ConnectorState, bool) {
	return ParseWireEnum(s, AllConnectorStates)
}

func (s *ConnectorState) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ConnectorState", ParseConnectorState, s)
}

type ConnectorStatus struct {
	Id          ConnectorID    `json:"id"`
	State       ConnectorState `json:"state"`
	Qr          string         `json:"qr"`
	PairCode    string         `json:"pairCode"`
	Channel     *string        `json:"channel,omitempty"`
	User        *string        `json:"user,omitempty"`
	Since       *int64         `json:"since,omitempty"`
	LastInbound *int64         `json:"lastInbound,omitempty"`
	PausedUntil *int64         `json:"pausedUntil,omitempty"`
	Pending     int64          `json:"pending"`
	Error       string         `json:"error"`
}

type ConnectorLogin struct {
	Force  *bool   `json:"force,omitempty"`
	AppId  *string `json:"appId,omitempty"`
	Secret *string `json:"secret,omitempty"`
}

type VerifyRequest struct {
	Code string `json:"code"`
}

type ConnectorsChannelRequest struct {
	Channel string `json:"channel"`
}

type FactConnectorChanged struct {
	At     int64           `json:"at"`
	Status ConnectorStatus `json:"status"`
}

type ConnectorLoginInput struct {
	Id     string  `json:"id"`
	Force  *bool   `json:"force,omitempty"`
	AppId  *string `json:"appId,omitempty"`
	Secret *string `json:"secret,omitempty"`
}

type ConnectorVerifyInput struct {
	Id   string `json:"id"`
	Code string `json:"code"`
}

type ConnectorLogoutInput struct {
	Id string `json:"id"`
}

type ConnectorChannelSetInput struct {
	Id      string `json:"id"`
	Channel string `json:"channel"`
}

type ConnectorOutboxSettings struct {
	AutoDropExcess bool  `json:"autoDropExcess"`
	MaxPending     int64 `json:"maxPending"`
	MaxAgeHours    int64 `json:"maxAgeHours"`
}

type ConnectorOutboxClearInput struct {
	Id         string `json:"id"`
	KeepLatest *int64 `json:"keepLatest,omitempty"`
}

type ConnectorOutboxClearResult struct {
	Id      string `json:"id"`
	Dropped int64  `json:"dropped"`
	Pending int64  `json:"pending"`
}

type CronWhenOnce struct {
	At int64 `json:"at"`
}

type CronWhenEvery struct {
	Minutes int64 `json:"minutes"`
}

type CronWhenDaily struct {
	Time string `json:"time"`
}

type CronWhenWeekly struct {
	Days []int64 `json:"days"`
	Time string  `json:"time"`
}

func (w CronWhenWeekly) MarshalJSON() ([]byte, error) {
	type alias CronWhenWeekly
	cp := alias(w)
	cp.Days = NonNilSlice(cp.Days)
	return json.Marshal(cp)
}

type CronWhenExpr struct {
	Expr string `json:"expr"`
}

type CronWhenKind string

const (
	CronWhenKindOnce   CronWhenKind = "once"
	CronWhenKindEvery  CronWhenKind = "every"
	CronWhenKindDaily  CronWhenKind = "daily"
	CronWhenKindWeekly CronWhenKind = "weekly"
	CronWhenKindCron   CronWhenKind = "cron"
)

type CronWhen struct {
	Kind   CronWhenKind    `json:"kind"`
	Once   *CronWhenOnce   `json:"-"`
	Every  *CronWhenEvery  `json:"-"`
	Daily  *CronWhenDaily  `json:"-"`
	Weekly *CronWhenWeekly `json:"-"`
	Cron   *CronWhenExpr   `json:"-"`
}

func (w CronWhen) MarshalJSON() ([]byte, error) {
	switch w.Kind {
	case CronWhenKindOnce:
		return MarshalTaggedOpt("kind", w.Kind, w.Once)
	case CronWhenKindEvery:
		return MarshalTaggedOpt("kind", w.Kind, w.Every)
	case CronWhenKindDaily:
		return MarshalTaggedOpt("kind", w.Kind, w.Daily)
	case CronWhenKindWeekly:
		return MarshalTagged("CronWhen", "kind", w.Kind, w.Weekly)
	case CronWhenKindCron:
		return MarshalTaggedOpt("kind", w.Kind, w.Cron)
	default:
		return nil, fmt.Errorf("CronWhen: unknown kind %q", w.Kind)
	}
}

func (w *CronWhen) UnmarshalJSON(data []byte) error {
	kind, err := UnmarshalKindTag[CronWhenKind](data)
	if err != nil {
		return err
	}
	*w = CronWhen{Kind: kind}
	switch kind {
	case CronWhenKindOnce:
		return UnmarshalTagged(data, &w.Once)
	case CronWhenKindEvery:
		return UnmarshalTagged(data, &w.Every)
	case CronWhenKindDaily:
		return UnmarshalTagged(data, &w.Daily)
	case CronWhenKindWeekly:
		return UnmarshalTagged(data, &w.Weekly)
	case CronWhenKindCron:
		return UnmarshalTagged(data, &w.Cron)
	default:
		return fmt.Errorf("CronWhen: unknown kind %q", kind)
	}
}

type Cron struct {
	Id      string    `json:"id"`
	Name    string    `json:"name"`
	Text    string    `json:"text"`
	Channel string    `json:"channel"`
	Agent   *string   `json:"agent,omitempty"`
	Repo    *string   `json:"repo,omitempty"`
	When    CronWhen  `json:"when"`
	Tz      string    `json:"tz"`
	Enabled bool      `json:"enabled"`
	Created int64     `json:"created"`
	LastRun *int64    `json:"lastRun,omitempty"`
	By      ActorKind `json:"by"`
	Pending bool      `json:"pending"`
}

type CronView struct {
	Id       string    `json:"id"`
	Name     string    `json:"name"`
	Text     string    `json:"text"`
	Channel  string    `json:"channel"`
	Agent    *string   `json:"agent,omitempty"`
	Repo     *string   `json:"repo,omitempty"`
	When     CronWhen  `json:"when"`
	Tz       string    `json:"tz"`
	Enabled  bool      `json:"enabled"`
	Created  int64     `json:"created"`
	LastRun  *int64    `json:"lastRun,omitempty"`
	By       ActorKind `json:"by"`
	Pending  bool      `json:"pending"`
	WhenText string    `json:"whenText"`
	NextText string    `json:"nextText"`
}

type CronRequest struct {
	Name    string   `json:"name"`
	Text    string   `json:"text"`
	Channel *string  `json:"channel,omitempty"`
	Agent   *string  `json:"agent,omitempty"`
	Repo    *string  `json:"repo,omitempty"`
	When    CronWhen `json:"when"`
	Tz      *string  `json:"tz,omitempty"`
}

type CronUpdate struct {
	Enabled *bool `json:"enabled,omitempty"`
}

type FactCronChanged struct {
	At   int64 `json:"at"`
	Cron Cron  `json:"cron"`
}

type FactCronRemoved struct {
	At int64  `json:"at"`
	Id string `json:"id"`
}

type CronUpdateInput struct {
	Id      string `json:"id"`
	Enabled *bool  `json:"enabled,omitempty"`
}

type CronDeleteInput struct {
	Id string `json:"id"`
}
