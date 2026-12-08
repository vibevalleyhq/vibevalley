package views

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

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

// ApplyMention replaces the trailing `@query` token with `@path ` safely (without `$` backreference corruption).
func ApplyMention(draft, target string) string {
	loc := reMentionEnd.FindStringSubmatchIndex(draft)
	if len(loc) < 4 {
		return draft
	}
	prefix := draft[:loc[0]]
	lead := draft[loc[2]:loc[3]]
	return prefix + lead + "@" + target + " "
}

// FlattenTreeFiles flattens a widgets.TreeItemNode hierarchy into leaf MentionFileItems.
func FlattenTreeFiles(nodes []widgets.TreeItemNode) []MentionFileItem {
	var out []MentionFileItem
	var walk func(items []widgets.TreeItemNode)
	walk = func(items []widgets.TreeItemNode) {
		for _, item := range items {
			if len(item.Children) > 0 {
				walk(item.Children)
			} else if item.ID != "" && item.Icon != "folder" {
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

// ApplyHashReference replaces trailing `#query` with `token ` safely (without `$` backreference corruption).
func ApplyHashReference(draft, token string) string {
	loc := reHashEnd.FindStringSubmatchIndex(draft)
	if len(loc) < 4 {
		return draft
	}
	prefix := draft[:loc[0]]
	lead := draft[loc[2]:loc[3]]
	return prefix + lead + token + " "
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

// RemoveDraftPart removes one inline token from draft cleanly without destroying multiline indentation.
func RemoveDraftPart(draft, token string) string {
	re := regexp.MustCompile(`(^|[ \t\n])` + regexp.QuoteMeta(token) + `(?:\s|$)`)
	replaced := re.ReplaceAllStringFunc(draft, func(match string) string {
		if strings.HasPrefix(match, "\n") {
			if strings.HasSuffix(match, "\n") {
				return "\n"
			}
			return "\n"
		}
		lead := strings.HasPrefix(match, " ") || strings.HasPrefix(match, "\t")
		trail := strings.HasSuffix(match, " ") || strings.HasSuffix(match, "\t")
		if lead && trail {
			return " "
		}
		return ""
	})
	if !strings.Contains(replaced, "\n") {
		for strings.Contains(replaced, "  ") {
			replaced = strings.ReplaceAll(replaced, "  ", " ")
		}
		return strings.TrimLeft(replaced, " \t")
	}
	return replaced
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

// CollectResolvedRequestIDs reconciles locally-resolved request IDs with persisted
// permission/resolved and interaction/resolved events in the session history so
// already-answered prompts never reappear after reloading or switching sessions.
func CollectResolvedRequestIDs(events []protocol.SessionEvent, local map[string]bool) map[string]bool {
	out := make(map[string]bool, len(local)+4)
	for id, ok := range local {
		if ok && id != "" {
			out[id] = true
		}
	}
	for _, ev := range events {
		switch ev.Type {
		case protocol.SessionEventTypePermissionResolved:
			if ev.Permission != nil && ev.Permission.RequestId != "" {
				out[ev.Permission.RequestId] = true
			}
			if ev.Input != nil && strings.TrimSpace(*ev.Input) != "" {
				out[strings.TrimSpace(*ev.Input)] = true
			}
		case protocol.SessionEventTypeInteractionResolved:
			if ev.InteractionResolution != nil && ev.InteractionResolution.RequestId != "" {
				out[ev.InteractionResolution.RequestId] = true
			}
			if strings.TrimSpace(ev.Text) != "" {
				out[strings.TrimSpace(ev.Text)] = true
			}
		}
	}
	return out
}

// PendingChatPrompt is one unresolved plan, permission, or ask-user interaction card
// queued in the Composer-seated Prompt Dock (FIFO order).
type PendingChatPrompt struct {
	RequestID    string
	Permission   *protocol.SessionPermissionRequest
	Interaction  *protocol.SessionInteractionRequest
	FallbackText string
}

// IsPlan reports whether this pending prompt is an ExitPlanMode / plan-review proposal.
func (p PendingChatPrompt) IsPlan() bool {
	return p.Permission != nil && p.Permission.Plan != nil && strings.TrimSpace(*p.Permission.Plan) != ""
}

// CollectPendingPrompts partitions unresolved plan, permission, and interaction events
// in FIFO order, and also returns non-plan pending permissions eligible for batch actions.
func CollectPendingPrompts(events []protocol.SessionEvent, resolved map[string]bool) (prompts []PendingChatPrompt, nonPlanPerms []protocol.SessionPermissionRequest) {
	seen := make(map[string]bool)
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypePermissionRequest && ev.Permission != nil {
			req := *ev.Permission
			if req.RequestId == "" || resolved[req.RequestId] || seen[req.RequestId] {
				continue
			}
			seen[req.RequestId] = true
			prompts = append(prompts, PendingChatPrompt{
				RequestID:    req.RequestId,
				Permission:   &req,
				FallbackText: ev.Text,
			})
			if req.Plan == nil || strings.TrimSpace(*req.Plan) == "" {
				nonPlanPerms = append(nonPlanPerms, req)
			}
		} else if ev.Type == protocol.SessionEventTypeInteractionRequest && ev.Interaction != nil {
			req := *ev.Interaction
			if req.RequestId == "" || resolved[req.RequestId] || seen[req.RequestId] {
				continue
			}
			seen[req.RequestId] = true
			prompts = append(prompts, PendingChatPrompt{
				RequestID:   req.RequestId,
				Interaction: &req,
			})
		}
	}
	return prompts, nonPlanPerms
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

// ComputeStepDurations computes elapsed milliseconds for each thinking/tool step using the next event timestamp in the same turn.
func ComputeStepDurations(steps []protocol.SessionEvent) map[int64]int64 {
	durations := make(map[int64]int64)
	for i, step := range steps {
		if step.Type != protocol.SessionEventTypeAssistantThinking && step.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		if step.Time <= 0 {
			continue
		}
		for j := i + 1; j < len(steps); j++ {
			next := steps[j]
			if next.Type == protocol.SessionEventTypeUserMessage {
				break
			}
			if next.Time >= step.Time {
				durations[step.Seq] = next.Time - step.Time
				break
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

type toolEditPair struct {
	Target             string `json:"Target"`
	Replacement        string `json:"Replacement"`
	TargetContent      string `json:"TargetContent"`
	ReplacementContent string `json:"ReplacementContent"`
	OldString          string `json:"old_string"`
	NewString          string `json:"new_string"`
}

type toolInputPayload struct {
	Command            string         `json:"command"`
	CommandLine        string         `json:"CommandLine"`
	Cmd                string         `json:"cmd"`
	Cwd                string         `json:"cwd"`
	WorkDir            string         `json:"workdir"`
	WorkDirCap         string         `json:"WorkDir"`
	Path               string         `json:"path"`
	PathCap            string         `json:"Path"`
	FilePath           string         `json:"file_path"`
	TargetFile         string         `json:"TargetFile"`
	AbsolutePath       string         `json:"AbsolutePath"`
	AbsolutePathSnake  string         `json:"absolute_path"`
	Directory          string         `json:"directory"`
	DirectoryPath      string         `json:"DirectoryPath"`
	SearchPath         string         `json:"SearchPath"`
	SearchDirectory    string         `json:"SearchDirectory"`
	StartLine          int            `json:"StartLine"`
	StartLineSnake     int            `json:"start_line"`
	Offset             int            `json:"offset"`
	EndLine            int            `json:"EndLine"`
	EndLineSnake       int            `json:"end_line"`
	Limit              int            `json:"limit"`
	Pattern            string         `json:"pattern"`
	PatternCap         string         `json:"Pattern"`
	Query              string         `json:"query"`
	QueryCap           string         `json:"Query"`
	Glob               string         `json:"glob"`
	Include            string         `json:"include"`
	URL                string         `json:"url"`
	URLCap             string         `json:"Url"`
	Domain             string         `json:"domain"`
	OldString          string         `json:"old_string"`
	NewString          string         `json:"new_string"`
	Target             string         `json:"Target"`
	Replacement        string         `json:"Replacement"`
	TargetContent      string         `json:"TargetContent"`
	ReplacementContent string         `json:"ReplacementContent"`
	Content            string         `json:"content"`
	ContentCap         string         `json:"Content"`
	CodeContent        string         `json:"CodeContent"`
	Edits              []toolEditPair `json:"Edits"`
	EditsLower         []toolEditPair `json:"edits"`
	ReplacementChunks  []toolEditPair `json:"ReplacementChunks"`
	Description        string         `json:"description"`
	ToolSummary        string         `json:"toolSummary"`
	Agent              string         `json:"agent"`
	Subagent           string         `json:"subagent"`
	Role               string         `json:"Role"`
	RoleLower          string         `json:"role"`
	Model              string         `json:"Model"`
	ModelLower         string         `json:"model"`
	TypeName           string         `json:"TypeName"`
	Prompt             string         `json:"prompt"`
	PromptCap          string         `json:"Prompt"`
	Steps              []ChatTodoItem `json:"steps"`
	Todos              []ChatTodoItem `json:"todos"`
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
	CacheHitPct    int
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
	if totalIn := out.CachedRead + out.UncachedInput; totalIn > 0 && out.CachedRead > 0 {
		out.CacheHitPct = min(100, max(0, int(math.Round(float64(out.CachedRead)/float64(totalIn)*100))))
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

// FormatChatDuration formats milliseconds into a calm integer-second duration.
// Durations under 1 full second (<1000ms) return "" so fast steps do not clutter the feed.
func FormatChatDuration(ms int64) string {
	return FormatChatDurationLocale(ms, false)
}

// FormatChatDurationLocale formats milliseconds into localized integer-second duration text
// (`12 秒` / `1 分 5 秒` in Chinese, `12s` / `1m05s` in English). Under 1 full second returns "".
func FormatChatDurationLocale(ms int64, zh bool) string {
	if ms < 1000 {
		return ""
	}
	secs := int(ms / 1000)
	if secs < 60 {
		if zh {
			return fmt.Sprintf("%d 秒", secs)
		}
		return fmt.Sprintf("%ds", secs)
	}
	mins := secs / 60
	rem := secs % 60
	if zh {
		if rem == 0 {
			return fmt.Sprintf("%d 分", mins)
		}
		return fmt.Sprintf("%d 分 %d 秒", mins, rem)
	}
	if rem == 0 {
		return fmt.Sprintf("%dm", mins)
	}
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
	ToolPreviewTodo     ToolPreviewKind = "todo"
	ToolPreviewOther    ToolPreviewKind = "other"
)

// SearchMatchLine is one parsed match line inside a grouped search result.
type SearchMatchLine struct {
	Line int
	Text string
}

// SearchMatchGroup groups search matches by file path for scannable visualization.
type SearchMatchGroup struct {
	FilePath string
	Matches  []SearchMatchLine
}

// WebSourceItem represents a parsed web source card (DeepSeek-style search citation).
type WebSourceItem struct {
	Title   string
	URL     string
	Domain  string
	Snippet string
}

// ToolParamKV is one structured key/value parameter extracted from JSON tool input.
type ToolParamKV struct {
	Key    string
	Value  string
	IsPath bool
	IsURL  bool
	Long   bool
}

// ToolPreviewData is the structured card model for a SessionEventToolCall.
type ToolPreviewData struct {
	Kind             ToolPreviewKind
	ToolName         string
	Title            string
	Subtitle         string
	Description      string
	Command          string
	Cwd              string
	ExitCode         *int
	FilePath         string
	StartLine        int
	EndLine          int
	LineRange        string
	Language         string
	OldText          string
	NewText          string
	IsWrite          bool
	WriteContent     string
	DiffLines        []widgets.DiffLine
	Added            int
	Removed          int
	SearchDir        string
	SearchGlob       string
	SearchGroups     []SearchMatchGroup
	SearchMatchCount int
	WebURL           string
	WebDomain        string
	WebSources       []WebSourceItem
	TodoItems        []ChatTodoItem
	TodoDone         int
	TodoTotal        int
	TodoActiveTitle  string
	SubagentRole     string
	SubagentModel    string
	SubagentPrompt   string
	Params           []ToolParamKV
	Output           string
	OutputLines      int
	StreamingBytes   int
	Failed           bool
}

var (
	reExitCodeLine  = regexp.MustCompile(`(?i)(?:exit\s+code|exited\s+with\s+code)\s*[:=]?\s*(-?\d+)`)
	reMarkdownLink  = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
	reBareHTTPURL   = regexp.MustCompile(`https?://[^\s)\]>,"']+`)
	reGrepMatchRow  = regexp.MustCompile(`^([^:\s][^:]*?):(\d+):(.*)$`)
	reANSIEscape    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	reSystemRemind  = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>\s*`)
)

// StripANSI removes terminal ANSI color/cursor escape sequences for clean chat display.
func StripANSI(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	return reANSIEscape.ReplaceAllString(s, "")
}

// MiddleTruncatePath preserves the leading root segment and full filename when shortening long paths.
func MiddleTruncatePath(path string, maxRunes int) string {
	if maxRunes <= 6 || len([]rune(path)) <= maxRunes {
		return path
	}
	if !strings.Contains(path, "/") && !strings.Contains(path, "\\") {
		return projectsTruncateRunes(path, maxRunes)
	}
	r := []rune(path)
	base := filepath.Base(path)
	baseR := []rune(base)
	if len(baseR)+6 >= maxRunes {
		return "…" + string(r[len(r)-(maxRunes-1):])
	}
	headBudget := maxRunes - len(baseR) - 2
	return string(r[:headBudget]) + "…/" + base
}

// FormatByteSize formats a byte count compactly (`512 B`, `3.2 KB`, `1.4 MB`).
func FormatByteSize(n int) string {
	switch {
	case n <= 0:
		return ""
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// BuildToolCallChildren groups nested child tool calls (`ev.Under != nil`) by their parent Seq
// for DeepSeek Harness-style ToolCallTree presentation.
func BuildToolCallChildren(events []protocol.SessionEvent) map[int64][]protocol.SessionEvent {
	out := make(map[int64][]protocol.SessionEvent)
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Under != nil && *ev.Under > 0 {
			out[*ev.Under] = append(out[*ev.Under], ev)
		}
	}
	return out
}

type toolPreviewCacheKey struct {
	seq         int64
	rev         int64
	tool        string
	inLen       int
	outLen      int
	okState     int8
	textLen     int
	hasAct      bool
	fingerprint uint64
}

func hashToolPreviewPayload(toolName, rawInput, outText, text string, act *protocol.ToolAction, actText *string) uint64 {
	h := fnv.New64a()
	writePart := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	writePart(toolName)
	writePart(rawInput)
	writePart(outText)
	writePart(text)
	if act != nil {
		writePart(string(*act))
	}
	if actText != nil {
		writePart(*actText)
	}
	return h.Sum64()
}

var (
	toolPreviewCacheMu sync.Mutex
	toolPreviewCache   = make(map[toolPreviewCacheKey]ToolPreviewData)
)

// BuildToolPreview classifies a `tool/call` SessionEvent into a rich parameter-aware ActivityWidget/ToolPreview card.
func BuildToolPreview(ev protocol.SessionEvent) ToolPreviewData {
	toolName := "tool"
	if ev.Tool != nil && *ev.Tool != "" {
		toolName = *ev.Tool
	}
	rawInput := ""
	if ev.Input != nil && strings.TrimSpace(*ev.Input) != "" {
		rawInput = strings.TrimSpace(*ev.Input)
	}
	outText := ""
	if ev.Output != nil {
		outText = *ev.Output
	}
	var okState int8 = -1
	if ev.Ok != nil {
		if *ev.Ok {
			okState = 1
		} else {
			okState = 0
		}
	}
	cacheKey := toolPreviewCacheKey{
		seq:         ev.Seq,
		rev:         ev.Revision,
		tool:        toolName,
		inLen:       len(rawInput),
		outLen:      len(outText),
		okState:     okState,
		textLen:     len(ev.Text),
		hasAct:      ev.Action != nil,
		fingerprint: hashToolPreviewPayload(toolName, rawInput, outText, ev.Text, ev.Action, ev.ActionText),
	}
	if ev.Seq > 0 {
		toolPreviewCacheMu.Lock()
		if cached, ok := toolPreviewCache[cacheKey]; ok {
			toolPreviewCacheMu.Unlock()
			return cached
		}
		toolPreviewCacheMu.Unlock()
	}

	low := strings.ToLower(toolName)
	var payload toolInputPayload
	if rawInput != "" {
		_ = json.Unmarshal([]byte(rawInput), &payload)
	}
	outLines := 0
	if strings.TrimSpace(outText) != "" {
		outLines = strings.Count(strings.TrimRight(outText, "\n"), "\n") + 1
	}
	failed := ev.Ok != nil && !*ev.Ok
	pv := ToolPreviewData{
		Kind:        ToolPreviewOther,
		ToolName:    toolName,
		Title:       toolName,
		Description: firstNonEmpty(payload.ToolSummary, payload.Description),
		Output:      outText,
		OutputLines: outLines,
		Failed:      failed,
	}
	if ev.ActionText != nil && *ev.ActionText != "" {
		pv.Title = *ev.ActionText
	}
	fp := firstNonEmpty(payload.FilePath, payload.AbsolutePath, payload.AbsolutePathSnake, payload.Path, payload.PathCap, payload.TargetFile)
	cmd := firstNonEmpty(payload.Command, payload.CommandLine, payload.Cmd)
	cwd := firstNonEmpty(payload.Cwd, payload.WorkDir, payload.WorkDirCap)
	oldStr := firstNonEmpty(payload.OldString, payload.Target, payload.TargetContent)
	newStr := firstNonEmpty(payload.NewString, payload.Replacement, payload.ReplacementContent)
	writeContent := firstNonEmpty(payload.Content, payload.ContentCap, payload.CodeContent)
	edits := payload.Edits
	if len(edits) == 0 {
		edits = payload.EditsLower
	}
	if len(edits) == 0 {
		edits = payload.ReplacementChunks
	}
	rawTodos := payload.Steps
	if len(rawTodos) == 0 {
		rawTodos = payload.Todos
	}

	switch {
	case len(rawTodos) > 0 && (strings.Contains(low, "update_steps") || strings.Contains(low, "todo") || strings.Contains(low, "plan")):
		pv.Kind = ToolPreviewTodo
		pv.TodoItems = append([]ChatTodoItem(nil), rawTodos...)
		pv.TodoTotal = len(rawTodos)
		for _, it := range rawTodos {
			switch strings.ToLower(strings.TrimSpace(it.Status)) {
			case "done", "completed":
				pv.TodoDone++
			case "in_progress", "working", "running":
				if pv.TodoActiveTitle == "" {
					pv.TodoActiveTitle = it.Title
				}
			}
		}
		if pv.TodoActiveTitle != "" {
			pv.Title = fmt.Sprintf("%d/%d · %s", pv.TodoDone, pv.TodoTotal, pv.TodoActiveTitle)
		} else {
			pv.Title = fmt.Sprintf("%d/%d", pv.TodoDone, pv.TodoTotal)
		}

	case ev.ThreadId != nil || strings.Contains(low, "subagent") || low == "task" || low == "agent":
		pv.Kind = ToolPreviewSubagent
		pv.SubagentRole = firstNonEmpty(payload.Role, payload.RoleLower, payload.Agent, payload.Subagent, payload.TypeName)
		pv.SubagentModel = firstNonEmpty(payload.Model, payload.ModelLower)
		pv.SubagentPrompt = firstNonEmpty(payload.Prompt, payload.PromptCap)
		if payload.Description != "" {
			pv.Title = payload.Description
		} else if pv.SubagentRole != "" {
			pv.Title = pv.SubagentRole
		}
		pv.Subtitle = pv.SubagentRole

	case (ev.Action != nil && *ev.Action == protocol.ToolActionRunCommand) || low == "bash" || strings.Contains(low, "run_command") || strings.Contains(low, "shell") || low == "command_status":
		pv.Kind = ToolPreviewBash
		pv.Command = firstNonEmpty(cmd, ev.Text)
		pv.Cwd = cwd
		pv.ExitCode = parseExitCodeFromOutput(outText, failed)
		if pv.Description != "" {
			pv.Title = pv.Description
		} else {
			pv.Title = projectsTruncateRunes(pv.Command, 64)
		}

	case (ev.Action != nil && *ev.Action == protocol.ToolActionEditFile) || low == "edit" || strings.Contains(low, "edit_file") || strings.Contains(low, "write_file") || strings.Contains(low, "write_to_file") || strings.Contains(low, "create_file") || strings.Contains(low, "replace_file") || strings.Contains(low, "patch"):
		pv.Kind = ToolPreviewEdit
		pv.FilePath = fp
		pv.Language = inferCodeLangFromPath(fp)
		if fp != "" {
			pv.Title = fp
		}
		if ev.Ok == nil {
			pv.StreamingBytes = max(len(writeContent), max(len(newStr), len(rawInput)))
		}
		if len(edits) > 0 {
			var allLines []widgets.DiffLine
			for idx, ed := range edits {
				o := firstNonEmpty(ed.OldString, ed.Target, ed.TargetContent)
				n := firstNonEmpty(ed.NewString, ed.Replacement, ed.ReplacementContent)
				if idx > 0 {
					allLines = append(allLines, widgets.DiffLine{Kind: widgets.DiffHunkHeader, Text: fmt.Sprintf("── #%d ──", idx+1)})
				}
				hunk := widgets.ComputeLineDiff(o, n)
				for _, dl := range hunk {
					if dl.Kind == widgets.DiffAdded {
						pv.Added++
					} else if dl.Kind == widgets.DiffRemoved {
						pv.Removed++
					}
				}
				allLines = append(allLines, hunk...)
			}
			pv.DiffLines = allLines
			if len(edits) == 1 {
				pv.OldText = firstNonEmpty(edits[0].OldString, edits[0].Target, edits[0].TargetContent)
				pv.NewText = firstNonEmpty(edits[0].NewString, edits[0].Replacement, edits[0].ReplacementContent)
			}
		} else if oldStr != "" || newStr != "" {
			pv.OldText = oldStr
			pv.NewText = newStr
			pv.DiffLines = widgets.ComputeLineDiff(oldStr, newStr)
			for _, dl := range pv.DiffLines {
				if dl.Kind == widgets.DiffAdded {
					pv.Added++
				} else if dl.Kind == widgets.DiffRemoved {
					pv.Removed++
				}
			}
		} else if writeContent != "" || strings.Contains(low, "write") || strings.Contains(low, "create") {
			pv.IsWrite = true
			pv.WriteContent = writeContent
			pv.NewText = writeContent
			if writeContent != "" {
				pv.Added = strings.Count(strings.TrimRight(writeContent, "\n"), "\n") + 1
			}
		}

	case (ev.Action != nil && *ev.Action == protocol.ToolActionReadFile) || low == "read" || strings.Contains(low, "read_file") || strings.Contains(low, "view_file") || strings.Contains(low, "view_code"):
		pv.Kind = ToolPreviewRead
		pv.FilePath = fp
		pv.Language = inferCodeLangFromPath(fp)
		if fp != "" {
			pv.Title = fp
		}
		startLine := firstPositive(payload.StartLine, payload.StartLineSnake, payload.Offset)
		endLine := firstPositive(payload.EndLine, payload.EndLineSnake)
		if endLine == 0 && payload.Limit > 0 {
			base := startLine
			if base <= 0 {
				base = 1
			}
			endLine = base + payload.Limit - 1
		}
		pv.StartLine = startLine
		pv.EndLine = endLine
		switch {
		case startLine > 0 && endLine > startLine:
			pv.LineRange = fmt.Sprintf("L%d–%d", startLine, endLine)
		case startLine > 0:
			pv.LineRange = fmt.Sprintf("L%d", startLine)
		case endLine > 0:
			pv.LineRange = fmt.Sprintf("L1–%d", endLine)
		}

	case (ev.Action != nil && *ev.Action == protocol.ToolActionWeb) || strings.Contains(low, "web") || strings.Contains(low, "fetch"):
		pv.Kind = ToolPreviewWeb
		pv.WebURL = firstNonEmpty(payload.URL, payload.URLCap)
		pv.WebDomain = firstNonEmpty(payload.Domain, extractURLDomain(pv.WebURL))
		pv.Subtitle = firstNonEmpty(payload.Query, payload.QueryCap, pv.WebURL, ev.Text)
		if pv.Subtitle != "" {
			pv.Title = pv.Subtitle
		}
		pv.WebSources = parseWebSourcesFromOutput(outText, pv.WebURL)

	case (ev.Action != nil && *ev.Action == protocol.ToolActionSearch) || low == "grep" || low == "glob" || low == "rg" || low == "ripgrep" || low == "list_dir" || strings.Contains(low, "search") || strings.Contains(low, "find"):
		pv.Kind = ToolPreviewSearch
		pv.Subtitle = firstNonEmpty(payload.Pattern, payload.PatternCap, payload.Query, payload.QueryCap, ev.Text)
		pv.SearchDir = firstNonEmpty(payload.SearchPath, payload.SearchDirectory, payload.Directory, payload.DirectoryPath, payload.Path, payload.PathCap)
		pv.SearchGlob = firstNonEmpty(payload.Glob, payload.Include)
		if pv.Subtitle != "" {
			pv.Title = pv.Subtitle
		}
		pv.SearchGroups, pv.SearchMatchCount = parseSearchMatchGroups(outText, 12, 4)

	case (ev.Action != nil && *ev.Action == protocol.ToolActionMcp) || strings.HasPrefix(low, "mcp_") || strings.Contains(low, "mcp"):
		pv.Kind = ToolPreviewMCP
		if ev.Connection != nil && ev.Connection.Server != "" {
			pv.Subtitle = ev.Connection.Server
		}
		pv.Params = parseStructuredToolParams(rawInput)
		if pv.Title == toolName && len(pv.Params) > 0 && !pv.Params[0].Long {
			pv.Title = fmt.Sprintf("%s=%s", pv.Params[0].Key, projectsTruncateRunes(pv.Params[0].Value, 40))
		}

	default:
		pv.Params = parseStructuredToolParams(rawInput)
		if pv.Title == toolName && len(pv.Params) > 0 && !pv.Params[0].Long {
			pv.Title = fmt.Sprintf("%s: %s", pv.Params[0].Key, projectsTruncateRunes(pv.Params[0].Value, 48))
		}
	}

	if ev.Seq > 0 {
		toolPreviewCacheMu.Lock()
		if len(toolPreviewCache) > 512 {
			clear(toolPreviewCache)
		}
		toolPreviewCache[cacheKey] = pv
		toolPreviewCacheMu.Unlock()
	}
	return pv
}

func firstPositive(vals ...int) int {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

func parseExitCodeFromOutput(output string, failed bool) *int {
	if m := reExitCodeLine.FindStringSubmatch(output); len(m) == 2 {
		if code, err := strconv.Atoi(m[1]); err == nil {
			if failed && code == 0 {
				c := 1
				return &c
			}
			return &code
		}
	}
	if failed {
		c := 1
		return &c
	}
	return nil
}

func inferCodeLangFromPath(fp string) string {
	base := strings.ToLower(filepath.Base(fp))
	switch base {
	case "dockerfile":
		return "dockerfile"
	case "makefile", "gnumakefile":
		return "makefile"
	case "justfile":
		return "bash"
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(fp), "."))
	switch ext {
	case "go":
		return "go"
	case "rs":
		return "rust"
	case "ts", "mts", "cts":
		return "typescript"
	case "tsx":
		return "tsx"
	case "js", "mjs", "cjs":
		return "javascript"
	case "jsx":
		return "jsx"
	case "py":
		return "python"
	case "swift":
		return "swift"
	case "sh", "zsh", "bash":
		return "bash"
	case "json":
		return "json"
	case "yaml", "yml":
		return "yaml"
	case "toml":
		return "toml"
	case "md", "markdown":
		return "markdown"
	case "sql":
		return "sql"
	case "css", "scss", "less":
		return "css"
	case "html", "htm", "xml", "svg":
		return "html"
	case "c", "h":
		return "c"
	case "cpp", "cc", "cxx", "hpp", "hh":
		return "cpp"
	case "java":
		return "java"
	case "kt", "kts":
		return "kotlin"
	case "rb":
		return "ruby"
	case "php":
		return "php"
	case "proto":
		return "protobuf"
	case "graphql", "gql":
		return "graphql"
	case "zig":
		return "zig"
	case "lua":
		return "lua"
	case "vue", "svelte":
		return "html"
	case "tf", "hcl":
		return "hcl"
	case "diff", "patch":
		return "diff"
	case "ini", "env", "conf":
		return "ini"
	default:
		return ext
	}
}

func extractURLDomain(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

func parseWebSourcesFromOutput(output, fallbackURL string) []WebSourceItem {
	seen := make(map[string]bool)
	var out []WebSourceItem
	add := func(title, rawURL, snippet string) {
		rawURL = strings.TrimRight(strings.TrimSpace(rawURL), ".,;:")
		if rawURL == "" || seen[rawURL] {
			return
		}
		dom := extractURLDomain(rawURL)
		if dom == "" {
			return
		}
		seen[rawURL] = true
		title = strings.TrimSpace(title)
		if title == "" {
			title = dom
		}
		out = append(out, WebSourceItem{
			Title:   projectsTruncateRunes(title, 72),
			URL:     rawURL,
			Domain:  dom,
			Snippet: projectsTruncateRunes(strings.TrimSpace(snippet), 140),
		})
	}
	// Try structured JSON array/object payloads first.
	trimmed := strings.TrimSpace(output)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		type webRes struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
			Summary string `json:"summary"`
		}
		var env struct {
			Results []webRes `json:"results"`
			Sources []webRes `json:"sources"`
			Items   []webRes `json:"items"`
		}
		if json.Unmarshal([]byte(trimmed), &env) == nil {
			for _, list := range [][]webRes{env.Results, env.Sources, env.Items} {
				for _, r := range list {
					add(r.Title, firstNonEmpty(r.URL, r.Link), firstNonEmpty(r.Snippet, r.Summary))
				}
			}
		} else {
			var arr []webRes
			if json.Unmarshal([]byte(trimmed), &arr) == nil {
				for _, r := range arr {
					add(r.Title, firstNonEmpty(r.URL, r.Link), firstNonEmpty(r.Snippet, r.Summary))
				}
			}
		}
	}
	// Fallback: Markdown links `[title](url)` and bare URLs.
	if len(out) == 0 {
		for _, m := range reMarkdownLink.FindAllStringSubmatch(output, 16) {
			if len(m) == 3 {
				add(m[1], m[2], "")
			}
		}
	}
	if len(out) == 0 {
		for _, raw := range reBareHTTPURL.FindAllString(output, 16) {
			add("", raw, "")
		}
	}
	if len(out) == 0 && fallbackURL != "" {
		add("", fallbackURL, "")
	}
	return out
}

func parseSearchMatchGroups(output string, maxFiles, maxLinesPerFile int) ([]SearchMatchGroup, int) {
	if strings.TrimSpace(output) == "" {
		return nil, 0
	}
	order := make([]string, 0)
	byFile := make(map[string]*SearchMatchGroup)
	total := 0
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := reGrepMatchRow.FindStringSubmatch(line); len(m) == 4 {
			fp := strings.TrimSpace(m[1])
			ln, _ := strconv.Atoi(m[2])
			txt := strings.TrimSpace(m[3])
			total++
			grp, ok := byFile[fp]
			if !ok {
				if len(order) >= maxFiles {
					continue
				}
				order = append(order, fp)
				grp = &SearchMatchGroup{FilePath: fp}
				byFile[fp] = grp
			}
			if len(grp.Matches) < maxLinesPerFile {
				grp.Matches = append(grp.Matches, SearchMatchLine{Line: ln, Text: txt})
			}
			continue
		}
		// Plain file-path lines (e.g. `rg -l` or glob output).
		cand := strings.TrimSpace(line)
		if !strings.ContainsAny(cand, " \t") && (strings.Contains(cand, "/") || strings.Contains(cand, ".")) {
			total++
			if _, ok := byFile[cand]; !ok && len(order) < maxFiles {
				order = append(order, cand)
				byFile[cand] = &SearchMatchGroup{FilePath: cand}
			}
		}
	}
	out := make([]SearchMatchGroup, 0, len(order))
	for _, fp := range order {
		out = append(out, *byFile[fp])
	}
	return out, total
}

func parseStructuredToolParams(rawJSON string) []ToolParamKV {
	trimmed := strings.TrimSpace(rawJSON)
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(trimmed), &obj) != nil || len(obj) == 0 {
		return nil
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]ToolParamKV, 0, len(keys))
	for _, k := range keys {
		raw := strings.TrimSpace(string(obj[k]))
		if raw == "" || raw == "null" || raw == `""` || raw == "[]" || raw == "{}" {
			continue
		}
		val := raw
		var s string
		if json.Unmarshal(obj[k], &s) == nil {
			val = strings.TrimSpace(s)
			if val == "" {
				continue
			}
		}
		isURL := strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://")
		isPath := !isURL && !strings.ContainsAny(val, "\n\t ") && (strings.Contains(val, "/") || strings.HasSuffix(val, ".go") || strings.HasSuffix(val, ".md") || strings.HasSuffix(val, ".ts") || strings.HasSuffix(val, ".json"))
		isLong := strings.Contains(val, "\n") || len([]rune(val)) > 72
		out = append(out, ToolParamKV{
			Key:    k,
			Value:  val,
			IsPath: isPath,
			IsURL:  isURL,
			Long:   isLong,
		})
	}
	return out
}

// CleanReadOutput strips common line-number prefixes (e.g. `12: ` or `12→`) and header notices
// from read_file outputs so they render cleanly in syntax-highlighted CodeBlock.
func CleanReadOutput(raw string, startLine int) (code string, effectiveStart int) {
	effectiveStart = max(1, startLine)
	cleaned := reSystemRemind.ReplaceAllString(raw, "")
	trimmed := strings.TrimRight(cleaned, "\n")
	if trimmed == "" {
		return "", effectiveStart
	}
	lines := strings.Split(trimmed, "\n")
	startIdx := 0
	if len(lines) > 0 && strings.HasPrefix(lines[0], "Showing lines ") {
		startIdx = 1
	}
	out := make([]string, 0, len(lines)-startIdx)
	firstParsed := false
	for i := startIdx; i < len(lines); i++ {
		line := lines[i]
		// Strip `123: text` or `  123→text` prefixes when present.
		trimmedLeft := strings.TrimLeft(line, " ")
		digits := 0
		for digits < len(trimmedLeft) && trimmedLeft[digits] >= '0' && trimmedLeft[digits] <= '9' {
			digits++
		}
		if digits > 0 && digits < len(trimmedLeft) {
			rest := trimmedLeft[digits:]
			var stripped string
			matched := false
			if after, ok := strings.CutPrefix(rest, ": "); ok {
				stripped = after
				matched = true
			} else if rest == ":" {
				stripped = ""
				matched = true
			} else if after, ok := strings.CutPrefix(rest, "→"); ok {
				stripped = after
				matched = true
			}
			if matched {
				if !firstParsed {
					if n, err := strconv.Atoi(trimmedLeft[:digits]); err == nil && n > 0 {
						effectiveStart = n
					}
					firstParsed = true
				}
				out = append(out, stripped)
				continue
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"), effectiveStart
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

// ChatActivityGroup folds consecutive tool/call steps into a DeepSeek-style collapsible process timeline.
// Thinking blocks remain standalone collapsible entries so reasoning and tool execution keep distinct narrative rhythm.
type ChatActivityGroup struct {
	Key           string
	Steps         []protocol.SessionEvent
	ThinkingCount int
	ReadCount     int
	SearchCount   int
	EditCount     int
	CommandCount  int
	WebCount      int
	SubagentCount int
	TodoCount     int
	OtherCount    int
	DurationMs    int64
}

// SummaryLabel returns a concise narrative header like `读 2 个文件 · 搜索 1 次 · 改 1 个文件`.
func (g ChatActivityGroup) SummaryLabel(zh bool) string {
	var parts []string
	add := func(n int, zhFmt, enSing, enPlur string) {
		if n <= 0 {
			return
		}
		if zh {
			parts = append(parts, fmt.Sprintf(zhFmt, n))
			return
		}
		if n == 1 {
			parts = append(parts, fmt.Sprintf("1 %s", enSing))
		} else {
			parts = append(parts, fmt.Sprintf("%d %s", n, enPlur))
		}
	}
	add(g.ThinkingCount, "思考 %d 次", "thought", "thoughts")
	add(g.WebCount, "联网 %d 次", "web lookup", "web lookups")
	add(g.ReadCount, "读 %d 个文件", "file read", "files read")
	add(g.SearchCount, "搜索 %d 次", "search", "searches")
	add(g.EditCount, "修改 %d 处", "edit", "edits")
	add(g.CommandCount, "执行 %d 条命令", "command", "commands")
	add(g.SubagentCount, "子代理 %d 个", "subagent", "subagents")
	add(g.TodoCount, "更新计划 %d 次", "plan update", "plan updates")
	add(g.OtherCount, "调用 %d 个工具", "tool call", "tool calls")
	if len(parts) == 0 {
		if zh {
			return fmt.Sprintf("执行 %d 步操作", len(g.Steps))
		}
		return fmt.Sprintf("%d steps", len(g.Steps))
	}
	return strings.Join(parts, " · ")
}

// ToolOperationVerb returns the short Chinese/English verb for ToolCallCard (`读`/`改`/`写`/`搜`/`网`/`计划`),
// matching ActivityWidgets.tsx toolOperationVerb (empty for bash commands without a summary, which show `$ cmd`).
func ToolOperationVerb(ev protocol.SessionEvent, pv ToolPreviewData, zh bool) string {
	switch pv.Kind {
	case ToolPreviewBash:
		if pv.Description != "" {
			if zh {
				return "执行"
			}
			return "Run"
		}
		return ""
	case ToolPreviewRead:
		if zh {
			return "读"
		}
		return "Read"
	case ToolPreviewEdit:
		if pv.IsWrite || (pv.OldText == "" && pv.NewText != "" && len(pv.DiffLines) == 0) {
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
			return "联网"
		}
		return "Web"
	case ToolPreviewTodo:
		if zh {
			return "计划"
		}
		return "Plan"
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

// ChatFeedEntry represents either a folded tool timeline group or a standalone step (message, thinking, single tool, etc.).
type ChatFeedEntry struct {
	Group *ChatActivityGroup
	Step  *protocol.SessionEvent
}

// ChatTurnAnchor represents one user prompt turn for the right-edge TurnNavigator.
type ChatTurnAnchor struct {
	Index      int
	Seq        int64
	Preview    string
	Time       int64
	EntryIndex int
}

// ExtractChatTurns collects user-message anchors across feed entries for TurnNavigator.
func ExtractChatTurns(entries []ChatFeedEntry) []ChatTurnAnchor {
	var out []ChatTurnAnchor
	for idx, entry := range entries {
		if entry.Step == nil || entry.Step.Type != protocol.SessionEventTypeUserMessage {
			continue
		}
		preview := strings.ReplaceAll(strings.TrimSpace(entry.Step.Text), "\n", " ")
		if preview == "" {
			preview = "Attachment"
		}
		out = append(out, ChatTurnAnchor{
			Index:      len(out) + 1,
			Seq:        entry.Step.Seq,
			Preview:    projectsTruncateRunes(preview, 44),
			Time:       entry.Step.Time,
			EntryIndex: idx,
		})
	}
	return out
}

// SummarizeActiveWork produces a live status label describing the currently executing
// tool call or thinking step along with its integer-second elapsed duration.
func SummarizeActiveWork(events []protocol.SessionEvent, zh bool, nowMs int64) string {
	for _, ev := range slices.Backward(events) {
		if ev.Type == protocol.SessionEventTypeUserMessage || ev.Type == protocol.SessionEventTypeRunEnd || ev.Type == protocol.SessionEventTypeRunError {
			break
		}
		var elapsed int64
		if ev.Time > 0 && nowMs > ev.Time {
			elapsed = nowMs - ev.Time
		}
		dur := FormatChatDurationLocale(elapsed, zh)
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Ok == nil {
			pv := BuildToolPreview(ev)
			verb := ToolOperationVerb(ev, pv, zh)
			head := pv.Title
			if pv.Kind == ToolPreviewBash && pv.Description == "" && pv.Command != "" {
				head = pv.Command
			}
			head = projectsTruncateRunes(strings.TrimSpace(head), 40)
			prefix := "Running"
			if zh {
				prefix = "正在"
			}
			body := strings.TrimSpace(verb + " " + head)
			if body == "" {
				body = pv.ToolName
			}
			var line string
			if zh {
				line = prefix + body
			} else {
				line = body
			}
			if dur != "" {
				return line + " · " + dur
			}
			return line + "..."
		}
		if ev.Type == protocol.SessionEventTypeAssistantThinking {
			if zh {
				if dur != "" {
					return "正在深度思考 · " + dur
				}
				return "正在深度思考..."
			}
			if dur != "" {
				return "Thinking · " + dur
			}
			return "Thinking..."
		}
	}
	return ""
}

// BuildChatFeedEntries projects raw SessionEvents into DeepSeek Harness-style ChatFeedEntries:
// - Standalone leading thinking blocks remain independent collapsible narratives.
// - Consecutive tool calls (>=2) and any interleaved mid-turn thinking+tool chains
//   (e.g. Tool -> Thinking -> Tool -> ...) fold into a unified TurnProcess ChatActivityGroup.
func BuildChatFeedEntries(events []protocol.SessionEvent) []ChatFeedEntry {
	presentToolSeqs := make(map[int64]bool)
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Seq > 0 {
			presentToolSeqs[ev.Seq] = true
		}
	}
	var out []ChatFeedEntry
	var run []protocol.SessionEvent

	flush := func(nextTime int64) {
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
			case ToolPreviewWeb:
				g.WebCount++
			case ToolPreviewSubagent:
				g.SubagentCount++
			case ToolPreviewTodo:
				g.TodoCount++
			default:
				g.OtherCount++
			}
		}
		endTime := max(run[len(run)-1].Time, nextTime)
		if endTime >= run[0].Time {
			g.DurationMs = endTime - run[0].Time
		}
		out = append(out, ChatFeedEntry{Group: g})
		run = nil
	}

	for i, ev := range events {
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Under != nil && presentToolSeqs[*ev.Under] {
			// Rendered inside its parent's ToolCallTree indentation block.
			continue
		}
		if ev.Type == protocol.SessionEventTypeToolCall {
			run = append(run, ev)
			continue
		}
		// Fold mid-turn thinking blocks that occur inside an active tool chain (after a tool call)
		// so interleaved "Read -> Think -> Edit -> Think -> Test" collapses cleanly into one TurnProcess group.
		if ev.Type == protocol.SessionEventTypeAssistantThinking && len(run) > 0 {
			// Look ahead: if followed by another tool call or thinking step in the same turn, fold into the TurnProcess group.
			hasMoreProcess := false
			for j := i + 1; j < len(events); j++ {
				t := events[j].Type
				if t == protocol.SessionEventTypeToolCall || t == protocol.SessionEventTypeAssistantThinking {
					hasMoreProcess = true
					break
				}
				if t == protocol.SessionEventTypeUserMessage || t == protocol.SessionEventTypeAssistantMessage || t == protocol.SessionEventTypeRunEnd {
					break
				}
			}
			if hasMoreProcess {
				run = append(run, ev)
				continue
			}
		}
		nextTime := int64(0)
		if ev.Type != protocol.SessionEventTypeUserMessage {
			nextTime = ev.Time
		}
		flush(nextTime)
		cp := ev
		out = append(out, ChatFeedEntry{Step: &cp})
	}
	flush(0)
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
