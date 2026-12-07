package session

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/agent/machine/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

// RunMode categorizes execution modes for issue-bound helper sessions.
type RunMode uint8

const (
	RunModeExecution RunMode = iota
	RunModeDrafting
	RunModeReadOnlyAnswer
	RunModeReadOnlyReview
	RunModeReadOnlyCollaborator
)

// RunModeFromSessionIssue derives RunMode from a session's SessionMode and bound Issue.
func RunModeFromSessionIssue(sess *protocol.Session, issue *protocol.Issue) RunMode {
	if sess != nil && sess.Mode != nil {
		switch *sess.Mode {
		case protocol.SessionModeDraft:
			return RunModeDrafting
		case protocol.SessionModeReview:
			return RunModeReadOnlyReview
		case protocol.SessionModeCollaborate:
			return RunModeReadOnlyCollaborator
		}
	}
	if issue != nil && issue.Refining != nil && sess != nil && issue.Refining.Session == sess.Id {
		return RunModeDrafting
	}
	if issue != nil && issue.Deliver == protocol.DeliverableAnswer {
		return RunModeReadOnlyAnswer
	}
	return RunModeExecution
}

// IsReadOnly reports whether this RunMode must run in Plan/read-only mode without occupying execution slots.
func (m RunMode) IsReadOnly() bool {
	return m != RunModeExecution
}

// LabelZH returns the localized Chinese label for RunMode.
func (m RunMode) LabelZH() string {
	switch m {
	case RunModeDrafting:
		return "起草"
	case RunModeReadOnlyAnswer:
		return "只读问答"
	case RunModeReadOnlyReview:
		return "只读审查"
	case RunModeReadOnlyCollaborator:
		return "只读协同"
	default:
		return "执行"
	}
}

// PersonaKind controls where a profile's persona text is injected.
type PersonaKind uint8

const (
	PersonaSystem PersonaKind = iota
	PersonaReplace
	PersonaPrompt
)

// Persona carries a profile's persona text and injection mode.
type Persona struct {
	Kind PersonaKind
	Text string
}

// AgentProfileInfo exposes lightweight profile metadata to runtime without importing profile.
type AgentProfileInfo struct {
	ID             string
	Code           string
	Name           string
	Enabled        bool
	IsOrchestrator bool
	IsExternal     bool
}

// HelperPlace identifies where a helper works an issue for building rules prompts.
type HelperPlace struct {
	Repo        string
	Cwd         string
	ID          string
	PullRequest bool
	House       string
}

// Drive bundles resolved OAR runtime and session options for opening a session.
type Drive struct {
	Agent           string
	Runtime         oarcore.Runtime
	RuntimeID       string
	MachineID       string
	IsLocal         bool
	Name            string
	Model           *string
	Env             []oarcore.EnvVar
	Persona         *Persona
	Effort          *string
	McpServers      []oarcore.McpServer
	DisallowedTools []string
}

// WorkInstructions splits rules into appendSystemPrompt vs inline prompt prefix
// for runtimes (kimi, codebuddy) that do not support appendSystemPrompt.
func (d *Drive) WorkInstructions(rules, prompt string) (appendSys *string, finalPrompt string) {
	if d.Runtime != nil {
		switch d.Runtime.ID() {
		case "kimi", "codebuddy":
			return nil, rules + "\n\n---\n\n" + prompt
		}
	}
	return &rules, prompt
}

// SessionDriver turns an assigned agent/profile/runtime into a concrete Drive.
type SessionDriver interface {
	Check(agent string) error
	Drive(ctx context.Context, agent *string, issue *protocol.Issue) (*Drive, error)
	DriveRuntime(ctx context.Context, runtimeID string, model, effort *string) (*Drive, error)
	DriveProfile(ctx context.Context, profileID string, model, effort *string) (*Drive, error)
	Drafter(ctx context.Context, issue *protocol.Issue) (*Drive, error)
	ResolveAgentKey(agent string) string
	ProfileInfo(id string) *AgentProfileInfo
	ReviewerProfile() *AgentProfileInfo
	ResolveMentionAgent(token string) *AgentProfileInfo
	Recall(ctx context.Context, agent, sessionID, repo, input string) string
	Rules(place HelperPlace, deliver protocol.Deliverable) string
	DraftRules(place HelperPlace) string
	ReviewRules(place HelperPlace, issueID string, issueNumber int64) string
	CollaboratorRules(place HelperPlace, issueID string, issueNumber int64) string
	TalkRules(cwd, channel, id string) string
}

// BaseSessionDriver provides standard default prompt rule implementations for SessionDriver.
type BaseSessionDriver struct{}

func (BaseSessionDriver) ResolveAgentKey(agent string) string    { return strings.TrimSpace(agent) }
func (BaseSessionDriver) ProfileInfo(_ string) *AgentProfileInfo { return nil }
func (BaseSessionDriver) ReviewerProfile() *AgentProfileInfo     { return nil }
func (BaseSessionDriver) ResolveMentionAgent(_ string) *AgentProfileInfo {
	return nil
}
func (BaseSessionDriver) Recall(_ context.Context, _, _, _, _ string) string { return "" }
func (BaseSessionDriver) Rules(_ HelperPlace, deliver protocol.Deliverable) string {
	return Instructions(deliver)
}
func (BaseSessionDriver) DraftRules(_ HelperPlace) string {
	return "你处于「起草」模式，只读查看代码与上下文以整理 VibeValley 工单草案；严禁修改、创建或提交任何文件，也不要调用写工具。"
}
func (BaseSessionDriver) ReviewRules(place HelperPlace, issueID string, issueNumber int64) string {
	return fmt.Sprintf(
		"你处于「只读审查」模式，正在自动审查工单 #%d（id=%s，工作区=%s）。\n严禁修改、创建、删除或提交任何代码文件。\n请先使用 `issue_get` 与 `issue_diff_get`（并按需只读查看工作区代码与测试）核对工单验收标准与当前改动：\n- 若全部达标且无阻塞问题，调用 `issue_review(id=%q, pass=true, text=\"...\")`。\n- 若存在问题或未达标，列出具体可操作的 `findings` 并调用 `issue_review(id=%q, pass=false, findings=[...], text=\"...\")` 打回修复。",
		issueNumber, issueID, place.Cwd, issueID, issueID,
	)
}
func (BaseSessionDriver) CollaboratorRules(place HelperPlace, issueID string, issueNumber int64) string {
	return fmt.Sprintf(
		"你处于「只读协同」模式，受邀就工单 #%d（id=%s，工作区=%s）参与只读评审或解答，不会抢占主工单执行会话。\n严禁修改、创建、删除或提交任何文件，也不要修改工单状态。\n请只读查看工单详情（`issue_get`）、改动（`issue_diff_get`）及相关源码后给出结论；完成后在讨论中回复或调用 `issue_report` 提交结论摘要。",
		issueNumber, issueID, place.Cwd,
	)
}
func (BaseSessionDriver) TalkRules(cwd, channel, id string) string {
	return fmt.Sprintf(
		"You are @%s, talking with the user in %s. Your own folder is %s; write files only there. Your last answer of a round is posted in the channel.",
		id, channel, cwd,
	)
}

// RuntimeDriver is a standalone SessionDriver resolving agents directly by OAR runtime ID.
type RuntimeDriver struct {
	BaseSessionDriver
	Provider pool.LocalRuntimeProvider
	Model    *string
}

func (d *RuntimeDriver) requireRuntime(id string) (oarcore.Runtime, error) {
	if d.Provider == nil {
		return nil, AgentRuntimeError(oarcore.UnknownRuntimeError(id))
	}
	if rt := d.Provider.Get(id); rt != nil {
		return rt, nil
	}
	if rt := oarcore.FindRuntime(d.Provider.List(), id); rt != nil {
		return rt, nil
	}
	return nil, AgentRuntimeError(oarcore.UnknownRuntimeError(id))
}

func (d *RuntimeDriver) Check(agent string) error {
	_, err := d.requireRuntime(strings.TrimSpace(agent))
	return err
}

func (d *RuntimeDriver) Drive(ctx context.Context, agent *string, _ *protocol.Issue) (*Drive, error) {
	rtID := "claude"
	if agent != nil && strings.TrimSpace(*agent) != "" {
		rtID = strings.TrimSpace(*agent)
	}
	return d.DriveRuntime(ctx, rtID, nil, nil)
}

func (d *RuntimeDriver) Drafter(ctx context.Context, issue *protocol.Issue) (*Drive, error) {
	var assigned *string
	if issue != nil {
		assigned = issue.AssignedAgent
	}
	return d.Drive(ctx, assigned, issue)
}

func (d *RuntimeDriver) DriveProfile(ctx context.Context, profileID string, model, effort *string) (*Drive, error) {
	return d.DriveRuntime(ctx, profileID, model, effort)
}

func (d *RuntimeDriver) DriveRuntime(ctx context.Context, runtimeID string, model, effort *string) (*Drive, error) {
	id := strings.TrimSpace(runtimeID)
	rt, err := d.requireRuntime(id)
	if err != nil {
		return nil, err
	}
	inst := rt.Installation(ctx)
	switch inst.Kind {
	case oarcore.InstallAvailable:
	case oarcore.InstallLoginRequired:
		return nil, OtherRuntimeError(fmt.Sprintf("%s requires a local sign-in", id))
	case oarcore.InstallMissingApiKey:
		return nil, OtherRuntimeError("API key is not configured")
	case oarcore.InstallNotInstalled:
		return nil, OtherRuntimeError(fmt.Sprintf("%s is not installed", id))
	default:
		return nil, OtherRuntimeError(fmt.Sprintf("%s cannot be used: %s", id, inst.Reason))
	}
	wireID := strings.TrimPrefix(rt.ID(), "acp:")
	resolvedModel := d.Model
	if model != nil && strings.TrimSpace(*model) != "" {
		m := strings.TrimSpace(*model)
		resolvedModel = &m
	}
	var resolvedEffort *string
	if effort != nil && strings.TrimSpace(*effort) != "" {
		e := strings.TrimSpace(*effort)
		resolvedEffort = &e
	}
	return &Drive{
		Agent:     wireID,
		Runtime:   rt,
		RuntimeID: wireID,
		MachineID: pool.LocalMachineID,
		IsLocal:   true,
		Name:      rt.DisplayName(),
		Model:     resolvedModel,
		Effort:    resolvedEffort,
	}, nil
}
