package projects

import (
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// SessionSlashCommand describes one slash command candidate offered in the session composer.
type SessionSlashCommand struct {
	Name         string  `json:"name"`
	Description  *string `json:"description,omitempty"`
	ArgumentHint *string `json:"argumentHint,omitempty"`
}

type SessionSwarmRole string

const (
	SessionSwarmRoleCoordinator SessionSwarmRole = "coordinator"
	SessionSwarmRoleWorker      SessionSwarmRole = "worker"
)

func ParseSessionSwarmRole(s string) (SessionSwarmRole, bool) {
	switch SessionSwarmRole(s) {
	case SessionSwarmRoleCoordinator, SessionSwarmRoleWorker:
		return SessionSwarmRole(s), true
	default:
		return "", false
	}
}

func (r *SessionSwarmRole) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "SessionSwarmRole", ParseSessionSwarmRole, r)
}

type SessionSwarmMemberState string

const (
	SessionSwarmMemberStateWorking SessionSwarmMemberState = "working"
	SessionSwarmMemberStateWaiting SessionSwarmMemberState = "waiting"
	SessionSwarmMemberStateStopped SessionSwarmMemberState = "stopped"
	SessionSwarmMemberStateKilled  SessionSwarmMemberState = "killed"
)

func ParseSessionSwarmMemberState(s string) (SessionSwarmMemberState, bool) {
	switch SessionSwarmMemberState(s) {
	case SessionSwarmMemberStateWorking, SessionSwarmMemberStateWaiting, SessionSwarmMemberStateStopped, SessionSwarmMemberStateKilled:
		return SessionSwarmMemberState(s), true
	default:
		return "", false
	}
}

func (s *SessionSwarmMemberState) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "SessionSwarmMemberState", ParseSessionSwarmMemberState, s)
}

type SessionSwarmMember struct {
	Name           string                  `json:"name"`
	ConversationId string                  `json:"conversationId"`
	Role           SessionSwarmRole        `json:"role"`
	State          SessionSwarmMemberState `json:"state"`
	WakeMode       *string                 `json:"wakeMode,omitempty"`
	WaitSince      *int64                  `json:"waitSince,omitempty"`
	Model          *string                 `json:"model,omitempty"`
	WorkspaceMode  *string                 `json:"workspaceMode,omitempty"`
	Workspace      *string                 `json:"workspace,omitempty"`
	DiffAdded      *int64                  `json:"diffAdded,omitempty"`
	DiffRemoved    *int64                  `json:"diffRemoved,omitempty"`
	Task           *string                 `json:"task,omitempty"`
}

type SessionSwarmThread struct {
	Id      string   `json:"id"`
	Title   string   `json:"title"`
	Goal    *string  `json:"goal,omitempty"`
	Members []string `json:"members"`
}

func (t SessionSwarmThread) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmThread
	cp := alias(t)
	cp.Members = protocol.NonNilSlice(cp.Members)
	return json.Marshal(cp)
}

type SessionSwarmOverview struct {
	GoalTitle *string              `json:"goalTitle,omitempty"`
	GoalLine  *string              `json:"goalLine,omitempty"`
	Threads   []SessionSwarmThread `json:"threads"`
	Tasks     map[string]string    `json:"tasks"`
}

func (o SessionSwarmOverview) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmOverview
	cp := alias(o)
	cp.Threads = protocol.NonNilSlice(cp.Threads)
	cp.Tasks = protocol.NonNilMap(cp.Tasks)
	return json.Marshal(cp)
}

type SessionSwarmMessage struct {
	Seq   int64   `json:"seq"`
	Agent string  `json:"agent"`
	Text  string  `json:"text"`
	Time  string  `json:"time"`
	Kind  *string `json:"kind,omitempty"`
}

type SessionSwarmState struct {
	SwarmId       string                `json:"swarmId"`
	Title         *string               `json:"title,omitempty"`
	WorkingCount  int64                 `json:"workingCount"`
	ActiveCount   int64                 `json:"activeCount"`
	Members       []SessionSwarmMember  `json:"members"`
	Overview      *SessionSwarmOverview `json:"overview,omitempty"`
	Messages      []SessionSwarmMessage `json:"messages"`
	TotalMessages int64                 `json:"totalMessages"`
}

func (s SessionSwarmState) MarshalJSON() ([]byte, error) {
	type alias SessionSwarmState
	cp := alias(s)
	cp.Members = protocol.NonNilSlice(cp.Members)
	cp.Messages = protocol.NonNilSlice(cp.Messages)
	return json.Marshal(cp)
}
