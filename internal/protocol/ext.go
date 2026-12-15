package protocol

import (
	"encoding/json"
	"math"
	"runtime"
	"slices"
	"strings"
)

type Millis = int64

const (
	DefaultOrchestrator           = "orchestrator"
	OrchestratorRuntime           = "vivian"
	Everyone                      = "everyone"
	LocalUserParticipant          = "user:self"
	MemoryKeep                    = 300
	QuotaLow                      = 15.0
	MaxRunning                    = 6
	DayMs                  Millis = 86_400_000
	StateEveryMs           uint64 = 200
	DefaultBotReviewRounds        = int64(3)
	AttachmentMax                 = 25 * 1024 * 1024
	MossBaseURL                   = "https://api.mosi.cn/v1"
)

var DefaultEffortLevels = [3]EffortLevel{EffortLevelLow, EffortLevelMedium, EffortLevelHigh}

var (
	ImageModels = []string{
		"moss-image-base-1.0",
		"moss-image-sft-1.0",
		"moss-image-base-1.0-2026-10-09",
		"moss-image-sft-1.0-2026-10-09",
	}
	LiveModels     = []string{"moss-live-1.1", "moss-live-1.0", "moss-live-1.0-2026-11-02"}
	SpeakersModels = []string{"moss-ttsd-1.0", "moss-ttsd-1.0-2026-03-20"}
	SpeechModels   = []string{
		"moss-tts-2.0-flash-preview",
		"moss-tts-2.0-flash-preview-2026-11-04",
		"moss-tts-1.5-flash",
		"moss-tts-1.5-flash-2026-06-26",
		"moss-tts-1.0-pro",
		"moss-tts-1.0-pro-2026-02-07",
	}
	TranscriptionModels = []string{
		"moss-transcribe-diarize-pro",
		"moss-transcribe-diarize-pro-2026-07-03",
		"moss-transcribe-diarize-flash-2026-09-02",
	}
	UnderstandingModels = []string{"moss-vl-1.0", "moss-vl-1.0-2026-07-08"}
	VisionModels        = []string{"moss-vl-realtime-1.0", "moss-vl-realtime-1.0-2026-09-09"}
	VoiceDesignModels   = []string{"moss-voice-generator-1.0", "moss-voice-generator-1.0-2026-07-22"}
)

func (a Actor) IsHuman() bool { return a.Kind == ActorKindUser }

func (a Actor) ParticipantId() (ParticipantId, bool) {
	switch a.Kind {
	case ActorKindUser:
		if p, ok := ParseParticipantId(a.ID); ok {
			return p, true
		}
		return ParticipantUser(a.ID), true
	case ActorKindAgent:
		if p, ok := ParseParticipantId(a.ID); ok {
			return p, true
		}
		return ParticipantAgent(a.ID), true
	default:
		return ParticipantId{}, false
	}
}

// PathOf returns the HTTP POST path for an endpoint op ("/api/v1/" + dots replaced with slashes).
func PathOf(op string) string {
	return "/api/v1/" + strings.ReplaceAll(op, ".", "/")
}

func CurrentMachinePlatform() MachinePlatform {
	switch runtime.GOOS {
	case "darwin":
		return MachinePlatformMacos
	case "linux":
		return MachinePlatformLinux
	default:
		return MachinePlatformOther
	}
}

func (i *Issue) AllExecutions() []Execution {
	var out []Execution
	for _, a := range i.Assignments {
		out = append(out, a.Executions...)
	}
	return out
}

func (i *Issue) WorkerSessions() []SessionId {
	var out []SessionId
	for _, a := range i.Assignments {
		for _, e := range a.Executions {
			if e.Kind == ExecutionKindWorker {
				out = append(out, e.Session)
			}
		}
	}
	return out
}

func (i *Issue) LatestSessionId() (SessionId, bool) {
	ws := i.WorkerSessions()
	if len(ws) == 0 {
		return "", false
	}
	return ws[len(ws)-1], true
}

func (i *Issue) WasSent() bool {
	if i.LastRun != nil {
		return true
	}
	for _, a := range i.Assignments {
		if len(a.Executions) > 0 {
			return true
		}
	}
	return false
}

func (i *Issue) OpenAssignedAgent() (string, bool) {
	for _, v := range slices.Backward(i.Assignments) {
		if v.EndedAt == nil {
			return v.Agent, true
		}
	}
	return "", false
}

func (i *Issue) FillAssignmentFields() {
	if ag, ok := i.OpenAssignedAgent(); ok {
		i.AssignedAgent = &ag
	} else {
		i.AssignedAgent = nil
	}
	i.Sessions = i.WorkerSessions()
}

func NewIssue(id IssueId, number int64, title string, createdAt Millis) Issue {
	return Issue{
		Id:          id,
		Number:      number,
		Title:       title,
		Mandate:     IssueMandateExplicit("", false),
		Assignments: []Assignment{},
		Priority:    PriorityMedium,
		CreatedAt:   createdAt,
		BlockedBy:   []IssueId{},
		Status:      IssueStatusBacklog,
		Moves:       []IssueMoveOption{},
		Deliver:     DeliverableChange,
		Findings:    []Finding{},
		Questions:   []Question{},
		Stage:       IssueStageDraft(createdAt),
		BodyNoteId:  "note_iss_" + id,
	}
}

func SessionIssue(issues []Issue, sessionId string) *Issue {
	for idx := range issues {
		iss := &issues[idx]
		if latest, ok := iss.LatestSessionId(); ok && latest == sessionId {
			return iss
		}
		for _, a := range iss.Assignments {
			for _, e := range a.Executions {
				if e.Session == sessionId {
					return iss
				}
			}
		}
	}
	return nil
}

func FindIssueByRef(issues []Issue, reference string) *Issue {
	ref, ok := ParseIssueRef(reference)
	if !ok {
		return nil
	}
	for idx := range issues {
		if ref.Matches(issues[idx]) {
			return &issues[idx]
		}
	}
	return nil
}

func SessionIssueId(issues []Issue, sessionId string) (IssueId, bool) {
	iss := SessionIssue(issues, sessionId)
	if iss == nil {
		return "", false
	}
	return iss.Id, true
}

func channelBinding(bindings []ContextRef) (string, bool) {
	if len(bindings) == 0 {
		return "", false
	}
	return bindings[0].Id, true
}

func policyRepo(policy ExecutionPolicy) (string, bool) {
	if policy.Kind == ExecutionPolicyKindDirectCwd && policy.Repo != nil {
		return *policy.Repo, true
	}
	return "", false
}

func (s *Session) IssueId() (string, bool) {
	if s.Subject != nil && s.Subject.Kind == SessionSubjectKindIssue {
		return s.Subject.Id, true
	}
	return "", false
}

func (s *Session) ChannelId() (string, bool) {
	if s.Subject != nil && s.Subject.Kind == SessionSubjectKindChannel {
		return s.Subject.Id, true
	}
	return channelBinding(s.Bindings)
}

func (s *Session) RepoName() (string, bool) { return policyRepo(s.Policy) }

func (s *Session) IsReadonlyIssueHelper() bool {
	if s.Mode != nil && (*s.Mode == SessionModeReview || *s.Mode == SessionModeCollaborate) {
		return true
	}
	return s.Controller == SessionControllerIssueBoard &&
		s.Policy.Kind == ExecutionPolicyKindDirectCwd &&
		s.Policy.PermissionMode == SessionPermissionModeReadOnly
}

func (s *Session) IsBoardWorker() bool {
	return s.Controller == SessionControllerIssueBoard && !s.IsReadonlyIssueHelper()
}
func (s *Session) IsDirectTalker() bool { return s.Controller == SessionControllerChannel }
func (s *Session) IsDaemon() bool       { return s.Controller == SessionControllerDaemon }
func (s *Session) IsOrchestrator() bool {
	return s.Controller == SessionControllerDaemon && s.Role != nil && *s.Role == AgentRoleOrchestrator
}
func (s *Session) IsFreeUser() bool {
	return s.Controller == SessionControllerUser && len(s.Bindings) == 0
}

func (s *Session) AttachBinding(binding ContextRef) bool {
	if slices.Contains(s.Bindings, binding) {
		return false
	}
	filtered := make([]ContextRef, 0, len(s.Bindings)+1)
	for _, existing := range s.Bindings {
		if existing.Kind == binding.Kind && existing.Id == binding.Id {
			continue
		}
		filtered = append(filtered, existing)
	}
	s.Bindings = append(filtered, binding)
	return true
}

func NewSession(id SessionId, controller SessionController, name, runtimeName string, policy ExecutionPolicy, hiredAt Millis) Session {
	var role *AgentRole
	var mode SessionMode
	switch controller {
	case SessionControllerDaemon:
		r := AgentRoleOrchestrator
		role = &r
		mode = SessionModeDaemon
	case SessionControllerIssueBoard:
		r := AgentRoleWorker
		role = &r
		mode = SessionModeExecute
	case SessionControllerChannel:
		r := AgentRoleWorker
		role = &r
		mode = SessionModeInteractive
	default:
		mode = SessionModeInteractive
	}
	return Session{
		Id:         id,
		Controller: controller,
		Role:       role,
		Mode:       &mode,
		Name:       name,
		Runtime:    runtimeName,
		Policy:     policy,
		Bindings:   []ContextRef{},
		HiredAt:    hiredAt,
		Phase:      NewPhaseResting(),
	}
}

func (s *SessionView) IssueId() (string, bool) {
	if s.Subject != nil && s.Subject.Kind == SessionSubjectKindIssue {
		return s.Subject.Id, true
	}
	return "", false
}

func (s *SessionView) ChannelId() (string, bool) {
	if s.Subject != nil && s.Subject.Kind == SessionSubjectKindChannel {
		return s.Subject.Id, true
	}
	return channelBinding(s.Bindings)
}

func (s *SessionView) RepoName() (string, bool) { return policyRepo(s.Policy) }

func (s *SessionView) IsReadonlyIssueHelper() bool {
	if s.Mode != nil && (*s.Mode == SessionModeReview || *s.Mode == SessionModeCollaborate) {
		return true
	}
	return s.Controller == SessionControllerIssueBoard &&
		s.Policy.Kind == ExecutionPolicyKindDirectCwd &&
		s.Policy.PermissionMode == SessionPermissionModeReadOnly
}
func (s *SessionView) IsBoardWorker() bool {
	return s.Controller == SessionControllerIssueBoard && !s.IsReadonlyIssueHelper()
}
func (s *SessionView) IsDirectTalker() bool { return s.Controller == SessionControllerChannel }
func (s *SessionView) IsDaemon() bool       { return s.Controller == SessionControllerDaemon }
func (s *SessionView) IsOrchestrator() bool {
	return s.Controller == SessionControllerDaemon && s.Role != nil && *s.Role == AgentRoleOrchestrator
}
func (s *SessionView) IsFreeUser() bool {
	return s.Controller == SessionControllerUser && len(s.Bindings) == 0
}

func (f Fact) At() Millis {
	switch f.Type {
	case FactTypeCallChanged:
		if f.CallChanged != nil {
			return f.CallChanged.At
		}
	case FactTypeSessionToolChanged:
		if f.SessionToolChanged != nil {
			return f.SessionToolChanged.At
		}
	case FactTypeSessionToolsReset:
		if f.SessionToolsReset != nil {
			return f.SessionToolsReset.At
		}
	case FactTypeSessionSubagentsChanged:
		if f.SessionSubagentsChanged != nil {
			return f.SessionSubagentsChanged.At
		}
	case FactTypeSessionPhaseChanged:
		if f.SessionPhaseChanged != nil {
			return f.SessionPhaseChanged.At
		}
	case FactTypeMessageChanged:
		if f.MessageChanged != nil {
			return f.MessageChanged.At
		}
	case FactTypeChannelChanged:
		if f.ChannelChanged != nil {
			return f.ChannelChanged.At
		}
	case FactTypeUserMentionsChanged:
		if f.UserMentionsChanged != nil {
			return f.UserMentionsChanged.At
		}
	case FactTypeSessionChanged:
		if f.SessionChanged != nil {
			return f.SessionChanged.At
		}
	case FactTypeSessionReported:
		if f.SessionReported != nil {
			return f.SessionReported.At
		}
	case FactTypeSessionLeft:
		if f.SessionLeft != nil {
			return f.SessionLeft.At
		}
	case FactTypeProgressChanged:
		if f.ProgressChanged != nil {
			return f.ProgressChanged.At
		}
	case FactTypeIssueChanged:
		if f.IssueChanged != nil {
			return f.IssueChanged.At
		}
	case FactTypeIssueRemoved:
		if f.IssueRemoved != nil {
			return f.IssueRemoved.At
		}
	case FactTypeChannelRemoved:
		if f.ChannelRemoved != nil {
			return f.ChannelRemoved.At
		}
	case FactTypeCronChanged:
		if f.CronChanged != nil {
			return f.CronChanged.At
		}
	case FactTypeCronRemoved:
		if f.CronRemoved != nil {
			return f.CronRemoved.At
		}
	case FactTypeConnectorChanged:
		if f.ConnectorChanged != nil {
			return f.ConnectorChanged.At
		}
	case FactTypeMachineChanged:
		if f.MachineChanged != nil {
			return f.MachineChanged.At
		}
	case FactTypeMachineRemoved:
		if f.MachineRemoved != nil {
			return f.MachineRemoved.At
		}
	case FactTypeMediaChanged:
		if f.MediaChanged != nil {
			return f.MediaChanged.At
		}
	case FactTypeRuntimeInboxChanged:
		if f.RuntimeInboxChanged != nil {
			return f.RuntimeInboxChanged.At
		}
	}
	return 0
}

type AcceptanceRowKind string

const (
	AcceptanceRowKindStandard   AcceptanceRowKind = "standard"
	AcceptanceRowKindSupplement AcceptanceRowKind = "supplement"
	AcceptanceRowKindFinding    AcceptanceRowKind = "finding"
)

func ParseAcceptanceRowKind(s string) (AcceptanceRowKind, bool) {
	trimmed := strings.TrimSpace(s)
	switch AcceptanceRowKind(trimmed) {
	case AcceptanceRowKindStandard, AcceptanceRowKindSupplement, AcceptanceRowKindFinding:
		return AcceptanceRowKind(trimmed), true
	default:
		return "", false
	}
}

func (k *AcceptanceRowKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AcceptanceRowKind", ParseAcceptanceRowKind, k)
}

type AcceptanceRow struct {
	Id       string
	Standard string
	Kind     AcceptanceRowKind
	Method   *string
	Result   AcceptanceResult
	Proof    string
	Compare  []ComparePair
}

func validateCompareImage(img *CompareImage) bool {
	if img.Attachment != nil && *img.Attachment == "" {
		return false
	}
	if img.Url != nil && *img.Url == "" {
		return false
	}
	return (img.Attachment != nil && *img.Attachment != "") || (img.Url != nil && *img.Url != "")
}

func validateCompareAnnotation(ann CompareAnnotation) bool {
	if ann.N <= 0 {
		return false
	}
	for _, v := range ann.Rect {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0.0 || v > 1.0 {
			return false
		}
	}
	return true
}

// ParseCompareSpec parses and validates raw JSON from a fenced `compare` block.
func ParseCompareSpec(raw string) (CompareSpec, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return CompareSpec{}, false
	}
	var spec CompareSpec
	if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
		return CompareSpec{}, false
	}
	if spec.Before == nil && spec.After == nil && spec.Image == nil {
		return CompareSpec{}, false
	}
	if spec.Before != nil && !validateCompareImage(spec.Before) {
		return CompareSpec{}, false
	}
	if spec.After != nil && !validateCompareImage(spec.After) {
		return CompareSpec{}, false
	}
	if spec.Image != nil && !validateCompareImage(spec.Image) {
		return CompareSpec{}, false
	}
	if spec.Annotations != nil {
		for _, ann := range *spec.Annotations {
			if !validateCompareAnnotation(ann) {
				return CompareSpec{}, false
			}
		}
	}
	return spec, true
}

func (a ProviderConnectionAdapter) DefaultBaseURL() string {
	switch a {
	case ProviderConnectionAdapterDeepSeek:
		return "https://api.deepseek.com"
	case ProviderConnectionAdapterMiniMax:
		return "https://api.minimaxi.com/v1"
	case ProviderConnectionAdapterMoss:
		return MossBaseURL
	case ProviderConnectionAdapterKimi:
		return "https://api.moonshot.cn/v1"
	case ProviderConnectionAdapterOpenRouter:
		return "https://openrouter.ai/api/v1"
	case ProviderConnectionAdapterQwen:
		return "https://dashscope.aliyuncs.com/compatible-mode/v1"
	case ProviderConnectionAdapterZhipu:
		return "https://open.bigmodel.cn/api/paas/v4"
	case ProviderConnectionAdapterSiliconFlow:
		return "https://api.siliconflow.cn/v1"
	case ProviderConnectionAdapterDoubao:
		return "https://ark.cn-beijing.volces.com/api/v3"
	case ProviderConnectionAdapterOpenAi:
		return "https://api.openai.com/v1"
	case ProviderConnectionAdapterAnthropic:
		return "https://api.anthropic.com/v1"
	case ProviderConnectionAdapterGemini:
		return "https://generativelanguage.googleapis.com/v1beta"
	case ProviderConnectionAdapterGrok:
		return "https://api.x.ai/v1"
	case ProviderConnectionAdapterCustomOpenAi:
		return "https://api.openai.com/v1"
	default:
		return "https://api.openai.com/v1"
	}
}

type SceneAccount struct {
	Connection string
	Revision   int64
	Model      string
	BaseURL    string
	Key        Secret
}

type MediaJobRow struct {
	Id        string `json:"id"`
	Kind      string `json:"kind"`
	Phase     string `json:"phase"`
	Data      string `json:"data"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

type MediaOutboxMessage struct {
	Topic       string
	PayloadJSON string
}

type MediaGeneratedLibraryRecord struct {
	AttachmentID string
	Origin       LibraryOrigin
}

type MediaJobAdmitDecision struct {
	Existing    *MediaJobRow
	AdmitRow    *MediaJobRow
	PinInputIDs []string
	Outbox      []MediaOutboxMessage
}

type MediaJobMutateDecision struct {
	Updated            *MediaJobRow
	NeedsCapacityCheck bool
	ReleaseInputPins   bool
	GeneratedLibrary   *MediaGeneratedLibraryRecord
	Outbox             []MediaOutboxMessage
}
