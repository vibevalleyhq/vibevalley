package protocol

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ResourceUriError is returned when a vv:// URI or pattern is malformed or unrecognized.
type ResourceUriError struct {
	URI    string
	Reason string
}

func (e *ResourceUriError) Error() string {
	return fmt.Sprintf("invalid resource URI `%s`: %s", e.URI, e.Reason)
}

// AgentChildKind discriminates AgentChild.
type AgentChildKind string

const (
	AgentChildKindProfile AgentChildKind = "profile"
	AgentChildKindMemory  AgentChildKind = "memory"
	AgentChildKindSkill   AgentChildKind = "skill"
)

// AgentChild is a sub-resource under vv://agent/{id}/...
type AgentChild struct {
	Kind  AgentChildKind
	Value string
}

func AgentChildProfile() AgentChild         { return AgentChild{Kind: AgentChildKindProfile} }
func AgentChildMemory(id string) AgentChild { return AgentChild{Kind: AgentChildKindMemory, Value: id} }
func AgentChildSkill(name string) AgentChild {
	return AgentChild{Kind: AgentChildKindSkill, Value: name}
}

// NoteChildKind discriminates NoteChild.
type NoteChildKind string

const (
	NoteChildKindBlock      NoteChildKind = "block"
	NoteChildKindRow        NoteChildKind = "row"
	NoteChildKindView       NoteChildKind = "view"
	NoteChildKindAsset      NoteChildKind = "asset"
	NoteChildKindVersion    NoteChildKind = "version"
	NoteChildKindSuggestion NoteChildKind = "suggestion"
	NoteChildKindLinks      NoteChildKind = "links"
)

// NoteChild is a sub-resource under vv://note/{id}/...
type NoteChild struct {
	Kind    NoteChildKind
	Value   string
	Version uint32
}

func NoteChildBlock(id string) NoteChild   { return NoteChild{Kind: NoteChildKindBlock, Value: id} }
func NoteChildRow(id string) NoteChild     { return NoteChild{Kind: NoteChildKindRow, Value: id} }
func NoteChildView(id string) NoteChild    { return NoteChild{Kind: NoteChildKindView, Value: id} }
func NoteChildAsset(path string) NoteChild { return NoteChild{Kind: NoteChildKindAsset, Value: path} }
func NoteChildVersion(v uint32) NoteChild  { return NoteChild{Kind: NoteChildKindVersion, Version: v} }
func NoteChildSuggestion(id string) NoteChild {
	return NoteChild{Kind: NoteChildKindSuggestion, Value: id}
}
func NoteChildLinks() NoteChild { return NoteChild{Kind: NoteChildKindLinks} }

// IssueChildKind discriminates IssueChild.
type IssueChildKind string

const (
	IssueChildKindComment  IssueChildKind = "comment"
	IssueChildKindRun      IssueChildKind = "run"
	IssueChildKindCheck    IssueChildKind = "check"
	IssueChildKindDelivery IssueChildKind = "delivery"
)

// IssueChild is a sub-resource under vv://issue/{id}/...
type IssueChild struct {
	Kind  IssueChildKind
	Value string
}

func IssueChildComment(id string) IssueChild {
	return IssueChild{Kind: IssueChildKindComment, Value: id}
}
func IssueChildRun(id string) IssueChild   { return IssueChild{Kind: IssueChildKindRun, Value: id} }
func IssueChildCheck(id string) IssueChild { return IssueChild{Kind: IssueChildKindCheck, Value: id} }
func IssueChildDelivery() IssueChild       { return IssueChild{Kind: IssueChildKindDelivery} }

// SessionChildKind discriminates SessionChild.
type SessionChildKind string

const (
	SessionChildKindTrajectory SessionChildKind = "trajectory"
	SessionChildKindEvent      SessionChildKind = "event"
	SessionChildKindWorkspace  SessionChildKind = "workspace"
)

// SessionChild is a sub-resource under vv://session/{id}/...
type SessionChild struct {
	Kind SessionChildKind
	Seq  int64
}

func SessionChildTrajectory() SessionChild { return SessionChild{Kind: SessionChildKindTrajectory} }
func SessionChildEvent(seq int64) SessionChild {
	return SessionChild{Kind: SessionChildKindEvent, Seq: seq}
}
func SessionChildWorkspace() SessionChild { return SessionChild{Kind: SessionChildKindWorkspace} }

// ChannelChildKind discriminates ChannelChild.
type ChannelChildKind string

const (
	ChannelChildKindMessages ChannelChildKind = "messages"
	ChannelChildKindMessage  ChannelChildKind = "message"
	ChannelChildKindThread   ChannelChildKind = "thread"
)

// ChannelChild is a sub-resource under vv://channel/{id}/...
type ChannelChild struct {
	Kind   ChannelChildKind
	Number int64
	Thread string
}

func ChannelChildMessages() ChannelChild { return ChannelChild{Kind: ChannelChildKindMessages} }
func ChannelChildMessage(n int64) ChannelChild {
	return ChannelChild{Kind: ChannelChildKindMessage, Number: n}
}
func ChannelChildThread(id string) ChannelChild {
	return ChannelChild{Kind: ChannelChildKindThread, Thread: id}
}

// MachineChildKind discriminates MachineChild.
type MachineChildKind string

const (
	MachineChildKindRuntime  MachineChildKind = "runtime"
	MachineChildKindSessions MachineChildKind = "sessions"
)

// MachineChild is a sub-resource under vv://machine/{m}/...
type MachineChild struct {
	Kind    MachineChildKind
	Runtime string
}

func MachineChildRuntime(r string) MachineChild {
	return MachineChild{Kind: MachineChildKindRuntime, Runtime: r}
}
func MachineChildSessions() MachineChild { return MachineChild{Kind: MachineChildKindSessions} }

// PullSection is a pull request snapshot section (checks, reviews, comments).
type PullSection string

const (
	PullSectionChecks   PullSection = "checks"
	PullSectionReviews  PullSection = "reviews"
	PullSectionComments PullSection = "comments"
)

var AllPullSections = []PullSection{
	PullSectionChecks,
	PullSectionReviews,
	PullSectionComments,
}

func ParsePullSection(s string) (PullSection, bool) {
	switch PullSection(s) {
	case PullSectionChecks, PullSectionReviews, PullSectionComments:
		return PullSection(s), true
	default:
		return "", false
	}
}

func (p *PullSection) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "PullSection", ParsePullSection, p)
}

// RepoChildKind discriminates RepoChild.
type RepoChildKind string

const (
	RepoChildKindWorktree RepoChildKind = "worktree"
	RepoChildKindPull     RepoChildKind = "pull"
	RepoChildKindMemory   RepoChildKind = "memory"
)

// RepoChild is a sub-resource under vv://repo/{name}/...
type RepoChild struct {
	Kind    RepoChildKind
	Value   string // Worktree branch or Memory id
	Number  int64
	Section *PullSection
}

func RepoChildWorktree(branch string) RepoChild {
	return RepoChild{Kind: RepoChildKindWorktree, Value: branch}
}
func RepoChildPull(number int64, section *PullSection) RepoChild {
	return RepoChild{Kind: RepoChildKindPull, Number: number, Section: section}
}
func RepoChildMemory(id string) RepoChild { return RepoChild{Kind: RepoChildKindMemory, Value: id} }

// AbsentKind identifies legacy absent resources (vv://trigger/{id}, vv://envelope/{id})
// that parse cleanly and resolve as missing rather than invalid URI.
type AbsentKind string

const (
	AbsentKindTrigger  AbsentKind = "trigger"
	AbsentKindEnvelope AbsentKind = "envelope"
)

var AllAbsentKinds = []AbsentKind{
	AbsentKindTrigger,
	AbsentKindEnvelope,
}

func ParseAbsentKind(s string) (AbsentKind, bool) {
	switch AbsentKind(s) {
	case AbsentKindTrigger, AbsentKindEnvelope:
		return AbsentKind(s), true
	default:
		return "", false
	}
}

func (k *AbsentKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AbsentKind", ParseAbsentKind, k)
}

// ResourceUriKind discriminates ResourceUri.
type ResourceUriKind string

const (
	ResourceUriKindUserMemory ResourceUriKind = "userMemory"
	ResourceUriKindSetting    ResourceUriKind = "setting"
	ResourceUriKindAgent      ResourceUriKind = "agent"
	ResourceUriKindNote       ResourceUriKind = "note"
	ResourceUriKindIssues     ResourceUriKind = "issues"
	ResourceUriKindIssue      ResourceUriKind = "issue"
	ResourceUriKindSession    ResourceUriKind = "session"
	ResourceUriKindChannel    ResourceUriKind = "channel"
	ResourceUriKindMachine    ResourceUriKind = "machine"
	ResourceUriKindRuntime    ResourceUriKind = "runtime"
	ResourceUriKindMcp        ResourceUriKind = "mcp"
	ResourceUriKindProvider   ResourceUriKind = "provider"
	ResourceUriKindRepo       ResourceUriKind = "repo"
	ResourceUriKindGithubPull ResourceUriKind = "githubPull"
	ResourceUriKindAttachment ResourceUriKind = "attachment"
	ResourceUriKindCron       ResourceUriKind = "cron"
	ResourceUriKindConnector  ResourceUriKind = "connector"
	ResourceUriKindAbsent     ResourceUriKind = "absent"
)

// ResourceUri is a canonical typed vv:// resource address.
type ResourceUri struct {
	Kind         ResourceUriKind
	ID           string // UserMemory.id, Agent.id, Note.id, Issue.id, Session.id, Channel.id, Machine.id, Runtime.id, Provider.id, Attachment.id, Cron.id, Connector.id, Absent.id
	Key          string // Setting.key
	Server       string // Mcp.server
	Name         string // Repo.name
	Repo         string // GithubPull.repo
	Number       int64  // GithubPull.number
	Section      *PullSection
	AbsentKind   AbsentKind
	AgentChild   *AgentChild
	NoteChild    *NoteChild
	IssueChild   *IssueChild
	SessionChild *SessionChild
	ChannelChild *ChannelChild
	MachineChild *MachineChild
	RepoChild    *RepoChild
}

// ResourceCallerKind discriminates ResourceCaller.
type ResourceCallerKind string

const (
	ResourceCallerKindUser          ResourceCallerKind = "user"
	ResourceCallerKindOrchestrator  ResourceCallerKind = "orchestrator"
	ResourceCallerKindHelper        ResourceCallerKind = "helper"
	ResourceCallerKindLocalReadOnly ResourceCallerKind = "localReadOnly"
)

// ResourceCaller is the caller identity used by ResourceUri.CanRead to enforce visibility in one place.
type ResourceCaller struct {
	Kind            ResourceCallerKind
	SessionID       string
	AgentID         *string
	AllowedChannels []string
}

func ResourceCallerUser() ResourceCaller {
	return ResourceCaller{Kind: ResourceCallerKindUser}
}

func ResourceCallerOrchestrator(agentID *string) ResourceCaller {
	return ResourceCaller{Kind: ResourceCallerKindOrchestrator, AgentID: agentID}
}

func ResourceCallerHelper(sessionID string, agentID *string, allowedChannels []string) ResourceCaller {
	return ResourceCaller{
		Kind:            ResourceCallerKindHelper,
		SessionID:       sessionID,
		AgentID:         agentID,
		AllowedChannels: allowedChannels,
	}
}

func ResourceCallerLocalReadOnly() ResourceCaller {
	return ResourceCaller{Kind: ResourceCallerKindLocalReadOnly}
}

// ParseResourceUri parses a vv:// URI string into a typed ResourceUri.
func ParseResourceUri(uri string) (ResourceUri, error) {
	mkErr := func(reason string) error {
		return &ResourceUriError{URI: uri, Reason: reason}
	}
	if !strings.HasPrefix(uri, "vv://") {
		return ResourceUri{}, mkErr("missing `vv://` scheme")
	}
	rest := strings.TrimPrefix(uri, "vv://")
	if rest == "" {
		return ResourceUri{}, mkErr("empty resource path")
	}
	if strings.ContainsAny(rest, "?@") {
		return ResourceUri{}, mkErr("query strings and userinfo are not allowed")
	}
	rawSegments := strings.Split(rest, "/")
	for _, s := range rawSegments {
		if s == "" {
			return ResourceUri{}, mkErr("empty path segment")
		}
	}
	head := rawSegments[0]
	if strings.ContainsRune(head, '#') {
		return ResourceUri{}, mkErr("fragment not allowed in resource kind")
	}
	parts := make([]string, 0, len(rawSegments)-1)
	for idx, seg := range rawSegments[1:] {
		// Allow #<digits> only as an issue number ref (vv://issue/#312).
		if strings.ContainsRune(seg, '#') && !(head == "issue" && idx == 0 && isIssueNumberRef(seg)) {
			return ResourceUri{}, mkErr("fragment not allowed in path segment")
		}
		decoded, ok := percentDecode(seg)
		if !ok {
			return ResourceUri{}, mkErr("invalid percent-encoding")
		}
		parts = append(parts, decoded)
	}

	switch head {
	case "user":
		if len(parts) == 2 && parts[0] == "memories" {
			return ResourceUri{Kind: ResourceUriKindUserMemory, ID: parts[1]}, nil
		}
	case "setting":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindSetting, Key: parts[0]}, nil
		}
	case "agent":
		switch len(parts) {
		case 1:
			return ResourceUri{Kind: ResourceUriKindAgent, ID: parts[0]}, nil
		case 2:
			if parts[1] == "profile" {
				c := AgentChildProfile()
				return ResourceUri{Kind: ResourceUriKindAgent, ID: parts[0], AgentChild: &c}, nil
			}
		case 3:
			if parts[1] == "memories" {
				c := AgentChildMemory(parts[2])
				return ResourceUri{Kind: ResourceUriKindAgent, ID: parts[0], AgentChild: &c}, nil
			}
			if parts[1] == "skills" {
				c := AgentChildSkill(parts[2])
				return ResourceUri{Kind: ResourceUriKindAgent, ID: parts[0], AgentChild: &c}, nil
			}
		}
	case "note":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindNote, ID: parts[0]}, nil
		}
		if len(parts) == 2 && parts[1] == "links" {
			c := NoteChildLinks()
			return ResourceUri{Kind: ResourceUriKindNote, ID: parts[0], NoteChild: &c}, nil
		}
		if len(parts) >= 3 && (parts[1] == "assets" || parts[1] == "asset") {
			restParts := parts[2:]
			for _, seg := range restParts {
				if seg == "." || seg == ".." {
					return ResourceUri{}, mkErr("path traversal segment is not allowed in note asset path")
				}
			}
			c := NoteChildAsset(strings.Join(restParts, "/"))
			return ResourceUri{Kind: ResourceUriKindNote, ID: parts[0], NoteChild: &c}, nil
		}
		if len(parts) == 3 {
			switch parts[1] {
			case "blocks":
				c := NoteChildBlock(parts[2])
				return ResourceUri{Kind: ResourceUriKindNote, ID: parts[0], NoteChild: &c}, nil
			case "rows":
				c := NoteChildRow(parts[2])
				return ResourceUri{Kind: ResourceUriKindNote, ID: parts[0], NoteChild: &c}, nil
			case "views":
				c := NoteChildView(parts[2])
				return ResourceUri{Kind: ResourceUriKindNote, ID: parts[0], NoteChild: &c}, nil
			case "versions":
				ver, err := strconv.ParseUint(parts[2], 10, 32)
				if err != nil || ver == 0 {
					return ResourceUri{}, mkErr("invalid note version")
				}
				c := NoteChildVersion(uint32(ver))
				return ResourceUri{Kind: ResourceUriKindNote, ID: parts[0], NoteChild: &c}, nil
			case "suggestions":
				c := NoteChildSuggestion(parts[2])
				return ResourceUri{Kind: ResourceUriKindNote, ID: parts[0], NoteChild: &c}, nil
			}
		}
	case "issues":
		if len(parts) == 0 {
			return ResourceUri{Kind: ResourceUriKindIssues}, nil
		}
	case "issue":
		switch len(parts) {
		case 1:
			return ResourceUri{Kind: ResourceUriKindIssue, ID: parts[0]}, nil
		case 2:
			if parts[1] == "delivery" {
				c := IssueChildDelivery()
				return ResourceUri{Kind: ResourceUriKindIssue, ID: parts[0], IssueChild: &c}, nil
			}
		case 3:
			switch parts[1] {
			case "comments":
				c := IssueChildComment(parts[2])
				return ResourceUri{Kind: ResourceUriKindIssue, ID: parts[0], IssueChild: &c}, nil
			case "runs":
				c := IssueChildRun(parts[2])
				return ResourceUri{Kind: ResourceUriKindIssue, ID: parts[0], IssueChild: &c}, nil
			case "checks":
				c := IssueChildCheck(parts[2])
				return ResourceUri{Kind: ResourceUriKindIssue, ID: parts[0], IssueChild: &c}, nil
			}
		}
	case "session":
		switch len(parts) {
		case 1:
			return ResourceUri{Kind: ResourceUriKindSession, ID: parts[0]}, nil
		case 2:
			switch parts[1] {
			case "trajectory":
				c := SessionChildTrajectory()
				return ResourceUri{Kind: ResourceUriKindSession, ID: parts[0], SessionChild: &c}, nil
			case "workspace":
				c := SessionChildWorkspace()
				return ResourceUri{Kind: ResourceUriKindSession, ID: parts[0], SessionChild: &c}, nil
			}
		case 3:
			if parts[1] == "events" {
				seq, err := strconv.ParseInt(parts[2], 10, 64)
				if err != nil || seq < 0 {
					return ResourceUri{}, mkErr("invalid event seq")
				}
				c := SessionChildEvent(seq)
				return ResourceUri{Kind: ResourceUriKindSession, ID: parts[0], SessionChild: &c}, nil
			}
		}
	case "channel":
		switch len(parts) {
		case 1:
			return ResourceUri{Kind: ResourceUriKindChannel, ID: parts[0]}, nil
		case 2:
			if parts[1] == "messages" {
				c := ChannelChildMessages()
				return ResourceUri{Kind: ResourceUriKindChannel, ID: parts[0], ChannelChild: &c}, nil
			}
		case 3:
			switch parts[1] {
			case "messages":
				number, err := strconv.ParseInt(parts[2], 10, 64)
				if err != nil || number <= 0 {
					return ResourceUri{}, mkErr("invalid message number")
				}
				c := ChannelChildMessage(number)
				return ResourceUri{Kind: ResourceUriKindChannel, ID: parts[0], ChannelChild: &c}, nil
			case "threads":
				c := ChannelChildThread(parts[2])
				return ResourceUri{Kind: ResourceUriKindChannel, ID: parts[0], ChannelChild: &c}, nil
			}
		}
	case "machine":
		switch len(parts) {
		case 1:
			return ResourceUri{Kind: ResourceUriKindMachine, ID: parts[0]}, nil
		case 2:
			if parts[1] == "sessions" {
				c := MachineChildSessions()
				return ResourceUri{Kind: ResourceUriKindMachine, ID: parts[0], MachineChild: &c}, nil
			}
		case 3:
			if parts[1] == "runtimes" {
				c := MachineChildRuntime(parts[2])
				return ResourceUri{Kind: ResourceUriKindMachine, ID: parts[0], MachineChild: &c}, nil
			}
		}
	case "runtime":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindRuntime, ID: parts[0]}, nil
		}
	case "mcp":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindMcp, Server: parts[0]}, nil
		}
	case "provider":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindProvider, ID: parts[0]}, nil
		}
	case "repo":
		switch len(parts) {
		case 1:
			return ResourceUri{Kind: ResourceUriKindRepo, Name: parts[0]}, nil
		case 3:
			switch parts[1] {
			case "worktrees":
				c := RepoChildWorktree(parts[2])
				return ResourceUri{Kind: ResourceUriKindRepo, Name: parts[0], RepoChild: &c}, nil
			case "pulls":
				number, err := strconv.ParseInt(parts[2], 10, 64)
				if err != nil || number <= 0 {
					return ResourceUri{}, mkErr("invalid pull number")
				}
				c := RepoChildPull(number, nil)
				return ResourceUri{Kind: ResourceUriKindRepo, Name: parts[0], RepoChild: &c}, nil
			case "memories":
				c := RepoChildMemory(parts[2])
				return ResourceUri{Kind: ResourceUriKindRepo, Name: parts[0], RepoChild: &c}, nil
			}
		case 4:
			if parts[1] == "pulls" {
				number, err := strconv.ParseInt(parts[2], 10, 64)
				if err != nil || number <= 0 {
					return ResourceUri{}, mkErr("invalid pull number")
				}
				sec, ok := ParsePullSection(parts[3])
				if !ok {
					return ResourceUri{}, mkErr("unknown pull section")
				}
				c := RepoChildPull(number, &sec)
				return ResourceUri{Kind: ResourceUriKindRepo, Name: parts[0], RepoChild: &c}, nil
			}
		}
	case "github":
		switch len(parts) {
		case 3:
			if parts[1] == "pulls" {
				number, err := strconv.ParseInt(parts[2], 10, 64)
				if err != nil || number <= 0 {
					return ResourceUri{}, mkErr("invalid pull number")
				}
				return ResourceUri{Kind: ResourceUriKindGithubPull, Repo: parts[0], Number: number}, nil
			}
		case 4:
			if parts[1] == "pulls" {
				number, err := strconv.ParseInt(parts[2], 10, 64)
				if err != nil || number <= 0 {
					return ResourceUri{}, mkErr("invalid pull number")
				}
				sec, ok := ParsePullSection(parts[3])
				if !ok {
					return ResourceUri{}, mkErr("unknown pull section")
				}
				return ResourceUri{Kind: ResourceUriKindGithubPull, Repo: parts[0], Number: number, Section: &sec}, nil
			}
			if parts[2] == "pulls" {
				number, err := strconv.ParseInt(parts[3], 10, 64)
				if err != nil || number <= 0 {
					return ResourceUri{}, mkErr("invalid pull number")
				}
				return ResourceUri{Kind: ResourceUriKindGithubPull, Repo: parts[0] + "/" + parts[1], Number: number}, nil
			}
		case 5:
			if parts[2] == "pulls" {
				number, err := strconv.ParseInt(parts[3], 10, 64)
				if err != nil || number <= 0 {
					return ResourceUri{}, mkErr("invalid pull number")
				}
				sec, ok := ParsePullSection(parts[4])
				if !ok {
					return ResourceUri{}, mkErr("unknown pull section")
				}
				return ResourceUri{Kind: ResourceUriKindGithubPull, Repo: parts[0] + "/" + parts[1], Number: number, Section: &sec}, nil
			}
		}
	case "attachment":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindAttachment, ID: parts[0]}, nil
		}
	case "cron":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindCron, ID: parts[0]}, nil
		}
	case "connector":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindConnector, ID: parts[0]}, nil
		}
	case "trigger":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindAbsent, AbsentKind: AbsentKindTrigger, ID: parts[0]}, nil
		}
	case "envelope":
		if len(parts) == 1 {
			return ResourceUri{Kind: ResourceUriKindAbsent, AbsentKind: AbsentKindEnvelope, ID: parts[0]}, nil
		}
	}

	return ResourceUri{}, mkErr("unrecognized resource address")
}

// ToURI formats this resource address as a canonical vv:// URI string.
func (r ResourceUri) ToURI() string {
	return r.String()
}

// String implements fmt.Stringer, formatting the canonical vv:// URI string.
func (r ResourceUri) String() string {
	var b strings.Builder
	b.WriteString("vv://")
	for i, seg := range r.segments() {
		if i > 0 {
			b.WriteByte('/')
		}
		if i == 0 || (r.Kind == ResourceUriKindIssue && i == 1 && isIssueNumberRef(seg)) {
			b.WriteString(seg)
		} else {
			writePercentEncoded(&b, seg)
		}
	}
	return b.String()
}

// ResourceUriFromEntity bridges a legacy (EntityKind, id) pair to its canonical ResourceUri.
func ResourceUriFromEntity(kind EntityKind, id string) (ResourceUri, bool) {
	if id == "" {
		return ResourceUri{}, false
	}
	switch kind {
	case EntityKindChannel:
		return ResourceUri{Kind: ResourceUriKindChannel, ID: id}, true
	case EntityKindMessage:
		channel, numStr, ok := strings.Cut(id, ":")
		if !ok {
			return ResourceUri{}, false
		}
		number, err := strconv.ParseInt(numStr, 10, 64)
		if err != nil || number <= 0 {
			return ResourceUri{}, false
		}
		c := ChannelChildMessage(number)
		return ResourceUri{Kind: ResourceUriKindChannel, ID: channel, ChannelChild: &c}, true
	case EntityKindIssue:
		return ResourceUri{Kind: ResourceUriKindIssue, ID: id}, true
	case EntityKindProject:
		return ResourceUri{Kind: ResourceUriKindRepo, Name: id}, true
	case EntityKindNote:
		return ResourceUri{Kind: ResourceUriKindNote, ID: id}, true
	case EntityKindSession:
		return ResourceUri{Kind: ResourceUriKindSession, ID: id}, true
	case EntityKindPull:
		idx := strings.LastIndexByte(id, '#')
		if idx < 0 {
			return ResourceUri{}, false
		}
		repo := id[:idx]
		number, err := strconv.ParseInt(id[idx+1:], 10, 64)
		if err != nil || number <= 0 {
			return ResourceUri{}, false
		}
		c := RepoChildPull(number, nil)
		return ResourceUri{Kind: ResourceUriKindRepo, Name: repo, RepoChild: &c}, true
	default:
		return ResourceUri{}, false
	}
}

// ToEntity returns the legacy (EntityKind, id) pair corresponding to this resource, if any.
func (r ResourceUri) ToEntity() (EntityKind, string, bool) {
	switch r.Kind {
	case ResourceUriKindChannel:
		if r.ChannelChild == nil {
			return EntityKindChannel, r.ID, true
		}
		if r.ChannelChild.Kind == ChannelChildKindMessage {
			return EntityKindMessage, fmt.Sprintf("%s:%d", r.ID, r.ChannelChild.Number), true
		}
		return "", "", false
	case ResourceUriKindIssue:
		if r.IssueChild == nil {
			return EntityKindIssue, r.ID, true
		}
		return "", "", false
	case ResourceUriKindRepo:
		if r.RepoChild == nil {
			return EntityKindProject, r.Name, true
		}
		if r.RepoChild.Kind == RepoChildKindPull && r.RepoChild.Section == nil {
			return EntityKindPull, fmt.Sprintf("%s#%d", r.Name, r.RepoChild.Number), true
		}
		return "", "", false
	case ResourceUriKindGithubPull:
		if r.Section == nil {
			return EntityKindPull, fmt.Sprintf("%s#%d", r.Repo, r.Number), true
		}
		return "", "", false
	case ResourceUriKindNote:
		if r.NoteChild == nil {
			return EntityKindNote, r.ID, true
		}
		return "", "", false
	case ResourceUriKindSession:
		if r.SessionChild == nil {
			return EntityKindSession, r.ID, true
		}
		return "", "", false
	default:
		return "", "", false
	}
}

// EntityKind returns the legacy EntityKind corresponding to this resource, if any.
func (r ResourceUri) EntityKind() (EntityKind, bool) {
	switch r.Kind {
	case ResourceUriKindChannel:
		if r.ChannelChild != nil && r.ChannelChild.Kind == ChannelChildKindMessage {
			return EntityKindMessage, true
		}
		return EntityKindChannel, true
	case ResourceUriKindIssue:
		return EntityKindIssue, true
	case ResourceUriKindRepo:
		if r.RepoChild != nil && r.RepoChild.Kind == RepoChildKindPull {
			return EntityKindPull, true
		}
		return EntityKindProject, true
	case ResourceUriKindGithubPull:
		return EntityKindPull, true
	case ResourceUriKindNote:
		return EntityKindNote, true
	case ResourceUriKindSession:
		return EntityKindSession, true
	default:
		return "", false
	}
}

// IsRedacted reports whether reads of this resource must redact secrets (setting/*, provider/*).
func (r ResourceUri) IsRedacted() bool {
	return r.Kind == ResourceUriKindSetting || r.Kind == ResourceUriKindProvider
}

// CanRead performs the centralized visibility check following containment rules.
func (r ResourceUri) CanRead(caller ResourceCaller) bool {
	switch caller.Kind {
	case ResourceCallerKindUser:
		return true
	case ResourceCallerKindLocalReadOnly:
		return r.Kind == ResourceUriKindIssues || (r.Kind == ResourceUriKindIssue && r.IssueChild == nil)
	case ResourceCallerKindOrchestrator:
		switch r.Kind {
		case ResourceUriKindUserMemory:
			return false
		case ResourceUriKindAgent:
			if r.AgentChild != nil && r.AgentChild.Kind == AgentChildKindMemory {
				return caller.AgentID != nil && *caller.AgentID == r.ID
			}
			return true
		default:
			return true
		}
	case ResourceCallerKindHelper:
		switch r.Kind {
		case ResourceUriKindIssues,
			ResourceUriKindIssue,
			ResourceUriKindNote,
			ResourceUriKindRepo,
			ResourceUriKindGithubPull,
			ResourceUriKindMachine,
			ResourceUriKindRuntime,
			ResourceUriKindAttachment,
			ResourceUriKindAbsent:
			return true
		case ResourceUriKindSession:
			return r.ID == caller.SessionID
		case ResourceUriKindChannel:
			for _, c := range caller.AllowedChannels {
				if c == r.ID {
					return true
				}
			}
			return false
		case ResourceUriKindAgent:
			if r.AgentChild != nil && r.AgentChild.Kind == AgentChildKindMemory {
				return caller.AgentID != nil && *caller.AgentID == r.ID
			}
			return true
		case ResourceUriKindUserMemory,
			ResourceUriKindSetting,
			ResourceUriKindProvider,
			ResourceUriKindMcp,
			ResourceUriKindCron,
			ResourceUriKindConnector:
			return false
		default:
			return false
		}
	default:
		return false
	}
}

func (r ResourceUri) segments() []string {
	switch r.Kind {
	case ResourceUriKindUserMemory:
		return []string{"user", "memories", r.ID}
	case ResourceUriKindSetting:
		return []string{"setting", r.Key}
	case ResourceUriKindAgent:
		v := []string{"agent", r.ID}
		if r.AgentChild != nil {
			switch r.AgentChild.Kind {
			case AgentChildKindProfile:
				v = append(v, "profile")
			case AgentChildKindMemory:
				v = append(v, "memories", r.AgentChild.Value)
			case AgentChildKindSkill:
				v = append(v, "skills", r.AgentChild.Value)
			}
		}
		return v
	case ResourceUriKindNote:
		v := []string{"note", r.ID}
		if r.NoteChild != nil {
			switch r.NoteChild.Kind {
			case NoteChildKindBlock:
				v = append(v, "blocks", r.NoteChild.Value)
			case NoteChildKindRow:
				v = append(v, "rows", r.NoteChild.Value)
			case NoteChildKindView:
				v = append(v, "views", r.NoteChild.Value)
			case NoteChildKindAsset:
				v = append(v, "assets")
				v = append(v, strings.Split(r.NoteChild.Value, "/")...)
			case NoteChildKindVersion:
				v = append(v, "versions", strconv.FormatUint(uint64(r.NoteChild.Version), 10))
			case NoteChildKindSuggestion:
				v = append(v, "suggestions", r.NoteChild.Value)
			case NoteChildKindLinks:
				v = append(v, "links")
			}
		}
		return v
	case ResourceUriKindIssues:
		return []string{"issues"}
	case ResourceUriKindIssue:
		v := []string{"issue", r.ID}
		if r.IssueChild != nil {
			switch r.IssueChild.Kind {
			case IssueChildKindComment:
				v = append(v, "comments", r.IssueChild.Value)
			case IssueChildKindRun:
				v = append(v, "runs", r.IssueChild.Value)
			case IssueChildKindCheck:
				v = append(v, "checks", r.IssueChild.Value)
			case IssueChildKindDelivery:
				v = append(v, "delivery")
			}
		}
		return v
	case ResourceUriKindSession:
		v := []string{"session", r.ID}
		if r.SessionChild != nil {
			switch r.SessionChild.Kind {
			case SessionChildKindTrajectory:
				v = append(v, "trajectory")
			case SessionChildKindEvent:
				v = append(v, "events", strconv.FormatInt(r.SessionChild.Seq, 10))
			case SessionChildKindWorkspace:
				v = append(v, "workspace")
			}
		}
		return v
	case ResourceUriKindChannel:
		v := []string{"channel", r.ID}
		if r.ChannelChild != nil {
			switch r.ChannelChild.Kind {
			case ChannelChildKindMessages:
				v = append(v, "messages")
			case ChannelChildKindMessage:
				v = append(v, "messages", strconv.FormatInt(r.ChannelChild.Number, 10))
			case ChannelChildKindThread:
				v = append(v, "threads", r.ChannelChild.Thread)
			}
		}
		return v
	case ResourceUriKindMachine:
		v := []string{"machine", r.ID}
		if r.MachineChild != nil {
			switch r.MachineChild.Kind {
			case MachineChildKindRuntime:
				v = append(v, "runtimes", r.MachineChild.Runtime)
			case MachineChildKindSessions:
				v = append(v, "sessions")
			}
		}
		return v
	case ResourceUriKindRuntime:
		return []string{"runtime", r.ID}
	case ResourceUriKindMcp:
		return []string{"mcp", r.Server}
	case ResourceUriKindProvider:
		return []string{"provider", r.ID}
	case ResourceUriKindRepo:
		v := []string{"repo", r.Name}
		if r.RepoChild != nil {
			switch r.RepoChild.Kind {
			case RepoChildKindWorktree:
				v = append(v, "worktrees", r.RepoChild.Value)
			case RepoChildKindPull:
				v = append(v, "pulls", strconv.FormatInt(r.RepoChild.Number, 10))
				if r.RepoChild.Section != nil {
					v = append(v, string(*r.RepoChild.Section))
				}
			case RepoChildKindMemory:
				v = append(v, "memories", r.RepoChild.Value)
			}
		}
		return v
	case ResourceUriKindGithubPull:
		v := []string{"github"}
		v = append(v, strings.Split(r.Repo, "/")...)
		v = append(v, "pulls", strconv.FormatInt(r.Number, 10))
		if r.Section != nil {
			v = append(v, string(*r.Section))
		}
		return v
	case ResourceUriKindAttachment:
		return []string{"attachment", r.ID}
	case ResourceUriKindCron:
		return []string{"cron", r.ID}
	case ResourceUriKindConnector:
		return []string{"connector", r.ID}
	case ResourceUriKindAbsent:
		return []string{string(r.AbsentKind), r.ID}
	default:
		return nil
	}
}

type patternSegKind uint8

const (
	patternSegLiteral patternSegKind = iota
	patternSegAnyOne
	patternSegAnyMany
)

type patternSeg struct {
	kind patternSegKind
	lit  string
}

// ResourcePattern is a glob-like pattern over vv:// resource paths (e.g. issue/*, note/n1/**).
// Supports literal segments, * (single segment), and trailing ** (zero or more segments).
type ResourcePattern struct {
	segments []patternSeg
}

// ParseResourcePattern parses a resource URI pattern.
func ParseResourcePattern(pattern string) (ResourcePattern, error) {
	mkErr := func(reason string) error {
		return &ResourceUriError{URI: pattern, Reason: reason}
	}
	rest := strings.TrimPrefix(pattern, "vv://")
	if rest == "" {
		return ResourcePattern{}, mkErr("empty pattern")
	}
	raw := strings.Split(rest, "/")
	for _, s := range raw {
		if s == "" {
			return ResourcePattern{}, mkErr("empty pattern segment")
		}
	}
	segments := make([]patternSeg, 0, len(raw))
	for idx, seg := range raw {
		switch seg {
		case "*":
			segments = append(segments, patternSeg{kind: patternSegAnyOne})
		case "**":
			if idx+1 != len(raw) {
				return ResourcePattern{}, mkErr("`**` wildcard must be the final segment")
			}
			segments = append(segments, patternSeg{kind: patternSegAnyMany})
		default:
			segments = append(segments, patternSeg{kind: patternSegLiteral, lit: seg})
		}
	}
	return ResourcePattern{segments: segments}, nil
}

// Matches reports whether uri matches this ResourcePattern.
func (p ResourcePattern) Matches(uri ResourceUri) bool {
	target := uri.segments()
	for i, pat := range p.segments {
		switch pat.kind {
		case patternSegAnyMany:
			return true
		case patternSegAnyOne:
			if i >= len(target) {
				return false
			}
		case patternSegLiteral:
			if i >= len(target) || target[i] != pat.lit {
				return false
			}
		}
	}
	return len(p.segments) == len(target)
}

func isIssueNumberRef(s string) bool {
	if !strings.HasPrefix(s, "#") || len(s) < 2 {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func percentDecode(input string) (string, bool) {
	out := make([]byte, 0, len(input))
	for i := 0; i < len(input); {
		if input[i] == '%' {
			if i+2 >= len(input) {
				return "", false
			}
			hi, ok1 := hexVal(input[i+1])
			lo, ok2 := hexVal(input[i+2])
			if !ok1 || !ok2 {
				return "", false
			}
			out = append(out, (hi<<4)|lo)
			i += 3
		} else {
			out = append(out, input[i])
			i++
		}
	}
	if !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}

func hexVal(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func writePercentEncoded(b *strings.Builder, seg string) {
	const hexDigits = "0123456789ABCDEF"
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if isAlphaNum || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		}
	}
}
