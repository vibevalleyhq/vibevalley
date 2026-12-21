package protocol

import "encoding/json"

// NoteCommentId uniquely identifies an inline note comment or reply.
type NoteCommentId = string

// NoteCommentStatus enumerates open vs resolved inline comment thread states.
type NoteCommentStatus string

const (
	NoteCommentStatusOpen     NoteCommentStatus = "open"
	NoteCommentStatusResolved NoteCommentStatus = "resolved"
)

var AllNoteCommentStatuses = []NoteCommentStatus{
	NoteCommentStatusOpen,
	NoteCommentStatusResolved,
}

func ParseNoteCommentStatus(s string) (NoteCommentStatus, bool) {
	return ParseWireEnum(s, AllNoteCommentStatuses)
}

func (s *NoteCommentStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "NoteCommentStatus", ParseNoteCommentStatus, s)
}

// NoteCommentReply is one threaded reply inside an inline NoteCommentThread.
type NoteCommentReply struct {
	ID         NoteCommentId `json:"id"`
	AuthorId   string        `json:"authorId"`
	AuthorName string        `json:"authorName"`
	AuthorKind ActorRefKind  `json:"authorKind"`
	Body       string        `json:"body"`
	Mentions   []ActorRef    `json:"mentions"`
	CreatedAt  int64         `json:"createdAt"`
}

func (r NoteCommentReply) MarshalJSON() ([]byte, error) {
	type alias NoteCommentReply
	r.Mentions = NonNilSlice(r.Mentions)
	return json.Marshal(alias(r))
}

// NoteCommentThread represents a persistent inline text comment anchored to a DocBlock
// character span via CRDT cursors, together with its discussion replies and resolution state.
type NoteCommentThread struct {
	ID          NoteCommentId      `json:"id"`
	NoteId      NoteId             `json:"noteId"`
	BlockId     string             `json:"blockId"`
	Quote       string             `json:"quote"`
	CursorStart *string            `json:"cursorStart,omitempty"`
	CursorEnd   *string            `json:"cursorEnd,omitempty"`
	StartOffset uint32             `json:"startOffset"`
	EndOffset   uint32             `json:"endOffset"`
	Orphaned    bool               `json:"orphaned"`
	AuthorId    string             `json:"authorId"`
	AuthorName  string             `json:"authorName"`
	AuthorKind  ActorRefKind       `json:"authorKind"`
	Body        string             `json:"body"`
	Mentions    []ActorRef         `json:"mentions"`
	Status      NoteCommentStatus  `json:"status"`
	CreatedAt   int64              `json:"createdAt"`
	UpdatedAt   int64              `json:"updatedAt"`
	ResolvedAt  *int64             `json:"resolvedAt,omitempty"`
	ResolvedBy  *string            `json:"resolvedBy,omitempty"`
	Replies     []NoteCommentReply `json:"replies"`
}

func (t NoteCommentThread) MarshalJSON() ([]byte, error) {
	type alias NoteCommentThread
	t.Mentions = NonNilSlice(t.Mentions)
	t.Replies = NonNilSlice(t.Replies)
	return json.Marshal(alias(t))
}

type NoteCommentListInput struct {
	ID NoteId `json:"id"`
}

type NoteCommentCreateInput struct {
	ID          NoteId        `json:"id"`
	BlockId     string        `json:"blockId"`
	StartOffset uint32        `json:"startOffset"`
	EndOffset   uint32        `json:"endOffset"`
	Quote       string        `json:"quote"`
	Body        string        `json:"body"`
	AuthorId    *string       `json:"authorId,omitempty"`
	AuthorName  *string       `json:"authorName,omitempty"`
	AuthorKind  *ActorRefKind `json:"authorKind,omitempty"`
}

type NoteCommentReplyInput struct {
	ID         NoteId        `json:"id"`
	CommentId  NoteCommentId `json:"commentId"`
	Body       string        `json:"body"`
	AuthorId   *string       `json:"authorId,omitempty"`
	AuthorName *string       `json:"authorName,omitempty"`
	AuthorKind *ActorRefKind `json:"authorKind,omitempty"`
}

type NoteCommentResolveInput struct {
	ID        NoteId        `json:"id"`
	CommentId NoteCommentId `json:"commentId"`
	Resolved  bool          `json:"resolved"`
}

type NoteCommentDeleteInput struct {
	ID        NoteId        `json:"id"`
	CommentId NoteCommentId `json:"commentId"`
}
