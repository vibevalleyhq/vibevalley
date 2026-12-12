package core

import (
	"fmt"
	"slices"
	"strings"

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
	return coreMsgs().ServerIssueBriefResume()
}

// CureWords wraps brief idempotently in the localized cure framing.
func CureWords(brief string) string {
	head := coreMsgs().ServerIssueBriefCureHead()
	tail := coreMsgs().ServerIssueBriefCureTail()
	original := brief
	if rest, ok := strings.CutPrefix(original, head); ok {
		original = rest
	}
	if rest, ok := strings.CutSuffix(original, tail); ok {
		original = rest
	}
	return coreMsgs().ServerIssueBriefCure(original)
}

// FailedText formats the open findings, numbered, followed by the user's words.
func FailedText(findings []protocol.Finding, text string) string {
	var out strings.Builder
	out.WriteString(coreMsgs().ServerIssueBriefFailedHead())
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
	out.WriteString(coreMsgs().ServerIssueBriefFailedEnd())
	return out.String()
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
