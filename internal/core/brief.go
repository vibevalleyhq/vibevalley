package core

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// splitBrief extracts the first non-blank line as title and the rest as description;
// a first line too long for a title is cut and kept whole in the description.
func splitBrief(brief string) (string, string) {
	text := strings.ReplaceAll(brief, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	i := -1
	for idx, l := range lines {
		if strings.TrimSpace(l) != "" {
			i = idx
			break
		}
	}
	if i < 0 {
		return "", ""
	}
	first := strings.TrimSpace(lines[i])
	title := ShortTitle(first)
	if title != first {
		return title, strings.TrimSpace(strings.Join(lines[i:], "\n"))
	}
	return first, strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
}

// IssueWords splits title and description as stored; returns ok=false when there is no title.
func IssueWords(title, description string) (string, string, bool) {
	t, rest := splitBrief(title)
	if t == "" {
		return "", "", false
	}
	desc := strings.TrimSpace(description)
	if rest != "" {
		desc = strings.TrimSpace(rest + "\n\n" + desc)
	}
	return t, desc, true
}

// FindingsOf splits text into one finding per non-blank line.
func FindingsOf(text string) []string {
	raw := strings.Split(text, "\n")
	out := make([]string, 0, len(raw))
	for _, l := range raw {
		if s := strings.TrimSpace(l); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ResumeWords returns the localized resume prompt text.
func ResumeWords() string {
	return T("server.issue.brief.resume")
}

// CureWords wraps brief idempotently in the localized cure framing.
func CureWords(brief string) string {
	head := T("server.issue.brief.cureHead")
	tail := T("server.issue.brief.cureTail")
	original := brief
	if rest, ok := strings.CutPrefix(original, head); ok {
		original = rest
	}
	if rest, ok := strings.CutSuffix(original, tail); ok {
		original = rest
	}
	return T("server.issue.brief.cure", PStr("brief", original))
}

// FailedText formats the open findings, numbered, followed by the user's words.
func FailedText(findings []protocol.Finding, text string) string {
	var out strings.Builder
	out.WriteString(T("server.issue.brief.failedHead"))
	n := 0
	for _, f := range findings {
		if !f.Resolved {
			n++
			fmt.Fprintf(&out, "\n%d. %s", n, f.Text)
		}
	}
	if text != "" {
		out.WriteString("\n\n")
		out.WriteString(text)
	}
	out.WriteString(T("server.issue.brief.failedEnd"))
	return out.String()
}

func startWords(trigger protocol.RunTrigger, first bool) string {
	switch trigger.Kind {
	case protocol.RunTriggerKindRefine:
		return T("server.issue.timeline.refine")
	case protocol.RunTriggerKindComment:
		return T("server.issue.timeline.told")
	case protocol.RunTriggerKindIssue:
		if first {
			return T("server.issue.timeline.start")
		}
		return T("server.issue.timeline.restart")
	case protocol.RunTriggerKindCron:
		missed := trigger.Missed != nil && *trigger.Missed
		return T("server.issue.timeline.cron", PBool("missed", missed))
	case protocol.RunTriggerKindRuntime:
		return T("server.issue.timeline.runtime")
	default:
		return T("server.issue.timeline.runtime")
	}
}

func formatDateYMD(at int64) string {
	return time.UnixMilli(at).Format("2006-01-02")
}

func actorDisplay(actor protocol.ActorRef, agentName func(string) *string) *string {
	switch actor.Kind {
	case protocol.ActorRefKindUser:
		s := T("server.issue.timeline.actorUser")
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
	sep := T("shared.join.separator")
	switch payload.Kind {
	case protocol.IssueActivityPayloadKindStatusChanged:
		if payload.StatusChanged == nil {
			return ""
		}
		return T(
			"server.issue.timeline.statusChanged",
			PStr("from", T("shared.status."+string(payload.StatusChanged.From))),
			PStr("to", T("shared.status."+string(payload.StatusChanged.To))),
		)
	case protocol.IssueActivityPayloadKindStartAtChanged:
		if payload.StartAtChanged == nil {
			return ""
		}
		from, to := payload.StartAtChanged.From, payload.StartAtChanged.To
		switch {
		case from != nil && to != nil:
			return T("server.issue.timeline.startAtChanged", PStr("from", formatDateYMD(*from)), PStr("to", formatDateYMD(*to)))
		case from == nil && to != nil:
			return T("server.issue.timeline.startAtSet", PStr("to", formatDateYMD(*to)))
		default:
			return T("server.issue.timeline.startAtCleared")
		}
	case protocol.IssueActivityPayloadKindDueAtChanged:
		if payload.DueAtChanged == nil {
			return ""
		}
		from, to := payload.DueAtChanged.From, payload.DueAtChanged.To
		switch {
		case from != nil && to != nil:
			return T("server.issue.timeline.dueAtChanged", PStr("from", formatDateYMD(*from)), PStr("to", formatDateYMD(*to)))
		case from == nil && to != nil:
			return T("server.issue.timeline.dueAtSet", PStr("to", formatDateYMD(*to)))
		default:
			return T("server.issue.timeline.dueAtCleared")
		}
	case protocol.IssueActivityPayloadKindAssigneeChanged:
		if payload.AssigneeChanged == nil || payload.AssigneeChanged.To == nil {
			return T("server.issue.timeline.assigneeCleared")
		}
		a := *payload.AssigneeChanged.To
		label := a
		if agentName != nil {
			if name := agentName(a); name != nil {
				label = *name
			}
		}
		return T("server.issue.timeline.assigneeSet", PStr("to", label))
	case protocol.IssueActivityPayloadKindOwnerChanged:
		if payload.OwnerChanged == nil || payload.OwnerChanged.To == nil {
			return T("server.issue.timeline.ownerCleared")
		}
		label := ""
		if d := actorDisplay(*payload.OwnerChanged.To, agentName); d != nil {
			label = *d
		}
		return T("server.issue.timeline.ownerSet", PStr("to", label))
	case protocol.IssueActivityPayloadKindPriorityChanged:
		if payload.PriorityChanged == nil {
			return ""
		}
		return T(
			"server.issue.timeline.priorityChanged",
			PStr("from", T("shared.priority."+string(payload.PriorityChanged.From))),
			PStr("to", T("shared.priority."+string(payload.PriorityChanged.To))),
		)
	case protocol.IssueActivityPayloadKindTagsChanged:
		if payload.TagsChanged == nil {
			return ""
		}
		added, removed := payload.TagsChanged.Added, payload.TagsChanged.Removed
		a := strings.Join(added, sep)
		r := strings.Join(removed, sep)
		switch {
		case len(added) > 0 && len(removed) > 0:
			return T("server.issue.timeline.tagsChanged", PStr("added", a), PStr("removed", r))
		case len(added) > 0:
			return T("server.issue.timeline.tagsAdded", PStr("added", a))
		case len(removed) > 0:
			return T("server.issue.timeline.tagsRemoved", PStr("removed", r))
		default:
			return ""
		}
	case protocol.IssueActivityPayloadKindParentChanged:
		if payload.ParentChanged == nil || payload.ParentChanged.To == nil {
			return T("server.issue.timeline.parentCleared")
		}
		return T("server.issue.timeline.parentSet", PStr("to", issueLabel(*payload.ParentChanged.To)))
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
			return T("server.issue.timeline.dependenciesChanged", PStr("added", a), PStr("removed", r))
		case len(added) > 0:
			return T("server.issue.timeline.dependenciesAdded", PStr("added", a))
		case len(removed) > 0:
			return T("server.issue.timeline.dependenciesRemoved", PStr("removed", r))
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
			return T("server.issue.timeline.relationsChanged", PStr("added", a), PStr("removed", r))
		case len(added) > 0:
			return T("server.issue.timeline.relationsAdded", PStr("added", a))
		case len(removed) > 0:
			return T("server.issue.timeline.relationsRemoved", PStr("removed", r))
		default:
			return ""
		}
	case protocol.IssueActivityPayloadKindTitleChanged:
		if payload.TitleChanged == nil {
			return ""
		}
		return T("server.issue.timeline.titleChanged", PStr("to", ShortTitle(payload.TitleChanged.To)))
	case protocol.IssueActivityPayloadKindRepoChanged:
		if payload.RepoChanged == nil || payload.RepoChanged.To == nil {
			return T("server.issue.timeline.repoCleared")
		}
		return T("server.issue.timeline.repoSet", PStr("to", *payload.RepoChanged.To))
	case protocol.IssueActivityPayloadKindMentionDispatched:
		if payload.MentionDispatched == nil {
			return ""
		}
		label := ""
		if d := actorDisplay(payload.MentionDispatched.Target, agentName); d != nil {
			label = *d
		}
		key := "server.issue.timeline.mentionDispatchedWake"
		switch payload.MentionDispatched.Mode {
		case "primary":
			key = "server.issue.timeline.mentionDispatchedPrimary"
		case "collaborator":
			key = "server.issue.timeline.mentionDispatchedCollaborator"
		}
		return T(key, PStr("target", label))
	default:
		return ""
	}
}

func optJsNumEqual(a, b *protocol.JsNumber) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func optJsNumToInt64Ptr(n *protocol.JsNumber) *int64 {
	if n == nil {
		return nil
	}
	v := int64(n.Get())
	return &v
}

func briefOptStrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func optActorRefEqual(a, b *protocol.ActorRef) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func cloneActorRefPtr(a *protocol.ActorRef) *protocol.ActorRef {
	if a == nil {
		return nil
	}
	cp := *a
	return &cp
}

// DiffIssueActivities computes structured property/status change records between two snapshots of the same issue.
func DiffIssueActivities(
	was protocol.Issue,
	now protocol.Issue,
	actor protocol.ActorRef,
	at int64,
	nextID func() string,
) []protocol.IssueActivityRecord {
	var payloads []protocol.IssueActivityPayload

	if was.Status != now.Status {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindStatusChanged,
			StatusChanged: &protocol.IssueActivityStatusChanged{
				From: was.Status,
				To:   now.Status,
			},
		})
	}
	if !optJsNumEqual(was.StartAt, now.StartAt) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindStartAtChanged,
			StartAtChanged: &protocol.IssueActivityTimestampChanged{
				From: optJsNumToInt64Ptr(was.StartAt),
				To:   optJsNumToInt64Ptr(now.StartAt),
			},
		})
	}
	if !optJsNumEqual(was.DueAt, now.DueAt) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindDueAtChanged,
			DueAtChanged: &protocol.IssueActivityTimestampChanged{
				From: optJsNumToInt64Ptr(was.DueAt),
				To:   optJsNumToInt64Ptr(now.DueAt),
			},
		})
	}

	var wasAssignee, nowAssignee *string
	if ag, ok := was.OpenAssignedAgent(); ok {
		wasAssignee = &ag
	}
	if ag, ok := now.OpenAssignedAgent(); ok {
		nowAssignee = &ag
	}
	if !briefOptStrEqual(wasAssignee, nowAssignee) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindAssigneeChanged,
			AssigneeChanged: &protocol.IssueActivityOptStringChanged{
				From: wasAssignee,
				To:   nowAssignee,
			},
		})
	}
	if !optActorRefEqual(was.Owner, now.Owner) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindOwnerChanged,
			OwnerChanged: &protocol.IssueActivityOwnerChanged{
				From: cloneActorRefPtr(was.Owner),
				To:   cloneActorRefPtr(now.Owner),
			},
		})
	}
	if was.Priority != now.Priority {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindPriorityChanged,
			PriorityChanged: &protocol.IssueActivityPriorityChanged{
				From: was.Priority,
				To:   now.Priority,
			},
		})
	}

	addedTags := make([]string, 0)
	for _, tag := range now.Tags {
		if !slices.Contains(was.Tags, tag) {
			addedTags = append(addedTags, tag)
		}
	}
	removedTags := make([]string, 0)
	for _, tag := range was.Tags {
		if !slices.Contains(now.Tags, tag) {
			removedTags = append(removedTags, tag)
		}
	}
	if len(addedTags) > 0 || len(removedTags) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindTagsChanged,
			TagsChanged: &protocol.IssueActivityStringListChanged{
				Added:   addedTags,
				Removed: removedTags,
			},
		})
	}
	if !briefOptStrEqual(was.Parent, now.Parent) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindParentChanged,
			ParentChanged: &protocol.IssueActivityOptStringChanged{
				From: cloneStrPtr(was.Parent),
				To:   cloneStrPtr(now.Parent),
			},
		})
	}

	addedDeps := make([]string, 0)
	for _, d := range now.BlockedBy {
		if !slices.Contains(was.BlockedBy, d) {
			addedDeps = append(addedDeps, d)
		}
	}
	removedDeps := make([]string, 0)
	for _, d := range was.BlockedBy {
		if !slices.Contains(now.BlockedBy, d) {
			removedDeps = append(removedDeps, d)
		}
	}
	if len(addedDeps) > 0 || len(removedDeps) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindDependenciesChanged,
			DependenciesChanged: &protocol.IssueActivityStringListChanged{
				Added:   addedDeps,
				Removed: removedDeps,
			},
		})
	}

	addedRels := make([]protocol.IssueRelation, 0)
	for _, r := range now.Relations {
		if !slices.Contains(was.Relations, r) {
			addedRels = append(addedRels, r)
		}
	}
	removedRels := make([]protocol.IssueRelation, 0)
	for _, r := range was.Relations {
		if !slices.Contains(now.Relations, r) {
			removedRels = append(removedRels, r)
		}
	}
	if len(addedRels) > 0 || len(removedRels) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindRelationsChanged,
			RelationsChanged: &protocol.IssueActivityRelationsChanged{
				Added:   addedRels,
				Removed: removedRels,
			},
		})
	}
	if was.Title != now.Title {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindTitleChanged,
			TitleChanged: &protocol.IssueActivityTitleChanged{
				From: was.Title,
				To:   now.Title,
			},
		})
	}
	if !briefOptStrEqual(was.Repo, now.Repo) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindRepoChanged,
			RepoChanged: &protocol.IssueActivityOptStringChanged{
				From: cloneStrPtr(was.Repo),
				To:   cloneStrPtr(now.Repo),
			},
		})
	}

	records := make([]protocol.IssueActivityRecord, len(payloads))
	for i, payload := range payloads {
		records[i] = protocol.IssueActivityRecord{
			Id:        nextID(),
			IssueId:   now.Id,
			Actor:     actor,
			Payload:   payload,
			CreatedAt: at,
		}
	}
	return records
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
			Text: T("server.issue.timeline.opened"),
		},
	}

	lastDone := -1
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].EndedAt != nil {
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
		for j := 0; j < i; j++ {
			if runs[j].TriggeredBy.Kind != protocol.RunTriggerKindRefine {
				first = false
				break
			}
		}
		runID := r.Id
		out = append(out, protocol.Milestone{
			At:   r.StartedAt,
			Kind: protocol.MilestoneKindStarted,
			Who:  cloneStrPtr(who),
			Text: startWords(r.TriggeredBy, first),
			Run:  &runID,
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
				text = T("server.issue.timeline.asked", PStr("questions", strings.Join(qs, " / ")))
			} else if draft {
				kind = protocol.MilestoneKindRefined
				text = T("server.issue.timeline.refined")
				said = summarySaid
			} else {
				kind = protocol.MilestoneKindReported
				text = T("server.issue.timeline.reported")
				said = summarySaid
			}
		case protocol.OutcomeFailed:
			kind = protocol.MilestoneKindFailed
			text = T("shared.outcome.failed")
			said = summarySaid
			fix = r.Fix
		case protocol.OutcomeInterrupted:
			kind = protocol.MilestoneKindStopped
			text = T("shared.outcome.interrupted")
			said = summarySaid
			fix = r.Fix
		}
		runID2 := r.Id
		out = append(out, protocol.Milestone{
			At:   *r.EndedAt,
			Kind: kind,
			Who:  who,
			Text: text,
			Said: said,
			Run:  &runID2,
			Fix:  fix,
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
	separator := T("server.issue.timeline.rejectedSeparator")
	for _, g := range sentBack {
		out = append(out, protocol.Milestone{
			At:   g.at,
			Kind: protocol.MilestoneKindRejected,
			Text: T("server.issue.timeline.rejected", PStr("lines", strings.Join(g.lines, separator))),
		})
	}

	if issue.ReviewedAt != nil {
		out = append(out, protocol.Milestone{
			At:   *issue.ReviewedAt,
			Kind: protocol.MilestoneKindAccepted,
			Text: T("server.issue.timeline.accepted"),
		})
	}

	hasClosedActivityAtClose := false
	for _, act := range activities {
		if act.Payload.Kind == protocol.IssueActivityPayloadKindStatusChanged &&
			act.Payload.StatusChanged != nil &&
			act.Payload.StatusChanged.To.IsClosed() &&
			issue.ClosedAt != nil &&
			*issue.ClosedAt == act.CreatedAt {
			hasClosedActivityAtClose = true
			out = append(out, protocol.Milestone{
				At:   act.CreatedAt,
				Kind: protocol.MilestoneKindClosed,
				Who:  actorDisplay(act.Actor, agentName),
				Text: ClosedText(issue),
			})
			continue
		}
		text := formatActivityPayload(act.Payload, agentName, issueLabel)
		if text == "" {
			continue
		}
		out = append(out, protocol.Milestone{
			At:   act.CreatedAt,
			Kind: act.Payload.MilestoneKind(),
			Who:  actorDisplay(act.Actor, agentName),
			Text: text,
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
func IsQuietActivityEntry(entry protocol.ActivityFoldEntry) bool {
	return !entry.IsMessage &&
		entry.MilestoneKind != nil &&
		IsQuietMilestoneKind(*entry.MilestoneKind) &&
		!entry.HasSaid &&
		!entry.AttachRunSteps
}

// FoldActivity groups merged issue activity entries by DayKey, filters to messages when commentsOnly is set,
// and collapses runs of QuietMilestoneFoldMin (3+) consecutive quiet milestones unless their fold key is in expanded.
func FoldActivity(entries []protocol.ActivityFoldEntry, commentsOnly bool, expanded []string) []protocol.ActivityFoldRow {
	rows := make([]protocol.ActivityFoldRow, 0)
	var day string
	hasDay := false

	type quietItem struct {
		idx   uint32
		entry protocol.ActivityFoldEntry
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
			rows = append(rows, protocol.ActivityFoldRow{
				Kind:    protocol.ActivityFoldRowKindFold,
				Key:     foldKey,
				Indices: indices,
			})
		} else {
			for _, item := range run {
				rows = append(rows, protocol.ActivityFoldRow{
					Kind:  protocol.ActivityFoldRowKindItem,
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
			rows = append(rows, protocol.ActivityFoldRow{
				Kind: protocol.ActivityFoldRowKindDay,
				Key:  "day:" + entry.DayKey,
				At:   entry.At,
			})
		}
		if IsQuietActivityEntry(entry) {
			run = append(run, quietItem{idx: idx, entry: entry})
			continue
		}
		flush()
		rows = append(rows, protocol.ActivityFoldRow{
			Kind:  protocol.ActivityFoldRowKindItem,
			Key:   entry.Key,
			Index: idx,
			Quiet: false,
		})
	}
	flush()
	return rows
}
