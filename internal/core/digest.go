package core

import (
	"slices"
	"sort"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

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
			Who:         cloneStrPtr(who),
			Text:        startWords(r.TriggeredBy, first),
			Run:         &runID,
			SessionId:   cloneStrPtr(runSessionID),
			SessionName: cloneStrPtr(who),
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
			SessionId:   cloneStrPtr(runSessionID),
			SessionName: cloneStrPtr(who),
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
				SessionId:   cloneStrPtr(act.SessionId),
				SessionName: cloneStrPtr(actSessionName),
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
			SessionId:   cloneStrPtr(act.SessionId),
			SessionName: cloneStrPtr(actSessionName),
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
