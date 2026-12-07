package core

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ScenarioNow is the fixed epoch used across scenarios and virtual-clock tests (2026-11-20 UTC).
const ScenarioNow protocol.Millis = 1_795_194_443_624

const (
	scenarioMinMs  protocol.Millis = 60_000
	scenarioHourMs protocol.Millis = 60 * scenarioMinMs
)

const (
	scenarioLongEn    = "Keep scrollback anchored during rapid window resize while streaming multi-kilobyte tool output and Shiki code blocks at 120fps without main-thread stalls"
	scenarioLongSha   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	scenarioLongPrURL = "https://github.com/vibevalley/vibevalley/pull/4242/commits/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

//go:embed assets/scenario.json
var scenarioJSON []byte

type scenarioNames struct {
	You            string `json:"you"`
	Laozhou        string `json:"laozhou"`
	Xiaolin        string `json:"xiaolin"`
	Ajie           string `json:"ajie"`
	Drafter        string `json:"drafter"`
	Orchestrator   string `json:"orchestrator"`
	FarmHelper     string `json:"farm_helper"`
	ConflictHunter string `json:"conflict_hunter"`
}

type scenarioMinimalCopy struct {
	IssueTitle  string `json:"issue_title"`
	IssueDesc   string `json:"issue_desc"`
	MsgUser     string `json:"msg_user"`
	MsgWorker   string `json:"msg_worker"`
	ChannelDesc string `json:"channel_desc"`
	CronName    string `json:"cron_name"`
}

type scenarioTypicalCopy struct {
	SubStep1      string `json:"sub_step_1"`
	SubStep2      string `json:"sub_step_2"`
	SubTask1      string `json:"sub_task_1"`
	SubActivity1  string `json:"sub_activity_1"`
	SubTask2      string `json:"sub_task_2"`
	AskSummary    string `json:"ask_summary"`
	ReviewSummary string `json:"review_summary"`
	FailSummary   string `json:"fail_summary"`
	I21Title      string `json:"i21_title"`
	I22Title      string `json:"i22_title"`
	I18Title      string `json:"i18_title"`
	I18Desc       string `json:"i18_desc"`
	I33Title      string `json:"i33_title"`
	I33Question   string `json:"i33_question"`
	I33Opt1       string `json:"i33_opt_1"`
	I33Opt2       string `json:"i33_opt_2"`
	I31Title      string `json:"i31_title"`
	I34Title      string `json:"i34_title"`
	I40Title      string `json:"i40_title"`
	I41Title      string `json:"i41_title"`
	I42Title      string `json:"i42_title"`
	I12Title      string `json:"i12_title"`
	I10Title      string `json:"i10_title"`
	GeneralDesc   string `json:"general_desc"`
	GeneralLast   string `json:"general_last"`
	DesignDesc    string `json:"design_desc"`
	ThreadTitle   string `json:"thread_title"`
	MentionText   string `json:"mention_text"`
	CronDaily     string `json:"cron_daily"`
	CronWeekly    string `json:"cron_weekly"`
}

type scenarioDenseCopy struct {
	CallConnecting string `json:"call_connecting"`
	WorkerNameTpl  string `json:"worker_name_tpl"`
	ModulePassTpl  string `json:"module_pass_tpl"`
	IssueTitleTpl  string `json:"issue_title_tpl"`
	CronNameTpl    string `json:"cron_name_tpl"`
}

type scenarioExtremeCopy struct {
	CallError       string `json:"call_error"`
	ConflictSummary string `json:"conflict_summary"`
	ConflictFinding string `json:"conflict_finding"`
}

type scenarioEdgeCopy struct {
	CallEnding               string `json:"call_ending"`
	GeneralDesc              string `json:"general_desc"`
	GeneralLastTpl           string `json:"general_last_tpl"`
	ThreadTitle              string `json:"thread_title"`
	MentionTpl               string `json:"mention_tpl"`
	PendingCronName          string `json:"pending_cron_name"`
	OrchIssueTitle           string `json:"orch_issue_title"`
	AskSummary               string `json:"ask_summary"`
	AskTitle                 string `json:"ask_title"`
	AskQuestion              string `json:"ask_question"`
	AskOpt1                  string `json:"ask_opt_1"`
	AskOpt2                  string `json:"ask_opt_2"`
	PrSummaryTpl             string `json:"pr_summary_tpl"`
	PrTitleTpl               string `json:"pr_title_tpl"`
	RevSummary               string `json:"rev_summary"`
	RevTitle                 string `json:"rev_title"`
	HandConclusion           string `json:"hand_conclusion"`
	HandSummary              string `json:"hand_summary"`
	HandTitle                string `json:"hand_title"`
	ConfSummary              string `json:"conf_summary"`
	ConfTitle                string `json:"conf_title"`
	FailSummary              string `json:"fail_summary"`
	FailTitle                string `json:"fail_title"`
	IntSummary               string `json:"int_summary"`
	IntTitle                 string `json:"int_title"`
	QuietTitle               string `json:"quiet_title"`
	UnkSummary               string `json:"unk_summary"`
	UnkTitle                 string `json:"unk_title"`
	FamTitle                 string `json:"fam_title"`
	Fam1Title                string `json:"fam_1_title"`
	Fam2Title                string `json:"fam_2_title"`
	Fam3Title                string `json:"fam_3_title"`
	Fam4Title                string `json:"fam_4_title"`
	Fam5Title                string `json:"fam_5_title"`
	Fam6Title                string `json:"fam_6_title"`
	LandMergedTitle          string `json:"land_merged_title"`
	LandPrTitle              string `json:"land_pr_title"`
	LandSubTitle             string `json:"land_sub_title"`
	LandKeptTitle            string `json:"land_kept_title"`
	LandNoneTitle            string `json:"land_none_title"`
	CanceledTitle            string `json:"canceled_title"`
	DraftTitle               string `json:"draft_title"`
	BudgetText               string `json:"budget_text"`
	BudgetLabel              string `json:"budget_label"`
	BudgetTitle              string `json:"budget_title"`
	MediaImageTpl            string `json:"media_image_tpl"`
	MediaSpeechTpl           string `json:"media_speech_tpl"`
	MediaUnderstandingPrompt string `json:"media_understanding_prompt"`
}

type scenarioCommonCopy struct {
	CronTextTpl         string `json:"cron_text_tpl"`
	DefaultImagePrompt  string `json:"default_image_prompt"`
	DefaultSpeechPrompt string `json:"default_speech_prompt"`
	MediaReadyText      string `json:"media_ready_text"`
}

type scenarioEventsCopy struct {
	Run1User      string `json:"run1_user"`
	Run1Thinking  string `json:"run1_thinking"`
	Run1Assistant string `json:"run1_assistant"`
	DenseStepTpl  string `json:"dense_step_tpl"`
	Run2User      string `json:"run2_user"`
}

type scenarioCopy struct {
	LongZh  string              `json:"long_zh"`
	Names   scenarioNames       `json:"names"`
	Minimal scenarioMinimalCopy `json:"minimal"`
	Typical scenarioTypicalCopy `json:"typical"`
	Dense   scenarioDenseCopy   `json:"dense"`
	Extreme scenarioExtremeCopy `json:"extreme"`
	Edge    scenarioEdgeCopy    `json:"edge"`
	Common  scenarioCommonCopy  `json:"common"`
	Events  scenarioEventsCopy  `json:"events"`
}

var (
	scenarioCopyOnce sync.Once
	loadedScenario   scenarioCopy
)

func getScenarioCopy() *scenarioCopy {
	scenarioCopyOnce.Do(func() {
		if err := json.Unmarshal(scenarioJSON, &loadedScenario); err != nil {
			panic("valid scenario.json: " + err.Error())
		}
	})
	return &loadedScenario
}

// Density selects preset data densities spanning empty onboarding to high-density and exhaustive edge cases.
type Density string

const (
	DensityEmpty   Density = "empty"
	DensityMinimal Density = "minimal"
	DensityTypical Density = "typical"
	DensityDense   Density = "dense"
	DensityExtreme Density = "extreme"
	DensityEdge    Density = "edge"
)

// AllDensities enumerates all 6 canonical scenario densities in order.
var AllDensities = []Density{
	DensityEmpty,
	DensityMinimal,
	DensityTypical,
	DensityDense,
	DensityExtreme,
	DensityEdge,
}

// Slug returns the filesystem-safe slug for this density.
func (d Density) Slug() string {
	return string(d)
}

func cloneScenarioSpaceState(s *protocol.SpaceState) protocol.SpaceState {
	cp := *s
	if s.Issues != nil {
		cp.Issues = make([]protocol.Issue, len(s.Issues))
		copy(cp.Issues, s.Issues)
	}
	if s.Sessions != nil {
		cp.Sessions = make([]protocol.Session, len(s.Sessions))
		copy(cp.Sessions, s.Sessions)
	}
	if s.Connectors != nil {
		cp.Connectors = make([]protocol.ConnectorStatus, len(s.Connectors))
		copy(cp.Connectors, s.Connectors)
	}
	if s.Machines != nil {
		cp.Machines = make([]protocol.Machine, len(s.Machines))
		copy(cp.Machines, s.Machines)
	}
	if s.Crons != nil {
		cp.Crons = make([]protocol.Cron, len(s.Crons))
		copy(cp.Crons, s.Crons)
	}
	if s.RuntimeInboxItems != nil {
		cp.RuntimeInboxItems = make([]protocol.InboxItem, len(s.RuntimeInboxItems))
		copy(cp.RuntimeInboxItems, s.RuntimeInboxItems)
	}
	if s.Media != nil {
		m := make([]protocol.MediaJob, len(*s.Media))
		copy(m, *s.Media)
		cp.Media = &m
	}
	if s.Chat != nil {
		c := *s.Chat
		c.Channels = append([]protocol.Channel(nil), s.Chat.Channels...)
		c.UserMentions = append([]protocol.UserMention(nil), s.Chat.UserMentions...)
		cp.Chat = &c
	}
	if s.Commits != nil {
		c := *s.Commits
		c.Repos = append([]protocol.Repo(nil), s.Commits.Repos...)
		cp.Commits = &c
	}
	if s.Progress != nil {
		p := *s.Progress
		if s.Progress.Counts != nil {
			p.Counts = make(map[string]int64, len(s.Progress.Counts))
			for k, v := range s.Progress.Counts {
				p.Counts[k] = v
			}
		}
		if s.Progress.Agents != nil {
			p.Agents = make(map[string]protocol.AgentTally, len(s.Progress.Agents))
			for k, v := range s.Progress.Agents {
				p.Agents[k] = v
			}
		}
		p.Unlocked = append([]protocol.Unlock(nil), s.Progress.Unlocked...)
		cp.Progress = &p
	}
	if s.Plays != nil {
		pm := make(map[string]protocol.SessionPlay, len(*s.Plays))
		for k, v := range *s.Plays {
			pm[k] = v
		}
		cp.Plays = &pm
	}
	return cp
}

// ScenarioBuilder is a fluent builder that applies real Fact batches through Reduce and GameEffectsOf.
type ScenarioBuilder struct {
	state   protocol.SpaceState
	seq     int64
	now     protocol.Millis
	effects []protocol.GameEffect
}

// NewScenarioBuilder creates a fresh ScenarioBuilder anchored at now.
func NewScenarioBuilder(now protocol.Millis) *ScenarioBuilder {
	return &ScenarioBuilder{
		state:   EmptySpaceState(),
		seq:     0,
		now:     now,
		effects: make([]protocol.GameEffect, 0),
	}
}

// Now returns the builder's current logical timestamp in Unix milliseconds.
func (b *ScenarioBuilder) Now() protocol.Millis {
	return b.now
}

// AdvanceMs advances the builder's logical timestamp by deltaMs milliseconds.
func (b *ScenarioBuilder) AdvanceMs(deltaMs protocol.Millis) {
	b.now += deltaMs
}

// Apply folds facts as one commit, accumulating game effects and incrementing seq when state changes.
func (b *ScenarioBuilder) Apply(facts []protocol.Fact) {
	next := cloneScenarioSpaceState(&b.state)
	changed := false
	for idx := range facts {
		fact := facts[idx]
		before := cloneScenarioSpaceState(&next)
		dirty := Reduce(&next, &fact)
		if dirty.IsEmpty() {
			continue
		}
		changed = true
		b.effects = append(b.effects, GameEffectsOf(&before, &fact)...)
	}
	if changed {
		b.state = next
		b.seq++
	}
}

// Bundle projects the current state and accumulated effects into a full SliceBundle.
func (b *ScenarioBuilder) Bundle() protocol.SliceBundle {
	eff := make([]protocol.GameEffect, len(b.effects))
	copy(eff, b.effects)
	return SliceBundleOf(&b.state, eff, b.seq)
}

// Preset builds the canonical SliceBundle for density at ScenarioNow.
func Preset(density Density) protocol.SliceBundle {
	b := NewScenarioBuilder(ScenarioNow)
	switch density {
	case DensityEmpty:
		b.Apply([]protocol.Fact{
			scenarioCallFact(b.Now(), protocol.CallStateIdle, ""),
			{
				Type: protocol.FactTypeChannelChanged,
				ChannelChanged: &protocol.FactChannelChanged{
					At:      b.Now(),
					Channel: scenarioChannel("general", protocol.ChannelTypeChannel, true, protocol.Ptr("general"), "", b.Now()),
				},
			},
			{
				Type: protocol.FactTypeMediaChanged,
				MediaChanged: &protocol.FactMediaChanged{
					At:   b.Now(),
					Jobs: []protocol.MediaJob{},
				},
			},
		})
	case DensityMinimal:
		c := getScenarioCopy()
		s := scenarioWorker("w1", c.Names.Laozhou, "laozhou", "claude", b.Now()-8*scenarioMinMs)
		scenarioBindWorkerIssue(&s, "i1", protocol.Ptr("~/vibevalley"), protocol.Ptr("issue-1-init"), nil, false)
		s.Phase = protocol.NewPhaseWorking(b.Now()-2*scenarioMinMs, protocol.SessionActionEditFile, "session.ts")
		s.Spent = protocol.Ptr(scenarioSpent(42_000, 0.08))

		i := scenarioIssue("i1", 1, c.Minimal.IssueTitle, protocol.PriorityHigh, b.Now()-scenarioHourMs)
		i.Repo = protocol.Ptr("~/vibevalley")
		i.Description = c.Minimal.IssueDesc
		scenarioAcceptance(&i, 0, 0, 1)
		scenarioAssign(&i, "laozhou", s.Id, b.Now()-3*scenarioMinMs)

		msg1 := scenarioMessage(
			"general",
			1,
			protocol.ActorUser(protocol.ParticipantLocalUser().String(), protocol.Ptr(c.Names.You)),
			protocol.MessageKindChat,
			c.Minimal.MsgUser,
			b.Now()-10*scenarioMinMs,
		)
		msg2 := scenarioMessage(
			"general",
			2,
			protocol.ActorAgent("laozhou", protocol.AgentRoleWorker, protocol.Ptr(c.Names.Laozhou), nil),
			protocol.MessageKindReport,
			c.Minimal.MsgWorker,
			b.Now()-2*scenarioMinMs,
		)
		msg2.From = "w1"
		msg2.Session = protocol.Ptr("w1")
		msg2.Run = protocol.Ptr("run-1")
		msg2.Spent = protocol.Ptr(scenarioSpent(42_000, 0.08))

		b.Apply([]protocol.Fact{
			scenarioCallFact(b.Now(), protocol.CallStateLive, ""),
			{Type: protocol.FactTypeSessionChanged, SessionChanged: &protocol.FactSessionChanged{At: b.Now(), Session: s}},
			{Type: protocol.FactTypeIssueChanged, IssueChanged: &protocol.FactIssueChanged{At: b.Now(), Issue: i}},
			{
				Type: protocol.FactTypeChannelChanged,
				ChannelChanged: &protocol.FactChannelChanged{
					At:      b.Now(),
					Channel: scenarioChannel("general", protocol.ChannelTypeChannel, true, protocol.Ptr("general"), c.Minimal.ChannelDesc, b.Now()),
				},
			},
			{Type: protocol.FactTypeMessageChanged, MessageChanged: &protocol.FactMessageChanged{At: msg1.At, Message: msg1}},
			{Type: protocol.FactTypeMessageChanged, MessageChanged: &protocol.FactMessageChanged{At: msg2.At, Message: msg2}},
			{
				Type: protocol.FactTypeCronChanged,
				CronChanged: &protocol.FactCronChanged{
					At: b.Now(),
					Cron: scenarioCron(
						"c1",
						c.Minimal.CronName,
						protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "09:30"}},
						true,
						b.Now()-scenarioHourMs,
					),
				},
			},
		})
	case DensityTypical:
		buildScenarioTypical(b)
	case DensityDense:
		buildScenarioDense(b)
	case DensityExtreme:
		buildScenarioExtreme(b)
	case DensityEdge:
		return buildScenarioEdge(b)
	}
	return b.Bundle()
}

func buildScenarioTypical(b *ScenarioBuilder) {
	now := b.Now()
	facts := []protocol.Fact{
		scenarioCallFact(now, protocol.CallStateLive, ""),
		scenarioLocalMachine(now, now-48*scenarioHourMs),
		{
			Type: protocol.FactTypeProgressChanged,
			ProgressChanged: &protocol.FactProgressChanged{
				At: now,
				Progress: &protocol.Progress{
					Coins:      1280,
					Streak:     4,
					BestStreak: 9,
					Counts:     map[string]int64{"harvested": 14, "reviewed": 11},
					Unlocked: []protocol.Unlock{
						{Id: "first_harvest", Tier: 1, At: now - 24*scenarioHourMs},
					},
					Title: &protocol.ProgressTitle{Id: "first_harvest", Tier: 1},
					Agents: map[string]protocol.AgentTally{
						"laozhou": {Hired: 8, Harvested: 6, Failed: 1},
					},
					Multiplier: protocol.Ptr(protocol.JsNumber(1.2)),
				},
				Commits: &protocol.CommitCount{Total: 42, Repos: []protocol.Repo{}},
			},
		},
	}

	c := getScenarioCopy()
	t := &c.Typical
	wWork := scenarioWorkerWith(
		"w1",
		c.Names.Laozhou,
		"laozhou",
		"codex",
		now-20*scenarioMinMs,
		protocol.NewPhaseWorking(now-3*scenarioMinMs, protocol.SessionActionEditFile, "session.ts"),
	)
	wWork.Cwd = protocol.Ptr("/tmp/vibevalley/.worktrees/i18")
	wWork.Runs = 2
	wWork.Spent = protocol.Ptr(scenarioSpent(182_400, 0.42))
	steps := []protocol.SubagentStep{
		{Step: t.SubStep1, Status: protocol.SubagentStepStatusCompleted},
		{Step: t.SubStep2, Status: protocol.SubagentStepStatusInProgress},
	}
	wWork.Subagents = &protocol.SessionSubagents{
		Run:          "run-2",
		RootThreadId: "main",
		Threads: []protocol.SubagentThread{
			{
				ThreadId:       "sub-check",
				AgentName:      protocol.Ptr("reviewer"),
				ParentThreadId: protocol.Ptr("main"),
				TurnId:         protocol.Ptr("t-1"),
				Steps:          &steps,
				Task:           protocol.Ptr(t.SubTask1),
				Status:         protocol.Ptr(protocol.SubagentStatusRunning),
				LastActivity:   protocol.Ptr(t.SubActivity1),
				LastAction:     protocol.Ptr(protocol.ToolActionRunCommand),
				UpdatedAt:      now - scenarioMinMs,
			},
			{
				ThreadId:       "sub-done",
				AgentName:      protocol.Ptr("scout"),
				ParentThreadId: protocol.Ptr("main"),
				Task:           protocol.Ptr(t.SubTask2),
				Status:         protocol.Ptr(protocol.SubagentStatusCompleted),
				LastAction:     protocol.Ptr(protocol.ToolActionReadFile),
				UpdatedAt:      now - 2*scenarioMinMs,
			},
		},
		Waits: []protocol.SubagentWait{
			{ThreadId: "main", CallId: "wait-1", Targets: []string{"sub-check"}},
		},
	}
	conns := []protocol.ToolConnection{
		{Server: "vibevalley-mcp", Status: protocol.ToolConnectionStatusReady},
	}
	wWork.ToolConnections = &conns

	wAsk := scenarioWorkerWith("w2", c.Names.Xiaolin, "xiaolin", "claude", now-40*scenarioMinMs, protocol.NewPhaseResting())
	wAsk.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeCompleted, t.AskSummary, now-5*scenarioMinMs, protocol.Ptr(scenarioSpent(64_000, 0.14))))

	wReview := scenarioWorkerWith("w3", c.Names.Laozhou, "laozhou", "claude", now-2*scenarioHourMs, protocol.NewPhaseDone())
	wReview.Runs = 2
	wReview.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeCompleted, t.ReviewSummary, now-15*scenarioMinMs, protocol.Ptr(scenarioSpent(120_000, 0.29))))

	wFail := scenarioWorkerWith("w4", c.Names.Ajie, "ajie", "claude", now-90*scenarioMinMs, protocol.NewPhaseFailed())
	wFail.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeFailed, t.FailSummary, now-12*scenarioMinMs, protocol.Ptr(scenarioSpent(33_000, 0.06))))

	wRefine := scenarioWorkerWith(
		"w5",
		c.Names.Drafter,
		"laozhou",
		"claude",
		now-10*scenarioMinMs,
		protocol.NewPhaseWorking(now-4*scenarioMinMs, protocol.SessionActionReadFile, "App.tsx"),
	)

	scenarioPushSessions(&facts, now, []protocol.Session{wWork, wAsk, wReview, wFail, wRefine})

	i21 := scenarioIssue("i21", 21, t.I21Title, protocol.PriorityLow, now-4*scenarioHourMs)
	i21.Refining = &protocol.IssueRefining{Session: "w5", Name: c.Names.Drafter}

	i22 := scenarioRepoIssue("i22", 22, t.I22Title, protocol.PriorityHigh, now-3*scenarioHourMs)
	i22.QueuedAt = protocol.Ptr(now - 25*scenarioMinMs)
	scenarioAssignPending(&i22, "laozhou", now-25*scenarioMinMs)

	i18 := scenarioAssignedIssue("i18", 18, t.I18Title, protocol.PriorityUrgent, now-5*scenarioHourMs, "laozhou", "w1", now-20*scenarioMinMs)
	i18.Description = t.I18Desc
	scenarioAcceptance(&i18, 1, 0, 2)

	i33 := scenarioAssignedIssue("i33", 33, t.I33Title, protocol.PriorityMedium, now-6*scenarioHourMs, "xiaolin", "w2", now-40*scenarioMinMs)
	i33.Questions = []protocol.Question{
		{Question: t.I33Question, Options: []string{t.I33Opt1, t.I33Opt2}},
	}

	i31 := scenarioAssignedIssue("i31", 31, t.I31Title, protocol.PriorityHigh, now-7*scenarioHourMs, "laozhou", "w3", now-2*scenarioHourMs)
	scenarioAcceptance(&i31, 2, 0, 0)

	i34 := scenarioAssignedIssue("i34", 34, t.I34Title, protocol.PriorityLow, now-8*scenarioHourMs, "ajie", "w4", now-90*scenarioMinMs)
	i40 := scenarioRepoIssue("i40", 40, t.I40Title, protocol.PriorityHigh, now-10*scenarioHourMs)

	i41 := scenarioChildIssue("i40", "i41", 41, t.I41Title, protocol.PriorityMedium, now-9*scenarioHourMs, nil)
	i41.Delivered = protocol.Ptr(protocol.LandingMerged)
	i41.ClosedAt = protocol.Ptr(now - scenarioHourMs)

	i42 := scenarioChildIssue("i40", "i42", 42, t.I42Title, protocol.PriorityMedium, now-8*scenarioHourMs, []string{"i41"})
	i42.QueuedAt = protocol.Ptr(now - 30*scenarioMinMs)

	i12 := scenarioClosedIssue("i12", 12, t.I12Title, protocol.PriorityMedium, now-24*scenarioHourMs, protocol.LandingMerged, now-5*scenarioHourMs)
	i12.ReviewedAt = protocol.Ptr(now - 5*scenarioHourMs)

	i10 := scenarioIssue("i10", 10, t.I10Title, protocol.PriorityLow, now-36*scenarioHourMs)
	i10.Canceled = protocol.Ptr(protocol.IssueCanceledDismissed)
	i10.ClosedAt = protocol.Ptr(now - 20*scenarioHourMs)

	scenarioPushIssues(&facts, now, []protocol.Issue{i21, i22, i18, i33, i31, i34, i40, i41, i42, i12, i10})

	general := scenarioChannel("general", protocol.ChannelTypeChannel, true, protocol.Ptr("general"), t.GeneralDesc, now-2*scenarioMinMs)
	general.LastNumber = protocol.Ptr(int64(3))
	general.Unread = protocol.Ptr(int64(1))
	general.Last = &protocol.ChannelLast{
		From: "w1",
		Name: c.Names.Laozhou,
		Text: t.GeneralLast,
		At:   now - 2*scenarioMinMs,
	}

	design := scenarioChannel("design", protocol.ChannelTypeChannel, false, protocol.Ptr("design"), t.DesignDesc, now-scenarioHourMs)
	thread := scenarioChannel("t-login", protocol.ChannelTypeThread, false, nil, "", now-5*scenarioMinMs)
	thread.Parent = protocol.Ptr("general")
	thread.RootNumber = protocol.Ptr(int64(1))
	thread.Replies = 4
	thread.SubjectKind = protocol.Ptr(protocol.SubjectKindIssue)
	thread.SubjectId = protocol.Ptr("i18")
	thread.Title = t.ThreadTitle

	dm := scenarioChannel("dm-laozhou", protocol.ChannelTypeDirect, false, protocol.Ptr(c.Names.Laozhou), "", now-10*scenarioMinMs)
	dm.Peer = protocol.Ptr("profile:laozhou")

	scenarioPushChannels(&facts, now, []protocol.Channel{general, design, thread, dm})
	facts = append(facts, scenarioMentionFact(now, "m-mention", 3, "w2", "xiaolin", c.Names.Xiaolin, t.MentionText, now-3*scenarioMinMs))

	for _, cr := range []protocol.Cron{
		scenarioCron("c1", t.CronDaily, protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: "09:30"}}, true, now-48*scenarioHourMs),
		scenarioCron("c2", t.CronWeekly, protocol.CronWhen{Kind: protocol.CronWhenKindWeekly, Weekly: &protocol.CronWhenWeekly{Days: []int64{5}, Time: "17:00"}}, true, now-72*scenarioHourMs),
	} {
		facts = append(facts, protocol.Fact{Type: protocol.FactTypeCronChanged, CronChanged: &protocol.FactCronChanged{At: now, Cron: cr}})
	}

	scenarioPushConnectors(&facts, now, []protocol.ConnectorStatus{
		scenarioConnector(protocol.ConnectorIDWeixin, protocol.ConnectorStateConnected, protocol.Ptr("general"), protocol.Ptr(c.Names.FarmHelper), 0, now-scenarioHourMs),
		scenarioConnector(protocol.ConnectorIDFeishu, protocol.ConnectorStateWaiting, protocol.Ptr("design"), nil, 2, now-10*scenarioMinMs),
		scenarioConnector(protocol.ConnectorIDQq, protocol.ConnectorStatePaused, nil, nil, 0, now-20*scenarioMinMs),
	})

	facts = append(facts, protocol.Fact{
		Type:         protocol.FactTypeMediaChanged,
		MediaChanged: &protocol.FactMediaChanged{At: now, Jobs: scenarioDefaultMediaJobs(now)},
	})

	b.Apply(facts)
}

func buildScenarioDense(b *ScenarioBuilder) {
	buildScenarioTypical(b)
	d := &getScenarioCopy().Dense
	now := b.Now()
	var facts []protocol.Fact

	facts = append(facts,
		scenarioCallFact(now, protocol.CallStateConnecting, d.CallConnecting),
		protocol.Fact{
			Type: protocol.FactTypeConnectorChanged,
			ConnectorChanged: &protocol.FactConnectorChanged{
				At:     now,
				Status: scenarioConnector(protocol.ConnectorIDQq, protocol.ConnectorStateOff, nil, nil, 0, now-25*scenarioMinMs),
			},
		},
	)

	for idx := int64(6); idx <= 12; idx++ {
		idxStr := strconv.FormatInt(idx, 10)
		sid := "w" + idxStr
		issueID := "i-d" + idxStr
		agent := "xiaolin"
		if idx%2 == 0 {
			agent = "laozhou"
		}
		s := scenarioWorker(sid, strings.ReplaceAll(d.WorkerNameTpl, "{idx}", idxStr), agent, "claude", now-idx*scenarioMinMs)
		scenarioBindWorkerIssue(&s, issueID, protocol.Ptr("vibevalley"), nil, nil, false)
		if idx <= 9 {
			s.Phase = protocol.NewPhaseWorking(now-idx*scenarioMinMs, protocol.SessionActionRunCommand, "cargo test module_"+idxStr)
		} else {
			s.Phase = protocol.NewPhaseDone()
			s.LastRun = protocol.Ptr(scenarioLastRun(
				protocol.OutcomeCompleted,
				strings.ReplaceAll(d.ModulePassTpl, "{idx}", idxStr),
				now-idx*scenarioMinMs,
				protocol.Ptr(scenarioSpent(20_000, 0.05)),
			))
		}
		facts = append(facts, protocol.Fact{Type: protocol.FactTypeSessionChanged, SessionChanged: &protocol.FactSessionChanged{At: now, Session: s}})
	}

	for n := int64(100); n < 154; n++ {
		nStr := strconv.FormatInt(n, 10)
		iid := "i-d" + nStr
		var p protocol.Priority
		switch n % 4 {
		case 0:
			p = protocol.PriorityUrgent
		case 1:
			p = protocol.PriorityHigh
		case 2:
			p = protocol.PriorityMedium
		default:
			p = protocol.PriorityLow
		}
		t := scenarioIssue(iid, n, strings.ReplaceAll(d.IssueTitleTpl, "{n}", nStr), p, now-n*5*scenarioMinMs)
		t.Repo = protocol.Ptr("vibevalley")
		switch n % 4 {
		case 0:
			t.Delivered = protocol.Ptr(protocol.LandingMerged)
			t.ClosedAt = protocol.Ptr(now - n*scenarioMinMs)
		case 1:
			t.QueuedAt = protocol.Ptr(now - n*scenarioMinMs)
		case 2:
			sidx := 6 + ((n - 100) % 4)
			sid := fmt.Sprintf("w%d", sidx)
			scenarioAssign(&t, "laozhou", sid, now-scenarioMinMs)
		default:
			scenarioAssign(&t, "xiaolin", "w10", now-2*scenarioMinMs)
		}
		facts = append(facts, protocol.Fact{Type: protocol.FactTypeIssueChanged, IssueChanged: &protocol.FactIssueChanged{At: now, Issue: t}})
	}

	for n := int64(3); n <= 10; n++ {
		nStr := strconv.FormatInt(n, 10)
		facts = append(facts, protocol.Fact{
			Type: protocol.FactTypeCronChanged,
			CronChanged: &protocol.FactCronChanged{
				At: now,
				Cron: scenarioCron(
					"c"+nStr,
					strings.ReplaceAll(d.CronNameTpl, "{n}", nStr),
					protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: n * 15}},
					n%2 == 0,
					now-n*scenarioHourMs,
				),
			},
		})
	}

	b.Apply(facts)
}

func buildScenarioExtreme(b *ScenarioBuilder) {
	buildScenarioTypical(b)
	c := getScenarioCopy()
	ex := &c.Extreme
	now := b.Now()
	var facts []protocol.Fact

	facts = append(facts, scenarioCallFact(now, protocol.CallStateError, ex.CallError))

	wConf := scenarioWorkerWith("w-ext-1", c.Names.ConflictHunter, "laozhou", "codex", now-30*scenarioMinMs, protocol.NewPhaseDone())
	wConf.Cwd = protocol.Ptr("/tmp/vibevalley/.worktrees/i-ext-conflict")
	wConf.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeCompleted, ex.ConflictSummary, now-4*scenarioMinMs, protocol.Ptr(scenarioSpent(990_000, 3.85))))
	facts = append(facts, protocol.Fact{Type: protocol.FactTypeSessionChanged, SessionChanged: &protocol.FactSessionChanged{At: now, Session: wConf}})

	iConf := scenarioIssue("i-ext-conflict", 901, c.LongZh, protocol.PriorityUrgent, now-4*scenarioHourMs)
	iConf.Repo = protocol.Ptr("vibevalley")
	iConf.Description = scenarioLongEn + "\n\n" + c.LongZh
	iConf.Conflict = &protocol.Conflict{
		Base: "main",
		Files: []string{
			"crates/vibevalley-core/src/core.rs",
			"apps/mac/ui/vv/web/features/issue/views/Board.tsx",
		},
	}
	iConf.Findings = []protocol.Finding{
		{Id: "f1", Text: ex.ConflictFinding, At: now - 3*scenarioMinMs, Resolved: false},
	}
	iConf.DeliveryEvidence = &protocol.DeliveryEvidence{
		Reviews: []protocol.CodeReview{},
		Check: &protocol.ProjectCheckReceipt{
			TargetBranch:    "main",
			TargetCommit:    "abc1234",
			SourceTree:      "tree-src",
			CandidateCommit: "def5678",
			CandidateTree:   "tree-cand",
			Status:          protocol.ProjectCheckStatusFailed,
			Command:         protocol.Ptr("vp run rust:check"),
			Output:          protocol.Ptr("error[E0599]: method not found in `BoardCard`"),
		},
	}
	scenarioAssign(&iConf, "laozhou", "w-ext-1", now-30*scenarioMinMs)
	facts = append(facts, protocol.Fact{Type: protocol.FactTypeIssueChanged, IssueChanged: &protocol.FactIssueChanged{At: now, Issue: iConf}})

	iLongEn := scenarioIssue("i-ext-en", 902, scenarioLongEn, protocol.PriorityHigh, now-2*scenarioHourMs)
	iLongEn.Repo = protocol.Ptr("vibevalley")
	iLongEn.QueuedAt = protocol.Ptr(now - 2*scenarioMinMs)
	facts = append(facts, protocol.Fact{Type: protocol.FactTypeIssueChanged, IssueChanged: &protocol.FactIssueChanged{At: now, Issue: iLongEn}})

	b.Apply(facts)
}

func buildScenarioEdge(b *ScenarioBuilder) protocol.SliceBundle {
	c := getScenarioCopy()
	e := &c.Edge
	now := b.Now()
	facts := []protocol.Fact{
		scenarioCallFact(now, protocol.CallStateEnding, e.CallEnding),
		scenarioLocalMachine(now, now-72*scenarioHourMs),
	}

	scenarioPushConnectors(&facts, now, []protocol.ConnectorStatus{
		scenarioConnector(protocol.ConnectorIDWeixin, protocol.ConnectorStateScanned, protocol.Ptr("general"), nil, 0, now-5*scenarioMinMs),
		scenarioConnector(protocol.ConnectorIDFeishu, protocol.ConnectorStateVerify, protocol.Ptr("general"), nil, 1, now-4*scenarioMinMs),
		scenarioConnector(protocol.ConnectorIDQq, protocol.ConnectorStatePairing, nil, nil, 0, now-3*scenarioMinMs),
	})

	general := scenarioChannel("general", protocol.ChannelTypeChannel, true, protocol.Ptr("general"), e.GeneralDesc, now-scenarioMinMs)
	general.LastNumber = protocol.Ptr(int64(1500))
	general.Unread = protocol.Ptr(int64(1248))
	general.Last = &protocol.ChannelLast{
		From: "w-edge-pr",
		Name: c.Names.Laozhou,
		Text: strings.ReplaceAll(e.GeneralLastTpl, "{sha}", scenarioLongSha),
		At:   now - scenarioMinMs,
	}
	thread := scenarioChannel("t-edge-burst", protocol.ChannelTypeThread, false, nil, "", now-2*scenarioMinMs)
	thread.Parent = protocol.Ptr("general")
	thread.RootNumber = protocol.Ptr(int64(1400))
	thread.Replies = 37
	thread.Unread = protocol.Ptr(int64(37))
	thread.SubjectKind = protocol.Ptr(protocol.SubjectKindIssue)
	thread.SubjectId = protocol.Ptr("i-edge-pr-open")
	thread.Title = e.ThreadTitle

	dm := scenarioChannel("dm-orch", protocol.ChannelTypeDirect, false, protocol.Ptr(c.Names.Orchestrator), "", now-3*scenarioMinMs)
	dm.Peer = protocol.Ptr("profile:" + protocol.DefaultOrchestrator)
	dm.Unread = protocol.Ptr(int64(2))
	scenarioPushChannels(&facts, now, []protocol.Channel{general, thread, dm})

	facts = append(facts, scenarioMentionFact(
		now,
		"m-edge-mention",
		1500,
		"w-edge-ask",
		"xiaolin",
		c.Names.Xiaolin,
		strings.ReplaceAll(e.MentionTpl, "{url}", scenarioLongPrURL),
		now-scenarioMinMs,
	))

	pendingCron := scenarioCron(
		"c-edge-ask",
		e.PendingCronName,
		protocol.CronWhen{Kind: protocol.CronWhenKindCron, Cron: &protocol.CronWhenExpr{Expr: "0 9 * * 1-5"}},
		true,
		now-15*scenarioMinMs,
	)
	pendingCron.Pending = true
	facts = append(facts, protocol.Fact{Type: protocol.FactTypeCronChanged, CronChanged: &protocol.FactCronChanged{At: now, Cron: pendingCron}})

	facts = append(facts, protocol.Fact{
		Type:         protocol.FactTypeMediaChanged,
		MediaChanged: &protocol.FactMediaChanged{At: now, Jobs: scenarioEdgeMediaJobs(now)},
	})

	sOrch := protocol.NewSession(
		"orch-1",
		protocol.SessionControllerDaemon,
		c.Names.Orchestrator,
		protocol.OrchestratorRuntime,
		protocol.ExecutionPolicySandboxDir(),
		now-2*scenarioHourMs,
	)
	sOrch.Profile = protocol.Ptr(protocol.DefaultOrchestrator)
	sOrch.Phase = protocol.NewPhaseWorking(now-scenarioMinMs, protocol.SessionActionSearch, "issue_list")
	sOrch.AttachBinding(protocol.ContextRefChannel("general"))
	facts = append(facts, protocol.Fact{Type: protocol.FactTypeSessionChanged, SessionChanged: &protocol.FactSessionChanged{At: now, Session: sOrch}})

	iOrch := scenarioIssue("i-edge-orch", 810, e.OrchIssueTitle, protocol.PriorityMedium, now-30*scenarioMinMs)
	iOrch.Deliver = protocol.DeliverableAnswer
	iOrch.Assignments = append(iOrch.Assignments, protocol.Assignment{
		Id:         "as-i-edge-orch",
		Issue:      "i-edge-orch",
		Agent:      protocol.DefaultOrchestrator,
		AssignedAt: now - 20*scenarioMinMs,
		Executions: []protocol.Execution{
			{Kind: protocol.ExecutionKindOrchestrator, Session: "orch-1", StartedAt: now - 20*scenarioMinMs},
		},
	})
	iOrch.LastRun = &protocol.IssueLastRun{StartedAt: now - 20*scenarioMinMs}
	facts = append(facts, protocol.Fact{Type: protocol.FactTypeIssueChanged, IssueChanged: &protocol.FactIssueChanged{At: now, Issue: iOrch}})

	// 1. Asking -> IssuePromptKindAsking + InboxKindAsk
	wAsk := scenarioWorkerWith("w-edge-ask", c.Names.Xiaolin, "xiaolin", "claude", now-45*scenarioMinMs, protocol.NewPhaseResting())
	wAsk.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeCompleted, e.AskSummary, now-10*scenarioMinMs, protocol.Ptr(scenarioSpent(50_000, 0.12))))
	iAsk := scenarioAssignedIssue("i-edge-ask", 811, e.AskTitle, protocol.PriorityHigh, now-50*scenarioMinMs, "xiaolin", "w-edge-ask", now-45*scenarioMinMs)
	iAsk.Questions = []protocol.Question{
		{Question: e.AskQuestion, Options: []string{e.AskOpt1, e.AskOpt2}},
	}

	// 2. Open PR + failed check + huge spent + long unbroken SHA/URL
	wPr := scenarioWorkerWith("w-edge-pr", c.Names.Laozhou, "laozhou", "codex", now-3*scenarioHourMs, protocol.NewPhaseDone())
	wPr.Cwd = protocol.Ptr("/tmp/vibevalley/.worktrees/i-edge-pr-open")
	wPr.Runs = 7
	wPr.Spent = protocol.Ptr(scenarioSpent(48_500_000, 1234.56))
	wPr.LastRun = protocol.Ptr(scenarioLastRun(
		protocol.OutcomeCompleted,
		strings.ReplaceAll(e.PrSummaryTpl, "{sha}", scenarioLongSha),
		now-6*scenarioMinMs,
		protocol.Ptr(scenarioSpent(48_500_000, 1234.56)),
	))
	iPr := scenarioAssignedIssue(
		"i-edge-pr-open",
		812,
		strings.ReplaceAll(e.PrTitleTpl, "{url}", scenarioLongPrURL),
		protocol.PriorityUrgent,
		now-4*scenarioHourMs,
		"laozhou",
		"w-edge-pr",
		now-3*scenarioHourMs,
	)
	iPr.Description = fmt.Sprintf("Commit SHA: %s\nURL: %s\n%s", scenarioLongSha, scenarioLongPrURL, scenarioLongEn)
	iPr.Deliver = protocol.DeliverablePullRequest
	iPr.PullRequest = &protocol.PullRequest{
		Url:    scenarioLongPrURL,
		Number: 4242,
		State:  protocol.PullRequestStateOpen,
	}
	iPr.DeliveryEvidence = &protocol.DeliveryEvidence{
		Reviews: []protocol.CodeReview{},
		Check: &protocol.ProjectCheckReceipt{
			TargetBranch:    "main",
			TargetCommit:    scenarioLongSha,
			SourceTree:      "abcdef0123456789abcdef0123456789abcdef01",
			CandidateCommit: "fedcba9876543210fedcba9876543210fedcba98",
			CandidateTree:   "9876543210fedcba9876543210fedcba98765432",
			Status:          protocol.ProjectCheckStatusFailed,
			Command:         protocol.Ptr("vp run release:verify"),
			Output:          protocol.Ptr("FAIL pr-check: clippy warning in crates/vibevalley-core/src/scenario.rs"),
		},
	}

	// 3. Reviewed + DeliverableBranch -> IssuePromptKindReviewed
	wRev := scenarioWorkerWith("w-edge-rev", c.Names.Laozhou, "laozhou", "claude", now-90*scenarioMinMs, protocol.NewPhaseDone())
	wRev.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeCompleted, e.RevSummary, now-9*scenarioMinMs, protocol.Ptr(scenarioSpent(91_000, 0.21))))
	iRev := scenarioAssignedIssue("i-edge-reviewed", 813, e.RevTitle, protocol.PriorityMedium, now-2*scenarioHourMs, "laozhou", "w-edge-rev", now-90*scenarioMinMs)
	iRev.Deliver = protocol.DeliverableBranch
	iRev.ReviewedAt = protocol.Ptr(now - 8*scenarioMinMs)

	// 4. HandedBack + DeliverableAnswer -> IssuePromptKindHandedBack
	answer := protocol.IssueAnswer{
		Conclusion: e.HandConclusion,
		Evidence:   []string{"crates/vibevalley-core/src/status.rs"},
		Unsure:     []string{},
		Next:       []string{},
	}
	wHand := scenarioWorkerWith("w-edge-hand", c.Names.Xiaolin, "xiaolin", "claude", now-70*scenarioMinMs, protocol.NewPhaseDone())
	handLR := scenarioLastRun(protocol.OutcomeCompleted, e.HandSummary, now-11*scenarioMinMs, protocol.Ptr(scenarioSpent(60_000, 0.15)))
	handLR.Answer = &answer
	wHand.LastRun = &handLR
	iHand := scenarioAssignedIssue("i-edge-handed", 814, e.HandTitle, protocol.PriorityLow, now-80*scenarioMinMs, "xiaolin", "w-edge-hand", now-70*scenarioMinMs)
	iHand.Deliver = protocol.DeliverableAnswer
	ansCopy := answer
	iHand.Answer = &ansCopy

	// 5. StuckConflict
	wConf := scenarioWorkerWith("w-edge-conf", c.Names.Ajie, "ajie", "codex", now-60*scenarioMinMs, protocol.NewPhaseDone())
	wConf.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeCompleted, e.ConfSummary, now-12*scenarioMinMs, protocol.Ptr(scenarioSpent(72_000, 0.18))))
	iConf := scenarioAssignedIssue("i-edge-conflict", 815, e.ConfTitle, protocol.PriorityUrgent, now-65*scenarioMinMs, "ajie", "w-edge-conf", now-60*scenarioMinMs)
	iConf.Conflict = &protocol.Conflict{
		Base:  "main",
		Files: []string{"crates/vibevalley-core/src/core.rs", "packages/protocol/src/core/schema.ts"},
	}

	// 6. StuckFailed
	wFail := scenarioWorkerWith("w-edge-fail", c.Names.Ajie, "ajie", "claude", now-55*scenarioMinMs, protocol.NewPhaseFailed())
	wFail.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeFailed, e.FailSummary, now-13*scenarioMinMs, protocol.Ptr(scenarioSpent(40_000, 0.09))))
	iFail := scenarioAssignedIssue("i-edge-failed", 816, e.FailTitle, protocol.PriorityHigh, now-60*scenarioMinMs, "ajie", "w-edge-fail", now-55*scenarioMinMs)

	// 7. StuckInterrupted + needsReconciliation
	wInt := scenarioWorkerWith("w-edge-int", c.Names.Laozhou, "laozhou", "claude", now-50*scenarioMinMs, protocol.NewPhaseResting())
	wInt.Cwd = protocol.Ptr("/tmp/vibevalley/.worktrees/i-edge-interrupted")
	intLR := scenarioLastRun(protocol.OutcomeInterrupted, e.IntSummary, now-14*scenarioMinMs, protocol.Ptr(scenarioSpent(88_000, 0.19)))
	intLR.NeedsReconciliation = true
	wInt.LastRun = &intLR
	iInt := scenarioAssignedIssue("i-edge-interrupted", 817, e.IntTitle, protocol.PriorityHigh, now-55*scenarioMinMs, "laozhou", "w-edge-int", now-50*scenarioMinMs)

	// 8. StuckQuiet
	wQuiet := scenarioWorkerWith(
		"w-edge-quiet",
		c.Names.Xiaolin,
		"xiaolin",
		"codex",
		now-40*scenarioMinMs,
		protocol.Phase{
			Tag: protocol.PhaseKindWorking,
			Working: &protocol.PhaseWorking{
				Since:      now - 35*scenarioMinMs,
				QuietSince: protocol.Ptr(now - 25*scenarioMinMs),
				Doing: protocol.Doing{
					Action: protocol.SessionActionRunCommand,
					Label:  "cargo test --workspace",
				},
			},
		},
	)
	iQuiet := scenarioAssignedIssue("i-edge-quiet", 818, e.QuietTitle, protocol.PriorityMedium, now-45*scenarioMinMs, "xiaolin", "w-edge-quiet", now-40*scenarioMinMs)

	// 9. Defensive StuckUnknown issue
	wUnk := scenarioWorkerWith("w-edge-unk", c.Names.Ajie, "ajie", "claude", now-38*scenarioMinMs, protocol.NewPhaseFailed())
	wUnk.LastRun = protocol.Ptr(scenarioLastRun(protocol.OutcomeFailed, e.UnkSummary, now-15*scenarioMinMs, nil))
	iUnk := scenarioAssignedIssue("i-edge-stuck-unknown", 819, e.UnkTitle, protocol.PriorityLow, now-42*scenarioMinMs, "ajie", "w-edge-unk", now-38*scenarioMinMs)

	// 10. Deep 1-parent-6-child family with chained blocked_by dependencies
	iFam := scenarioRepoIssue("i-edge-family", 800, e.FamTitle, protocol.PriorityHigh, now-6*scenarioHourMs)

	f1 := scenarioChildIssue("i-edge-family", "i-edge-fam-1", 801, e.Fam1Title, protocol.PriorityHigh, now-5*scenarioHourMs, nil)
	f1.Delivered = protocol.Ptr(protocol.LandingMerged)
	f1.ClosedAt = protocol.Ptr(now - 4*scenarioHourMs)

	f2 := scenarioChildIssue("i-edge-family", "i-edge-fam-2", 802, e.Fam2Title, protocol.PriorityHigh, now-5*scenarioHourMs+scenarioMinMs, []string{"i-edge-fam-1"})
	f2.Delivered = protocol.Ptr(protocol.LandingMerged)
	f2.ClosedAt = protocol.Ptr(now - 3*scenarioHourMs)

	f3 := scenarioChildIssue("i-edge-family", "i-edge-fam-3", 803, e.Fam3Title, protocol.PriorityLow, now-5*scenarioHourMs+2*scenarioMinMs, []string{"i-edge-fam-2"})
	f3.Canceled = protocol.Ptr(protocol.IssueCanceledDismissed)
	f3.ClosedAt = protocol.Ptr(now - 2*scenarioHourMs)

	wFam4 := scenarioWorkerWith(
		"w-edge-fam4",
		c.Names.Laozhou,
		"laozhou",
		"codex",
		now-20*scenarioMinMs,
		protocol.NewPhaseWorking(now-10*scenarioMinMs, protocol.SessionActionEditFile, "status.rs"),
	)
	f4 := scenarioChildIssue("i-edge-family", "i-edge-fam-4", 804, e.Fam4Title, protocol.PriorityHigh, now-5*scenarioHourMs+3*scenarioMinMs, []string{"i-edge-fam-2", "i-edge-fam-3"})
	scenarioAssign(&f4, "laozhou", "w-edge-fam4", now-20*scenarioMinMs)

	f5 := scenarioChildIssue("i-edge-family", "i-edge-fam-5", 805, e.Fam5Title, protocol.PriorityMedium, now-5*scenarioHourMs+4*scenarioMinMs, []string{"i-edge-fam-4"})
	f5.QueuedAt = protocol.Ptr(now - 18*scenarioMinMs)

	f6 := scenarioChildIssue("i-edge-family", "i-edge-fam-6", 806, e.Fam6Title, protocol.PriorityMedium, now-5*scenarioHourMs+5*scenarioMinMs, []string{"i-edge-fam-4", "i-edge-fam-5"})

	// 11. Closed issues covering all remaining Landing variants + PullRequestState + CanceledReopenable
	iMerged := scenarioClosedIssue("i-edge-land-merged", 820, e.LandMergedTitle, protocol.PriorityMedium, now-10*scenarioHourMs, protocol.LandingMerged, now-9*scenarioHourMs)

	iLandPr := scenarioClosedIssue("i-edge-land-pr", 821, e.LandPrTitle, protocol.PriorityMedium, now-11*scenarioHourMs, protocol.LandingPullRequest, now-8*scenarioHourMs)
	iLandPr.Deliver = protocol.DeliverablePullRequest
	iLandPr.PullRequest = &protocol.PullRequest{
		Url:    "https://github.com/vibevalley/vibevalley/pull/4201",
		Number: 4201,
		State:  protocol.PullRequestStateMerged,
	}

	iLandSub := scenarioClosedIssue("i-edge-land-submitted", 822, e.LandSubTitle, protocol.PriorityLow, now-12*scenarioHourMs, protocol.LandingSubmitted, now-7*scenarioHourMs)
	iLandSub.Deliver = protocol.DeliverableBranch

	iLandKept := scenarioClosedIssue("i-edge-land-kept", 823, e.LandKeptTitle, protocol.PriorityLow, now-13*scenarioHourMs, protocol.LandingKept, now-6*scenarioHourMs)

	iLandNone := scenarioIssue("i-edge-land-none", 824, e.LandNoneTitle, protocol.PriorityLow, now-14*scenarioHourMs)
	iLandNone.Deliver = protocol.DeliverableAnswer
	iLandNone.Delivered = protocol.Ptr(protocol.LandingNone)
	iLandNone.ClosedAt = protocol.Ptr(now - 5*scenarioHourMs)

	iCanceled := scenarioRepoIssue("i-edge-canceled", 825, e.CanceledTitle, protocol.PriorityLow, now-15*scenarioHourMs)
	iCanceled.Deliver = protocol.DeliverablePullRequest
	iCanceled.PullRequest = &protocol.PullRequest{
		Url:    "https://github.com/vibevalley/vibevalley/pull/4199",
		Number: 4199,
		State:  protocol.PullRequestStateClosed,
	}
	iCanceled.Canceled = protocol.Ptr(protocol.IssueCanceledLost)
	iCanceled.ClosedAt = protocol.Ptr(now - 4*scenarioHourMs)

	iDraft := scenarioIssue("i-edge-draft", 826, e.DraftTitle, protocol.PriorityLow, now-3*scenarioMinMs)

	scenarioPushSessions(&facts, now, []protocol.Session{wAsk, wPr, wRev, wHand, wConf, wFail, wInt, wQuiet, wUnk, wFam4})
	scenarioPushIssues(&facts, now, []protocol.Issue{
		iAsk, iPr, iRev, iHand, iConf, iFail, iInt, iQuiet, iUnk,
		iFam, f1, f2, f3, f4, f5, f6,
		iMerged, iLandPr, iLandSub, iLandKept, iLandNone, iCanceled, iDraft,
	})

	budgetAlert := protocol.InboxItem{
		Id:     "durable:budget_reached:task-edge-budget:1795194383624:0",
		Kind:   protocol.InboxKindBudgetReached,
		From:   protocol.NewInboxFromRuntime(),
		Who:    "Runtime",
		Text:   e.BudgetText,
		At:     now - scenarioMinMs,
		Target: protocol.NewInboxTargetRuntime("task-edge-budget", protocol.Ptr("w-edge-pr")),
		Words: protocol.InboxWords{
			Label: e.BudgetLabel,
			Title: e.BudgetTitle,
			Body:  e.BudgetText,
			Tray:  e.BudgetTitle,
		},
	}
	facts = append(facts, protocol.Fact{
		Type: protocol.FactTypeRuntimeInboxChanged,
		RuntimeInboxChanged: &protocol.FactRuntimeInboxChanged{
			At:    now - scenarioMinMs,
			Items: []protocol.InboxItem{budgetAlert},
		},
	})

	b.Apply(facts)

	// Exercise the defensive wire case where a stuck stage carries no stuck reason (IssuePromptKindStuckUnknown).
	state := cloneScenarioSpaceState(&b.state)
	for idx := range state.Issues {
		if state.Issues[idx].Id == "i-edge-stuck-unknown" {
			state.Issues[idx].Stage.State = protocol.IssueStageKindStuck
			state.Issues[idx].Stage.Stuck = nil
			state.Issues[idx].Stage.Prompt = issuePromptOf(&state.Issues[idx])
			break
		}
	}
	eff := make([]protocol.GameEffect, len(b.effects))
	copy(eff, b.effects)
	return SliceBundleOf(&state, eff, b.seq)
}

func scenarioMediaImageJob(
	id string,
	prompt string,
	phase protocol.MediaPhase,
	phaseText string,
	problem string,
	attachment *protocol.Attachment,
	createdAt, updatedAt protocol.Millis,
) protocol.MediaJob {
	var usage *protocol.MediaImageUsage
	if phase == protocol.MediaPhaseReady {
		usage = &protocol.MediaImageUsage{Images: 1, Width: 1024, Height: 1024}
	}
	return protocol.NewMediaJobImage(protocol.MediaImageJob{
		Kind:             protocol.MediaImageJobKindImage,
		Id:               id,
		Prompt:           prompt,
		Model:            "moss-image-1",
		Connection:       "moss-main",
		Revision:         1,
		Source:           protocol.MediaSourceUser(),
		Usage:            usage,
		Phase:            phase,
		PhaseText:        phaseText,
		Problem:          problem,
		Attachment:       attachment,
		CanCancel:        phase == protocol.MediaPhaseQueued || phase == protocol.MediaPhaseGenerating || phase == protocol.MediaPhaseDownloading,
		CanRetryDownload: phase == protocol.MediaPhaseDownloadFailed,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
	})
}

func scenarioMediaSpeechJob(
	id string,
	prompt string,
	phase protocol.MediaPhase,
	phaseText string,
	problem string,
	usage *protocol.MediaAudioUsage,
	attachment *protocol.Attachment,
	createdAt, updatedAt protocol.Millis,
) protocol.MediaJob {
	return protocol.NewMediaJobSpeech(protocol.MediaSpeechJob{
		Kind:             protocol.MediaSpeechJobKindSpeech,
		Id:               id,
		Prompt:           prompt,
		Model:            "moss-tts-1.5-flash",
		Connection:       "moss-main",
		Revision:         1,
		Source:           protocol.MediaSourceOrchestrator(protocol.DefaultOrchestrator, "general"),
		Voice:            "voice-warm",
		Format:           protocol.MediaAudioFormatWav,
		ContentType:      protocol.Ptr("audio/wav"),
		Usage:            usage,
		CanResume:        protocol.Ptr(false),
		CanRelease:       phase == protocol.MediaPhaseReady,
		Phase:            phase,
		PhaseText:        phaseText,
		Problem:          problem,
		Attachment:       attachment,
		CanCancel:        phase == protocol.MediaPhaseQueued || phase == protocol.MediaPhaseGenerating || phase == protocol.MediaPhaseDownloading,
		CanRetryDownload: phase == protocol.MediaPhaseDownloadFailed,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
	})
}

func scenarioEdgeMediaJobs(now protocol.Millis) []protocol.MediaJob {
	e := &getScenarioCopy().Edge
	specs := []struct {
		id      string
		isImg   bool
		phase   protocol.MediaPhase
		problem string
	}{
		{"job-edge-queued", true, protocol.MediaPhaseQueued, ""},
		{"job-edge-generating", true, protocol.MediaPhaseGenerating, ""},
		{"job-edge-downloading", false, protocol.MediaPhaseDownloading, ""},
		{"job-edge-ready", true, protocol.MediaPhaseReady, ""},
		{"job-edge-failed", true, protocol.MediaPhaseFailed, "provider quota exceeded"},
		{"job-edge-unknown", false, protocol.MediaPhaseUnknown, "remote poll timed out"},
		{"job-edge-canceled", true, protocol.MediaPhaseCanceled, ""},
		{"job-edge-dl-failed", false, protocol.MediaPhaseDownloadFailed, "connection reset while saving audio"},
	}
	jobs := make([]protocol.MediaJob, 0, len(specs)+1)
	for _, sp := range specs {
		if sp.isImg {
			var att *protocol.Attachment
			if sp.phase == protocol.MediaPhaseReady {
				att = &protocol.Attachment{
					Id:   "lib-edge-img",
					Name: "edge-poster.png",
					Type: "image/png",
					Size: 256_000,
				}
			}
			jobs = append(jobs, scenarioMediaImageJob(
				sp.id,
				strings.ReplaceAll(e.MediaImageTpl, "{phase}", string(sp.phase)),
				sp.phase,
				string(sp.phase),
				sp.problem,
				att,
				now-10*scenarioMinMs,
				now-scenarioMinMs,
			))
		} else {
			jobs = append(jobs, scenarioMediaSpeechJob(
				sp.id,
				strings.ReplaceAll(e.MediaSpeechTpl, "{phase}", string(sp.phase)),
				sp.phase,
				string(sp.phase),
				sp.problem,
				nil,
				nil,
				now-8*scenarioMinMs,
				now-scenarioMinMs,
			))
		}
	}
	jobs = append(jobs, protocol.NewMediaJobUnderstanding(protocol.MediaUnderstandingJob{
		Kind:   protocol.MediaUnderstandingJobKindUnderstanding,
		Id:     "job-edge-understanding",
		Prompt: e.MediaUnderstandingPrompt,
		Inputs: []protocol.MediaInputReference{
			{
				Id:   "in-edge-1",
				Kind: protocol.MediaInputKindImage,
				Name: "edge-trace.png",
				Mime: "image/png",
				Size: 120_000,
				Hash: scenarioLongSha,
			},
		},
		Model:            "moss-vision-1",
		Connection:       "moss-main",
		Revision:         1,
		Source:           protocol.MediaSourceUser(),
		Phase:            protocol.MediaUnderstandingPhaseGenerating,
		PhaseText:        "generating",
		Cleanup:          protocol.MediaCleanupPending,
		CanCancel:        true,
		CanCleanup:       false,
		CanRetryDownload: protocol.LitFalse{},
		CreatedAt:        now - 2*scenarioMinMs,
		UpdatedAt:        now - scenarioMinMs,
	}))
	return jobs
}

func scenarioSpent(tokens int64, cny float64) protocol.Spent {
	return protocol.Spent{
		Tokens: tokens,
		Cny:    protocol.Ptr(protocol.JsNumber(cny)),
	}
}

func scenarioLastRun(outcome protocol.Outcome, summary string, at protocol.Millis, spent *protocol.Spent) protocol.LastRun {
	return protocol.LastRun{
		Outcome: outcome,
		Summary: summary,
		At:      at,
		Spent:   spent,
	}
}

func scenarioCallFact(at protocol.Millis, state protocol.CallState, reason string) protocol.Fact {
	return protocol.Fact{
		Type: protocol.FactTypeCallChanged,
		CallChanged: &protocol.FactCallChanged{
			At:     at,
			State:  state,
			Reason: reason,
		},
	}
}

func scenarioLocalMachine(at, joinedAt protocol.Millis) protocol.Fact {
	return protocol.Fact{
		Type: protocol.FactTypeMachineChanged,
		MachineChanged: &protocol.FactMachineChanged{
			At: at,
			Machine: protocol.Machine{
				Id:       "local",
				Name:     "Mac Studio",
				Here:     true,
				Online:   true,
				JoinedAt: joinedAt,
			},
		},
	}
}

func scenarioMentionFact(now protocol.Millis, msgID string, number int64, fromSession, agentID, agentName, text string, at protocol.Millis) protocol.Fact {
	msg := scenarioMessage(
		"general",
		number,
		protocol.ActorAgent(agentID, protocol.AgentRoleWorker, protocol.Ptr(agentName), nil),
		protocol.MessageKindChat,
		text,
		at,
	)
	msg.Id = msgID
	msg.From = fromSession
	return protocol.Fact{
		Type: protocol.FactTypeUserMentionsChanged,
		UserMentionsChanged: &protocol.FactUserMentionsChanged{
			At: now,
			Mentions: []protocol.UserMention{
				{
					Message: msg,
					Channel: "general",
					Address: "#general",
				},
			},
		},
	}
}

func scenarioPushSessions(facts *[]protocol.Fact, at protocol.Millis, sessions []protocol.Session) {
	for _, s := range sessions {
		*facts = append(*facts, protocol.Fact{
			Type:           protocol.FactTypeSessionChanged,
			SessionChanged: &protocol.FactSessionChanged{At: at, Session: s},
		})
	}
}

func scenarioPushIssues(facts *[]protocol.Fact, at protocol.Millis, issues []protocol.Issue) {
	for _, iss := range issues {
		*facts = append(*facts, protocol.Fact{
			Type:         protocol.FactTypeIssueChanged,
			IssueChanged: &protocol.FactIssueChanged{At: at, Issue: iss},
		})
	}
}

func scenarioPushChannels(facts *[]protocol.Fact, at protocol.Millis, channels []protocol.Channel) {
	for _, ch := range channels {
		*facts = append(*facts, protocol.Fact{
			Type:           protocol.FactTypeChannelChanged,
			ChannelChanged: &protocol.FactChannelChanged{At: at, Channel: ch},
		})
	}
}

func scenarioPushConnectors(facts *[]protocol.Fact, at protocol.Millis, statuses []protocol.ConnectorStatus) {
	for _, st := range statuses {
		*facts = append(*facts, protocol.Fact{
			Type:             protocol.FactTypeConnectorChanged,
			ConnectorChanged: &protocol.FactConnectorChanged{At: at, Status: st},
		})
	}
}

func scenarioIssue(id string, number int64, title string, priority protocol.Priority, createdAt protocol.Millis) protocol.Issue {
	t := protocol.NewIssue(id, number, title, createdAt)
	t.Priority = priority
	return t
}

func scenarioRepoIssue(id string, number int64, title string, priority protocol.Priority, createdAt protocol.Millis) protocol.Issue {
	t := scenarioIssue(id, number, title, priority, createdAt)
	t.Repo = protocol.Ptr("vibevalley")
	return t
}

func scenarioAssignedIssue(id string, number int64, title string, priority protocol.Priority, createdAt protocol.Millis, agent, session string, assignedAt protocol.Millis) protocol.Issue {
	t := scenarioRepoIssue(id, number, title, priority, createdAt)
	scenarioAssign(&t, agent, session, assignedAt)
	return t
}

func scenarioClosedIssue(id string, number int64, title string, priority protocol.Priority, createdAt protocol.Millis, delivered protocol.Landing, closedAt protocol.Millis) protocol.Issue {
	t := scenarioRepoIssue(id, number, title, priority, createdAt)
	t.Delivered = &delivered
	t.ClosedAt = &closedAt
	return t
}

func scenarioChildIssue(parent, id string, number int64, title string, priority protocol.Priority, createdAt protocol.Millis, blockedBy []string) protocol.Issue {
	t := scenarioRepoIssue(id, number, title, priority, createdAt)
	t.Parent = protocol.Ptr(parent)
	t.BlockedBy = append([]string{}, blockedBy...)
	return t
}

func scenarioWorker(id, name, agent, runtimeName string, hiredAt protocol.Millis) protocol.Session {
	s := protocol.NewSession(
		id,
		protocol.SessionControllerIssueBoard,
		name,
		runtimeName,
		protocol.ExecutionPolicyDirectCwd(protocol.Ptr("vibevalley"), protocol.SessionPermissionModeBypass),
		hiredAt,
	)
	if agent != "" {
		s.Profile = protocol.Ptr(agent)
	}
	s.Runs = 1
	return s
}

func scenarioWorkerWith(id, name, agent, runtimeName string, hiredAt protocol.Millis, phase protocol.Phase) protocol.Session {
	s := scenarioWorker(id, name, agent, runtimeName, hiredAt)
	s.Phase = phase
	return s
}

func scenarioBindWorkerIssue(s *protocol.Session, _ string, repo, _ *string, cwd *string, _ bool) {
	if cwd != nil {
		s.Cwd = cloneStrPtr(cwd)
	}
	if repo != nil {
		s.Policy = protocol.ExecutionPolicyDirectCwd(cloneStrPtr(repo), protocol.SessionPermissionModeBypass)
	}
}

func scenarioAcceptance(issue *protocol.Issue, passed, failed, pending int64) {
	issue.AcceptanceNoteId = protocol.Ptr("note_acc_" + issue.Id)
	issue.Acceptance = &protocol.AcceptanceProgress{
		Passed:        passed,
		Failed:        failed,
		Pending:       pending,
		NotApplicable: 0,
		Total:         passed + failed + pending,
	}
}

func scenarioAssign(t *protocol.Issue, agent, session string, at protocol.Millis) {
	t.Assignments = append(t.Assignments, protocol.Assignment{
		Id:         "as-" + t.Id,
		Issue:      t.Id,
		Agent:      agent,
		AssignedAt: at,
		Executions: []protocol.Execution{
			{Kind: protocol.ExecutionKindWorker, Session: session, StartedAt: at},
		},
	})
	t.QueuedAt = protocol.Ptr(at)
}

func scenarioAssignPending(t *protocol.Issue, agent string, at protocol.Millis) {
	t.Assignments = append(t.Assignments, protocol.Assignment{
		Id:         "as-" + t.Id,
		Issue:      t.Id,
		Agent:      agent,
		AssignedAt: at,
		Executions: []protocol.Execution{},
	})
}

func scenarioChannel(id string, chType protocol.ChannelType, isDefault bool, name *string, description string, at protocol.Millis) protocol.Channel {
	title := id
	if name != nil {
		title = *name
	}
	return protocol.Channel{
		Id:           id,
		Type:         chType,
		Default:      isDefault,
		Orchestrator: protocol.Ptr("orchestrator"),
		Position:     protocol.Ptr(int64(1)),
		Notify:       protocol.NotifyAll,
		Name:         cloneStrPtr(name),
		Description:  description,
		Replies:      0,
		Title:        title,
		At:           at,
	}
}

func scenarioMessage(channel string, number int64, actor protocol.Actor, kind protocol.MessageKind, text string, at protocol.Millis) protocol.ChatMessage {
	from := actor.ID
	name := actor.ID
	if actor.Name != nil {
		name = *actor.Name
	}
	return protocol.ChatMessage{
		Id:          fmt.Sprintf("m-%s-%d", channel, number),
		Number:      number,
		Channel:     channel,
		From:        from,
		Actor:       actor,
		Name:        name,
		Kind:        kind,
		Text:        text,
		Mentions:    []string{},
		At:          at,
		Revision:    1,
		Reactions:   []protocol.Reaction{},
		Attachments: []protocol.Attachment{},
		Embeds:      []protocol.Embed{},
	}
}

func scenarioCron(id, name string, when protocol.CronWhen, enabled bool, created protocol.Millis) protocol.Cron {
	return protocol.Cron{
		Id:      id,
		Name:    name,
		Text:    strings.ReplaceAll(getScenarioCopy().Common.CronTextTpl, "{name}", name),
		Channel: "general",
		Agent:   protocol.Ptr("orchestrator"),
		Repo:    protocol.Ptr("vibevalley"),
		When:    when,
		Tz:      "Asia/Shanghai",
		Enabled: enabled,
		Created: created,
		LastRun: protocol.Ptr(created + scenarioHourMs),
		By:      protocol.ActorKindUser,
		Pending: false,
	}
}

func scenarioConnector(id protocol.ConnectorID, state protocol.ConnectorState, ch, user *string, pending int64, since protocol.Millis) protocol.ConnectorStatus {
	var pausedUntil *int64
	if state == protocol.ConnectorStatePaused {
		pausedUntil = protocol.Ptr(since + scenarioHourMs)
	}
	return protocol.ConnectorStatus{
		Id:          id,
		State:       state,
		Channel:     cloneStrPtr(ch),
		User:        cloneStrPtr(user),
		Since:       protocol.Ptr(since),
		LastInbound: protocol.Ptr(since + scenarioMinMs),
		PausedUntil: pausedUntil,
		Pending:     pending,
	}
}

func scenarioDefaultMediaJobs(now protocol.Millis) []protocol.MediaJob {
	cm := &getScenarioCopy().Common
	return []protocol.MediaJob{
		scenarioMediaImageJob(
			"job-img-ready",
			cm.DefaultImagePrompt,
			protocol.MediaPhaseReady,
			cm.MediaReadyText,
			"",
			&protocol.Attachment{
				Id:   "lib-poster",
				Name: "farm-poster.png",
				Type: "image/png",
				Size: 482_113,
			},
			now-30*scenarioMinMs,
			now-29*scenarioMinMs,
		),
		scenarioMediaSpeechJob(
			"job-speech-ready",
			cm.DefaultSpeechPrompt,
			protocol.MediaPhaseReady,
			cm.MediaReadyText,
			"",
			&protocol.MediaAudioUsage{
				InputCharacters: protocol.Ptr(int64(12)),
			},
			&protocol.Attachment{
				Id:   "lib-speech",
				Name: "speech.wav",
				Type: "audio/wav",
				Size: 115_244,
			},
			now-20*scenarioMinMs,
			now-19*scenarioMinMs,
		),
	}
}

func scenarioSessionEvent(seq int64, at protocol.Millis, evType protocol.SessionEventType, run, text string) protocol.SessionEvent {
	ev := protocol.NewSessionEvent(seq, 1, at, evType, text)
	ev.Run = protocol.Ptr(run)
	return ev
}

func scenarioToolCall(seq int64, at protocol.Millis, run string, action protocol.ToolAction, tool, input string) protocol.SessionEvent {
	ev := protocol.NewSessionEvent(seq, 1, at, protocol.SessionEventTypeToolCall, "")
	ev.Run = protocol.Ptr(run)
	ev.Action = protocol.Ptr(action)
	ev.ActionText = protocol.Ptr(input)
	ev.Tool = protocol.Ptr(tool)
	ev.Input = protocol.Ptr(input)
	return ev
}

// ScenarioSessionEvents returns the session event log for density: one finished run, then for every density
// except minimal a second run still working; dense adds fifty-odd steps to the first run.
func ScenarioSessionEvents(density Density) []protocol.SessionEvent {
	if density == DensityEmpty {
		return []protocol.SessionEvent{}
	}
	ev := &getScenarioCopy().Events
	now := ScenarioNow
	t0 := now - 3*scenarioMinMs

	toolRes := protocol.NewSessionEvent(5, 1, t0+5_000, protocol.SessionEventTypeToolResult, "")
	toolRes.Run = protocol.Ptr("run-1")
	toolRes.Call = protocol.Ptr(int64(4))
	toolRes.Output = protocol.Ptr("export function isExpired() {}")
	toolRes.Ok = protocol.Ptr(true)

	events := []protocol.SessionEvent{
		scenarioSessionEvent(1, t0, protocol.SessionEventTypeRunStart, "run-1", ""),
		scenarioSessionEvent(2, t0+1_000, protocol.SessionEventTypeUserMessage, "run-1", ev.Run1User),
		scenarioSessionEvent(3, t0+2_000, protocol.SessionEventTypeAssistantThinking, "run-1", ev.Run1Thinking),
		scenarioToolCall(4, t0+4_000, "run-1", protocol.ToolActionReadFile, "read", "session.ts"),
		toolRes,
		scenarioSessionEvent(6, t0+12_000, protocol.SessionEventTypeAssistantMessage, "run-1", ev.Run1Assistant),
	}
	if density == DensityDense {
		for i := int64(7); i <= 58; i++ {
			at := t0 + i*2_000
			iStr := strconv.FormatInt(i, 10)
			if i%2 == 0 {
				events = append(events, scenarioSessionEvent(i, at, protocol.SessionEventTypeAssistantMessage, "run-1", strings.ReplaceAll(ev.DenseStepTpl, "{i}", iStr)))
			} else {
				events = append(events, scenarioToolCall(i, at, "run-1", protocol.ToolActionRunCommand, "bash", "step-"+iStr))
			}
		}
	}
	next := int64(len(events)) + 1
	if density == DensityMinimal {
		events = append(events, scenarioSessionEvent(next, now-30_000, protocol.SessionEventTypeRunEnd, "run-1", ""))
	} else {
		events = append(events,
			scenarioSessionEvent(next, now-45_000, protocol.SessionEventTypeRunStart, "run-2", ""),
			scenarioSessionEvent(next+1, now-44_000, protocol.SessionEventTypeUserMessage, "run-2", ev.Run2User),
			scenarioToolCall(next+2, now-30_000, "run-2", protocol.ToolActionRunCommand, "bash", "vp test run"),
		)
	}
	return events
}

// ScenarioSessionEventPage builds the session.event.list page for ScenarioSessionEvents.
func ScenarioSessionEventPage(density Density) protocol.SessionEventPage {
	events := ScenarioSessionEvents(density)
	var endMs int64
	var oldestSeq, newestSeq *int64
	if len(events) > 0 {
		endMs = events[len(events)-1].Time
		o := events[0].Seq
		n := events[len(events)-1].Seq
		oldestSeq = &o
		newestSeq = &n
	}
	trajectory := ProjectTrajectory(events, endMs)
	return protocol.SessionEventPage{
		OldestSeq:  oldestSeq,
		NewestSeq:  newestSeq,
		HasMore:    false,
		Events:     events,
		Trajectory: trajectory,
	}
}

// ScenarioFixture holds a scenario fixture's relative path and pretty-printed JSON contents.
type ScenarioFixture struct {
	Path    string
	Content string
}

// ScenarioFixtureFiles returns the two fixture JSON documents (state and trajectory) for density.
func ScenarioFixtureFiles(density Density) [2]ScenarioFixture {
	slug := density.Slug()
	stateJSON, err := json.MarshalIndent(Preset(density), "", "  ")
	if err != nil {
		panic("serialize scenario state: " + err.Error())
	}
	pageJSON, err := json.MarshalIndent(ScenarioSessionEventPage(density), "", "  ")
	if err != nil {
		panic("serialize scenario event page: " + err.Error())
	}
	return [2]ScenarioFixture{
		{Path: fmt.Sprintf("scenarios/%s/state.json", slug), Content: string(stateJSON)},
		{Path: fmt.Sprintf("trajectory/%s.json", slug), Content: string(pageJSON)},
	}
}
