package chat

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

var (
	// A Chinese punctuation mark terminates an unquoted file mention even without whitespace;
	// paths containing spaces or punctuation may be wrapped as @"path with spaces".
	reFilePart   = regexp.MustCompile(`(?:^|[[:space:]（「【])(@(?:"[^"\r\n]+"|[^[:space:]"（），。！？；：、【】「」《》]+))`)
	reSlashWhole = regexp.MustCompile(`^/(\S*)$`)
	reMentionEnd = regexp.MustCompile(`(^|\s)@([^\s@]*)$`)
	reHashEnd    = regexp.MustCompile(`(^|\s)#([^\s#]*)$`)
	reSkillLead  = regexp.MustCompile(`^/([a-zA-Z0-9._:-]+)(?:\s|$)`)
	reNotePart   = regexp.MustCompile(`\[\[([^\[\]]+)\]\]`)
	reImageExt   = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp|svg|avif|bmp|ico|tiff?|heic)$`)
	reDocExt     = regexp.MustCompile(`(?i)\.(?:pdf|docx?|xlsx?|pptx?|odt|ods|odp|rtf|epub|csv|tsv|md|markdown|txt)$`)
)

var builtInSlashItems = []SlashItem{
	{Name: "compact", Description: locales.ChatSlashCompactDesc(), Action: SlashActionCompact},
	{Name: "clear", Description: locales.ChatSlashClearDesc(), Action: SlashActionClear},
	{Name: "model", Description: locales.ChatSlashModelDesc(), Action: SlashActionModel},
	{Name: "plan", Description: locales.ChatSlashPlanDesc(), Action: SlashActionPlan},
	{Name: "stop", Description: locales.ChatSlashStopDesc(), Action: SlashActionStop},
	{Name: "effort", Description: locales.ChatSlashEffortDesc(), Action: SlashActionEffort},
	{Name: "review", Description: locales.ChatSlashReviewDesc(), Action: SlashActionReview},
	{Name: "crew", Description: locales.ChatSlashCrewDesc(), Action: SlashActionCrew},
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
func SlashItems(commands []SlashCommandInput, query string) []SlashItem {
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
		all = append(all, SlashItem{
			Name:         c.Name,
			Description:  c.Description,
			ArgumentHint: c.ArgumentHint,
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
	case strings.Contains(name, "swarm") || strings.Contains(name, "team") || strings.Contains(name, "crew"):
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

// MentionQuery returns the trailing `@query` token when typing an `@` mention.
func MentionQuery(draft string) (string, bool) {
	m := reMentionEnd.FindStringSubmatch(draft)
	if len(m) != 3 {
		return "", false
	}
	return m[2], true
}

// ApplyMention replaces the trailing `@query` token with `@target ` safely.
func ApplyMention(draft, target string) string {
	loc := reMentionEnd.FindStringSubmatchIndex(draft)
	if len(loc) < 4 {
		return draft
	}
	return draft[:loc[0]] + draft[loc[2]:loc[3]] + "@" + target + " "
}

// FlattenTreeFiles flattens a design.TreeItemNode hierarchy into leaf MentionFileItems.
func FlattenTreeFiles(nodes []design.TreeItemNode) []MentionFileItem {
	var out []MentionFileItem
	var walk func(items []design.TreeItemNode)
	walk = func(items []design.TreeItemNode) {
		for _, item := range items {
			if len(item.Children) > 0 {
				walk(item.Children)
			} else if item.ID != "" && item.Icon != "folder" {
				out = append(out, MentionFileItem{Path: item.ID, Name: item.Label, Kind: "file"})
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
	for _, tab := range openTabs {
		if tab.Kind != "file" || tab.Title == "" {
			continue
		}
		path := tab.Title
		if _, exists := byPath[path]; exists {
			continue
		}
		badge := MentionBadgeOpen
		if tab.Active {
			badge = MentionBadgeActive
		}
		order = append(order, path)
		byPath[path] = MentionFileItem{Path: path, Name: filepath.Base(path), Kind: "file", Badge: badge}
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

// RankMentionFilesGitFirst ranks git-changed files ahead of open tabs, tree files, and agents.
func RankMentionFilesGitFirst(treeFiles []MentionFileItem, openTabs []MentionTabHint, changes []GitChangeItem, agentNames []string) ([]MentionFileItem, map[string]string) {
	gitStatusMap := make(map[string]string, len(changes))
	gitOrder := make([]string, 0, len(changes))
	for _, ch := range changes {
		norm := filepath.ToSlash(strings.TrimSpace(ch.Path))
		if norm == "" {
			continue
		}
		code := strings.ToUpper(strings.TrimSpace(ch.Status))
		if code == "" || code == "?" {
			code = "A"
		}
		if _, exists := gitStatusMap[norm]; !exists {
			gitStatusMap[norm] = code
			gitOrder = append(gitOrder, norm)
		} else if code == "M" {
			gitStatusMap[norm] = "M"
		}
	}
	seen := make(map[string]bool, len(treeFiles)+len(gitOrder))
	out := make([]MentionFileItem, 0, len(treeFiles)+len(gitOrder)+len(agentNames))
	for _, gf := range gitOrder {
		seen[gf] = true
		out = append(out, MentionFileItem{Path: gf, Name: filepath.Base(gf), Badge: MentionBadgeModified, Kind: "file"})
	}
	for _, item := range PrioritizeMentionFiles(treeFiles, openTabs, nil) {
		norm := filepath.ToSlash(strings.TrimSpace(item.Path))
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, item)
	}
	for _, name := range agentNames {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			out = append(out, MentionFileItem{Path: trimmed, Name: trimmed, Badge: MentionBadgeAgent, Kind: "agent"})
		}
	}
	return out, gitStatusMap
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

// HashQuery returns the active `#query` token at the end of draft.
func HashQuery(draft string) (string, bool) {
	m := reHashEnd.FindStringSubmatch(draft)
	if len(m) != 3 {
		return "", false
	}
	return m[2], true
}

// ApplyHashReference replaces trailing `#query` with `token ` safely.
func ApplyHashReference(draft, token string) string {
	loc := reHashEnd.FindStringSubmatchIndex(draft)
	if len(loc) < 4 {
		return draft
	}
	return draft[:loc[0]] + draft[loc[2]:loc[3]] + token + " "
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
	for _, bounds := range reFilePart.FindAllStringSubmatchIndex(draft, -1) {
		token := draft[bounds[2]:bounds[3]]
		path := token[1:]
		quoted := len(path) >= 2 && strings.HasPrefix(path, `"`) && strings.HasSuffix(path, `"`)
		if quoted {
			path = path[1 : len(path)-1]
		} else if strings.Contains(path, "@") {
			continue
		}
		if path == "" {
			continue
		}
		isDir := strings.HasSuffix(path, "/") && path != "/"
		key := "file:" + path
		if seen[key] {
			continue
		}
		seen[key] = true
		cleanBase := filepath.Base(strings.TrimRight(path, "/"))
		if cleanBase == "." || cleanBase == "" {
			cleanBase = path
		}
		label := cleanBase
		if isDir && !strings.HasSuffix(label, "/") {
			label += "/"
		}
		parts = append(parts, DraftInlinePart{
			Key:     key,
			Kind:    "file",
			Token:   token,
			Label:   label,
			Path:    path,
			IsImage: !isDir && reImageExt.MatchString(cleanBase),
			IsDir:   isDir,
		})
	}
	for field := range strings.FieldsSeq(draft) {
		if len(field) > 1 && field[0] == '#' {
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
	if strings.HasPrefix(token, "@") {
		var out strings.Builder
		start := 0
		for _, bounds := range reFilePart.FindAllStringSubmatchIndex(draft, -1) {
			if draft[bounds[2]:bounds[3]] == token {
				out.WriteString(draft[start:bounds[2]])
				start = bounds[3]
			}
		}
		out.WriteString(draft[start:])
		return out.String()
	}
	re := regexp.MustCompile(`(^|[ \t\n])` + regexp.QuoteMeta(token) + `(?:\s|$)`)
	replaced := re.ReplaceAllStringFunc(draft, func(match string) string {
		if strings.HasPrefix(match, "\n") {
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

var githubPRIssueURLRe = regexp.MustCompile(`^https?://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/(pull|issues)/(\d+)(?:[/?#].*)?$`)

// ParseGitHubPRIssueURL detects pasted GitHub PR or Issue URLs and returns a concise chip title.
func ParseGitHubPRIssueURL(raw string) (kind, title, url string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	m := githubPRIssueURLRe.FindStringSubmatch(trimmed)
	if len(m) != 5 {
		return "", "", "", false
	}
	if m[3] == "pull" {
		return "link", "PR #" + m[4] + " · " + m[1] + "/" + m[2], trimmed, true
	}
	return "link", "Issue #" + m[4] + " · " + m[1] + "/" + m[2], trimmed, true
}

// ClassifyPastedCodeOrStack classifies large pasted code snippets (>30 lines) or stack traces into smart paste chips.
func ClassifyPastedCodeOrStack(raw string) (kind string, lineCount int, preview string, ok bool) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	lineCount = len(lines)
	lower := strings.ToLower(norm)
	isStack := strings.Contains(norm, "goroutine ") ||
		strings.Contains(norm, "Traceback (most recent call last):") ||
		strings.Contains(lower, "panic:") ||
		(lineCount >= 5 && (strings.Contains(norm, "\tat ") || (strings.Contains(norm, ".go:") && strings.Contains(lower, "error"))))
	if !isStack && lineCount <= 30 {
		return "", lineCount, "", false
	}
	kind = "code"
	if isStack {
		kind = "stack"
	}
	var prevLines []string
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			prevLines = append(prevLines, t)
			if len(prevLines) == 3 {
				break
			}
		}
	}
	return kind, lineCount, strings.Join(prevLines, "\n"), true
}

func composerCommands(snap ComposerSnapshot, query string) []SlashItem {
	items := SlashItems(snap.SlashCommands, query)
	if query != "" || snap.SentCount > 0 {
		return items
	}
	out := items[:0]
	for _, item := range items {
		if item.Action == SlashActionClear || item.Action == SlashActionCompact || item.Action == SlashActionStop {
			continue
		}
		out = append(out, item)
	}
	return out
}
