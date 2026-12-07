package core

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func trimPrefixRepeated(s, prefix string) string {
	for strings.HasPrefix(s, prefix) {
		s = s[len(prefix):]
	}
	return s
}

func trimSuffixRepeated(s, suffix string) string {
	for strings.HasSuffix(s, suffix) {
		s = s[:len(s)-len(suffix)]
	}
	return s
}

// GitHubRefOf parses a GitHub pull request or issue URL into a GitHubRef with no remote fields filled.
// Returns nil for anything that is not `github.com/<owner>/<name>/(pull|pulls|issues)/<n>`.
func GitHubRefOf(rawURL string, origin protocol.GitHubRefOrigin) *protocol.GitHubRef {
	rest := strings.TrimSpace(rawURL)
	rest = trimPrefixRepeated(rest, "https://")
	rest = trimPrefixRepeated(rest, "http://")
	rest = trimPrefixRepeated(rest, "www.")
	path, ok := strings.CutPrefix(rest, "github.com/")
	if !ok {
		return nil
	}
	rawParts := splitOnAnyByte(path, '/', '?', '#')
	if len(rawParts) < 4 {
		return nil
	}
	owner, name, kindRaw, numRaw := rawParts[0], rawParts[1], rawParts[2], rawParts[3]
	if owner == "" || name == "" {
		return nil
	}
	var kind protocol.GitHubRefKind
	var segment string
	switch kindRaw {
	case "pull", "pulls":
		kind = protocol.GitHubRefKindPullRequest
		segment = "pull"
	case "issues":
		kind = protocol.GitHubRefKindIssue
		segment = "issues"
	default:
		return nil
	}
	number, err := strconv.ParseInt(numRaw, 10, 64)
	if err != nil || number <= 0 {
		return nil
	}
	repo := owner + "/" + trimSuffixRepeated(name, ".git")
	return &protocol.GitHubRef{
		Kind:   kind,
		Origin: origin,
		Url:    fmt.Sprintf("https://github.com/%s/%s/%d", repo, segment, number),
		Repo:   repo,
		Number: number,
	}
}

func splitOnAnyByte(s string, a, b, c byte) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == a || ch == b || ch == c {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func isGitHubURLEndRune(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case ')', ']', '>', '<', '"', '\'', '`', ',', '，', '。', '）':
		return true
	default:
		return false
	}
}

// GitHubRefsIn returns every GitHub pull request and issue URL in text, in the order they appear.
func GitHubRefsIn(text string) []protocol.GitHubRef {
	const host = "github.com/"
	out := make([]protocol.GitHubRef, 0)
	from := 0
	for from < len(text) {
		rel := strings.Index(text[from:], host)
		if rel < 0 {
			break
		}
		start := from + rel
		end := len(text)
		if n := strings.IndexFunc(text[start:], isGitHubURLEndRune); n >= 0 {
			end = start + n
		}
		if ref := GitHubRefOf(text[start:end], protocol.GitHubRefOriginMention); ref != nil {
			out = append(out, *ref)
		}
		from = max(end, start+len(host))
	}
	return out
}

// IssueGitHubRefs returns the deduplicated GitHub refs an issue carries:
// delivered PR / delivery receipt first, then mentions from description and bodyMarkdown.
func IssueGitHubRefs(issue protocol.Issue, bodyMarkdown string) []protocol.GitHubRef {
	var candidates []protocol.GitHubRef
	if issue.PullRequest != nil {
		if ref := GitHubRefOf(issue.PullRequest.Url, protocol.GitHubRefOriginDelivery); ref != nil {
			candidates = append(candidates, *ref)
		}
	}
	if issue.DeliveryReceipt != nil &&
		issue.DeliveryReceipt.Kind == protocol.DeliveryReceiptKindPullRequest &&
		issue.DeliveryReceipt.PullRequest != nil {
		if ref := GitHubRefOf(issue.DeliveryReceipt.PullRequest.Url, protocol.GitHubRefOriginDelivery); ref != nil {
			candidates = append(candidates, *ref)
		}
	}
	candidates = append(candidates, GitHubRefsIn(issue.Description)...)
	candidates = append(candidates, GitHubRefsIn(bodyMarkdown)...)

	out := make([]protocol.GitHubRef, 0, len(candidates))
	for _, r := range candidates {
		exists := false
		for _, o := range out {
			if o.Kind == r.Kind && o.Number == r.Number && strings.EqualFold(o.Repo, r.Repo) {
				exists = true
				break
			}
		}
		if !exists {
			out = append(out, r)
		}
	}
	return out
}

// GitHubStateOf maps GitHub's own PR/issue state (`state`, `isDraft`, `stateReason`) to GitHubRefState.
func GitHubStateOf(kind protocol.GitHubRefKind, state string, draft bool, reason *string) *protocol.GitHubRefState {
	var out protocol.GitHubRefState
	switch strings.ToUpper(state) {
	case "OPEN":
		if kind == protocol.GitHubRefKindPullRequest && draft {
			out = protocol.GitHubRefStateDraft
		} else {
			out = protocol.GitHubRefStateOpen
		}
	case "MERGED":
		if kind != protocol.GitHubRefKindPullRequest {
			return nil
		}
		out = protocol.GitHubRefStateMerged
	case "CLOSED":
		if kind == protocol.GitHubRefKindIssue && reason != nil && strings.EqualFold(*reason, "COMPLETED") {
			out = protocol.GitHubRefStateCompleted
		} else {
			out = protocol.GitHubRefStateClosed
		}
	default:
		return nil
	}
	return &out
}
