package protocol

import (
	"encoding/json"
	"fmt"
	"sync"
)

var (
	resultCheckersMu sync.RWMutex
	resultCheckers   = map[EndpointId]func(op string, raw json.RawMessage) error{}
)

// RegisterResultChecker registers a typed payload validator for an endpoint whose
// schema lives in a domain subpackage under internal/protocol/*.
func RegisterResultChecker(id EndpointId, fn func(op string, raw json.RawMessage) error) {
	resultCheckersMu.Lock()
	resultCheckers[id] = fn
	resultCheckersMu.Unlock()
}

func lookupResultChecker(id EndpointId) func(op string, raw json.RawMessage) error {
	resultCheckersMu.RLock()
	fn := resultCheckers[id]
	resultCheckersMu.RUnlock()
	return fn
}

// DecodeRelayPayload validates that raw JSON decodes cleanly into T.
func DecodeRelayPayload[T any](what string, raw json.RawMessage) error {
	return decodeRelayPayload[T](what, raw)
}

type RelayDecodeErrorKind int

const (
	RelayDecodeErrorUnknownOp RelayDecodeErrorKind = iota
	RelayDecodeErrorUnknownSubscription
	RelayDecodeErrorInvalidPayload
)

type RelayDecodeError struct {
	Kind  RelayDecodeErrorKind
	What  string
	Cause error
}

func (e *RelayDecodeError) Error() string {
	switch e.Kind {
	case RelayDecodeErrorUnknownOp:
		return fmt.Sprintf("%s: not an op of the contract", e.What)
	case RelayDecodeErrorUnknownSubscription:
		return fmt.Sprintf("%s: not a subscription of the contract", e.What)
	default:
		return fmt.Sprintf("%s: %v", e.What, e.Cause)
	}
}

func (e *RelayDecodeError) Unwrap() error {
	if e.Kind == RelayDecodeErrorInvalidPayload {
		return e.Cause
	}
	return nil
}

func decodeRelayPayload[T any](what string, raw json.RawMessage) error {
	if len(raw) == 0 {
		raw = json.RawMessage("null")
	}
	var dst T
	if err := json.Unmarshal(raw, &dst); err != nil {
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: what, Cause: err}
	}
	return nil
}

// CheckResult validates raw JSON as the result of op (Endpoints or NativeEndpoints).
func CheckResult(op string, data json.RawMessage) error {
	if id, ok := EndpointIdFromOp(op); ok {
		return id.CheckResult(data)
	}
	if id, ok := NativeEndpointIdFromOp(op); ok {
		switch id {
		case NativeEndpointMediaInputFile:
			return decodeRelayPayload[AttachmentFile](op, data)
		case NativeEndpointMediaInputUploadFile:
			return decodeRelayPayload[MediaInput](op, data)
		case NativeEndpointAttachmentFile:
			return decodeRelayPayload[AttachmentFile](op, data)
		}
	}
	return &RelayDecodeError{Kind: RelayDecodeErrorUnknownOp, What: op}
}

// CheckEvent validates raw JSON as an event of subscription name.
func CheckEvent(name string, event json.RawMessage) error {
	id, ok := SubscriptionIdFromName(name)
	if !ok {
		return &RelayDecodeError{Kind: RelayDecodeErrorUnknownSubscription, What: name}
	}
	switch id {
	case SubscriptionChannelFollow, SubscriptionChannelReports:
		return decodeRelayPayload[ChannelEvent](name, event)
	case SubscriptionNoteFollow:
		return decodeRelayPayload[NoteEvent](name, event)
	case SubscriptionNoteSuggestionFollow:
		return decodeRelayPayload[SuggestionEvent](name, event)
	case SubscriptionNotePresenceFollow:
		return decodeRelayPayload[NotePresenceEvent](name, event)
	case SubscriptionSessionWatch:
		return decodeRelayPayload[SessionWatchEvent](name, event)
	case SubscriptionIssueWatch:
		return decodeRelayPayload[IssueWatch](name, event)
	default:
		return &RelayDecodeError{Kind: RelayDecodeErrorUnknownSubscription, What: name}
	}
}

// CheckSlice validates raw JSON as a frame of slice kind.
func CheckSlice(kind SliceKind, frame json.RawMessage) error {
	switch kind {
	case SliceKindBoard:
		return decodeRelayPayload[BoardSlice]("board", frame)
	case SliceKindSessions:
		return decodeRelayPayload[SessionsSlice]("sessions", frame)
	case SliceKindCollab:
		return decodeRelayPayload[CollabSlice]("collab", frame)
	case SliceKindInbox:
		return decodeRelayPayload[InboxSlice]("inbox", frame)
	case SliceKindOps:
		return decodeRelayPayload[OpsSlice]("ops", frame)
	case SliceKindFarm:
		return decodeRelayPayload[FarmFrame]("farm", frame)
	default:
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: string(kind), Cause: fmt.Errorf("unknown slice kind")}
	}
}
