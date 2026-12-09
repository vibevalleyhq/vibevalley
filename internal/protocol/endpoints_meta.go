package protocol

// SubscriptionId is the compile-time exhaustive identifier for every subscription in Subscriptions.
type SubscriptionId int

const (
	SubscriptionChannelFollow SubscriptionId = iota
	SubscriptionChannelReports
	SubscriptionNoteFollow
	SubscriptionNoteSuggestionFollow
	SubscriptionNotePresenceFollow
	SubscriptionSessionWatch
	SubscriptionIssueWatch
)

var AllSubscriptionIds = []SubscriptionId{
	SubscriptionChannelFollow,
	SubscriptionChannelReports,
	SubscriptionNoteFollow,
	SubscriptionNoteSuggestionFollow,
	SubscriptionNotePresenceFollow,
	SubscriptionSessionWatch,
	SubscriptionIssueWatch,
}

var Subscriptions = []SubscriptionSpec{
	{Name: "channel.follow", Doc: "What changed in a channel after the revision after, then each change from now on, each the message as it now is.", Module: "channel", Can: []Caller{CallerUser, CallerRemote}, Payload: "ChannelFollowPayload", Event: "ChannelEvent"},
	{Name: "channel.reports", Doc: "The turn reports in any channel after the one with this id (by message id, which sorts by time), or the newest when absent, then each report from now on.", Module: "channel", Can: []Caller{CallerUser, CallerRemote}, Payload: "ChannelReportsPayload", Event: "ChannelEvent"},
	{Name: "note.follow", Doc: "A note directory's collaborative file changes after this seq, then each commit from now on.", Module: "note", Can: []Caller{CallerUser, CallerRemote}, Payload: "NoteFollowPayload", Event: "NoteEvent"},
	{Name: "note.suggestion.follow", Doc: "A note's suggestions as they now are, then the whole list after each change.", Module: "note", Can: []Caller{CallerUser, CallerRemote}, Payload: "NoteSuggestionFollowPayload", Event: "SuggestionEvent"},
	{Name: "note.presence.follow", Doc: "A note's ephemeral live presence peers as a snapshot, then incremental upserts and removals.", Module: "note", Can: []Caller{CallerUser, CallerRemote}, Payload: "NotePresenceFollowRequest", Event: "NotePresenceEvent"},
	{Name: "session.watch", Doc: "One session's state, pending permissions/interactions, and live trajectory events after afterSeq.", Module: "session", Can: []Caller{CallerUser, CallerRemote}, Payload: "SessionWatchPayload", Event: "SessionWatchEvent"},
	{Name: "issue.watch", Module: "issue", Can: []Caller{CallerUser, CallerRemote}, Payload: "IssueGetInput", Event: "IssueWatch"},
}

func SubscriptionIdFromName(name string) (SubscriptionId, bool) {
	switch name {
	case "channel.follow":
		return SubscriptionChannelFollow, true
	case "channel.reports":
		return SubscriptionChannelReports, true
	case "note.follow":
		return SubscriptionNoteFollow, true
	case "note.suggestion.follow":
		return SubscriptionNoteSuggestionFollow, true
	case "note.presence.follow":
		return SubscriptionNotePresenceFollow, true
	case "session.watch":
		return SubscriptionSessionWatch, true
	case "issue.watch":
		return SubscriptionIssueWatch, true
	default:
		return -1, false
	}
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

// EndpointKind distinguishes read vs write endpoints.
type EndpointKind string

const (
	EndpointKindRead  EndpointKind = "read"
	EndpointKindWrite EndpointKind = "write"
)

type EndpointResources struct {
	Kind   EndpointKind
	Reads  []string
	Writes []string
}

func (id EndpointId) Resources() EndpointResources {
	spec := id.Spec()
	pats := resourcePatternsFor(spec.Module, spec.Op)
	if isReadOp(spec.Op) {
		return EndpointResources{Kind: EndpointKindRead, Reads: pats}
	}
	return EndpointResources{Kind: EndpointKindWrite, Writes: pats}
}

func (id EndpointId) ReadsURI(uri ResourceUri) bool {
	for _, pat := range id.Resources().Reads {
		if p, err := ParseResourcePattern(pat); err == nil && p.Matches(uri) {
			return true
		}
	}
	return false
}

func (id EndpointId) InvalidatesURI(uri ResourceUri) bool {
	for _, pat := range id.Resources().Writes {
		if p, err := ParseResourcePattern(pat); err == nil && p.Matches(uri) {
			return true
		}
	}
	return false
}
