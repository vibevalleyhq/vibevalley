// Package dashboard implements the desktop Workbench Overview, Retro, and Runs dashboard page.
// All UI state lives on the MyGo main thread using Solid-2 Stores, Signals, and Memos
// with zero mutexes.
package dashboard

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type dashboardUXState struct {
	secondaryOpen *myui.Signal[bool]
	digestOpen    *myui.Signal[bool]
}

// Page owns UI state, digest/retro caches, and navigation callbacks for `/dashboard`
// on the MyGo main thread with zero mutexes.
type Page struct {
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
	triageConfirmed   map[string]bool
	triageDismissed   map[string]bool
	refreshCount      int
	ux                *dashboardUXState
	tasks             *kitcore.TaskGroup

	OnOpenChat    func(s *state.App, agentID string)
	ArchivedInbox func() map[string]bool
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
			secondaryOpen: myui.NewSignal(false),
			digestOpen:    myui.NewSignal(true),
		},
		tasks: kitcore.NewTaskGroup(context.Background()),
	}
}

// Close shuts down background RPC tasks owned by the Dashboard page.
func (st *Page) Close() {
	if st == nil || st.tasks == nil {
		return
	}
	_ = st.tasks.Shutdown(time.Second)
}

func (st *Page) ensureTasks() *kitcore.TaskGroup {
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.tasks
}

func (st *Page) callAsync[Req, Resp any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, Resp],
	req Req,
	onDone func(Resp, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !s.IsAppRunning() || !s.HasLiveWindow() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(resp, err)
		}
		return
	}
	st.ensureTasks().Go("dashboard-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.UpdateOnMain(func() {
				onDone(resp, err)
			})
		}
	})
}

func boardSliceGet(s *state.App) *protocol.BoardSlice {
	if s == nil {
		return &protocol.BoardSlice{}
	}
	if s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Get()
		if s.Bridge != nil {
			if fresh := s.Bridge.Board(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		if b := s.Bridge.Board(); b != nil {
			return b
		}
	}
	return &protocol.BoardSlice{}
}

func sessionsSliceGet(s *state.App) *protocol.SessionsSlice {
	if s == nil {
		return &protocol.SessionsSlice{}
	}
	if s.Store != nil && s.Store.Sessions != nil {
		snap := s.Store.Sessions.Get()
		if s.Bridge != nil {
			if fresh := s.Bridge.Sessions(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			return ss
		}
	}
	return &protocol.SessionsSlice{}
}

func inboxSliceGet(s *state.App) *protocol.InboxSlice {
	if s == nil {
		return &protocol.InboxSlice{}
	}
	if s.Store != nil && s.Store.Inbox != nil {
		snap := s.Store.Inbox.Get()
		if s.Bridge != nil {
			if fresh := s.Bridge.Inbox(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		if in := s.Bridge.Inbox(); in != nil {
			return in
		}
	}
	return &protocol.InboxSlice{}
}

func (st *Page) Tab() string {
	return st.tab
}

func (st *Page) SetTab(tab string) {
	st.tab = tab
}

func (st *Page) RetroWindow() protocol.RetroWindow {
	return st.retroWindow
}

func (st *Page) SecondaryOpen() bool {
	if st.ux == nil || st.ux.secondaryOpen == nil {
		return true
	}
	return st.ux.secondaryOpen.Peek()
}

// BuildDecisionQueue constructs the prioritized decision queue for tests and overview rendering.
func (st *Page) BuildDecisionQueue(s *state.App, board *protocol.BoardSlice, sessions *protocol.SessionsSlice, inbox *protocol.InboxSlice) []DecisionItem {
	return st.buildDecisionQueue(s, board, sessions, inbox)
}

func uxText(s *state.App, zh, en string) string { return s.Text(zh, en) }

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
	Category string // "approval" | "failed" | "mention" | "review" | "high_priority"
	Priority int    // higher = pinned earlier
}

// #094: Time-of-day aware greeting + vector icon.
func TimeGreeting(s *state.App, now time.Time) (string, string) {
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
	s *state.App,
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
				Category: "failed", Priority: 100,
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
		sub := rich.InboxKindLabel(item.Kind, item.Words.Label)
		tone, cat, prio := "warn", "approval", 90
		switch item.Kind {
		case protocol.InboxKindFix, protocol.InboxKindConflict, protocol.InboxKindInterrupted, protocol.InboxKindBudgetReached:
			tone, cat, prio = "bad", "failed", 98
		case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
			tone, cat, prio = "warn", "approval", 95
		case protocol.InboxKindMention:
			tone, cat, prio = "neutral", "mention", 80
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
			category, tone, sub := "approval", "warn", locales.MobileAwaitingReply()
			if iss.Stage.State == protocol.IssueStageKindStuck {
				category, tone, sub = "failed", "bad", locales.BoardStuck()
			}
			out = append(out, DecisionItem{
				Item: dashboardAttentionItem{
					Key: "stuck:" + iss.Id, Title: fmt.Sprintf("#%d %s", iss.Number, iss.Title),
					Subtitle: sub,
					Tone:     tone, IssueID: iss.Id, TargetKind: "issue",
				},
				Category: category, Priority: 96,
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

func decisionCategoryLabel(s *state.App, cat string) (string, design.TagTone) {
	switch cat {
	case "approval":
		return locales.MobileAwaitingReply(), design.TagToneWait
	case "failed":
		return locales.DashboardFailed(), design.TagToneBad
	case "mention":
		return locales.InboxMention(), design.TagToneNeutral
	case "review":
		return locales.SharedStatusInReview(), design.TagToneWait
	default:
		return uxText(s, "高优", "High"), design.TagToneWait
	}
}

func (st *Page) openDecisionTarget(s *state.App, item dashboardAttentionItem) {
	switch item.TargetKind {
	case "issue":
		s.OpenTarget(state.RouteBoard, item.IssueID)
	case "session":
		s.OpenTarget(state.RouteSessions, item.SessionID)
	case "channel":
		s.OpenTarget(state.RouteChannels, item.ChannelID)
	default:
		s.Navigate("/inbox")
	}
}

// ResolveMorningDigest returns the cached or freshly-loaded morning digest for board.
func (st *Page) ResolveMorningDigest(s *state.App, board *protocol.BoardSlice, sessions *protocol.SessionsSlice) protocol.MorningDigest {
	boardSeq := board.Seq
	cached := st.digest
	loaded := st.digestLoaded && st.digestBoardSeq == boardSeq
	if !loaded && !st.digestLoading && s != nil && s.IsAppRunning() && s.HasLiveWindow() && s.Bridge != nil {
		st.digestLoading = true
		st.callAsync(s, "digest", 3*time.Second, protocol.OpIssueDigestGet, protocol.IssueDigestGetInput{}, func(got protocol.MorningDigest, err error) {
			st.digestLoading = false
			if err == nil {
				st.digest = &got
				st.digestLoaded = true
				st.digestBoardSeq = boardSeq
			}
			s.BumpSlice(protocol.SliceMaskBoard)
		})
		if cached != nil {
			return *cached
		}
		return deriveMorningDigestFromSlices(board, sessions)
	}

	if loaded && cached != nil {
		return *cached
	}

	if s != nil && s.Bridge != nil && (!s.IsAppRunning() || !s.HasLiveWindow()) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		got, err := s.Bridge.Call(ctx, protocol.OpIssueDigestGet, protocol.IssueDigestGetInput{})
		cancel()
		if err == nil {
			st.digest = &got
			st.digestLoaded = true
			st.digestBoardSeq = boardSeq
			return got
		}
	}

	derived := deriveMorningDigestFromSlices(board, sessions)
	st.digest = &derived
	st.digestLoaded = true
	st.digestBoardSeq = boardSeq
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
func (st *Page) ResolveRetroReport(s *state.App, board *protocol.BoardSlice, win protocol.RetroWindow) protocol.IssueRetroReport {
	boardSeq := board.Seq
	if st.retro != nil && st.retroWindowLoaded == win && st.retroBoardSeq == boardSeq {
		return *st.retro
	}
	cached := st.retro
	if !st.retroLoading && s != nil && s.IsAppRunning() && s.HasLiveWindow() && s.Bridge != nil {
		st.retroLoading = true
		wCopy := win
		st.callAsync(s, "retro", 3*time.Second, protocol.OpIssueRetroGet, protocol.IssueRetroGetInput{Window: &wCopy}, func(got protocol.IssueRetroReport, err error) {
			st.retroLoading = false
			if err == nil {
				st.retro = &got
				st.retroWindowLoaded = win
				st.retroBoardSeq = boardSeq
			}
			s.BumpSlice(protocol.SliceMaskBoard)
		})
		if cached != nil && st.retroWindowLoaded == win {
			return *cached
		}
		return core.IssueRetro(board.Issues, win, time.Now().UnixMilli())
	}

	if s != nil && s.Bridge != nil && (!s.IsAppRunning() || !s.HasLiveWindow()) {
		wCopy := win
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		got, err := s.Bridge.Call(ctx, protocol.OpIssueRetroGet, protocol.IssueRetroGetInput{Window: &wCopy})
		cancel()
		if err == nil {
			st.retro = &got
			st.retroWindowLoaded = win
			st.retroBoardSeq = boardSeq
			return got
		}
	}

	computed := core.IssueRetro(board.Issues, win, time.Now().UnixMilli())
	st.retro = &computed
	st.retroWindowLoaded = win
	st.retroBoardSeq = boardSeq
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

func repoHealthBadgeStyle(s *state.App, status protocol.RepoHealthStatus, p design.Palette) (bg, fg style.Color, text string) {
	switch status {
	case protocol.RepoHealthStatusAtRisk:
		return p.WarnSoft, p.WarnInk, locales.DashboardAtRisk()
	case protocol.RepoHealthStatusOffTrack:
		return p.BadSoft, p.Berry, locales.DashboardOffTrack()
	default:
		return p.OkSoft, p.OkInk, locales.DashboardOnTrack()
	}
}

func repoHealthDetailText(s *state.App, rh protocol.RepoHealth, nowMs int64) string {
	if rh.Status != protocol.RepoHealthStatusOnTrack && len(rh.Reasons) > 0 {
		parts := make([]string, 0, len(rh.Reasons))
		for _, r := range rh.Reasons {
			parts = append(parts, repoHealthReasonLabel(s, r))
		}
		return strings.Join(parts, "、")
	}
	if rh.LastCommitAt != nil && *rh.LastCommitAt > 0 {
		return locales.DashboardLastCommit() + design.RelativeAgo(*rh.LastCommitAt, nowMs)
	}
	return fmt.Sprintf(locales.DashboardDActiveDIn(), rh.InProgressIssues, rh.InReviewIssues)
}

func repoHealthReasonLabel(s *state.App, r protocol.RepoHealthReason) string {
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

func formatDurationCompact(ms int64, s *state.App) string {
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
