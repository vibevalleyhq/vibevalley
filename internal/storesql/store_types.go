package storesql

import (
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ConnectorAccountRow is the domain persistence view of a `connector_account` row.
// String() redacts Secrets so tokens never leak into logs.
type ConnectorAccountRow struct {
	Secrets      string
	User         string
	PairCode     string
	Cursor       string
	ReplyContext string
	LastInbound  int64
	PausedUntil  int64
	ConnectedAt  int64
	Channel      *string
}

func (r ConnectorAccountRow) String() string {
	return fmt.Sprintf(
		"ConnectorAccountRow{Secrets:***, User:%q, PairCode:%q, Cursor:%q, LastInbound:%d, PausedUntil:%d, ConnectedAt:%d, Channel:%v}",
		r.User, r.PairCode, r.Cursor, r.LastInbound, r.PausedUntil, r.ConnectedAt, r.Channel,
	)
}

type ConnectorInboundRow struct {
	ID     string
	From   string
	Text   string
	Reply  string
	Quoted string
}

type ConnectorOutgoingRow struct {
	Seq     int64
	Message string
	Body    string
	Meta    *string
}

type DeliveryStatus string

const (
	DeliveryStatusPending   DeliveryStatus = "pending"
	DeliveryStatusDelivered DeliveryStatus = "delivered"
	DeliveryStatusWithdrawn DeliveryStatus = "withdrawn"
	DeliveryStatusFailed    DeliveryStatus = "failed"
)

func ParseDeliveryStatus(s string) (DeliveryStatus, bool) {
	switch DeliveryStatus(s) {
	case DeliveryStatusPending, DeliveryStatusDelivered, DeliveryStatusWithdrawn, DeliveryStatusFailed:
		return DeliveryStatus(s), true
	default:
		return "", false
	}
}

type ChannelRow struct {
	ID          string
	Type        protocol.ChannelType
	IsDefault   bool
	RootID      *string
	RootNumber  *int64
	LastNumber  *int64
	ReplyCount  int64
	CreatedAt   int64
	Name        *string
	Description *string
	Repo        *string
	ParentID    *string
	Revision    int64
	Category    *string
	Position    *int64
	ArchivedAt  *int64
	Notify      protocol.Notify
}

func EmptyChannelRow(id string, kind protocol.ChannelType, createdAt int64) ChannelRow {
	return ChannelRow{
		ID:        id,
		Type:      kind,
		CreatedAt: createdAt,
		Notify:    protocol.NotifyAll,
	}
}

type NewChannel struct {
	ID          string
	IsDefault   bool
	Name        string
	Description *string
	Repo        *string
	At          int64
}

type NewThread struct {
	ID         string
	RootID     string
	RootNumber int64
	ParentID   string
	At         int64
}

type ParticipantRow struct {
	ChannelID  string
	ID         string
	Kind       protocol.ActorKind
	Name       string
	AgentID    *string
	IsHome     bool
	FromNumber *int64
	ReadNumber int64
	ReadAt     *int64
	JoinedAt   int64
	LeftAt     *int64
}

func DirectoryParticipant(id string, kind protocol.ActorKind, name string, agentID *string, at int64) ParticipantRow {
	return ParticipantRow{
		ID:       id,
		Kind:     kind,
		Name:     name,
		AgentID:  agentID,
		JoinedAt: at,
	}
}

type MsgRow struct {
	ID          string
	ChannelID   string
	Number      int64
	SenderID    string
	Kind        protocol.MessageKind
	Body        string
	Meta        *string
	SendKey     *string
	CreatedAt   int64
	Revision    int64
	ReplyNumber *int64
	EditedAt    *int64
	DeletedAt   *int64
	PinnedAt    *int64
	Reactions   *string
	SenderName  string
	SenderKind  protocol.ActorKind
	SenderAgent *string
}

type DeliveryRow struct {
	ID        int64
	MessageID string
	ChannelID string
	Recipient protocol.ParticipantId
	Reason    string
	Wakes     bool
	HeldBy    *string
	Status    DeliveryStatus
	CreatedAt int64
	SettledAt *int64
}

type PlacedRow struct {
	Row         MsgRow
	ChannelType protocol.ChannelType
	RootNumber  *int64
	TopID       string
	ChannelName string
}

type UnreadRow struct {
	Type             protocol.ChannelType
	RootNumber       *int64
	ChannelName      string
	Unread           int64
	MentionsYou      bool
	LatestSenderName *string
}

type SearchParams struct {
	Text     string
	Channel  string
	Sender   string
	HasFile  bool
	HasImage bool
	HasLink  bool
	After    int64
	Before   int64
	N        int64
}

type NewMessage struct {
	ID          string
	ChannelID   string
	Sender      string
	SenderKind  protocol.ActorKind
	SenderName  string
	SenderAgent *string
	Kind        protocol.MessageKind
	Body        string
	Meta        *string
	SystemCode  *string
	SendKey     *string
	At          int64
	Revision    int64
	ReplyNumber *int64
}

type NewDelivery struct {
	MessageID string
	ChannelID string
	Recipient protocol.ParticipantId
	Reason    string
	Wakes     bool
	HeldBy    *string
	At        int64
}

// NewMemory is the insert payload for a memory row.
type NewMemory struct {
	ID         string
	Agent      string
	Kind       protocol.MemoryKind
	Scope      string
	Title      *string
	Body       string
	Repo       *string
	Session    *string
	Author     protocol.ActorKind
	Importance int64
	CreatedAt  int64
}

// MediaInputQuota aggregates total bytes and entries currently stored in `media_input`.
type MediaInputQuota struct {
	Bytes   int64
	Entries int64
}

// MediaJobRow is the persistence row for an asynchronous media job (`media_job`).
type MediaJobRow struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Phase     string `json:"phase"`
	Data      string `json:"data"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}
