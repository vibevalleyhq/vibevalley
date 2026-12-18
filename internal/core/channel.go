package core

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// KeepChannels is the maximum number of channels retained in live SpaceState; the DB keeps all.
const KeepChannels = 100

// feedRunMs is the maximum gap between messages by the same sender that share one header.
const feedRunMs int64 = 5 * 60_000

func emptyChat() protocol.Chat {
	return protocol.Chat{
		Channels:     []protocol.Channel{},
		UserMentions: []protocol.UserMention{},
	}
}

func trimChannelSlice(channels []protocol.Channel) []protocol.Channel {
	if len(channels) <= KeepChannels {
		return channels
	}
	ranked := make([]int, len(channels))
	for i := range ranked {
		ranked[i] = i
	}
	top := func(c protocol.Channel) int {
		if c.Type != protocol.ChannelTypeThread {
			return 1
		}
		return 0
	}
	lastNum := func(c protocol.Channel) int64 {
		if c.LastNumber != nil {
			return *c.LastNumber
		}
		return 0
	}
	slices.SortStableFunc(ranked, func(ai, bi int) int {
		a, b := channels[ai], channels[bi]
		if c := cmp.Compare(top(b), top(a)); c != 0 {
			return c
		}
		return cmp.Compare(lastNum(b), lastNum(a))
	})
	keep := make(map[string]struct{}, KeepChannels)
	for _, idx := range ranked[:KeepChannels] {
		keep[channels[idx].Id] = struct{}{}
	}
	out := make([]protocol.Channel, 0, KeepChannels)
	for _, ch := range channels {
		if _, ok := keep[ch.Id]; ok {
			out = append(out, ch)
		}
	}
	return out
}

// TrimChannels keeps at most KeepChannels channels, dropping the quietest threads.
func TrimChannels(chat protocol.Chat) protocol.Chat {
	cp := make([]protocol.Channel, len(chat.Channels))
	copy(cp, chat.Channels)
	chat.Channels = trimChannelSlice(cp)
	if chat.UserMentions == nil {
		chat.UserMentions = []protocol.UserMention{}
	}
	return chat
}

func trimAndSortChannels(channels []protocol.Channel) []protocol.Channel {
	channels = trimChannelSlice(channels)
	slices.SortFunc(channels, func(a, b protocol.Channel) int {
		return strings.Compare(a.Id, b.Id)
	})
	return channels
}

// WithUserMentions replaces state.Chat.UserMentions and reports whether it changed.
func WithUserMentions(state *protocol.SpaceState, mentions []protocol.UserMention) bool {
	if state == nil {
		return false
	}
	if state.Chat != nil {
		if len(state.Chat.UserMentions) == 0 && len(mentions) == 0 {
			return false
		}
		if reflect.DeepEqual(state.Chat.UserMentions, mentions) {
			return false
		}
	}
	if state.Chat == nil {
		empty := emptyChat()
		state.Chat = &empty
	}
	cp := make([]protocol.UserMention, len(mentions))
	copy(cp, mentions)
	state.Chat.UserMentions = cp
	return true
}

// WithMessage advances the channel's lastNumber in state when msg.Number is newer.
// Returns true when the message is news (newer than lastNumber, or channel not in state).
func WithMessage(state *protocol.SpaceState, msg protocol.ChatMessage, at int64) bool {
	_ = at
	if state == nil || state.Chat == nil {
		return true
	}
	for i := range state.Chat.Channels {
		c := &state.Chat.Channels[i]
		if c.Id != msg.Channel {
			continue
		}
		var prev int64
		if c.LastNumber != nil {
			prev = *c.LastNumber
		}
		if msg.Number <= prev {
			return false
		}
		n := msg.Number
		c.LastNumber = &n
		return true
	}
	return true
}

// WithChannel upserts ch into state.Chat, trimming to KeepChannels and sorting by Id.
// Returns false if an identical channel is already present.
func WithChannel(state *protocol.SpaceState, ch protocol.Channel) bool {
	if state == nil {
		return false
	}
	if state.Chat != nil {
		for _, existing := range state.Chat.Channels {
			if existing.Id == ch.Id && reflect.DeepEqual(existing, ch) {
				return false
			}
		}
	} else {
		empty := emptyChat()
		state.Chat = &empty
	}
	kept := make([]protocol.Channel, 0, len(state.Chat.Channels)+1)
	for _, existing := range state.Chat.Channels {
		if existing.Id != ch.Id {
			kept = append(kept, existing)
		}
	}
	kept = append(kept, ch)
	state.Chat.Channels = trimAndSortChannels(kept)
	return true
}

// ChannelSummaryOf computes total unread count across all channels plus per-channel
// unread rolled up with direct child threads.
func ChannelSummaryOf(chat *protocol.Chat) protocol.ChannelSummary {
	var channels []protocol.Channel
	if chat != nil {
		channels = chat.Channels
	}
	var unreadTotal int64
	childrenUnread := make(map[string]int64)
	for i := range channels {
		c := &channels[i]
		var n int64
		if c.Unread != nil {
			n = *c.Unread
		}
		unreadTotal += n
		if c.Parent != nil && *c.Parent != c.Id {
			childrenUnread[*c.Parent] += n
		}
	}
	unreadUnder := make(map[string]int64, len(channels))
	for i := range channels {
		c := &channels[i]
		var own int64
		if c.Unread != nil {
			own = *c.Unread
		}
		unreadUnder[c.Id] = own + childrenUnread[c.Id]
	}
	return protocol.ChannelSummary{
		UnreadTotal: unreadTotal,
		UnreadUnder: unreadUnder,
	}
}

// SortChannelsForSidebar orders channels in place for sidebar display:
// default first; open before archived; open placed (position) ascending, then by latest
// activity newest first; archived newest first; ties by id.
func SortChannelsForSidebar(channels []protocol.Channel) {
	activity := func(c protocol.Channel) int64 {
		if c.Last != nil {
			return c.Last.At
		}
		return c.At
	}
	slices.SortStableFunc(channels, func(a, b protocol.Channel) int {
		if a.Default != b.Default {
			if a.Default {
				return -1
			}
			return 1
		}
		aArch := a.Archived != nil
		bArch := b.Archived != nil
		if aArch != bArch {
			if !aArch {
				return -1
			}
			return 1
		}
		if aArch && bArch {
			if c := cmp.Compare(*b.Archived, *a.Archived); c != 0 {
				return c
			}
		}
		aNoPos := a.Position == nil
		bNoPos := b.Position == nil
		if aNoPos != bNoPos {
			if !aNoPos {
				return -1
			}
			return 1
		}
		if !aNoPos && !bNoPos {
			if c := cmp.Compare(*a.Position, *b.Position); c != 0 {
				return c
			}
		}
		if c := cmp.Compare(activity(b), activity(a)); c != 0 {
			return c
		}
		return strings.Compare(a.Id, b.Id)
	})
}

// MergeChannelMessages merges incoming messages into held in ascending message number order,
// replacing an existing copy unless the incoming revision is older.
func MergeChannelMessages(held *[]protocol.ChatMessage, more []protocol.ChatMessage) {
	if held == nil {
		return
	}
	for _, m := range more {
		idx, found := slices.BinarySearchFunc(*held, m.Number, func(h protocol.ChatMessage, target int64) int {
			return cmp.Compare(h.Number, target)
		})
		if found {
			if m.Revision >= (*held)[idx].Revision {
				(*held)[idx] = m
			}
		} else {
			*held = slices.Insert(*held, idx, m)
		}
	}
}

// ForUser reports whether message m should notify the user under notify setting.
func ForUser(m protocol.ChatMessage, notify protocol.Notify) bool {
	mentionsUser := false
	for _, x := range m.Mentions {
		if x == protocol.Everyone {
			mentionsUser = true
			break
		}
		if p, ok := protocol.ParseParticipantId(x); ok && p.IsHuman() {
			mentionsUser = true
			break
		}
	}
	if m.Actor.IsHuman() || notify == protocol.NotifyNone {
		return false
	}
	if notify == protocol.NotifyMentions {
		return mentionsUser
	}
	switch m.Kind {
	case protocol.MessageKindReport, protocol.MessageKindDispatch:
		return true
	case protocol.MessageKindChat:
		isOrch := m.Actor.Kind == protocol.ActorKindAgent &&
			m.Actor.Role != nil &&
			*m.Actor.Role == protocol.AgentRoleOrchestrator
		return isOrch || mentionsUser
	case protocol.MessageKindNotice:
		return false
	default:
		return false
	}
}

// FoldFeed computes which feed entries continue the previous sender run and which start a new day.
func FoldFeed(entries []FeedFoldEntry) []FeedFoldRow {
	rows := make([]FeedFoldRow, len(entries))
	hasDay := false
	day := ""
	for i, e := range entries {
		newDay := !hasDay || day != e.DayKey
		hasDay = true
		day = e.DayKey
		continues := false
		if !newDay && i > 0 {
			before := entries[i-1]
			continues = !e.IsReply &&
				!before.HasReactions &&
				!before.StartsThread &&
				e.Sender != "" &&
				before.Sender == e.Sender &&
				e.At-before.At < feedRunMs &&
				before.DayKey == e.DayKey
		}
		rows[i] = FeedFoldRow{
			Continues: continues,
			NewDay:    newDay,
		}
	}
	return rows
}

// RankSwitchTargets ranks quick-switcher target indices for query, best first, truncated to max.
func RankSwitchTargets(targets []SwitchTarget, query string, maxResults int, spelled func(text, q string) bool) []uint32 {
	typed := strings.ToLower(strings.TrimSpace(query))
	if rest, ok := strings.CutPrefix(typed, "＃"); ok {
		typed = "#" + rest
	}
	if rest, ok := strings.CutPrefix(typed, "＠"); ok {
		typed = "@" + rest
	}
	var only byte
	words := typed
	if len(typed) > 0 && (typed[0] == '#' || typed[0] == '@') {
		only = typed[0]
		words = typed[1:]
	}
	startsRank := func(t SwitchTarget) uint8 {
		label := strings.ToLower(t.Label)
		bare := label
		if rest, ok := strings.CutPrefix(label, "#"); ok {
			bare = rest
		} else if rest, ok := strings.CutPrefix(label, "@"); ok {
			bare = rest
		}
		if words == "" || !strings.HasPrefix(bare, words) {
			return 1
		}
		return 0
	}

	kept := make([]uint32, 0, len(targets))
	for i, t := range targets {
		kindOK := true
		switch only {
		case '#':
			kindOK = t.Kind == SwitchTargetKindChannel || t.Kind == SwitchTargetKindThread
		case '@':
			kindOK = t.Kind == SwitchTargetKindDirect || t.Kind == SwitchTargetKindProfile
		}
		if kindOK && spelled(t.Label, words) {
			kept = append(kept, uint32(i))
		}
	}
	slices.SortStableFunc(kept, func(ai, bi uint32) int {
		a, b := targets[ai], targets[bi]
		if c := cmp.Compare(startsRank(a), startsRank(b)); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Unread, a.Unread); c != 0 {
			return c
		}
		if c := cmp.Compare(b.At, a.At); c != 0 {
			return c
		}
		return strings.Compare(a.Id, b.Id)
	})
	if maxResults >= 0 && len(kept) > maxResults {
		kept = kept[:maxResults]
	}
	return kept
}

func inboxOfState(state *protocol.SpaceState) []protocol.InboxItem {
	var userMentions []protocol.UserMention
	if state.Chat != nil {
		userMentions = state.Chat.UserMentions
	}
	return InboxItems(state.Issues, state.Sessions, state.Crons, userMentions, state.RuntimeInboxItems)
}

// InboxItems computes the sorted inbox items (newest first, stable order for ties).
func InboxItems(
	issues []protocol.Issue,
	sessions []protocol.Session,
	crons []protocol.Cron,
	userMentions []protocol.UserMention,
	runtimeInboxItems []protocol.InboxItem,
) []protocol.InboxItem {
	raw := gatheredInbox(issues, sessions, crons, userMentions)
	items := make([]protocol.InboxItem, 0, len(raw)+len(runtimeInboxItems))
	for _, b := range raw {
		items = append(items, wordedInbox(b))
	}
	if len(runtimeInboxItems) > 0 {
		items = append(items, runtimeInboxItems...)
	}
	slices.SortStableFunc(items, func(a, b protocol.InboxItem) int {
		return cmp.Compare(b.At, a.At)
	})
	return items
}

type bareInboxItem struct {
	id       string
	kind     protocol.InboxKind
	from     protocol.InboxFrom
	userName string
	text     string
	at       int64
	target   protocol.InboxTarget
}

type wantKind int

const (
	wantNone wantKind = iota
	wantAsk
	wantReview
	wantFix
	wantInterrupted
	wantConflict
	wantQuiet
)

type sessionWant struct {
	kind      wantKind
	questions []protocol.Question
	since     int64
}

func wantOf(h protocol.Session, issue *protocol.Issue) sessionWant {
	if issue != nil {
		latest, ok := issue.LatestSessionId()
		if !ok || latest != h.Id {
			issue = nil
		}
	}
	if issue == nil {
		need := needOf(h, nil)
		switch need.kind {
		case needReview:
			return sessionWant{kind: wantReview}
		case needFix:
			return sessionWant{kind: wantFix}
		case needConflict:
			return sessionWant{kind: wantConflict}
		case needQuiet:
			return sessionWant{kind: wantQuiet, since: need.since}
		default:
			return sessionWant{kind: wantNone}
		}
	}
	st := issue.Stage
	switch st.State {
	case protocol.IssueStageKindAsking:
		return sessionWant{kind: wantAsk, questions: issue.Questions}
	case protocol.IssueStageKindReviewing:
		if issue.Parent == nil {
			return sessionWant{kind: wantReview}
		}
		return sessionWant{kind: wantNone}
	case protocol.IssueStageKindStuck:
		if st.Stuck == nil || *st.Stuck == protocol.StuckReasonFailed {
			return sessionWant{kind: wantFix}
		}
		switch *st.Stuck {
		case protocol.StuckReasonInterrupted:
			return sessionWant{kind: wantInterrupted}
		case protocol.StuckReasonConflict:
			return sessionWant{kind: wantConflict}
		case protocol.StuckReasonQuiet:
			since := h.HiredAt
			if st.Since != nil {
				since = *st.Since
			}
			return sessionWant{kind: wantQuiet, since: since}
		default:
			return sessionWant{kind: wantFix}
		}
	default:
		return sessionWant{kind: wantNone}
	}
}

func gatheredInbox(issues []protocol.Issue, sessions []protocol.Session, crons []protocol.Cron, userMentions []protocol.UserMention) []bareInboxItem {
	var out []bareInboxItem
	sessIssues := sessionIssuesMap(issues)
	children := make(map[string][]*protocol.Issue)
	for i := range issues {
		if issues[i].Parent != nil {
			children[*issues[i].Parent] = append(children[*issues[i].Parent], &issues[i])
		}
	}
	sessionIds := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		sessionIds[s.Id] = true
	}

	for _, h := range sessions {
		if !IsFarmWorker(h) {
			continue
		}
		issue := sessIssues[h.Id]
		want := wantOf(h, issue)
		if want.kind == wantNone {
			continue
		}
		agent := ""
		if h.Profile != nil {
			agent = *h.Profile
		}
		from := protocol.NewInboxFromSession(protocol.InboxFromSession{Id: h.Id, Name: h.Name, Agent: agent})
		target := protocol.NewInboxTargetSession(h.Id)
		at := h.HiredAt
		if h.LastRun != nil {
			at = h.LastRun.At
		}
		summary := h.Brief
		if h.LastRun != nil && h.LastRun.Summary != "" {
			summary = h.LastRun.Summary
		}

		var id, text string
		var kind protocol.InboxKind
		switch want.kind {
		case wantAsk:
			q := ""
			if len(want.questions) > 0 {
				q = want.questions[0].Question
			}
			id = fmt.Sprintf("%s:ask:%d", h.Id, h.Runs)
			kind = protocol.InboxKindAsk
			text = Cut(q, 40)
		case wantReview:
			id = fmt.Sprintf("%s:review:%d", h.Id, h.Runs)
			kind = protocol.InboxKindReview
			text = Cut(summary, 40)
		case wantFix:
			id = fmt.Sprintf("%s:fix:%d", h.Id, h.Runs)
			kind = protocol.InboxKindFix
			text = Cut(summary, 40)
		case wantInterrupted:
			id = fmt.Sprintf("%s:interrupted:%d", h.Id, h.Runs)
			kind = protocol.InboxKindInterrupted
			text = Cut(summary, 40)
		case wantConflict:
			files := int64(0)
			if issue != nil && issue.Conflict != nil {
				files = int64(len(issue.Conflict.Files))
			}
			id = fmt.Sprintf("%s:conflict:%d", h.Id, h.Runs)
			kind = protocol.InboxKindConflict
			text = coreMsgs().ServerInboxConflictFiles(int(files))
		case wantQuiet:
			id = fmt.Sprintf("%s:quiet:%d", h.Id, want.since)
			kind = protocol.InboxKindQuiet
			text = Cut(h.Brief, 40)
			at = want.since
		}
		out = append(out, bareInboxItem{id: id, kind: kind, from: from, text: text, at: at, target: target})
	}

	for i := range issues {
		issue := &issues[i]
		conflicted := issue.Stage.State == protocol.IssueStageKindStuck && issue.Stage.Stuck != nil && *issue.Stage.Stuck == protocol.StuckReasonConflict
		if issue.Stage.State != protocol.IssueStageKindReviewing && !conflicted {
			continue
		}
		if latest, ok := issue.LatestSessionId(); ok && sessionIds[latest] {
			continue
		}
		kids := children[issue.Id]
		if len(kids) == 0 {
			continue
		}
		at := issue.CreatedAt
		for _, c := range kids {
			t := c.CreatedAt
			if c.ClosedAt != nil {
				t = *c.ClosedAt
			}
			if t > at {
				at = t
			}
		}
		kind := protocol.InboxKindReview
		word := "review"
		if conflicted {
			kind = protocol.InboxKindConflict
			word = "conflict"
		}
		out = append(out, bareInboxItem{
			id:     fmt.Sprintf("%s:%s:%d", issue.Id, word, at),
			kind:   kind,
			from:   protocol.NewInboxFromOrchestrator(),
			text:   Cut(issue.Title, 40),
			at:     at,
			target: protocol.NewInboxTargetIssue(issue.Id),
		})
	}

	for _, sc := range crons {
		if !sc.Pending {
			continue
		}
		out = append(out, bareInboxItem{
			id:     fmt.Sprintf("%s:ask", sc.Id),
			kind:   protocol.InboxKindCronAsk,
			from:   protocol.NewInboxFromOrchestrator(),
			text:   Cut(sc.Name, 40),
			at:     sc.Created,
			target: protocol.NewInboxTargetChat(sc.Channel),
		})
	}

	for _, um := range userMentions {
		m := um.Message
		var from protocol.InboxFrom
		var userName string
		if role := ActorRoleOf(m.Actor); role != nil && *role == protocol.AgentRoleWorker {
			sid := m.From
			if m.Session != nil {
				sid = *m.Session
			}
			ag := ""
			if m.Agent != nil {
				ag = *m.Agent
			}
			from = protocol.NewInboxFromSession(protocol.InboxFromSession{Id: sid, Name: m.Name, Agent: ag})
		} else {
			from = protocol.NewInboxFromOrchestrator()
			if m.Actor.IsHuman() {
				userName = m.Name
			}
		}
		out = append(out, bareInboxItem{
			id:       m.Id,
			kind:     protocol.InboxKindMention,
			from:     from,
			userName: userName,
			text:     Cut(m.Text, 40),
			at:       m.At,
			target:   protocol.NewInboxTargetChat(m.Channel),
		})
	}
	return out
}

func wordedInbox(b bareInboxItem) protocol.InboxItem {
	who := "runtime"
	switch b.from.Kind {
	case protocol.InboxFromKindSession:
		if b.from.Session != nil {
			who = b.from.Session.Name
		}
	case protocol.InboxFromKindOrchestrator:
		who = coreMsgs().ServerInboxOrchestrator()
	}
	if b.userName != "" {
		who = b.userName
	}
	words := inboxWords(b.kind, who, clipRules(b.text, 140))
	return protocol.InboxItem{
		Id:     b.id,
		Kind:   b.kind,
		From:   b.from,
		Who:    who,
		Text:   b.text,
		At:     b.at,
		Target: b.target,
		Words:  words,
	}
}

func inboxWords(kind protocol.InboxKind, who, text string) protocol.InboxWords {
	m := coreMsgs()
	switch kind {
	case protocol.InboxKindReview:
		return protocol.InboxWords{
			Label: m.ServerInboxItemReviewLabel(),
			Title: m.ServerInboxItemReviewTitle(who),
			Body:  text,
			Tray:  m.ServerInboxItemReviewTray(who),
		}
	case protocol.InboxKindAsk:
		return protocol.InboxWords{
			Label: m.ServerInboxItemAskLabel(),
			Title: m.ServerInboxItemAskTitle(who),
			Body:  text,
		}
	case protocol.InboxKindFix:
		return protocol.InboxWords{
			Label: m.ServerInboxItemFixLabel(),
			Title: m.ServerInboxItemFixTitle(who),
			Body:  text,
			Tray:  m.ServerInboxItemFixTray(who),
		}
	case protocol.InboxKindInterrupted:
		return protocol.InboxWords{
			Label: m.SharedStuckInterrupted(),
			Title: m.ServerInboxItemInterruptedTitle(who),
			Body:  text,
		}
	case protocol.InboxKindConflict:
		return protocol.InboxWords{
			Label: m.ServerInboxItemConflictLabel(),
			Title: m.ServerInboxItemConflictTitle(who),
			Body:  text,
			Tray:  m.ServerInboxItemConflictTray(who),
		}
	case protocol.InboxKindQuiet:
		return protocol.InboxWords{
			Label: m.ServerInboxItemQuietLabel(),
			Title: m.ServerInboxItemQuietTitle(who),
			Body:  m.ServerInboxItemQuietBody(),
			Tray:  m.ServerInboxItemQuietTray(who),
		}
	case protocol.InboxKindMention:
		return protocol.InboxWords{
			Label: m.ServerInboxItemMentionLabel(),
			Title: m.ServerInboxItemMentionTitle(who),
			Body:  text,
		}
	case protocol.InboxKindCronAsk:
		return protocol.InboxWords{
			Label: m.ServerInboxItemCronAskLabel(),
			Title: m.ServerInboxItemCronAskTitle(),
			Body:  m.ServerInboxItemCronAskBody(text),
			Tray:  m.ServerInboxItemCronAskTray(text),
		}
	case protocol.InboxKindBudgetReached:
		return protocol.InboxWords{
			Label: "budget_reached",
			Title: who,
			Body:  text,
			Tray:  text,
		}
	default:
		return protocol.InboxWords{Label: string(kind), Title: who, Body: text}
	}
}

func startWords(trigger protocol.RunTrigger, first bool) string {
	switch trigger.Kind {
	case protocol.RunTriggerKindRefine:
		return coreMsgs().ServerIssueTimelineRefine()
	case protocol.RunTriggerKindComment:
		return coreMsgs().ServerIssueTimelineTold()
	case protocol.RunTriggerKindIssue:
		if first {
			return coreMsgs().ServerIssueTimelineStart()
		}
		return coreMsgs().ServerIssueTimelineRestart()
	case protocol.RunTriggerKindCron:
		missed := trigger.Missed != nil && *trigger.Missed
		return coreMsgs().ServerIssueTimelineCron(i18nBool(missed))
	case protocol.RunTriggerKindRuntime:
		return coreMsgs().ServerIssueTimelineRuntime()
	default:
		return coreMsgs().ServerIssueTimelineRuntime()
	}
}

func formatDateYMD(at int64) string {
	return time.UnixMilli(at).Format("2006-01-02")
}

func actorDisplay(actor protocol.ActorRef, agentName func(string) *string) *string {
	switch actor.Kind {
	case protocol.ActorRefKindUser:
		s := coreMsgs().ServerIssueTimelineActorUser()
		return &s
	case protocol.ActorRefKindAgent:
		if agentName != nil {
			if name := agentName(actor.Id); name != nil {
				cp := *name
				return &cp
			}
		}
		cp := actor.Id
		return &cp
	default:
		cp := actor.Id
		return &cp
	}
}

func formatActivityPayload(
	payload protocol.IssueActivityPayload,
	agentName func(string) *string,
	issueLabel func(string) string,
) string {
	sep := coreMsgs().SharedJoinSeparator()
	switch payload.Kind {
	case protocol.IssueActivityPayloadKindStatusChanged:
		if payload.StatusChanged == nil {
			return ""
		}
		return coreMsgs().ServerIssueTimelineStatusChanged(sharedStatusText(string(payload.StatusChanged.From)), sharedStatusText(string(payload.StatusChanged.To)))
	case protocol.IssueActivityPayloadKindStartAtChanged:
		if payload.StartAtChanged == nil {
			return ""
		}
		from, to := payload.StartAtChanged.From, payload.StartAtChanged.To
		switch {
		case from != nil && to != nil:
			return coreMsgs().ServerIssueTimelineStartAtChanged(formatDateYMD(*from), formatDateYMD(*to))
		case from == nil && to != nil:
			return coreMsgs().ServerIssueTimelineStartAtSet(formatDateYMD(*to))
		default:
			return coreMsgs().ServerIssueTimelineStartAtCleared()
		}
	case protocol.IssueActivityPayloadKindDueAtChanged:
		if payload.DueAtChanged == nil {
			return ""
		}
		from, to := payload.DueAtChanged.From, payload.DueAtChanged.To
		switch {
		case from != nil && to != nil:
			return coreMsgs().ServerIssueTimelineDueAtChanged(formatDateYMD(*from), formatDateYMD(*to))
		case from == nil && to != nil:
			return coreMsgs().ServerIssueTimelineDueAtSet(formatDateYMD(*to))
		default:
			return coreMsgs().ServerIssueTimelineDueAtCleared()
		}
	case protocol.IssueActivityPayloadKindAssigneeChanged:
		if payload.AssigneeChanged == nil || payload.AssigneeChanged.To == nil {
			return coreMsgs().ServerIssueTimelineAssigneeCleared()
		}
		a := *payload.AssigneeChanged.To
		label := a
		if agentName != nil {
			if name := agentName(a); name != nil {
				label = *name
			}
		}
		return coreMsgs().ServerIssueTimelineAssigneeSet(label)
	case protocol.IssueActivityPayloadKindOwnerChanged:
		if payload.OwnerChanged == nil || payload.OwnerChanged.To == nil {
			return coreMsgs().ServerIssueTimelineOwnerCleared()
		}
		label := ""
		if d := actorDisplay(*payload.OwnerChanged.To, agentName); d != nil {
			label = *d
		}
		return coreMsgs().ServerIssueTimelineOwnerSet(label)
	case protocol.IssueActivityPayloadKindPriorityChanged:
		if payload.PriorityChanged == nil {
			return ""
		}
		return coreMsgs().ServerIssueTimelinePriorityChanged(sharedPriorityText(string(payload.PriorityChanged.From)), sharedPriorityText(string(payload.PriorityChanged.To)))
	case protocol.IssueActivityPayloadKindTagsChanged:
		if payload.TagsChanged == nil {
			return ""
		}
		added, removed := payload.TagsChanged.Added, payload.TagsChanged.Removed
		a := strings.Join(added, sep)
		r := strings.Join(removed, sep)
		switch {
		case len(added) > 0 && len(removed) > 0:
			return coreMsgs().ServerIssueTimelineTagsChanged(a, r)
		case len(added) > 0:
			return coreMsgs().ServerIssueTimelineTagsAdded(a)
		case len(removed) > 0:
			return coreMsgs().ServerIssueTimelineTagsRemoved(r)
		default:
			return ""
		}
	case protocol.IssueActivityPayloadKindParentChanged:
		if payload.ParentChanged == nil || payload.ParentChanged.To == nil {
			return coreMsgs().ServerIssueTimelineParentCleared()
		}
		return coreMsgs().ServerIssueTimelineParentSet(issueLabel(*payload.ParentChanged.To))
	case protocol.IssueActivityPayloadKindDependenciesChanged:
		if payload.DependenciesChanged == nil {
			return ""
		}
		added, removed := payload.DependenciesChanged.Added, payload.DependenciesChanged.Removed
		aList := make([]string, len(added))
		for i, id := range added {
			aList[i] = issueLabel(id)
		}
		rList := make([]string, len(removed))
		for i, id := range removed {
			rList[i] = issueLabel(id)
		}
		a := strings.Join(aList, sep)
		r := strings.Join(rList, sep)
		switch {
		case len(added) > 0 && len(removed) > 0:
			return coreMsgs().ServerIssueTimelineDependenciesChanged(a, r)
		case len(added) > 0:
			return coreMsgs().ServerIssueTimelineDependenciesAdded(a)
		case len(removed) > 0:
			return coreMsgs().ServerIssueTimelineDependenciesRemoved(r)
		default:
			return ""
		}
	case protocol.IssueActivityPayloadKindRelationsChanged:
		if payload.RelationsChanged == nil {
			return ""
		}
		added, removed := payload.RelationsChanged.Added, payload.RelationsChanged.Removed
		aList := make([]string, len(added))
		for i, rel := range added {
			aList[i] = issueLabel(rel.Issue)
		}
		rList := make([]string, len(removed))
		for i, rel := range removed {
			rList[i] = issueLabel(rel.Issue)
		}
		a := strings.Join(aList, sep)
		r := strings.Join(rList, sep)
		switch {
		case len(added) > 0 && len(removed) > 0:
			return coreMsgs().ServerIssueTimelineRelationsChanged(a, r)
		case len(added) > 0:
			return coreMsgs().ServerIssueTimelineRelationsAdded(a)
		case len(removed) > 0:
			return coreMsgs().ServerIssueTimelineRelationsRemoved(r)
		default:
			return ""
		}
	case protocol.IssueActivityPayloadKindTitleChanged:
		if payload.TitleChanged == nil {
			return ""
		}
		return coreMsgs().ServerIssueTimelineTitleChanged(ShortTitle(payload.TitleChanged.To))
	case protocol.IssueActivityPayloadKindRepoChanged:
		if payload.RepoChanged == nil || payload.RepoChanged.To == nil {
			return coreMsgs().ServerIssueTimelineRepoCleared()
		}
		return coreMsgs().ServerIssueTimelineRepoSet(*payload.RepoChanged.To)
	case protocol.IssueActivityPayloadKindMentionDispatched:
		if payload.MentionDispatched == nil {
			return ""
		}
		label := ""
		if d := actorDisplay(payload.MentionDispatched.Target, agentName); d != nil {
			label = *d
		}
		switch payload.MentionDispatched.Mode {
		case "primary":
			return coreMsgs().ServerIssueTimelineMentionDispatchedPrimary(label)
		case "collaborator":
			return coreMsgs().ServerIssueTimelineMentionDispatchedCollaborator(label)
		default:
			return coreMsgs().ServerIssueTimelineMentionDispatchedWake(label)
		}
	default:
		return ""
	}
}

// MilestonesOf builds chronological oldest-first milestones combining issue lifecycle, runs, and persisted activities.
func MilestonesOf(
	issue protocol.Issue,
	runs []protocol.Run,
	activities []protocol.IssueActivityRecord,
	sessionName func(string) *string,
	agentName func(string) *string,
	issueLabel func(string) string,
) protocol.IssueTimeline {
	out := []protocol.Milestone{
		{
			At:   issue.CreatedAt,
			Kind: protocol.MilestoneKindOpened,
			Text: coreMsgs().ServerIssueTimelineOpened(),
		},
	}

	lastDone := -1
	for i, run := range slices.Backward(runs) {
		if run.EndedAt != nil {
			lastDone = i
			break
		}
	}

	for i, r := range runs {
		var who *string
		if sessionName != nil {
			who = sessionName(r.Session)
		}
		draft := r.TriggeredBy.Kind == protocol.RunTriggerKindRefine
		first := true
		for j := range i {
			if runs[j].TriggeredBy.Kind != protocol.RunTriggerKindRefine {
				first = false
				break
			}
		}
		runID := r.Id
		var runSessionID *string
		if sid := strings.TrimSpace(r.Session); sid != "" {
			runSessionID = &sid
		}
		out = append(out, protocol.Milestone{
			At:          r.StartedAt,
			Kind:        protocol.MilestoneKindStarted,
			Who:         clonePtr(who),
			Text:        startWords(r.TriggeredBy, first),
			Run:         &runID,
			SessionId:   clonePtr(runSessionID),
			SessionName: clonePtr(who),
		})
		if r.EndedAt == nil || r.Outcome == nil {
			continue
		}
		var summarySaid *string
		if plain := RulesPlainText(r.Summary); plain != "" {
			summarySaid = &plain
		}
		var kind protocol.MilestoneKind
		var text string
		var said *string
		var fix *protocol.Missing
		switch *r.Outcome {
		case protocol.OutcomeCompleted:
			if i == lastDone && len(issue.Questions) > 0 {
				qs := make([]string, len(issue.Questions))
				for qi, q := range issue.Questions {
					qs[qi] = q.Question
				}
				kind = protocol.MilestoneKindAsked
				text = coreMsgs().ServerIssueTimelineAsked(strings.Join(qs, " / "))
			} else if draft {
				kind = protocol.MilestoneKindRefined
				text = coreMsgs().ServerIssueTimelineRefined()
				said = summarySaid
			} else {
				kind = protocol.MilestoneKindReported
				text = coreMsgs().ServerIssueTimelineReported()
				said = summarySaid
			}
		case protocol.OutcomeFailed:
			kind = protocol.MilestoneKindFailed
			text = coreMsgs().SharedOutcomeFailed()
			said = summarySaid
			fix = r.Fix
		case protocol.OutcomeInterrupted:
			kind = protocol.MilestoneKindStopped
			text = coreMsgs().SharedOutcomeInterrupted()
			said = summarySaid
			fix = r.Fix
		}
		runID2 := r.Id
		out = append(out, protocol.Milestone{
			At:          *r.EndedAt,
			Kind:        kind,
			Who:         who,
			Text:        text,
			Said:        said,
			Run:         &runID2,
			SessionId:   clonePtr(runSessionID),
			SessionName: clonePtr(who),
			Fix:         fix,
		})
	}

	type sentBackGroup struct {
		at    int64
		lines []string
	}
	var sentBack []sentBackGroup
	for _, f := range issue.Findings {
		found := false
		for idx := range sentBack {
			if sentBack[idx].at == f.At {
				sentBack[idx].lines = append(sentBack[idx].lines, f.Text)
				found = true
				break
			}
		}
		if !found {
			sentBack = append(sentBack, sentBackGroup{at: f.At, lines: []string{f.Text}})
		}
	}
	separator := coreMsgs().ServerIssueTimelineRejectedSeparator()
	for _, g := range sentBack {
		out = append(out, protocol.Milestone{
			At:   g.at,
			Kind: protocol.MilestoneKindRejected,
			Text: coreMsgs().ServerIssueTimelineRejected(strings.Join(g.lines, separator)),
		})
	}

	if issue.ReviewedAt != nil {
		out = append(out, protocol.Milestone{
			At:   *issue.ReviewedAt,
			Kind: protocol.MilestoneKindAccepted,
			Text: coreMsgs().ServerIssueTimelineAccepted(),
		})
	}

	hasClosedActivityAtClose := false
	for _, act := range activities {
		var actSessionName *string
		if act.SessionId != nil && strings.TrimSpace(*act.SessionId) != "" && sessionName != nil {
			actSessionName = sessionName(strings.TrimSpace(*act.SessionId))
		}
		if act.Payload.Kind == protocol.IssueActivityPayloadKindStatusChanged &&
			act.Payload.StatusChanged != nil &&
			act.Payload.StatusChanged.To.IsClosed() &&
			issue.ClosedAt != nil &&
			*issue.ClosedAt == act.CreatedAt {
			hasClosedActivityAtClose = true
			out = append(out, protocol.Milestone{
				At:          act.CreatedAt,
				Kind:        protocol.MilestoneKindClosed,
				Who:         actorDisplay(act.Actor, agentName),
				Text:        ClosedText(issue),
				SessionId:   clonePtr(act.SessionId),
				SessionName: clonePtr(actSessionName),
			})
			continue
		}
		text := formatActivityPayload(act.Payload, agentName, issueLabel)
		if text == "" {
			continue
		}
		out = append(out, protocol.Milestone{
			At:          act.CreatedAt,
			Kind:        act.Payload.MilestoneKind(),
			Who:         actorDisplay(act.Actor, agentName),
			Text:        text,
			SessionId:   clonePtr(act.SessionId),
			SessionName: clonePtr(actSessionName),
		})
	}

	if issue.ClosedAt != nil && !hasClosedActivityAtClose {
		out = append(out, protocol.Milestone{
			At:   *issue.ClosedAt,
			Kind: protocol.MilestoneKindClosed,
			Text: ClosedText(issue),
		})
	}

	// Oldest first; at the same moment, preserve earlier story step first.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].At < out[j].At
	})

	var spent *protocol.Spent
	for _, r := range runs {
		if r.Spent == nil {
			continue
		}
		if spent == nil {
			s := protocol.Spent{Tokens: r.Spent.Tokens}
			if r.Spent.Cny != nil {
				c := *r.Spent.Cny
				s.Cny = &c
			}
			spent = &s
		} else {
			spent.Tokens += r.Spent.Tokens
			if r.Spent.Cny != nil {
				prev := 0.0
				if spent.Cny != nil {
					prev = spent.Cny.Get()
				}
				c := protocol.JsNumber(prev + r.Spent.Cny.Get())
				spent.Cny = &c
			}
		}
	}

	return protocol.IssueTimeline{
		Milestones: out,
		Spent:      spent,
	}
}

// QuietMilestoneFoldMin is the minimum number of consecutive quiet milestones on the same day
// before collapsing into a fold row.
const QuietMilestoneFoldMin = 3

// IsQuietMilestoneKind reports whether a milestone kind renders as a quiet line and folds when consecutive.
func IsQuietMilestoneKind(kind protocol.MilestoneKind) bool {
	switch kind {
	case protocol.MilestoneKindOpened,
		protocol.MilestoneKindRefined,
		protocol.MilestoneKindStarted,
		protocol.MilestoneKindAccepted,
		protocol.MilestoneKindClosed,
		protocol.MilestoneKindStopped,
		protocol.MilestoneKindStatusChanged,
		protocol.MilestoneKindDatesChanged,
		protocol.MilestoneKindAssigneeChanged,
		protocol.MilestoneKindOwnerChanged,
		protocol.MilestoneKindPriorityChanged,
		protocol.MilestoneKindTagsChanged,
		protocol.MilestoneKindParentChanged,
		protocol.MilestoneKindDependenciesChanged,
		protocol.MilestoneKindRelationsChanged,
		protocol.MilestoneKindTitleChanged,
		protocol.MilestoneKindRepoChanged,
		protocol.MilestoneKindMentionDispatched:
		return true
	case protocol.MilestoneKindReported,
		protocol.MilestoneKindAsked,
		protocol.MilestoneKindFailed,
		protocol.MilestoneKindRejected:
		return false
	default:
		return false
	}
}

// IsQuietActivityEntry reports whether one activity entry qualifies as a foldable quiet milestone.
func IsQuietActivityEntry(entry ActivityFoldEntry) bool {
	return !entry.IsMessage &&
		entry.MilestoneKind != nil &&
		IsQuietMilestoneKind(*entry.MilestoneKind) &&
		!entry.HasSaid &&
		!entry.AttachRunSteps
}

// FoldActivity groups merged issue activity entries by DayKey, filters to messages when commentsOnly is set,
// and collapses runs of QuietMilestoneFoldMin (3+) consecutive quiet milestones unless their fold key is in expanded.
func FoldActivity(entries []ActivityFoldEntry, commentsOnly bool, expanded []string) []ActivityFoldRow {
	rows := make([]ActivityFoldRow, 0)
	var day string
	hasDay := false

	type quietItem struct {
		idx   uint32
		entry ActivityFoldEntry
	}
	var run []quietItem

	flush := func() {
		if len(run) == 0 {
			return
		}
		foldKey := "fold:" + run[0].entry.Key
		if len(run) >= QuietMilestoneFoldMin && !slices.Contains(expanded, foldKey) {
			indices := make([]uint32, len(run))
			for i, item := range run {
				indices[i] = item.idx
			}
			rows = append(rows, ActivityFoldRow{
				Kind:    ActivityFoldRowKindFold,
				Key:     foldKey,
				Indices: indices,
			})
		} else {
			for _, item := range run {
				rows = append(rows, ActivityFoldRow{
					Kind:  ActivityFoldRowKindItem,
					Key:   item.entry.Key,
					Index: item.idx,
					Quiet: true,
				})
			}
		}
		run = run[:0]
	}

	for rawIdx, entry := range entries {
		if commentsOnly && !entry.IsMessage {
			continue
		}
		idx := uint32(rawIdx)
		if !hasDay || day != entry.DayKey {
			flush()
			day = entry.DayKey
			hasDay = true
			rows = append(rows, ActivityFoldRow{
				Kind: ActivityFoldRowKindDay,
				Key:  "day:" + entry.DayKey,
				At:   entry.At,
			})
		}
		if IsQuietActivityEntry(entry) {
			run = append(run, quietItem{idx: idx, entry: entry})
			continue
		}
		flush()
		rows = append(rows, ActivityFoldRow{
			Kind:  ActivityFoldRowKindItem,
			Key:   entry.Key,
			Index: idx,
			Quiet: false,
		})
	}
	flush()
	return rows
}
