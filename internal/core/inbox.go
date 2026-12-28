package core

import (
	"cmp"
	"fmt"
	"slices"

	"vibevalley.dev/vibevalley/internal/protocol"
)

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
			from:   protocol.InboxFrom{Kind: protocol.InboxFromKindRuntime, Runtime: &protocol.InboxFromRuntime{}},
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
			from:   protocol.InboxFrom{Kind: protocol.InboxFromKindRuntime, Runtime: &protocol.InboxFromRuntime{}},
			text:   Cut(sc.Name, 40),
			at:     sc.Created,
			target: protocol.NewInboxTargetChat(sc.Channel),
		})
	}

	for _, um := range userMentions {
		m := um.Message
		var from protocol.InboxFrom
		var userName string
		if m.Actor.IsHuman() {
			from = protocol.NewInboxFromUser(protocol.InboxFromUser{Id: m.Actor.ID, Name: m.Name})
			userName = m.Name
		} else if m.Actor.Kind == protocol.ActorKindBot {
			botID := m.Actor.ID
			if m.Agent != nil && *m.Agent != "" {
				botID = *m.Agent
			}
			from = protocol.NewInboxFromBot(protocol.InboxFromBot{Id: botID, Name: m.Name})
		} else {
			from = protocol.InboxFrom{Kind: protocol.InboxFromKindRuntime, Runtime: &protocol.InboxFromRuntime{}}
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
	case protocol.InboxFromKindUser:
		if b.from.User != nil && b.from.User.Name != "" {
			who = b.from.User.Name
		}
	case protocol.InboxFromKindBot:
		if b.from.Bot != nil && b.from.Bot.Name != "" {
			who = b.from.Bot.Name
		}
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
