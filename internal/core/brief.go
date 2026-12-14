package core

import (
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

func optJsNumToInt64Ptr(n *protocol.JsNumber) *int64 {
	if n == nil {
		return nil
	}
	v := int64(n.Get())
	return &v
}

func diffSlice[T comparable](was, now []T) (added, removed []T) {
	added = make([]T, 0)
	for _, v := range now {
		if !slices.Contains(was, v) {
			added = append(added, v)
		}
	}
	removed = make([]T, 0)
	for _, v := range was {
		if !slices.Contains(now, v) {
			removed = append(removed, v)
		}
	}
	return added, removed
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
			Kind:          protocol.IssueActivityPayloadKindStatusChanged,
			StatusChanged: &protocol.IssueActivityStatusChanged{From: was.Status, To: now.Status},
		})
	}
	if !ptrEqual(was.StartAt, now.StartAt) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindStartAtChanged,
			StartAtChanged: &protocol.IssueActivityTimestampChanged{
				From: optJsNumToInt64Ptr(was.StartAt),
				To:   optJsNumToInt64Ptr(now.StartAt),
			},
		})
	}
	if !ptrEqual(was.DueAt, now.DueAt) {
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
	if !ptrEqual(wasAssignee, nowAssignee) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:            protocol.IssueActivityPayloadKindAssigneeChanged,
			AssigneeChanged: &protocol.IssueActivityOptStringChanged{From: wasAssignee, To: nowAssignee},
		})
	}
	if !ptrEqual(was.Owner, now.Owner) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:         protocol.IssueActivityPayloadKindOwnerChanged,
			OwnerChanged: &protocol.IssueActivityOwnerChanged{From: clonePtr(was.Owner), To: clonePtr(now.Owner)},
		})
	}
	if was.Priority != now.Priority {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:            protocol.IssueActivityPayloadKindPriorityChanged,
			PriorityChanged: &protocol.IssueActivityPriorityChanged{From: was.Priority, To: now.Priority},
		})
	}
	if added, removed := diffSlice(was.Tags, now.Tags); len(added) > 0 || len(removed) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:        protocol.IssueActivityPayloadKindTagsChanged,
			TagsChanged: &protocol.IssueActivityStringListChanged{Added: added, Removed: removed},
		})
	}
	if !ptrEqual(was.Parent, now.Parent) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:          protocol.IssueActivityPayloadKindParentChanged,
			ParentChanged: &protocol.IssueActivityOptStringChanged{From: clonePtr(was.Parent), To: clonePtr(now.Parent)},
		})
	}
	if added, removed := diffSlice(was.BlockedBy, now.BlockedBy); len(added) > 0 || len(removed) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:                protocol.IssueActivityPayloadKindDependenciesChanged,
			DependenciesChanged: &protocol.IssueActivityStringListChanged{Added: added, Removed: removed},
		})
	}
	if added, removed := diffSlice(was.Relations, now.Relations); len(added) > 0 || len(removed) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:             protocol.IssueActivityPayloadKindRelationsChanged,
			RelationsChanged: &protocol.IssueActivityRelationsChanged{Added: added, Removed: removed},
		})
	}
	if was.Title != now.Title {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:         protocol.IssueActivityPayloadKindTitleChanged,
			TitleChanged: &protocol.IssueActivityTitleChanged{From: was.Title, To: now.Title},
		})
	}
	if !ptrEqual(was.Repo, now.Repo) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:        protocol.IssueActivityPayloadKindRepoChanged,
			RepoChanged: &protocol.IssueActivityOptStringChanged{From: clonePtr(was.Repo), To: clonePtr(now.Repo)},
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
