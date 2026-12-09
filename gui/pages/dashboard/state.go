// Package dashboard implements the desktop Workbench Overview, Retro, and Runs dashboard page.
package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type dashboardUXState struct {
	secondaryOpen *myui.Signal[bool]
	digestOpen    *myui.Signal[bool]
}

// Page owns UI state, digest/retro caches, async RPC tasks, and navigation callbacks for `/dashboard`.
type Page struct {
	mu                sync.Mutex
	tab               string // "overview" | "retro" | "runs"
	retroWindow       protocol.RetroWindow
	runsFilter        string // "all" | "active" | "ended"
	digest            *protocol.MorningDigest
	digestLoaded      bool
	digestBoardSeq    int64
	digestLoading     bool
	retro             *protocol.IssueRetroReport
	retroWindowLoaded protocol.RetroWindow
	retroBoardSeq     int64
	retroLoading      bool
	tasks             *kitcore.TaskGroup
	triageConfirmed   map[string]bool
	triageDismissed   map[string]bool
	refreshCount      int
	ux                *dashboardUXState
	OnSelectIssue     func(id protocol.IssueId)
	OnSelectChannel   func(id string)
	OnSelectSession   func(id string)
	OnFilterBoardRepo func(repo string)
	OnSetBoardScope   func(scope string)
	OnNewIssue        func(s *shell.Shell, status protocol.IssueStatus)
	ArchivedInbox     func() map[string]bool
}

// New constructs a Dashboard page defaulted to Overview and a 7-day Retro window.
func New() *Page {
	return &Page{
		tab:             "overview",
		retroWindow:     protocol.RetroWindowDays7,
		runsFilter:      "all",
		triageConfirmed: map[string]bool{},
		triageDismissed: map[string]bool{},
		ux: &dashboardUXState{
			secondaryOpen: myui.NewSignal(true),
			digestOpen:    myui.NewSignal(true),
		},
	}
}

// Close shuts down background RPC tasks owned by the Dashboard page.
func (st *Page) Close() {
	if st == nil {
		return
	}
	st.mu.Lock()
	tg := st.tasks
	st.tasks = nil
	st.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

func (st *Page) Tab() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.tab
}

func (st *Page) SetTab(tab string) {
	st.mu.Lock()
	st.tab = tab
	st.mu.Unlock()
}

func (st *Page) RetroWindow() protocol.RetroWindow {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.retroWindow
}

func (st *Page) SecondaryOpen() bool {
	if st.ux == nil || st.ux.secondaryOpen == nil {
		return true
	}
	return st.ux.secondaryOpen.Peek()
}

// BuildDecisionQueue constructs the prioritized decision queue for tests and overview rendering.
func (st *Page) BuildDecisionQueue(s *shell.Shell, board *protocol.BoardSlice, sessions *protocol.SessionsSlice, inbox *protocol.InboxSlice) []DecisionItem {
	return st.buildDecisionQueue(s, board, sessions, inbox)
}

func trackSignals(s *shell.Shell) {
	s.TrackRev()
	if s == nil {
		return
	}
	shell.TrackSeqSig(s.BoardSeq)
	shell.TrackSeqSig(s.SessionsSeq)
	shell.TrackSeqSig(s.CollabSeq)
	shell.TrackSeqSig(s.InboxSeq)
}

func inboxKindLabel(_ *shell.Shell, k protocol.InboxKind, fallback string) string {
	switch k {
	case protocol.InboxKindReview:
		return locales.InboxReview()
	case protocol.InboxKindMention:
		return locales.InboxMention()
	case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
		return locales.CommonAsking()
	case protocol.InboxKindFix, protocol.InboxKindConflict:
		return locales.InboxFix()
	case protocol.InboxKindBudgetReached:
		return locales.InboxBudget()
	case protocol.InboxKindInterrupted:
		return locales.InboxInterrupted()
	default:
		if fallback != "" {
			return fallback
		}
		return string(k)
	}
}

func uxText(s *shell.Shell, zh, en string) string {
	if s != nil && s.Locale == protocol.LocaleEn {
		return en
	}
	return zh
}

// OpenOrchestratorChat opens or navigates to the direct channel for agentID.
func (st *Page) OpenOrchestratorChat(s *shell.Shell, agentID string) {
	if agentID == "" {
		agentID = "orchestrator"
	}
	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), "channel.direct.create", protocol.ChannelDirectCreateInput{Agent: agentID}); err == nil && len(reply.Payload) > 0 {
			var chID string
			if json.Unmarshal(reply.Payload, &chID) == nil && strings.TrimSpace(chID) != "" {
				if st.OnSelectChannel != nil {
					st.OnSelectChannel(strings.TrimSpace(chID))
				}
				s.Navigate("/channels/" + strings.TrimSpace(chID))
				return
			}
		}
	}
	s.Navigate("/channels")
}

type dashboardAttentionItem struct {
	Key        string
	Title      string
	Subtitle   string
	Tone       string // "warn" | "bad" | "info"
	IssueID    string
	SessionID  string
	ChannelID  string
	TargetKind string // "issue" | "session" | "channel" | "inbox"
}

type DecisionItem struct {
	Item     dashboardAttentionItem
	Category string // "approval" | "mention" | "review" | "high_priority"
	Priority int    // higher = pinned earlier
}

// #094: Time-of-day aware greeting + vector icon.
func TimeGreeting(s *shell.Shell, now time.Time) (string, string) {
	h := now.Hour()
	switch {
	case h >= 5 && h < 12:
		return uxText(s, "早上好", "Good morning"), "themeLight"
	case h >= 12 && h < 14:
		return uxText(s, "中午好", "Good midday"), "themeLight"
	case h >= 14 && h < 18:
		return uxText(s, "下午好", "Good afternoon"), "themeLight"
	case h >= 18 && h < 23:
		return uxText(s, "晚上好", "Good evening"), "themeDark"
	default:
		return uxText(s, "夜深了，注意休息", "Late night — take care"), "themeDark"
	}
}

// #022 / #094: Build priority-ranked decision queue (Approvals/Blocked > Mentions > Reviews > High-Priority Issues).
func (st *Page) buildDecisionQueue(
	s *shell.Shell,
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
) []DecisionItem {
	out := make([]DecisionItem, 0, 10)
	seenIssue := make(map[string]bool)

	var archived map[string]bool
	if st.ArchivedInbox != nil {
		archived = st.ArchivedInbox()
	}

	for _, sess := range sessions.Sessions {
		if sess.Phase.Tag == protocol.PhaseKindFailed {
			out = append(out, DecisionItem{
				Item: dashboardAttentionItem{
					Key: "sess:" + sess.Id, Title: sess.Name, Subtitle: locales.DashboardSessionNeedsAttention(),
					Tone: "bad", SessionID: sess.Id, TargetKind: "session",
				},
				Category: "approval", Priority: 100,
			})
		}
	}

	for _, item := range inbox.Items {
		if archived[item.Id] {
			continue
		}
		title := item.Words.Title
		if title == "" {
			title = item.Who
		}
		if title == "" {
			title = locales.DashboardWaitingOnYou2()
		}
		sub := inboxKindLabel(s, item.Kind, item.Text)
		tone, cat, prio := "warn", "approval", 90
		switch item.Kind {
		case protocol.InboxKindFix, protocol.InboxKindConflict, protocol.InboxKindInterrupted, protocol.InboxKindBudgetReached:
			tone, cat, prio = "bad", "approval", 98
		case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
			tone, cat, prio = "warn", "approval", 95
		case protocol.InboxKindMention:
			tone, cat, prio = "info", "mention", 80
		case protocol.InboxKindReview:
			tone, cat, prio = "warn", "review", 65
		}
		att := dashboardAttentionItem{Key: "inbox:" + item.Id, Title: title, Subtitle: sub, Tone: tone, TargetKind: "inbox"}
		if item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil {
			att.TargetKind, att.IssueID = "issue", item.Target.Issue.Id
			seenIssue[item.Target.Issue.Id] = true
		} else if item.Target.Kind == protocol.InboxTargetKindSession && item.Target.Session != nil {
			att.TargetKind, att.SessionID = "session", item.Target.Session.Id
		} else if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil {
			att.TargetKind, att.ChannelID = "channel", item.Target.Chat.Channel
		}
		out = append(out, DecisionItem{Item: att, Category: cat, Priority: prio})
	}

	for _, iss := range board.Issues {
		if seenIssue[iss.Id] {
			continue
		}
		if iss.Stage.State == protocol.IssueStageKindAsking || iss.Stage.State == protocol.IssueStageKindStuck {
			out = append(out, DecisionItem{
				Item: dashboardAttentionItem{
					Key: "stuck:" + iss.Id, Title: fmt.Sprintf("#%d %s", iss.Number, iss.Title),
					Subtitle: uxText(s, "等待你的审批或决策", "Waiting on your approval"),
					Tone:     "bad", IssueID: iss.Id, TargetKind: "issue",
				},
				Category: "approval", Priority: 96,
			})
			seenIssue[iss.Id] = true
			continue
		}
		if iss.Status == protocol.IssueStatusInReview {
			out = append(out, DecisionItem{
				Item: dashboardAttentionItem{
					Key: "review:" + iss.Id, Title: fmt.Sprintf("#%d %s", iss.Number, iss.Title),
					Subtitle: locales.DashboardIssueInReview(), Tone: "warn", IssueID: iss.Id, TargetKind: "issue",
				},
				Category: "review", Priority: 60,
			})
			seenIssue[iss.Id] = true
		} else if !iss.Status.IsClosed() && (iss.Priority == protocol.PriorityUrgent || iss.Priority == protocol.PriorityHigh) {
			prio, tone := 45, "warn"
			if iss.Priority == protocol.PriorityUrgent {
				prio, tone = 52, "bad"
			}
			out = append(out, DecisionItem{
				Item: dashboardAttentionItem{
					Key: "high:" + iss.Id, Title: fmt.Sprintf("#%d %s", iss.Number, iss.Title),
					Subtitle: uxText(s, "高优先级待办工单", "High-priority open issue"),
					Tone:     tone, IssueID: iss.Id, TargetKind: "issue",
				},
				Category: "high_priority", Priority: prio,
			})
			seenIssue[iss.Id] = true
		}
	}

	slices.SortStableFunc(out, func(a, b DecisionItem) int {
		if a.Priority > b.Priority {
			return -1
		}
		if a.Priority < b.Priority {
			return 1
		}
		return 0
	})
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

// #094: Dynamically rank top-level overview sections based on live work state.
func ComputeSectionOrder(decisions []DecisionItem, working []protocol.SessionView) []string {
	for _, d := range decisions {
		if d.Priority >= 60 {
			return []string{"decisions", "secondary", "digest"}
		}
	}
	if len(working) > 0 && len(decisions) == 0 {
		return []string{"secondary", "decisions", "digest"}
	}
	return []string{"decisions", "secondary", "digest"}
}

func decisionCategoryLabel(s *shell.Shell, cat string) (string, components.TagTone) {
	switch cat {
	case "approval":
		return uxText(s, "待审批", "Approval"), components.TagToneBad
	case "mention":
		return uxText(s, "@提及", "Mention"), components.TagToneInfo
	case "review":
		return uxText(s, "待验收", "Review"), components.TagToneWait
	default:
		return uxText(s, "高优", "High"), components.TagToneWait
	}
}

func (st *Page) openDecisionTarget(s *shell.Shell, item dashboardAttentionItem) {
	switch item.TargetKind {
	case "issue":
		if st.OnSelectIssue != nil {
			st.OnSelectIssue(item.IssueID)
		}
		s.Navigate("/board/" + item.IssueID)
	case "session":
		if st.OnSelectSession != nil {
			st.OnSelectSession(item.SessionID)
		}
		s.Navigate("/sessions/" + item.SessionID)
	case "channel":
		if st.OnSelectChannel != nil {
			st.OnSelectChannel(item.ChannelID)
		}
		s.Navigate("/channels/" + item.ChannelID)
	default:
		s.Navigate("/inbox")
	}
}

func (st *Page) ensureTasksLocked() *kitcore.TaskGroup {
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.tasks
}

// ResolveMorningDigest returns the cached or freshly-loaded morning digest for board.
func (st *Page) ResolveMorningDigest(s *shell.Shell, board *protocol.BoardSlice, sessions *protocol.SessionsSlice) protocol.MorningDigest {
	boardSeq := board.Seq
	st.mu.Lock()
	cached := st.digest
	loaded := st.digestLoaded && st.digestBoardSeq == boardSeq
	alreadyLoading := st.digestLoading
	if !loaded && !alreadyLoading && platform.IsAppRunning() && s.Bridge != nil {
		st.digestLoading = true
		tg := st.ensureTasksLocked()
		st.mu.Unlock()
		tg.Go("dashboard-digest", func(parentCtx context.Context) {
			ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
			reply, err := s.Bridge.Call(ctx, "issue.digest.get", protocol.IssueDigestGetInput{})
			cancel()
			st.mu.Lock()
			st.digestLoading = false
			if err == nil && len(reply.Payload) > 0 {
				var got protocol.MorningDigest
				if json.Unmarshal(reply.Payload, &got) == nil {
					st.digest = &got
					st.digestLoaded = true
					st.digestBoardSeq = boardSeq
				}
			}
			st.mu.Unlock()
			s.WakeSliceFromBackground(protocol.SliceMaskBoard)
		})
		if cached != nil {
			return *cached
		}
		return deriveMorningDigestFromSlices(board, sessions)
	}
	st.mu.Unlock()

	if loaded && cached != nil {
		return *cached
	}

	if s.Bridge != nil && !platform.IsAppRunning() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		reply, err := s.Bridge.Call(ctx, "issue.digest.get", protocol.IssueDigestGetInput{})
		cancel()
		if err == nil && len(reply.Payload) > 0 {
			var got protocol.MorningDigest
			if json.Unmarshal(reply.Payload, &got) == nil {
				st.mu.Lock()
				st.digest = &got
				st.digestLoaded = true
				st.digestBoardSeq = boardSeq
				st.mu.Unlock()
				return got
			}
		}
	}

	derived := deriveMorningDigestFromSlices(board, sessions)
	st.mu.Lock()
	st.digest = &derived
	st.digestLoaded = true
	st.digestBoardSeq = boardSeq
	st.mu.Unlock()
	return derived
}

func deriveMorningDigestFromSlices(board *protocol.BoardSlice, sessions *protocol.SessionsSlice) protocol.MorningDigest {
	nowMs := time.Now().UnixMilli()
	var completed []protocol.DigestIssueRef
	for _, iss := range board.Issues {
		if iss.Status == protocol.IssueStatusDone {
			completed = append(completed, protocol.DigestIssueRef{
				Id:     iss.Id,
				Number: iss.Number,
				Title:  iss.Title,
			})
		}
	}
	if len(completed) > 6 {
		completed = completed[:6]
	}

	var runsTotal, runsCompleted int64
	for _, sess := range sessions.Sessions {
		runsTotal += sess.Runs
		if sess.Phase.Tag == protocol.PhaseKindResting || sess.Phase.Tag == protocol.PhaseKindDone {
			runsCompleted += sess.Runs
		}
	}

	health := slices.Clone(board.RepoHealth)
	if len(health) == 0 {
		byRepo := map[string]*protocol.RepoHealth{}
		for _, iss := range board.Issues {
			if iss.Repo == nil || strings.TrimSpace(*iss.Repo) == "" {
				continue
			}
			repoName := strings.TrimSpace(*iss.Repo)
			rh, ok := byRepo[repoName]
			if !ok {
				nowCopy := nowMs
				rh = &protocol.RepoHealth{
					Repo:         repoName,
					Status:       protocol.RepoHealthStatusOnTrack,
					LastCommitAt: &nowCopy,
					EvaluatedAt:  nowMs,
				}
				byRepo[repoName] = rh
			}
			if !iss.Status.IsClosed() {
				rh.OpenIssues++
			}
			if iss.Status == protocol.IssueStatusInProgress {
				rh.InProgressIssues++
			}
			if iss.Status == protocol.IssueStatusInReview {
				rh.InReviewIssues++
			}
		}
		for _, rh := range byRepo {
			health = append(health, *rh)
		}
		slices.SortFunc(health, func(a, b protocol.RepoHealth) int {
			return strings.Compare(a.Repo, b.Repo)
		})
	}

	return protocol.MorningDigest{
		GeneratedAt: nowMs,
		Progress: protocol.DigestProgressSummary{
			CompletedRecent: completed,
			RunsTotal:       runsTotal,
			RunsCompleted:   runsCompleted,
		},
		RepoHealth: health,
	}
}

// ResolveRetroReport returns the cached or freshly-loaded retro report for board/win.
func (st *Page) ResolveRetroReport(s *shell.Shell, board *protocol.BoardSlice, win protocol.RetroWindow) protocol.IssueRetroReport {
	boardSeq := board.Seq
	st.mu.Lock()
	if st.retro != nil && st.retroWindowLoaded == win && st.retroBoardSeq == boardSeq {
		out := *st.retro
		st.mu.Unlock()
		return out
	}
	cached := st.retro
	alreadyLoading := st.retroLoading
	if !alreadyLoading && platform.IsAppRunning() && s.Bridge != nil {
		st.retroLoading = true
		tg := st.ensureTasksLocked()
		st.mu.Unlock()
		wCopy := win
		tg.Go("dashboard-retro", func(parentCtx context.Context) {
			ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
			reply, err := s.Bridge.Call(ctx, "issue.retro.get", protocol.IssueRetroGetInput{Window: &wCopy})
			cancel()
			st.mu.Lock()
			st.retroLoading = false
			if err == nil && len(reply.Payload) > 0 {
				var got protocol.IssueRetroReport
				if json.Unmarshal(reply.Payload, &got) == nil {
					st.retro = &got
					st.retroWindowLoaded = win
					st.retroBoardSeq = boardSeq
				}
			}
			st.mu.Unlock()
			s.WakeSliceFromBackground(protocol.SliceMaskBoard)
		})
		if cached != nil && st.retroWindowLoaded == win {
			return *cached
		}
		return core.IssueRetro(board.Issues, win, time.Now().UnixMilli())
	}
	st.mu.Unlock()

	if s.Bridge != nil && !platform.IsAppRunning() {
		wCopy := win
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		reply, err := s.Bridge.Call(ctx, "issue.retro.get", protocol.IssueRetroGetInput{Window: &wCopy})
		cancel()
		if err == nil && len(reply.Payload) > 0 {
			var got protocol.IssueRetroReport
			if json.Unmarshal(reply.Payload, &got) == nil {
				st.mu.Lock()
				st.retro = &got
				st.retroWindowLoaded = win
				st.retroBoardSeq = boardSeq
				st.mu.Unlock()
				return got
			}
		}
	}

	computed := core.IssueRetro(board.Issues, win, time.Now().UnixMilli())
	st.mu.Lock()
	st.retro = &computed
	st.retroWindowLoaded = win
	st.retroBoardSeq = boardSeq
	st.mu.Unlock()
	return computed
}

func countWorkingSessions(sessions []protocol.SessionView) int {
	n := 0
	for _, sess := range sessions {
		if !sess.FreeUser && sess.Phase.Tag == protocol.PhaseKindWorking {
			n++
		}
	}
	return n
}

func workingSessionsOf(sessions []protocol.SessionView) []protocol.SessionView {
	out := make([]protocol.SessionView, 0)
	for _, sess := range sessions {
		if !sess.FreeUser && sess.Phase.Tag == protocol.PhaseKindWorking {
			out = append(out, sess)
		}
	}
	return out
}

func countWaitingInbox(items []protocol.InboxItem) int {
	n := 0
	for _, it := range items {
		if it.Kind == protocol.InboxKindAsk || it.Kind == protocol.InboxKindCronAsk || it.Kind == protocol.InboxKindMention {
			n++
		}
	}
	return n
}

func countDashboardIssues(board *protocol.BoardSlice) (openCount int, reviewCount int) {
	lc := board.BoardSummary.LaneCounts
	if lc.Todo+lc.InProgress+lc.InReview+lc.Backlog+lc.Done+lc.Canceled > 0 {
		return int(lc.Todo + lc.InProgress), int(lc.InReview)
	}
	for _, iss := range board.Issues {
		switch iss.Status {
		case protocol.IssueStatusTodo, protocol.IssueStatusInProgress:
			openCount++
		case protocol.IssueStatusInReview:
			reviewCount++
		}
	}
	return openCount, reviewCount
}

func repoHealthBadgeStyle(s *shell.Shell, status protocol.RepoHealthStatus, p components.Palette) (bg, fg style.Color, text string) {
	switch status {
	case protocol.RepoHealthStatusAtRisk:
		return p.WarnSoft, p.WarnInk, locales.DashboardAtRisk()
	case protocol.RepoHealthStatusOffTrack:
		return p.BadSoft, p.Berry, locales.DashboardOffTrack()
	default:
		return p.OkSoft, p.OkInk, locales.DashboardOnTrack()
	}
}

func repoHealthDetailText(s *shell.Shell, rh protocol.RepoHealth, nowMs int64) string {
	if rh.Status != protocol.RepoHealthStatusOnTrack && len(rh.Reasons) > 0 {
		parts := make([]string, 0, len(rh.Reasons))
		for _, r := range rh.Reasons {
			parts = append(parts, repoHealthReasonLabel(s, r))
		}
		return strings.Join(parts, "、")
	}
	if rh.LastCommitAt != nil && *rh.LastCommitAt > 0 {
		return locales.DashboardLastCommit() + relativeAgoText(s, *rh.LastCommitAt, nowMs)
	}
	return fmt.Sprintf(locales.DashboardDActiveDIn(), rh.InProgressIssues, rh.InReviewIssues)
}

func repoHealthReasonLabel(s *shell.Shell, r protocol.RepoHealthReason) string {
	switch r {
	case protocol.RepoHealthReasonBlockedIssues:
		return locales.DashboardHasBlockedIssues()
	case protocol.RepoHealthReasonOverdueIssues:
		return locales.DashboardHasOverdueIssues()
	case protocol.RepoHealthReasonStuckIssues:
		return locales.DashboardHasStuckIssues()
	case protocol.RepoHealthReasonFailedChecks:
		return locales.DashboardHasFailedChecks()
	case protocol.RepoHealthReasonAskingUser:
		return locales.DashboardWaitingOnResponse()
	case protocol.RepoHealthReasonNoActiveProgress:
		return locales.DashboardNoActiveProgress()
	case protocol.RepoHealthReasonStaleActivity:
		return locales.DashboardStaleActivity()
	default:
		return locales.DashboardOnTrack()
	}
}

func relativeAgoText(s *shell.Shell, tsMs, nowMs int64) string {
	diff := nowMs - tsMs
	if diff < 60_000 {
		return locales.DashboardJustNow()
	}
	mins := diff / 60_000
	if mins < 60 {
		return locales.DashboardDmAgo(int(mins))
	}
	hours := mins / 60
	if hours < 24 {
		return locales.DashboardDhAgo(int(hours))
	}
	days := hours / 24
	return locales.DashboardDdAgo(int(days))
}

func formatCompactTokens(tokens int64) string {
	if tokens >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(tokens)/1_000_000)
	}
	if tokens >= 1_000 {
		return fmt.Sprintf("%.1fk", float64(tokens)/1_000)
	}
	return fmt.Sprintf("%d", tokens)
}

func formatDurationCompact(ms int64, s *shell.Shell) string {
	if ms < 60_000 {
		return locales.DashboardDs(int(max(1, ms/1000)))
	}
	mins := ms / 60_000
	if mins < 60 {
		return locales.DashboardDm(int(mins))
	}
	hours := float64(ms) / 3_600_000.0
	return locales.Dashboard1fh(fmt.Sprintf("%.1f", hours))
}
