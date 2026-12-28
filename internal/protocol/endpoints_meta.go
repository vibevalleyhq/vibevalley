package protocol

// SubscriptionId is the compile-time exhaustive identifier for every subscription in Subscriptions.
type SubscriptionId int

const (
	SubscriptionNotePresenceFollow SubscriptionId = iota
)

var AllSubscriptionIds = []SubscriptionId{
	SubscriptionNotePresenceFollow,
}

var Subscriptions = []SubscriptionSpec{
	{Name: "note.presence.follow", Doc: "A note's ephemeral live presence peers as a snapshot, then incremental upserts and removals.", Module: "note", Can: []Caller{CallerUser, CallerRemote}, Payload: "NotePresenceFollowRequest", Event: "NotePresenceEvent"},
}

func SubscriptionIdFromName(name string) (SubscriptionId, bool) {
	if name == "note.presence.follow" {
		return SubscriptionNotePresenceFollow, true
	}
	return -1, false
}

func (id SubscriptionId) Name() string {
	if id >= 0 && int(id) < len(Subscriptions) {
		return Subscriptions[id].Name
	}
	return ""
}

func (id SubscriptionId) Spec() SubscriptionSpec {
	return Subscriptions[id]
}

func SubscriptionByName(name string) (SubscriptionSpec, bool) {
	if id, ok := SubscriptionIdFromName(name); ok {
		return id.Spec(), true
	}
	return SubscriptionSpec{}, false
}

// ContractFingerprint computes the canonical 64-bit FNV-1a 16-hex contract fingerprint.
func ContractFingerprint() string {
	return ContractFingerprintFrom(Endpoints, Subscriptions)
}
