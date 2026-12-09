package board

import (
	"regexp"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// dmCompareFenceRE matches a ```compare fenced block opener in receipt Markdown.
var dmCompareFenceRE = regexp.MustCompile("(?i)(?:^|\\n)[ \\t]{0,3}(?:`{3,}|~{3,})compare\\b")

// DeliveryHasCompare reports whether a receipt summary embeds a visual compare block.
func DeliveryHasCompare(summary string) bool {
	return dmCompareFenceRE.MatchString(summary)
}

// DeliveryShortSha truncates a commit SHA to its first 12 characters for display.
func DeliveryShortSha(sha string) string {
	sha = strings.TrimSpace(sha)
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// DeliveryKindMeta is the icon, plain-English label and tag tone of a receipt kind.
type DeliveryKindMeta struct {
	Icon  string
	Label string
	Tone  components.TagTone
}

// DeliveryReceiptKindMeta resolves the badge presentation for a delivery receipt kind.
func DeliveryReceiptKindMeta(kind protocol.DeliveryReceiptKind) DeliveryKindMeta {
	switch kind {
	case protocol.DeliveryReceiptKindPullRequest:
		return DeliveryKindMeta{Icon: "branch", Label: "Pull Request", Tone: components.TagToneInfo}
	case protocol.DeliveryReceiptKindCommit:
		return DeliveryKindMeta{Icon: "diff", Label: "Commit", Tone: components.TagToneOk}
	case protocol.DeliveryReceiptKindNote:
		return DeliveryKindMeta{Icon: "notes", Label: "Note", Tone: components.TagToneWait}
	case protocol.DeliveryReceiptKindAnswer:
		return DeliveryKindMeta{Icon: "chat", Label: "Answer", Tone: components.TagToneNeutral}
	default:
		return DeliveryKindMeta{Icon: "diff", Label: string(kind), Tone: components.TagToneNeutral}
	}
}

// DeliveryReceiptSummary returns the free-form Markdown words of any receipt kind.
func DeliveryReceiptSummary(r protocol.DeliveryReceipt) string {
	deref := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	switch r.Kind {
	case protocol.DeliveryReceiptKindPullRequest:
		if r.PullRequest != nil {
			return deref(r.PullRequest.Summary)
		}
	case protocol.DeliveryReceiptKindCommit:
		if r.Commit != nil {
			return deref(r.Commit.Summary)
		}
	case protocol.DeliveryReceiptKindNote:
		if r.Note != nil {
			return deref(r.Note.Summary)
		}
	case protocol.DeliveryReceiptKindAnswer:
		if r.Answer != nil {
			return r.Answer.Summary
		}
	}
	return ""
}

// DeliveryReceiptBranch returns the branch badge text of a PR / commit receipt.
func DeliveryReceiptBranch(r protocol.DeliveryReceipt) string {
	var b *string
	switch r.Kind {
	case protocol.DeliveryReceiptKindPullRequest:
		if r.PullRequest != nil {
			b = r.PullRequest.Branch
		}
	case protocol.DeliveryReceiptKindCommit:
		if r.Commit != nil {
			b = r.Commit.Branch
		}
	}
	if b == nil {
		return ""
	}
	return strings.TrimSpace(*b)
}

// GitHubSectionsInput is the raw material of the Made / Mentioned grouping.
type GitHubSectionsInput struct {
	// Refs is the GitHub list the server found for the issue.
	Refs []protocol.GitHubRef
	// Loaded reports the list has been read; Failed reports reading it errored.
	Loaded, Failed bool
	// Receipt is the issue's recorded delivery receipt, if any.
	Receipt *protocol.DeliveryReceipt
	// HasAnswer reports an answer issue conclusion is shown in Made.
	HasAnswer bool
}

// GitHubSections is the grouped, deduplicated result for the Made / Mentioned areas.
type GitHubSections struct {
	// Made holds refs delivered by the issue (origin "delivery"), deduped by URL.
	Made []protocol.GitHubRef
	// Mentioned holds refs only mentioned in the issue (origin "mention"), deduped by URL.
	Mentioned []protocol.GitHubRef
	// ReceiptCard is the receipt to render as a card; nil when a Made PR card stands in
	// for a pull_request receipt, or while the list is unread.
	ReceiptCard *protocol.DeliveryReceipt
	// PRSummary is the words of a pull_request receipt whose PR card stands in for it.
	PRSummary string
	// HasMade reports the Made area has anything to show.
	HasMade bool
}

// GroupGitHubRefs splits refs by Origin into Made / Mentioned and applies PR receipt dedupe:
// a pull_request receipt is the PR its Made GitHub card shows, so the card stands in for it
// and the receipt keeps only its words. Until the list is read nothing stands for it; when
// the list cannot be read the receipt shows as it always did.
func GroupGitHubRefs(in GitHubSectionsInput) GitHubSections {
	var out GitHubSections
	seenMade := map[string]bool{}
	seenMention := map[string]bool{}
	for _, ref := range in.Refs {
		switch ref.Origin {
		case protocol.GitHubRefOriginDelivery:
			if !seenMade[ref.Url] {
				seenMade[ref.Url] = true
				out.Made = append(out.Made, ref)
			}
		case protocol.GitHubRefOriginMention:
			if !seenMention[ref.Url] {
				seenMention[ref.Url] = true
				out.Mentioned = append(out.Mentioned, ref)
			}
		}
	}

	if r := in.Receipt; r != nil {
		if r.Kind != protocol.DeliveryReceiptKindPullRequest || r.PullRequest == nil {
			out.ReceiptCard = r
		} else if !in.Loaded {
			if in.Failed {
				out.ReceiptCard = r
			}
		} else if !dmPRCovered(in.Refs, *r.PullRequest) {
			out.ReceiptCard = r
		} else {
			out.PRSummary = DeliveryReceiptSummary(*r)
		}
	}
	out.HasMade = len(out.Made) > 0 || out.ReceiptCard != nil || out.PRSummary != "" || in.HasAnswer
	return out
}

// dmPRCovered reports whether a Made PR ref already shows the receipt's pull request.
func dmPRCovered(refs []protocol.GitHubRef, pr protocol.DeliveryReceiptPullRequest) bool {
	for _, g := range refs {
		if g.Origin != protocol.GitHubRefOriginDelivery || g.Kind != protocol.GitHubRefKindPullRequest {
			continue
		}
		if g.Url == pr.Url || (pr.Number != nil && g.Number == *pr.Number) {
			return true
		}
	}
	return false
}
