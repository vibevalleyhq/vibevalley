package projects

import (
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func parseSessionSwarmRole(s string) (SessionSwarmRole, bool) {
	switch SessionSwarmRole(s) {
	case SessionSwarmRoleCoordinator, SessionSwarmRoleWorker:
		return SessionSwarmRole(s), true
	default:
		return "", false
	}
}

func (r *SessionSwarmRole) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "SessionSwarmRole", parseSessionSwarmRole, r)
}

func parseSessionSwarmMemberState(s string) (SessionSwarmMemberState, bool) {
	switch SessionSwarmMemberState(s) {
	case SessionSwarmMemberStateWorking, SessionSwarmMemberStateWaiting, SessionSwarmMemberStateStopped, SessionSwarmMemberStateKilled:
		return SessionSwarmMemberState(s), true
	default:
		return "", false
	}
}

func (s *SessionSwarmMemberState) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "SessionSwarmMemberState", parseSessionSwarmMemberState, s)
}

func (t SessionSwarmThread) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmThread
	cp := alias(t)
	cp.Members = protocol.NonNilSlice(cp.Members)
	return json.Marshal(cp)
}

func (o SessionSwarmOverview) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmOverview
	cp := alias(o)
	cp.Threads = protocol.NonNilSlice(cp.Threads)
	cp.Tasks = protocol.NonNilMap(cp.Tasks)
	return json.Marshal(cp)
}

func (s SessionSwarmState) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmState
	cp := alias(s)
	cp.Members = protocol.NonNilSlice(cp.Members)
	cp.Messages = protocol.NonNilSlice(cp.Messages)
	return json.Marshal(cp)
}
