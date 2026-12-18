package protocol

import (
	"encoding/json"
)

type GitHubAuthMode string

const (
	GitHubAuthModeToken GitHubAuthMode = "token"
	GitHubAuthModeGh    GitHubAuthMode = "gh"
	GitHubAuthModeNone  GitHubAuthMode = "none"
)

var AllGitHubAuthModes = []GitHubAuthMode{
	GitHubAuthModeToken,
	GitHubAuthModeGh,
	GitHubAuthModeNone,
}

func ParseGitHubAuthMode(s string) (GitHubAuthMode, bool) {
	return ParseWireEnum(s, AllGitHubAuthModes)
}

func (m *GitHubAuthMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "GitHubAuthMode", ParseGitHubAuthMode, m)
}

type GitHubStatus struct {
	Installed bool           `json:"installed"`
	Version   *string        `json:"version,omitempty"`
	LoggedIn  bool           `json:"loggedIn"`
	Account   *string        `json:"account,omitempty"`
	AuthMode  GitHubAuthMode `json:"authMode"`
	Reason    string         `json:"reason"`
	CheckedAt int64          `json:"checkedAt"`
}

func (s GitHubStatus) MarshalJSON() ([]byte, error) {
	type alias GitHubStatus
	cp := alias(s)
	if cp.AuthMode == "" {
		cp.AuthMode = GitHubAuthModeNone
	}
	return json.Marshal(cp)
}

func (s *GitHubStatus) UnmarshalJSON(data []byte) error {
	type alias GitHubStatus
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.AuthMode == "" {
		tmp.AuthMode = GitHubAuthModeNone
	}
	*s = GitHubStatus(tmp)
	return nil
}

type DayCount struct {
	Day     string `json:"day"`
	Commits int64  `json:"commits"`
}

type Author struct {
	Name    string `json:"name"`
	Commits int64  `json:"commits"`
}

type RepoActivity struct {
	Repo    string     `json:"repo"`
	At      int64      `json:"at"`
	Days    []DayCount `json:"days"`
	Authors []Author   `json:"authors"`
	Total   int64      `json:"total"`
	First   *int64     `json:"first,omitempty"`
	Last    *int64     `json:"last,omitempty"`
}

func (a RepoActivity) MarshalJSON() ([]byte, error) {
	type alias RepoActivity
	cp := alias(a)
	cp.Days = NonNilSlice(cp.Days)
	cp.Authors = NonNilSlice(cp.Authors)
	return json.Marshal(cp)
}

type LanguageCount struct {
	Name     string `json:"name"`
	Files    int64  `json:"files"`
	Code     int64  `json:"code"`
	Comments int64  `json:"comments"`
	Blanks   int64  `json:"blanks"`
}

type RepoLanguages struct {
	Repo      string          `json:"repo"`
	At        int64           `json:"at"`
	Languages []LanguageCount `json:"languages"`
}

func (l RepoLanguages) MarshalJSON() ([]byte, error) {
	type alias RepoLanguages
	cp := alias(l)
	cp.Languages = NonNilSlice(cp.Languages)
	return json.Marshal(cp)
}

type RepoStack struct {
	Name  string  `json:"name"`
	Label string  `json:"label"`
	Test  *string `json:"test,omitempty"`
	Lint  *string `json:"lint,omitempty"`
	Build *string `json:"build,omitempty"`
}

type TemplateBlank struct {
	Start JsNumber `json:"start"`
	End   JsNumber `json:"end"`
}

type IssueTemplate struct {
	Id    string         `json:"id"`
	Title string         `json:"title"`
	Done  string         `json:"done"`
	Text  string         `json:"text"`
	Blank *TemplateBlank `json:"blank,omitempty"`
}

type TemplateKind struct {
	Id        string          `json:"id"`
	Name      string          `json:"name"`
	Icon      string          `json:"icon"`
	Templates []IssueTemplate `json:"templates"`
}

func (k TemplateKind) MarshalJSON() ([]byte, error) {
	type alias TemplateKind
	cp := alias(k)
	cp.Templates = NonNilSlice(cp.Templates)
	return json.Marshal(cp)
}

type RepoTemplates struct {
	Repo   string         `json:"repo"`
	Stack  RepoStack      `json:"stack"`
	Recent []string       `json:"recent"`
	Kinds  []TemplateKind `json:"kinds"`
}

func (t RepoTemplates) MarshalJSON() ([]byte, error) {
	type alias RepoTemplates
	cp := alias(t)
	cp.Recent = NonNilSlice(cp.Recent)
	cp.Kinds = NonNilSlice(cp.Kinds)
	return json.Marshal(cp)
}

type PullRequestCapability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
}

type RepoHealthStatus string

const (
	RepoHealthStatusOnTrack  RepoHealthStatus = "on_track"
	RepoHealthStatusAtRisk   RepoHealthStatus = "at_risk"
	RepoHealthStatusOffTrack RepoHealthStatus = "off_track"
)

var AllRepoHealthStatuses = []RepoHealthStatus{
	RepoHealthStatusOnTrack,
	RepoHealthStatusAtRisk,
	RepoHealthStatusOffTrack,
}

func ParseRepoHealthStatus(s string) (RepoHealthStatus, bool) {
	return ParseWireEnum(s, AllRepoHealthStatuses)
}

func (s *RepoHealthStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RepoHealthStatus", ParseRepoHealthStatus, s)
}

type RepoHealthReason string

const (
	RepoHealthReasonStuckIssues      RepoHealthReason = "stuck_issues"
	RepoHealthReasonFailedChecks     RepoHealthReason = "failed_checks"
	RepoHealthReasonOverdueIssues    RepoHealthReason = "overdue_issues"
	RepoHealthReasonAskingUser       RepoHealthReason = "asking_user"
	RepoHealthReasonBlockedIssues    RepoHealthReason = "blocked_issues"
	RepoHealthReasonNoActiveProgress RepoHealthReason = "no_active_progress"
	RepoHealthReasonStaleActivity    RepoHealthReason = "stale_activity"
	RepoHealthReasonHealthy          RepoHealthReason = "healthy"
)

var AllRepoHealthReasons = []RepoHealthReason{
	RepoHealthReasonStuckIssues,
	RepoHealthReasonFailedChecks,
	RepoHealthReasonOverdueIssues,
	RepoHealthReasonAskingUser,
	RepoHealthReasonBlockedIssues,
	RepoHealthReasonNoActiveProgress,
	RepoHealthReasonStaleActivity,
	RepoHealthReasonHealthy,
}

func ParseRepoHealthReason(s string) (RepoHealthReason, bool) {
	return ParseWireEnum(s, AllRepoHealthReasons)
}

func (r *RepoHealthReason) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RepoHealthReason", ParseRepoHealthReason, r)
}

type RepoHealth struct {
	Repo             string             `json:"repo"`
	Status           RepoHealthStatus   `json:"status"`
	Reasons          []RepoHealthReason `json:"reasons"`
	OpenIssues       int64              `json:"openIssues"`
	InProgressIssues int64              `json:"inProgressIssues"`
	InReviewIssues   int64              `json:"inReviewIssues"`
	BlockedIssues    int64              `json:"blockedIssues"`
	StuckIssues      int64              `json:"stuckIssues"`
	AskingIssues     int64              `json:"askingIssues"`
	FailedChecks     int64              `json:"failedChecks"`
	OverdueIssues    int64              `json:"overdueIssues"`
	LastCommitAt     *int64             `json:"lastCommitAt,omitempty"`
	EvaluatedAt      int64              `json:"evaluatedAt"`
}

func (h RepoHealth) MarshalJSON() ([]byte, error) {
	type alias RepoHealth
	cp := alias(h)
	cp.Reasons = NonNilSlice(cp.Reasons)
	return json.Marshal(cp)
}

type RepoSummary struct {
	Name        string                `json:"name"`
	Path        string                `json:"path"`
	Git         bool                  `json:"git"`
	External    bool                  `json:"external"`
	Last        *int64                `json:"last,omitempty"`
	Branch      *string               `json:"branch,omitempty"`
	MaxSessions int64                 `json:"maxSessions"`
	PullRequest PullRequestCapability `json:"pullRequest"`
	Health      *RepoHealth           `json:"health,omitempty"`
}

type NewRepo struct {
	Name   string  `json:"name"`
	Github *string `json:"github,omitempty"`
}

type MountRepo struct {
	Path    string  `json:"path"`
	Name    *string `json:"name,omitempty"`
	InitGit *bool   `json:"initGit,omitempty"`
}

type RepoUnmountInput struct {
	Id string `json:"id"`
}

type Commit struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
	At      int64  `json:"at"`
}

type UncommittedItem struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

type SubmitBranch struct {
	Cwd    string `json:"cwd"`
	Branch string `json:"branch"`
	Sha    string `json:"sha"`
	Base   string `json:"base"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	DryRun *bool  `json:"dryRun,omitempty"`
}

type PublishPlatform string

const (
	PublishPlatformGithub PublishPlatform = "github"
	PublishPlatformGitlab PublishPlatform = "gitlab"
)

var AllPublishPlatforms = []PublishPlatform{
	PublishPlatformGithub,
	PublishPlatformGitlab,
}

func ParsePublishPlatform(s string) (PublishPlatform, bool) {
	return ParseWireEnum(s, AllPublishPlatforms)
}

func (p *PublishPlatform) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "PublishPlatform", ParsePublishPlatform, p)
}

type BranchCheck string

const (
	BranchCheckPreview BranchCheck = "preview"
	BranchCheckPassed  BranchCheck = "passed"
	BranchCheckNotRun  BranchCheck = "not-run"
)

var AllBranchChecks = []BranchCheck{
	BranchCheckPreview,
	BranchCheckPassed,
	BranchCheckNotRun,
}

func ParseBranchCheck(s string) (BranchCheck, bool) {
	return ParseWireEnum(s, AllBranchChecks)
}

func (c *BranchCheck) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BranchCheck", ParseBranchCheck, c)
}

type BranchPublicationState string

const (
	BranchPublicationStateOpen BranchPublicationState = "open"
)

var AllBranchPublicationStates = []BranchPublicationState{
	BranchPublicationStateOpen,
}

func ParseBranchPublicationState(s string) (BranchPublicationState, bool) {
	return ParseWireEnum(s, AllBranchPublicationStates)
}

func (s *BranchPublicationState) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BranchPublicationState", ParseBranchPublicationState, s)
}

type BranchPublication struct {
	Platform   PublishPlatform         `json:"platform"`
	Repository string                  `json:"repository"`
	Branch     string                  `json:"branch"`
	Sha        string                  `json:"sha"`
	Base       string                  `json:"base"`
	Check      BranchCheck             `json:"check"`
	Pushed     bool                    `json:"pushed"`
	Url        *string                 `json:"url,omitempty"`
	Number     *int64                  `json:"number,omitempty"`
	Reused     *bool                   `json:"reused,omitempty"`
	State      *BranchPublicationState `json:"state,omitempty"`
}

// Repo is a repo the farm works in, and how many commits helpers made in it.
type Repo struct {
	Path    string `json:"path"`
	Commits int64  `json:"commits"`
}

type Conflict struct {
	Base  string   `json:"base"`
	Files []string `json:"files"`
}

func (c Conflict) MarshalJSON() ([]byte, error) {
	type alias Conflict
	cp := alias(c)
	cp.Files = NonNilSlice(cp.Files)
	return json.Marshal(cp)
}

type ChangedFile struct {
	Path    string  `json:"path"`
	Status  string  `json:"status"`
	Added   int64   `json:"added"`
	Removed int64   `json:"removed"`
	Patch   *string `json:"patch,omitempty"`
}

type ReviewRevision struct {
	BaseCommit string `json:"baseCommit"`
	Tree       string `json:"tree"`
}

type Changes struct {
	Revision    *ReviewRevision   `json:"revision,omitempty"`
	SinceReview *[]ChangedFile    `json:"sinceReview,omitempty"`
	Repo        string            `json:"repo"`
	Base        string            `json:"base"`
	Branch      *string           `json:"branch,omitempty"`
	Commits     []Commit          `json:"commits"`
	Files       []ChangedFile     `json:"files"`
	Uncommitted []UncommittedItem `json:"uncommitted"`
	Conflicts   []string          `json:"conflicts"`
	Behind      int64             `json:"behind"`
}

func (c Changes) MarshalJSON() ([]byte, error) {
	type alias Changes
	cp := alias(c)
	cp.Commits = NonNilSlice(cp.Commits)
	cp.Files = NonNilSlice(cp.Files)
	cp.Uncommitted = NonNilSlice(cp.Uncommitted)
	cp.Conflicts = NonNilSlice(cp.Conflicts)
	return json.Marshal(cp)
}

type RepoLanguageListInput struct {
	Id string `json:"id"`
}

type RepoTemplateListInput struct {
	Id string `json:"id"`
}

type RepoActivityGetInput struct {
	Id string `json:"id"`
}

// ProjectId uniquely identifies a first-class logical Project.
type ProjectId = string

// Project is a lightweight logical workspace container decoupled from disk/Git repositories.
// A Project may attach 0..N Repositories as optional code carriers and hosts independent Sessions.
type Project struct {
	Id                ProjectId `json:"id"`
	Name              string    `json:"name"`
	Description       string    `json:"description,omitempty"`
	Repositories      []string  `json:"repositories"`
	DefaultRepository *string   `json:"defaultRepository,omitempty"`
	Archived          bool      `json:"archived,omitempty"`
	CreatedAt         int64     `json:"createdAt"`
	UpdatedAt         int64     `json:"updatedAt"`
}

func (p Project) MarshalJSON() ([]byte, error) {
	type alias Project
	cp := alias(p)
	cp.Repositories = NonNilSlice(cp.Repositories)
	return json.Marshal(cp)
}

// ProjectCreateInput creates a new logical Project with optional Repository attachments.
type ProjectCreateInput struct {
	Id                *ProjectId `json:"id,omitempty"`
	Name              string     `json:"name"`
	Description       *string    `json:"description,omitempty"`
	Repositories      []string   `json:"repositories,omitempty"`
	DefaultRepository *string    `json:"defaultRepository,omitempty"`
}

// ProjectUpdateInput updates logical Project metadata and its attached Repositories.
type ProjectUpdateInput struct {
	Id                ProjectId `json:"id"`
	Name              *string   `json:"name,omitempty"`
	Description       *string   `json:"description,omitempty"`
	Repositories      *[]string `json:"repositories,omitempty"`
	DefaultRepository *string   `json:"defaultRepository,omitempty"`
	Archived          *bool     `json:"archived,omitempty"`
}

// ProjectDeleteInput deletes a logical Project without touching any attached Repository on disk.
type ProjectDeleteInput struct {
	Id ProjectId `json:"id"`
}

type ContextRefKind string

const (
	ContextRefKindChannel    ContextRefKind = "channel"
	ContextRefKindProject    ContextRefKind = "project"
	ContextRefKindRepository ContextRefKind = "repository"
)

type ContextRef struct {
	Kind ContextRefKind `json:"kind"`
	Id   string         `json:"id"`
}

func ContextRefChannel(id string) ContextRef {
	return ContextRef{Kind: ContextRefKindChannel, Id: id}
}

func ContextRefProject(projectId ProjectId) ContextRef {
	return ContextRef{Kind: ContextRefKindProject, Id: projectId}
}
func ContextRefRepository(repository string) ContextRef {
	return ContextRef{Kind: ContextRefKindRepository, Id: repository}
}

func SessionSubjectProject(projectId ProjectId) SessionSubject {
	return SessionSubject{Kind: SessionSubjectKindProject, Id: projectId}
}

// ProjectId returns the logical Project this session belongs to, if any.
func (s Session) ProjectId() (ProjectId, bool) {
	if s.Subject != nil && s.Subject.Kind == SessionSubjectKindProject && s.Subject.Id != "" {
		return s.Subject.Id, true
	}
	for _, b := range s.Bindings {
		if b.Kind == ContextRefKindProject && b.Id != "" {
			return b.Id, true
		}
	}
	return "", false
}

// Repositories returns the deduplicated list of Repository carriers attached to this session.
func (s Session) Repositories() []string {
	var out []string
	seen := make(map[string]struct{}, 2)
	add := func(name string) {
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	for _, b := range s.Bindings {
		if b.Kind == ContextRefKindRepository {
			add(b.Id)
		}
	}
	if s.Subject != nil && s.Subject.Kind == SessionSubjectKindWorkspace {
		add(s.Subject.Repo)
	}
	if s.Policy.Repo != nil {
		add(*s.Policy.Repo)
	}
	return out
}
