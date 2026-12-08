package views

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// ChatErrorKind categorizes agent runtime failures for retry UX.
type ChatErrorKind string

const (
	ChatErrorNetwork   ChatErrorKind = "network"
	ChatErrorModel     ChatErrorKind = "model"
	ChatErrorRateLimit ChatErrorKind = "rate_limit"
	ChatErrorQuota     ChatErrorKind = "quota"
	ChatErrorOther     ChatErrorKind = "other"
)

var (
	reRateLimit       = regexp.MustCompile(`(?i)(429|rate[_ -]?limit|too many requests|throttl)`)
	reQuota           = regexp.MustCompile(`(?i)(quota|credit|balance|billing|insufficient|exceeded your current|usage limit)`)
	reNetwork         = regexp.MustCompile(`(?i)(network|timeout|timed out|econn|enotfound|socket|connection|fetch failed|offline|dns|504)`)
	reModel           = regexp.MustCompile(`(?i)(model|context length|max tokens|overloaded|503|502|invalid_request|unsupported)`)
	reRetryLong       = regexp.MustCompile(`(?i)(?:retry(?:\s+after|\s+in)?|wait|after)\s+(\d+)\s*(?:s|sec|secs|second|seconds)\b`)
	reRetryShort      = regexp.MustCompile(`(?i)\b(\d+)\s*s\b`)
	reSlashWhole      = regexp.MustCompile(`^/(\S*)$`)
	reMentionEnd      = regexp.MustCompile(`(^|\s)@([^\s@]*)$`)
	reHashEnd         = regexp.MustCompile(`(^|\s)#([^\s#]*)$`)
	reSkillLead       = regexp.MustCompile(`^/([a-zA-Z0-9._:-]+)(?:\s|$)`)
	reNotePart        = regexp.MustCompile(`\[\[([^\[\]]+)\]\]`)
	reIssueMentionRef = regexp.MustCompile(`(?:^|[\s(\x{FF08}[\x{3010}\x{300C}\x{300E}"'` + "`" + `,:;\x{FF0C}\x{3002}\x{3001}/#])#(\d{1,6})(?:$|[\s)\x{FF09}\]\x{3011}\x{300D}\x{300F}"'` + "`" + `,:;\x{FF0C}\x{3002}\x{3001}.!?\x{FF01}\x{FF1F}/])`)
	reImageExt        = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp|svg|avif|bmp|ico)$`)
	reHighRiskPerm    = regexp.MustCompile(`(?i)(rm\s+-rf|rm\s+-fr|git\s+push\s+.*--force|git\s+reset\s+--hard|sudo\s+|mkfs\.|dd\s+if=|chmod\s+-r\s+777|drop\s+table|shutdown\b|reboot\b)`)
	reBoardToken      = regexp.MustCompile(`(@[a-zA-Z0-9_-]+|#\d+|\[(?:done|stall|blocked|warn|ok)\])`)
	reFileLineSuffix  = regexp.MustCompile(`^(.*?)(?:#L(\d+)(?:-L?\d+)?|:(\d+)(?::\d+)?)$`)
)

// ClassifyChatError mirrors apps/mac/ui/workspace/chat/chatHelpers.ts classifyChatError.
func ClassifyChatError(text string) ChatErrorKind {
	if reRateLimit.MatchString(text) {
		return ChatErrorRateLimit
	}
	if reQuota.MatchString(text) {
		return ChatErrorQuota
	}
	if reNetwork.MatchString(text) {
		return ChatErrorNetwork
	}
	if reModel.MatchString(text) {
		return ChatErrorModel
	}
	return ChatErrorOther
}

// ParseRetryAfterSeconds extracts retry delay seconds from server notices.
func ParseRetryAfterSeconds(text string) (int, bool) {
	if m := reRetryLong.FindStringSubmatch(text); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return n, true
		}
	}
	if m := reRetryShort.FindStringSubmatch(text); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

// SlashAction is a built-in client-handled `/` command in ChatComposer.
type SlashAction string

const (
	SlashActionCompact SlashAction = "compact"
	SlashActionClear   SlashAction = "clear"
	SlashActionModel   SlashAction = "model"
	SlashActionPlan    SlashAction = "plan"
	SlashActionStop    SlashAction = "stop"
	SlashActionEffort  SlashAction = "effort"
	SlashActionReview  SlashAction = "review"
)

// SlashItem describes one command in SlashMenu.
type SlashItem struct {
	Name         string
	Description  string
	ArgumentHint string
	Action       SlashAction
}

var builtInSlashItems = []SlashItem{
	{Name: "compact", Description: "压缩当前会话上下文", Action: SlashActionCompact},
	{Name: "clear", Description: "清空当前草稿并开始新对话", Action: SlashActionClear},
	{Name: "model", Description: "切换运行时与模型", Action: SlashActionModel},
	{Name: "plan", Description: "切换 Plan 规划模式", Action: SlashActionPlan},
	{Name: "stop", Description: "停止当前正在执行的轮次", Action: SlashActionStop},
	{Name: "effort", Description: "切换推理强度 (low/medium/high)", Action: SlashActionEffort},
	{Name: "review", Description: "审查当前工作区 Git 变更", Action: SlashActionReview},
}

// SlashQuery reads a lone `/word` token when the composer holds only a slash command query.
func SlashQuery(draft string) (string, bool) {
	m := reSlashWhole.FindStringSubmatch(draft)
	if len(m) != 2 {
		return "", false
	}
	return m[1], true
}

// SlashItems lists built-in chat commands first, deduplicating matching session commands,
// and ranks prefix matches ahead of substring matches.
func SlashItems(commands []protocol.SessionSlashCommand, query string) []SlashItem {
	builtInSet := make(map[string]bool, len(builtInSlashItems))
	all := make([]SlashItem, 0, len(builtInSlashItems)+len(commands))
	for _, b := range builtInSlashItems {
		builtInSet[b.Name] = true
		all = append(all, b)
	}
	for _, c := range commands {
		if builtInSet[c.Name] {
			continue
		}
		desc := ""
		if c.Description != nil {
			desc = *c.Description
		}
		hint := ""
		if c.ArgumentHint != nil {
			hint = *c.ArgumentHint
		}
		all = append(all, SlashItem{
			Name:         c.Name,
			Description:  desc,
			ArgumentHint: hint,
		})
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return all
	}
	var starts, contains []SlashItem
	for _, item := range all {
		low := strings.ToLower(item.Name)
		if strings.HasPrefix(low, needle) {
			starts = append(starts, item)
		} else if strings.Contains(low, needle) {
			contains = append(contains, item)
		}
	}
	return append(starts, contains...)
}

// SkillIconFor returns a semantic built-in icon name for a slash command or skill.
func SkillIconFor(rawName string) string {
	name := strings.ToLower(strings.TrimLeft(rawName, "/"))
	switch {
	case name == "compact":
		return "collapse"
	case name == "clear":
		return "add"
	case name == "model" || name == "effort":
		return "bolt"
	case name == "stop":
		return "stop"
	case strings.Contains(name, "search") || strings.Contains(name, "find"):
		return "search"
	case name == "plan" || strings.Contains(name, "plan") || strings.Contains(name, "arch"):
		return "log"
	case name == "review" || strings.Contains(name, "pr") || strings.Contains(name, "git") || strings.Contains(name, "branch") || strings.Contains(name, "commit"):
		return "branch"
	case strings.Contains(name, "accept") || strings.Contains(name, "test") || strings.Contains(name, "verify") || strings.Contains(name, "check"):
		return "check"
	case strings.Contains(name, "image") || strings.Contains(name, "media") || strings.Contains(name, "design") || strings.Contains(name, "ui"):
		return "media"
	case strings.Contains(name, "voice") || strings.Contains(name, "audio"):
		return "record"
	case strings.Contains(name, "swarm") || strings.Contains(name, "team"):
		return "agents"
	case strings.Contains(name, "term") || strings.Contains(name, "shell"):
		return "terminal"
	case strings.Contains(name, "mcp") || strings.Contains(name, "plug"):
		return "plug"
	case strings.Contains(name, "doc") || strings.Contains(name, "note"):
		return "notes"
	default:
		return "info"
	}
}

// MentionFileBadge classifies mention priority badges.
type MentionFileBadge string

const (
	MentionBadgeNone     MentionFileBadge = ""
	MentionBadgeActive   MentionFileBadge = "active"
	MentionBadgeOpen     MentionFileBadge = "open"
	MentionBadgeModified MentionFileBadge = "modified"
	MentionBadgeAgent    MentionFileBadge = "agent"
)

// MentionFileItem represents a workspace file or agent selectable via `@`.
type MentionFileItem struct {
	Path  string
	Name  string
	Badge MentionFileBadge
	Kind  string // "file" | "agent"
}

// MentionTabHint carries open workspace tab info for `@` mention prioritization.
type MentionTabHint struct {
	Title  string
	Active bool
	Kind   string
}

// MentionQuery returns the trailing `@query` token when typing an `@` mention.
func MentionQuery(draft string) (string, bool) {
	m := reMentionEnd.FindStringSubmatch(draft)
	if len(m) != 3 {
		return "", false
	}
	return m[2], true
}

// ApplyMention replaces the trailing `@query` token with `@path `.
func ApplyMention(draft, target string) string {
	return reMentionEnd.ReplaceAllString(draft, "${1}@"+target+" ")
}

// FlattenTreeFiles flattens a widgets.TreeItemNode hierarchy into leaf MentionFileItems.
func FlattenTreeFiles(nodes []widgets.TreeItemNode) []MentionFileItem {
	var out []MentionFileItem
	var walk func(items []widgets.TreeItemNode)
	walk = func(items []widgets.TreeItemNode) {
		for _, item := range items {
			if len(item.Children) > 0 {
				walk(item.Children)
			} else if item.ID != "" {
				out = append(out, MentionFileItem{
					Path: item.ID,
					Name: item.Label,
					Kind: "file",
				})
			}
		}
	}
	walk(nodes)
	return out
}

func mentionBadgeRank(b MentionFileBadge) int {
	switch b {
	case MentionBadgeActive:
		return 0
	case MentionBadgeOpen:
		return 1
	case MentionBadgeModified:
		return 2
	case MentionBadgeAgent:
		return 3
	default:
		return 4
	}
}

// PrioritizeMentionFiles ranks active tab files first, then open tabs, then git-modified files, then remaining files.
func PrioritizeMentionFiles(treeFiles []MentionFileItem, openTabs []MentionTabHint, gitFiles []string) []MentionFileItem {
	activeTitles := make(map[string]bool)
	openTitles := make(map[string]bool)
	for _, tab := range openTabs {
		k := strings.ToLower(tab.Kind)
		if k == "chat" || k == "terminal" || k == "session" {
			continue
		}
		title := strings.TrimSpace(tab.Title)
		if title == "" {
			continue
		}
		if tab.Active {
			activeTitles[title] = true
		} else {
			openTitles[title] = true
		}
	}
	modified := make(map[string]bool, len(gitFiles))
	for _, gf := range gitFiles {
		modified[gf] = true
	}

	order := make([]string, 0, len(treeFiles)+len(gitFiles))
	byPath := make(map[string]MentionFileItem, len(treeFiles)+len(gitFiles))
	for _, f := range treeFiles {
		badge := f.Badge
		switch {
		case activeTitles[f.Name] || activeTitles[f.Path]:
			badge = MentionBadgeActive
		case openTitles[f.Name] || openTitles[f.Path]:
			badge = MentionBadgeOpen
		case modified[f.Path]:
			badge = MentionBadgeModified
		}
		if _, exists := byPath[f.Path]; !exists {
			order = append(order, f.Path)
		}
		f.Badge = badge
		if f.Kind == "" {
			f.Kind = "file"
		}
		byPath[f.Path] = f
	}
	for _, gf := range gitFiles {
		if _, exists := byPath[gf]; exists {
			continue
		}
		name := filepath.Base(gf)
		badge := MentionBadgeModified
		if activeTitles[name] || activeTitles[gf] {
			badge = MentionBadgeActive
		} else if openTitles[name] || openTitles[gf] {
			badge = MentionBadgeOpen
		}
		order = append(order, gf)
		byPath[gf] = MentionFileItem{Path: gf, Name: name, Badge: badge, Kind: "file"}
	}

	out := make([]MentionFileItem, 0, len(order))
	for _, p := range order {
		out = append(out, byPath[p])
	}
	slices.SortStableFunc(out, func(a, b MentionFileItem) int {
		return mentionBadgeRank(a.Badge) - mentionBadgeRank(b.Badge)
	})
	return out
}

// FilterMentionFiles filters workspace files and agents by query up to limit items.
func FilterMentionFiles(files []MentionFileItem, query string, limit int) []MentionFileItem {
	if limit <= 0 {
		limit = 8
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		if len(files) > limit {
			return files[:limit]
		}
		return files
	}
	out := make([]MentionFileItem, 0, min(limit, len(files)))
	for _, f := range files {
		if strings.Contains(strings.ToLower(f.Path), q) || strings.Contains(strings.ToLower(f.Name), q) {
			out = append(out, f)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// HashRefItem represents an `#issue` or `[[note:...]]` reference selectable via `#`.
type HashRefItem struct {
	Key      string
	Kind     string // "issue" | "note"
	Token    string
	Title    string
	Subtitle string
}

// HashQuery returns the active `#query` token at the end of draft.
func HashQuery(draft string) (string, bool) {
	m := reHashEnd.FindStringSubmatch(draft)
	if len(m) != 3 {
		return "", false
	}
	return m[2], true
}

// ApplyHashReference replaces trailing `#query` with `token `.
func ApplyHashReference(draft, token string) string {
	return reHashEnd.ReplaceAllString(draft, "${1}"+token+" ")
}

// BuildHashRefItems builds canonical `#N` issue and `[[note:id|title]]` note reference items.
func BuildHashRefItems(issues []protocol.Issue, notes []protocol.Note) []HashRefItem {
	out := make([]HashRefItem, 0, len(issues)+len(notes))
	for _, iss := range issues {
		out = append(out, HashRefItem{
			Key:      "issue:" + iss.Id,
			Kind:     "issue",
			Token:    fmt.Sprintf("#%d", iss.Number),
			Title:    iss.Title,
			Subtitle: string(iss.Status),
		})
	}
	for _, n := range notes {
		title := strings.TrimSpace(n.Title)
		if title == "" {
			title = n.ID
		}
		out = append(out, HashRefItem{
			Key:      "note:" + n.ID,
			Kind:     "note",
			Token:    fmt.Sprintf("[[note:%s|%s]]", n.ID, title),
			Title:    title,
			Subtitle: string(n.NoteType),
		})
	}
	return out
}

// FilterHashRefs filters issue/note reference items by query up to limit items.
func FilterHashRefs(items []HashRefItem, query string, limit int) []HashRefItem {
	if limit <= 0 {
		limit = 8
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		if len(items) > limit {
			return items[:limit]
		}
		return items
	}
	out := make([]HashRefItem, 0, min(limit, len(items)))
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Token), q) ||
			strings.Contains(strings.ToLower(item.Title), q) ||
			strings.Contains(strings.ToLower(item.Subtitle), q) {
			out = append(out, item)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// DraftInlinePart represents a parsed `/skill`, `@file`, `#issue`, or `[[note]]` chip in the composer or user bubble.
type DraftInlinePart struct {
	Key     string
	Kind    string // "skill" | "file" | "issue" | "note"
	Token   string
	Label   string
	Path    string
	IsImage bool
}

// ExtractDraftParts extracts structured inline tokens from a draft string.
func ExtractDraftParts(draft string) []DraftInlinePart {
	var parts []DraftInlinePart
	seen := make(map[string]bool)

	if m := reSkillLead.FindStringSubmatch(draft); len(m) == 2 {
		tok := "/" + m[1]
		key := "skill:" + tok
		seen[key] = true
		parts = append(parts, DraftInlinePart{Key: key, Kind: "skill", Token: tok, Label: tok})
	}
	for field := range strings.FieldsSeq(draft) {
		if strings.HasPrefix(field, "@") && len(field) > 1 && !strings.Contains(field[1:], "@") {
			p := field[1:]
			key := "file:" + p
			if !seen[key] {
				seen[key] = true
				label := filepath.Base(p)
				parts = append(parts, DraftInlinePart{
					Key:     key,
					Kind:    "file",
					Token:   field,
					Label:   label,
					Path:    p,
					IsImage: reImageExt.MatchString(label),
				})
			}
		} else if len(field) > 1 && field[0] == '#' {
			allDigits := true
			for _, r := range field[1:] {
				if r < '0' || r > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				key := "issue:" + field
				if !seen[key] {
					seen[key] = true
					parts = append(parts, DraftInlinePart{Key: key, Kind: "issue", Token: field, Label: field})
				}
			}
		}
	}
	for _, m := range reNotePart.FindAllStringSubmatch(draft, -1) {
		if len(m) != 2 {
			continue
		}
		raw := strings.TrimSpace(m[1])
		if raw == "" {
			continue
		}
		tok := "[[" + m[1] + "]]"
		label := raw
		key := "note:" + raw
		if rest, ok := strings.CutPrefix(raw, "note:"); ok {
			if id, title, ok := strings.Cut(rest, "|"); ok {
				if strings.TrimSpace(title) != "" {
					label = strings.TrimSpace(title)
				}
				if strings.TrimSpace(id) != "" {
					key = "note:" + strings.TrimSpace(id)
				}
			}
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		parts = append(parts, DraftInlinePart{Key: key, Kind: "note", Token: tok, Label: label})
	}
	return parts
}

// RemoveDraftPart removes one inline token from draft cleanly.
func RemoveDraftPart(draft, token string) string {
	re := regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(token) + `(?:\s|$)`)
	replaced := re.ReplaceAllStringFunc(draft, func(match string) string {
		lead := strings.HasPrefix(match, " ") || strings.HasPrefix(match, "\t")
		trail := strings.HasSuffix(match, " ") || strings.HasSuffix(match, "\t")
		if lead && trail {
			return " "
		}
		return ""
	})
	for strings.Contains(replaced, "  ") {
		replaced = strings.ReplaceAll(replaced, "  ", " ")
	}
	return strings.TrimLeft(replaced, " \t")
}

// ParseFileLineURL strips `file://` scheme, decodes percent escapes, and parses `:line` / `#L18-L24` suffixes.
func ParseFileLineURL(raw string) (string, int) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "file://")
	line := 0
	if m := reFileLineSuffix.FindStringSubmatch(cleaned); len(m) == 4 {
		cleaned = m[1]
		numStr := m[2]
		if numStr == "" {
			numStr = m[3]
		}
		if n, err := strconv.Atoi(numStr); err == nil && n > 0 {
			line = n
		}
	}
	if decoded, err := url.PathUnescape(cleaned); err == nil {
		cleaned = decoded
	}
	return cleaned, line
}

// ClassifyPermissionRisk returns "high" for destructive commands/actions, else "normal".
func ClassifyPermissionRisk(tool, summary, input string) string {
	hay := tool + " " + summary + " " + input
	if reHighRiskPerm.MatchString(hay) {
		return "high"
	}
	return "normal"
}

// FormatPermissionScope returns a concise human-readable scope hint like `Edit (ChatPane.tsx)`.
func FormatPermissionScope(tool, summary, input string) string {
	if strings.TrimSpace(summary) != "" {
		return fmt.Sprintf("%s (%s)", tool, strings.TrimSpace(summary))
	}
	var payload toolInputPayload
	if input != "" && json.Unmarshal([]byte(input), &payload) == nil {
		if payload.FilePath != "" {
			return fmt.Sprintf("%s (%s)", tool, payload.FilePath)
		}
		if payload.Path != "" {
			return fmt.Sprintf("%s (%s)", tool, payload.Path)
		}
		if payload.Command != "" {
			return fmt.Sprintf("%s (%s)", tool, projectsTruncateRunes(payload.Command, 48))
		}
	}
	return tool
}

// PartitionBatchPermissions separates safe non-destructive permissions from risky or plan approvals.
func PartitionBatchPermissions(reqs []protocol.SessionPermissionRequest) (safe, risky []protocol.SessionPermissionRequest) {
	for _, r := range reqs {
		input := ""
		if r.Input != nil {
			input = *r.Input
		}
		hasPlan := r.Plan != nil && strings.TrimSpace(*r.Plan) != ""
		if hasPlan || strings.EqualFold(r.Tool, "ExitPlanMode") || ClassifyPermissionRisk(r.Tool, r.Summary, input) == "high" {
			risky = append(risky, r)
		} else {
			safe = append(safe, r)
		}
	}
	return safe, risky
}

// ComputeDeniedToolSeqs identifies tool calls that failed due to user permission denial.
func ComputeDeniedToolSeqs(steps []protocol.SessionEvent) map[int64]bool {
	denied := make(map[int64]bool)
	deniedTools := make(map[string]bool)
	for _, step := range steps {
		if step.Type == protocol.SessionEventTypePermissionResolved && step.Ok != nil && !*step.Ok {
			if step.Permission != nil && step.Permission.Tool != "" {
				deniedTools[step.Permission.Tool] = true
			}
		} else if step.Type == protocol.SessionEventTypeToolCall && step.Ok != nil && !*step.Ok {
			toolName := ""
			if step.Tool != nil {
				toolName = *step.Tool
			}
			out := step.Text
			if step.Output != nil && *step.Output != "" {
				out = *step.Output
			}
			low := strings.ToLower(out)
			if deniedTools[toolName] {
				denied[step.Seq] = true
				delete(deniedTools, toolName)
			} else if strings.Contains(low, "permission denied") || strings.Contains(low, "user denied") || strings.Contains(low, "denied by user") {
				denied[step.Seq] = true
			}
		}
	}
	return denied
}

// ComputeTurnDurations computes elapsed milliseconds from each user/message or run/start to llm/usage or run/end.
func ComputeTurnDurations(steps []protocol.SessionEvent) map[int64]int64 {
	durations := make(map[int64]int64)
	hasStart := false
	var turnStart int64
	for _, step := range steps {
		if step.Type == protocol.SessionEventTypeUserMessage || (step.Type == protocol.SessionEventTypeRunStart && !hasStart) {
			turnStart = step.Time
			hasStart = true
		} else if (step.Type == protocol.SessionEventTypeLlmUsage || step.Type == protocol.SessionEventTypeRunEnd) && hasStart {
			elapsed := max(int64(0), step.Time-turnStart)
			durations[step.Seq] = elapsed
			if step.Type == protocol.SessionEventTypeRunEnd {
				hasStart = false
			}
		}
	}
	return durations
}

// ExtractMentionedIssueNumbers extracts unique `#N` issue numbers newest-first from draft and conversation steps.
func ExtractMentionedIssueNumbers(steps []protocol.SessionEvent, draft string, limit int) []int64 {
	if limit <= 0 {
		limit = 4
	}
	seen := make(map[int64]bool)
	out := make([]int64, 0, limit)
	scan := func(text string) {
		if text == "" || len(out) >= limit {
			return
		}
		for _, m := range reIssueMentionRef.FindAllStringSubmatch(text, -1) {
			if len(m) != 2 {
				continue
			}
			n, err := strconv.ParseInt(m[1], 10, 64)
			if err != nil || n <= 0 || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
			if len(out) >= limit {
				return
			}
		}
	}
	scan(draft)
	for i := len(steps) - 1; i >= 0 && len(out) < limit; i-- {
		s := steps[i]
		switch s.Type {
		case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeAssistantMessage:
			scan(s.Text)
		case protocol.SessionEventTypeToolCall:
			tool := ""
			if s.Tool != nil {
				tool = strings.ToLower(*s.Tool)
			}
			if strings.Contains(tool, "issue") {
				if s.Input != nil {
					scan(*s.Input)
				}
				if s.Output != nil {
					scan(*s.Output)
				}
			}
		}
	}
	return out
}

// ChatTodoItem represents one step in the live FloatingTaskHud checklist.
type ChatTodoItem struct {
	Title  string `json:"title"`
	Status string `json:"status"` // "pending" | "in_progress" | "done" | "failed" | "skipped"
}

// ChatTodoChecklist holds the latest extracted checklist from `update_steps` / `TodoWrite` tool calls.
type ChatTodoChecklist struct {
	Seq             int64
	Steps           []ChatTodoItem
	DoneCount       int
	InProgressCount int
	FailedCount     int
	TotalCount      int
	ActiveStep      *ChatTodoItem
}

type toolInputPayload struct {
	Command     string         `json:"command"`
	CommandLine string         `json:"CommandLine"`
	Path        string         `json:"path"`
	FilePath    string         `json:"file_path"`
	TargetFile  string         `json:"TargetFile"`
	Pattern     string         `json:"pattern"`
	Query       string         `json:"query"`
	OldString   string         `json:"old_string"`
	NewString   string         `json:"new_string"`
	Target      string         `json:"Target"`
	Replacement string         `json:"Replacement"`
	Description string         `json:"description"`
	Agent       string         `json:"agent"`
	Subagent    string         `json:"subagent"`
	Prompt      string         `json:"prompt"`
	Steps       []ChatTodoItem `json:"steps"`
	Todos       []ChatTodoItem `json:"todos"`
}

// ExtractChatTodos extracts the latest task checklist from `update_steps` or `TodoWrite` tool calls.
func ExtractChatTodos(steps []protocol.SessionEvent) *ChatTodoChecklist {
	var latest *ChatTodoChecklist
	var lastUserSeq int64 = -1
	for _, ev := range steps {
		if ev.Type == protocol.SessionEventTypeUserMessage && ev.Seq > lastUserSeq {
			lastUserSeq = ev.Seq
		}
		if ev.Type != protocol.SessionEventTypeToolCall || ev.Tool == nil || ev.Input == nil {
			continue
		}
		tool := strings.ToLower(*ev.Tool)
		if !strings.Contains(tool, "update_steps") && !strings.Contains(tool, "todo") {
			continue
		}
		var payload toolInputPayload
		if json.Unmarshal([]byte(*ev.Input), &payload) != nil {
			continue
		}
		raw := payload.Steps
		if len(raw) == 0 {
			raw = payload.Todos
		}
		if len(raw) == 0 {
			continue
		}
		chk := &ChatTodoChecklist{
			Seq:        ev.Seq,
			Steps:      append([]ChatTodoItem(nil), raw...),
			TotalCount: len(raw),
		}
		for i := range chk.Steps {
			switch chk.Steps[i].Status {
			case "done", "completed":
				chk.DoneCount++
			case "in_progress":
				chk.InProgressCount++
				if chk.ActiveStep == nil {
					cp := chk.Steps[i]
					chk.ActiveStep = &cp
				}
			case "failed":
				chk.FailedCount++
			}
		}
		latest = chk
	}
	if latest != nil && lastUserSeq > latest.Seq {
		return nil
	}
	return latest
}

// HudSubagentItem is a compact subagent status row in FloatingTaskHud.
type HudSubagentItem struct {
	Seq            int64
	Title          string
	Agent          string
	ConversationID string
	StepCount      int
	Status         string // "running" | "done" | "failed"
	StartedAt      int64
}

// ExtractHudSubagents projects subagent tool calls from session events (newest first).
func ExtractHudSubagents(steps []protocol.SessionEvent, working bool) []HudSubagentItem {
	childCount := make(map[int64]int)
	for _, ev := range steps {
		if ev.Under != nil {
			childCount[*ev.Under]++
		}
	}
	var out []HudSubagentItem
	for _, ev := range slices.Backward(steps) {
		if ev.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		pv := BuildToolPreview(ev)
		if pv.Kind != ToolPreviewSubagent {
			continue
		}
		status := "done"
		if ev.Ok != nil && !*ev.Ok {
			status = "failed"
		} else if ev.Ok == nil && working {
			status = "running"
		}
		title := pv.Title
		if title == "" {
			title = "Subagent"
		}
		convID := ""
		if ev.ThreadId != nil {
			convID = *ev.ThreadId
		}
		out = append(out, HudSubagentItem{
			Seq:            ev.Seq,
			Title:          title,
			Agent:          pv.Subtitle,
			ConversationID: convID,
			StepCount:      childCount[ev.Seq],
			Status:         status,
			StartedAt:      ev.Time,
		})
	}
	return out
}

// HudEditedFileItem summarizes deduplicated file edits across the session.
type HudEditedFileItem struct {
	Path    string
	Added   int
	Removed int
}

// ExtractHudEditedFiles deduplicates and accumulates edited file stats across session tool calls.
func ExtractHudEditedFiles(steps []protocol.SessionEvent) []HudEditedFileItem {
	order := make([]string, 0)
	byPath := make(map[string]HudEditedFileItem)
	for _, ev := range steps {
		if ev.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		pv := BuildToolPreview(ev)
		if pv.Kind != ToolPreviewEdit || pv.FilePath == "" {
			continue
		}
		prev, ok := byPath[pv.FilePath]
		if !ok {
			order = append(order, pv.FilePath)
			byPath[pv.FilePath] = HudEditedFileItem{Path: pv.FilePath, Added: pv.Added, Removed: pv.Removed}
		} else {
			prev.Added += pv.Added
			prev.Removed += pv.Removed
			byPath[pv.FilePath] = prev
		}
	}
	out := make([]HudEditedFileItem, 0, len(order))
	for _, p := range order {
		out = append(out, byPath[p])
	}
	return out
}

// HudIssueItem represents a bound or mentioned issue in FloatingTaskHud.
type HudIssueItem struct {
	ID            string
	Number        int64
	Title         string
	Status        protocol.IssueStatus
	IsBound       bool
	OpenQuestions int
	OpenFindings  int
	HasPR         bool
}

// ResolveHudIssues orders bound session issues before mentioned issue numbers.
func ResolveHudIssues(issues []protocol.Issue, sessionID string, mentionedNumbers []int64, limit int) []HudIssueItem {
	if limit <= 0 {
		limit = 4
	}
	byNumber := make(map[int64]protocol.Issue, len(issues))
	var bound []protocol.Issue
	for _, iss := range issues {
		byNumber[iss.Number] = iss
		if sessionID != "" && slices.Contains(iss.Sessions, sessionID) {
			bound = append(bound, iss)
		}
	}
	seen := make(map[string]bool)
	out := make([]HudIssueItem, 0, limit)
	push := func(iss protocol.Issue, isBound bool) {
		if seen[iss.Id] || len(out) >= limit {
			return
		}
		seen[iss.Id] = true
		openFindings := 0
		for _, f := range iss.Findings {
			if !f.Resolved {
				openFindings++
			}
		}
		out = append(out, HudIssueItem{
			ID:            iss.Id,
			Number:        iss.Number,
			Title:         iss.Title,
			Status:        iss.Status,
			IsBound:       isBound,
			OpenQuestions: len(iss.Questions),
			OpenFindings:  openFindings,
			HasPR:         iss.PullRequest != nil,
		})
	}
	for _, iss := range bound {
		push(iss, true)
	}
	for _, n := range mentionedNumbers {
		if iss, ok := byNumber[n]; ok {
			push(iss, false)
		}
	}
	return out
}

// TaskHudSummary holds glanceable aggregate counters for FloatingTaskHud.
type TaskHudSummary struct {
	HasContent          bool
	HasActiveWork       bool
	PendingCount        int
	RunningSubagents    int
	TotalSubagents      int
	WorkingSwarmMembers int
	TotalSwarmMembers   int
	TodoDone            int
	TodoTotal           int
	TodoPct             int
	TodoActive          bool
	TodoFailed          bool
}

// SummarizeTaskHud mirrors apps/mac/ui/workspace/chat/taskHudModel.ts summarizeTaskHud.
func SummarizeTaskHud(
	todos *ChatTodoChecklist,
	subagents []HudSubagentItem,
	swarm *protocol.SessionSwarmState,
	issues []HudIssueItem,
	editedFiles []HudEditedFileItem,
	pendingCount int,
	working bool,
) TaskHudSummary {
	var todoDone, todoTotal, todoPct int
	var todoActive, todoFailed bool
	if todos != nil {
		todoDone = todos.DoneCount
		todoTotal = todos.TotalCount
		if todoTotal > 0 {
			todoPct = min(100, int(math.Round(float64(todoDone)/float64(todoTotal)*100)))
		}
		todoActive = todos.InProgressCount > 0 || (working && todoDone < todoTotal)
		todoFailed = todos.FailedCount > 0
	}
	runningSub := 0
	for _, sub := range subagents {
		if sub.Status == "running" {
			runningSub++
		}
	}
	workingSwarm, totalSwarm := 0, 0
	if swarm != nil {
		totalSwarm = len(swarm.Members)
		for _, m := range swarm.Members {
			if m.State == protocol.SessionSwarmMemberStateWorking {
				workingSwarm++
			}
		}
	}
	hasContent := todoTotal > 0 || len(subagents) > 0 || totalSwarm > 0 || len(issues) > 0 || len(editedFiles) > 0 || pendingCount > 0
	hasActive := todoActive || runningSub > 0 || workingSwarm > 0 || pendingCount > 0
	return TaskHudSummary{
		HasContent:          hasContent,
		HasActiveWork:       hasActive,
		PendingCount:        pendingCount,
		RunningSubagents:    runningSub,
		TotalSubagents:      len(subagents),
		WorkingSwarmMembers: workingSwarm,
		TotalSwarmMembers:   totalSwarm,
		TodoDone:            todoDone,
		TodoTotal:           todoTotal,
		TodoPct:             todoPct,
		TodoActive:          todoActive,
		TodoFailed:          todoFailed,
	}
}

// ChatTelemetrySummary aggregates context usage, token breakdown, and cost for TelemetryPopover.
type ChatTelemetrySummary struct {
	Turns          int
	ContextUsed    int64
	ContextWindow  int64
	ContextPct     int
	CachedRead     int64
	UncachedInput  int64
	Output         int64
	Reasoning      int64
	TotalCostMicro int64
	LastCostMicro  int64
}

// ComputeChatTelemetry aggregates llm/usage token telemetry from session events.
func ComputeChatTelemetry(steps []protocol.SessionEvent, defaultWindow int64) ChatTelemetrySummary {
	if defaultWindow <= 0 {
		defaultWindow = 200_000
	}
	out := ChatTelemetrySummary{ContextWindow: defaultWindow}
	for _, ev := range steps {
		if ev.Type != protocol.SessionEventTypeLlmUsage || ev.Tokens == nil {
			continue
		}
		tok := ev.Tokens
		out.Turns++
		out.CachedRead += tok.CacheRead
		out.UncachedInput += tok.Input
		out.Output += tok.Output
		if tok.Reasoning != nil {
			out.Reasoning += *tok.Reasoning
		}
		if tok.ContextUsed != nil && *tok.ContextUsed > 0 {
			out.ContextUsed = *tok.ContextUsed
		} else {
			out.ContextUsed = tok.Input + tok.CacheRead + tok.Output
		}
		if tok.ContextWindow != nil && *tok.ContextWindow > 0 {
			out.ContextWindow = *tok.ContextWindow
		}
		if tok.CostMicros != nil {
			out.TotalCostMicro += *tok.CostMicros
			out.LastCostMicro = *tok.CostMicros
		}
	}
	if out.ContextWindow > 0 && out.ContextUsed > 0 {
		out.ContextPct = min(100, max(0, int(math.Round(float64(out.ContextUsed)/float64(out.ContextWindow)*100))))
	}
	return out
}

// FormatChatTokens formats token counts compactly (e.g. `12.4k`, `1.2M`).
func FormatChatTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// FormatChatUSD formats microdollars (1e-6 USD) into `$0.0123`.
func FormatChatUSD(micros int64) string {
	usd := float64(micros) / 1_000_000.0
	if usd < 0.01 {
		return fmt.Sprintf("$%.4f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

// FormatChatDuration formats milliseconds into a compact human duration.
func FormatChatDuration(ms int64) string {
	if ms <= 0 {
		return ""
	}
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	secs := float64(ms) / 1000.0
	if secs < 60 {
		return fmt.Sprintf("%.1fs", secs)
	}
	mins := int(secs) / 60
	rem := int(secs) % 60
	return fmt.Sprintf("%dm%02ds", mins, rem)
}

// BoardToken is a parsed inline token inside a SwarmPanel board message.
type BoardToken struct {
	Kind  string // "text" | "mention" | "seq" | "tag"
	Value string
}

// ParseBoardTokens tokenizes `@mentions`, `#seq`, and `[done]`/`[stall]` status pills in swarm messages.
func ParseBoardTokens(text string) []BoardToken {
	idxs := reBoardToken.FindAllStringIndex(text, -1)
	if len(idxs) == 0 {
		if text == "" {
			return nil
		}
		return []BoardToken{{Kind: "text", Value: text}}
	}
	var out []BoardToken
	pos := 0
	for _, span := range idxs {
		if span[0] > pos {
			seg := strings.TrimSpace(text[pos:span[0]])
			if seg != "" {
				out = append(out, BoardToken{Kind: "text", Value: seg})
			}
		}
		tok := text[span[0]:span[1]]
		kind := "tag"
		switch {
		case strings.HasPrefix(tok, "@"):
			kind = "mention"
		case strings.HasPrefix(tok, "#"):
			kind = "seq"
		}
		out = append(out, BoardToken{Kind: kind, Value: tok})
		pos = span[1]
	}
	if pos < len(text) {
		seg := strings.TrimSpace(text[pos:])
		if seg != "" {
			out = append(out, BoardToken{Kind: "text", Value: seg})
		}
	}
	return out
}

// ToolPreviewKind classifies tool call cards in ActivityWidgets & ToolPreviews.
type ToolPreviewKind string

const (
	ToolPreviewBash     ToolPreviewKind = "bash"
	ToolPreviewRead     ToolPreviewKind = "read"
	ToolPreviewEdit     ToolPreviewKind = "edit"
	ToolPreviewSearch   ToolPreviewKind = "search"
	ToolPreviewWeb      ToolPreviewKind = "web"
	ToolPreviewMCP      ToolPreviewKind = "mcp"
	ToolPreviewSubagent ToolPreviewKind = "subagent"
	ToolPreviewOther    ToolPreviewKind = "other"
)

// ToolPreviewData is the structured card model for a SessionEventToolCall.
type ToolPreviewData struct {
	Kind     ToolPreviewKind
	ToolName string
	Title    string
	Subtitle string
	Command  string
	FilePath string
	OldText  string
	NewText  string
	Added    int
	Removed  int
	Output   string
	Failed   bool
}

// BuildToolPreview classifies a `tool/call` SessionEvent into a rich ActivityWidget/ToolPreview card.
func BuildToolPreview(ev protocol.SessionEvent) ToolPreviewData {
	toolName := "tool"
	if ev.Tool != nil && *ev.Tool != "" {
		toolName = *ev.Tool
	}
	low := strings.ToLower(toolName)
	var payload toolInputPayload
	if ev.Input != nil && *ev.Input != "" {
		_ = json.Unmarshal([]byte(*ev.Input), &payload)
	}
	outText := ""
	if ev.Output != nil {
		outText = *ev.Output
	}
	failed := ev.Ok != nil && !*ev.Ok
	pv := ToolPreviewData{
		Kind:     ToolPreviewOther,
		ToolName: toolName,
		Title:    toolName,
		Output:   outText,
		Failed:   failed,
	}
	if ev.ActionText != nil && *ev.ActionText != "" {
		pv.Title = *ev.ActionText
	}
	fp := firstNonEmpty(payload.FilePath, payload.Path, payload.TargetFile)
	cmd := firstNonEmpty(payload.Command, payload.CommandLine)
	oldStr := firstNonEmpty(payload.OldString, payload.Target)
	newStr := firstNonEmpty(payload.NewString, payload.Replacement)

	switch {
	case ev.ThreadId != nil || strings.Contains(low, "subagent") || low == "task" || low == "agent":
		pv.Kind = ToolPreviewSubagent
		if payload.Description != "" {
			pv.Title = payload.Description
		}
		pv.Subtitle = firstNonEmpty(payload.Agent, payload.Subagent)
	case (ev.Action != nil && *ev.Action == protocol.ToolActionRunCommand) || low == "bash" || strings.Contains(low, "run_command") || strings.Contains(low, "shell"):
		pv.Kind = ToolPreviewBash
		pv.Command = firstNonEmpty(cmd, ev.Text)
		pv.Title = projectsTruncateRunes(pv.Command, 64)
	case (ev.Action != nil && *ev.Action == protocol.ToolActionEditFile) || low == "edit" || strings.Contains(low, "edit_file") || strings.Contains(low, "write_file"):
		pv.Kind = ToolPreviewEdit
		pv.FilePath = fp
		if fp != "" {
			pv.Title = fp
		}
		pv.OldText = oldStr
		pv.NewText = newStr
		pv.Added = countNonEmptyLines(newStr)
		pv.Removed = countNonEmptyLines(oldStr)
	case (ev.Action != nil && *ev.Action == protocol.ToolActionReadFile) || low == "read" || strings.Contains(low, "read_file"):
		pv.Kind = ToolPreviewRead
		pv.FilePath = fp
		if fp != "" {
			pv.Title = fp
		}
	case (ev.Action != nil && *ev.Action == protocol.ToolActionWeb) || strings.Contains(low, "web") || strings.Contains(low, "fetch"):
		pv.Kind = ToolPreviewWeb
		pv.Subtitle = firstNonEmpty(payload.Query, ev.Text)
	case (ev.Action != nil && *ev.Action == protocol.ToolActionSearch) || low == "grep" || low == "glob" || strings.Contains(low, "search") || strings.Contains(low, "find"):
		pv.Kind = ToolPreviewSearch
		pv.Subtitle = firstNonEmpty(payload.Pattern, payload.Query, ev.Text)
		if pv.Subtitle != "" {
			pv.Title = pv.Subtitle
		}
	case (ev.Action != nil && *ev.Action == protocol.ToolActionMcp) || strings.HasPrefix(low, "mcp_") || strings.Contains(low, "mcp"):
		pv.Kind = ToolPreviewMCP
		if ev.Connection != nil && ev.Connection.Server != "" {
			pv.Subtitle = ev.Connection.Server
		}
	}
	return pv
}

// ShouldRenderPreviewFailureOutput mirrors chatHelpers.ts shouldRenderPreviewFailureOutput:
// failed rich preview cards must surface raw error output rather than swallowing it.
func ShouldRenderPreviewFailureOutput(failed, hasRichPreview bool, rawOutput string) bool {
	return failed && hasRichPreview && strings.TrimSpace(rawOutput) != ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func countNonEmptyLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// ChatActivityGroup folds consecutive thinking + tool/call steps into a collapsible ActivityGroup
// matching apps/mac/ui/workspace/chat/ActivityWidgets.tsx.
type ChatActivityGroup struct {
	Key           string
	Steps         []protocol.SessionEvent
	ThinkingCount int
	ReadCount     int
	SearchCount   int
	EditCount     int
	CommandCount  int
	OtherCount    int
	DurationMs    int64
}

// SummaryLabel returns the concise Chinese/English folded header like `思考 1 · 读 2 · 改 1 · 命令 1`.
func (g ChatActivityGroup) SummaryLabel(zh bool) string {
	var parts []string
	add := func(n int, zhLabel, enLabel string) {
		if n > 0 {
			if zh {
				parts = append(parts, fmt.Sprintf("%s %d", zhLabel, n))
			} else {
				parts = append(parts, fmt.Sprintf("%d %s", n, enLabel))
			}
		}
	}
	add(g.ThinkingCount, "思考", "thought")
	add(g.ReadCount, "读", "read")
	add(g.SearchCount, "搜", "search")
	add(g.EditCount, "改", "edit")
	add(g.CommandCount, "命令", "cmd")
	add(g.OtherCount, "步骤", "step")
	if len(parts) == 0 {
		if zh {
			return fmt.Sprintf("%d 步活动", len(g.Steps))
		}
		return fmt.Sprintf("%d steps", len(g.Steps))
	}
	return strings.Join(parts, " · ")
}

// ToolOperationVerb returns the short Chinese/English verb for ToolCallCard (`读`/`改`/`写`/`搜`/`网`),
// matching ActivityWidgets.tsx toolOperationVerb (empty for bash commands which show `$ cmd`).
func ToolOperationVerb(ev protocol.SessionEvent, pv ToolPreviewData, zh bool) string {
	switch pv.Kind {
	case ToolPreviewBash:
		return ""
	case ToolPreviewRead:
		if zh {
			return "读"
		}
		return "Read"
	case ToolPreviewEdit:
		if pv.OldText == "" && pv.NewText != "" {
			if zh {
				return "写"
			}
			return "Write"
		}
		if zh {
			return "改"
		}
		return "Edit"
	case ToolPreviewSearch:
		if zh {
			return "搜"
		}
		return "Search"
	case ToolPreviewWeb:
		if zh {
			return "网"
		}
		return "Web"
	case ToolPreviewMCP:
		if pv.Subtitle != "" {
			return pv.Subtitle + " · " + pv.ToolName
		}
		return pv.ToolName
	case ToolPreviewSubagent:
		if zh {
			return "子代理"
		}
		return "Subagent"
	default:
		if ev.ActionText != nil && *ev.ActionText != "" {
			return *ev.ActionText
		}
		return pv.ToolName
	}
}

// GroupChatFeedEntries folds consecutive assistant/thinking + tool/call runs (>=2 steps)
// into ActivityGroup entries while keeping single steps standalone, matching ChatFeed.tsx.
type ChatFeedEntry struct {
	Group *ChatActivityGroup
	Step  *protocol.SessionEvent
}

// BuildChatFeedEntries projects raw SessionEvents into grouped ChatFeedEntries.
func BuildChatFeedEntries(events []protocol.SessionEvent) []ChatFeedEntry {
	var out []ChatFeedEntry
	var run []protocol.SessionEvent

	flush := func() {
		if len(run) == 0 {
			return
		}
		if len(run) == 1 {
			cp := run[0]
			out = append(out, ChatFeedEntry{Step: &cp})
			run = nil
			return
		}
		g := &ChatActivityGroup{
			Key:   fmt.Sprintf("act:%d", run[0].Seq),
			Steps: append([]protocol.SessionEvent(nil), run...),
		}
		for _, ev := range run {
			if ev.Type == protocol.SessionEventTypeAssistantThinking {
				g.ThinkingCount++
				continue
			}
			pv := BuildToolPreview(ev)
			switch pv.Kind {
			case ToolPreviewRead:
				g.ReadCount++
			case ToolPreviewSearch:
				g.SearchCount++
			case ToolPreviewEdit:
				g.EditCount++
			case ToolPreviewBash:
				g.CommandCount++
			default:
				g.OtherCount++
			}
		}
		if len(run) >= 2 && run[len(run)-1].Time >= run[0].Time {
			g.DurationMs = run[len(run)-1].Time - run[0].Time
		}
		out = append(out, ChatFeedEntry{Group: g})
		run = nil
	}

	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeAssistantThinking || ev.Type == protocol.SessionEventTypeToolCall {
			run = append(run, ev)
			continue
		}
		flush()
		cp := ev
		out = append(out, ChatFeedEntry{Step: &cp})
	}
	flush()
	return out
}

// IsAntigravityRuntime returns true for any Antigravity runtime alias ("antigravity", "agy", "acp:antigravity").
func IsAntigravityRuntime(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "antigravity", "agy", "acp:antigravity":
		return true
	default:
		return false
	}
}

// RuntimeDisplayName returns the human-friendly label for a runtime ID.
func RuntimeDisplayName(runtimes []protocol.RuntimeInfo, id string) string {
	for _, rt := range runtimes {
		if strings.EqualFold(rt.Id, id) || (IsAntigravityRuntime(rt.Id) && IsAntigravityRuntime(id)) {
			if strings.TrimSpace(rt.Preset.Label) != "" {
				return rt.Preset.Label
			}
			return rt.Id
		}
	}
	if IsAntigravityRuntime(id) {
		return "Antigravity"
	}
	if strings.EqualFold(id, "claude") {
		return "Claude"
	}
	if id == "" {
		return "Antigravity"
	}
	return id
}

func defaultModelForRuntimeInfo(rt protocol.RuntimeInfo) string {
	if strings.TrimSpace(rt.Settings.DefaultModel) != "" {
		return strings.TrimSpace(rt.Settings.DefaultModel)
	}
	if rt.Models != nil && len(*rt.Models) > 0 {
		for _, m := range *rt.Models {
			if m.IsDefault && m.Id != "" {
				return m.Id
			}
		}
		if (*rt.Models)[0].Id != "" {
			return (*rt.Models)[0].Id
		}
	}
	return ""
}

// PickPreferredRuntime selects the active runtime for /projects ChatPane:
// 1. Honors explicit user selection when userPicked is true.
// 2. Prioritizes an installed & enabled Antigravity (`antigravity` / `agy`) runtime first.
// 3. Otherwise selects the first installed & enabled runtime.
// 4. Falls back cleanly to current or "claude".
func PickPreferredRuntime(runtimes []protocol.RuntimeInfo, current string, userPicked bool) (runtimeID, defaultModel string) {
	if userPicked && strings.TrimSpace(current) != "" {
		for _, rt := range runtimes {
			if strings.EqualFold(rt.Id, current) || (IsAntigravityRuntime(rt.Id) && IsAntigravityRuntime(current)) {
				return rt.Id, defaultModelForRuntimeInfo(rt)
			}
		}
		return current, ""
	}
	// Pass 1: available + enabled Antigravity (agy) first.
	for _, rt := range runtimes {
		if IsAntigravityRuntime(rt.Id) && rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Settings.Enabled {
			return rt.Id, defaultModelForRuntimeInfo(rt)
		}
	}
	// Pass 2: first available + enabled runtime.
	for _, rt := range runtimes {
		if rt.Id != "" && rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Settings.Enabled {
			return rt.Id, defaultModelForRuntimeInfo(rt)
		}
	}
	// Pass 3: first non-empty runtime if none marked available (e.g. offline test stubs).
	for _, rt := range runtimes {
		if IsAntigravityRuntime(rt.Id) {
			return rt.Id, defaultModelForRuntimeInfo(rt)
		}
	}
	if strings.TrimSpace(current) != "" {
		return current, ""
	}
	if len(runtimes) > 0 && runtimes[0].Id != "" {
		return runtimes[0].Id, defaultModelForRuntimeInfo(runtimes[0])
	}
	return "claude", ""
}

// RuntimesHaveLiveModels reports whether at least one available runtime has probed models.
func RuntimesHaveLiveModels(runtimes []protocol.RuntimeInfo) bool {
	for _, rt := range runtimes {
		if rt.Models != nil && len(*rt.Models) > 0 {
			return true
		}
	}
	return false
}

// RuntimeHasModel reports whether modelID exists in the probed model list for runtimeID.
func RuntimeHasModel(runtimes []protocol.RuntimeInfo, runtimeID, modelID string) bool {
	if strings.TrimSpace(modelID) == "" {
		return false
	}
	for _, rt := range runtimes {
		if strings.EqualFold(rt.Id, runtimeID) || (IsAntigravityRuntime(rt.Id) && IsAntigravityRuntime(runtimeID)) {
			if rt.Models == nil {
				return false
			}
			for _, m := range *rt.Models {
				if m.Id == modelID {
					return true
				}
			}
			return false
		}
	}
	return false
}
