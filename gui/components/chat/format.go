package chat

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/gui/design"
)

var (
	reRateLimit      = regexp.MustCompile(`(?i)(429|rate[_ -]?limit|too many requests|throttl)`)
	reQuota          = regexp.MustCompile(`(?i)(quota|credit|balance|billing|insufficient|exceeded your current|usage limit)`)
	reNetwork        = regexp.MustCompile(`(?i)(network|timeout|timed out|econn|enotfound|socket|connection|fetch failed|offline|dns|504)`)
	reModel          = regexp.MustCompile(`(?i)(model|context length|max tokens|overloaded|503|502|invalid_request|unsupported)`)
	reRetryLong      = regexp.MustCompile(`(?i)(?:retry(?:\s+after|\s+in)?|wait|after)\s+(\d+)\s*(?:s|sec|secs|second|seconds)\b`)
	reRetryShort     = regexp.MustCompile(`(?i)\b(\d+)\s*s\b`)
	reHighRiskPerm   = regexp.MustCompile(`(?i)(rm\s+-rf|rm\s+-fr|git\s+push\s+.*--force|git\s+reset\s+--hard|sudo\s+|mkfs\.|dd\s+if=|chmod\s+-r\s+777|drop\s+table|shutdown\b|reboot\b)`)
	reBoardToken     = regexp.MustCompile(`(@[a-zA-Z0-9_-]+|#\d+|\[(?:done|stall|blocked|warn|ok)\])`)
	reFileLineSuffix = regexp.MustCompile(`^(.*?)(?:#L(\d+)(?:-L?\d+)?|:(\d+)(?::\d+)?)$`)
	reHeaderFilePath = regexp.MustCompile(`^(?://|#|/\*|--)\s*([a-zA-Z0-9._-]+(?:/[a-zA-Z0-9._-]+)+\.[a-zA-Z0-9]+)`)
	reOutputFileLoc  = regexp.MustCompile(`([a-zA-Z0-9._-]+(?:/[a-zA-Z0-9._-]+)*\.(?:go|ts|tsx|js|jsx|py|rs|swift|md|json|yaml|yml|sql|css|html|c|cpp|h|java|rb|sh)):(\d+)`)
	reOutputImageLoc = regexp.MustCompile(`(?i)((?:file://)?(?:~|/|[A-Za-z0-9_.-]+/)[^\s"'<>` + "`" + `():]+\.(?:png|jpe?g|gif|webp|svg|bmp|ico))\b`)
	reANSIEscape     = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
)

// TruncateRunes truncates s to at most limit runes with a single ellipsis rune.
func TruncateRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return string(r[:limit-1]) + "…"
}

// ClassifyError categorizes a runtime failure message for retry UX.
func ClassifyError(text string) ErrorKind {
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "already has active turn"):
		return ErrorBusy
	case reRateLimit.MatchString(text):
		return ErrorRateLimit
	case reQuota.MatchString(text):
		return ErrorQuota
	case reNetwork.MatchString(text):
		return ErrorNetwork
	case reModel.MatchString(text):
		return ErrorModel
	default:
		return ErrorOther
	}
}

// HumanizeRuntimeError splits a raw runtime error into a calm human-readable summary
// and an optional collapsible raw technical detail (hiding internal module prefixes and UUIDs).
func HumanizeRuntimeError(kind ErrorKind, raw string, zh bool) (summary, detail string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return design.PickLocale(zh, "本轮执行遇到异常", "Runtime error"), ""
	}
	low := strings.ToLower(trimmed)
	if kind == ErrorBusy || strings.Contains(low, "already has active turn") {
		return design.PickLocale(
			zh,
			"上一轮仍在运行中，请等待完成或停止后再试",
			"Previous turn is still running. Wait for it to finish or stop it first.",
		), trimmed
	}
	isTechnical := strings.Contains(low, "runtimebridge:") ||
		strings.Contains(low, "sess_") ||
		strings.Contains(low, "run_") ||
		strings.Contains(low, "rpc ") ||
		strings.Contains(trimmed, "\n") ||
		strings.Contains(trimmed, "{") ||
		len([]rune(trimmed)) > 96
	if !isTechnical {
		return trimmed, ""
	}
	switch kind {
	case ErrorRateLimit:
		return design.PickLocale(zh, "请求过于频繁，请稍后重试", "Too many requests. Retry shortly."), trimmed
	case ErrorQuota:
		return design.PickLocale(zh, "当前模型配额已用尽，请检查供应商配置或切换模型", "Quota reached. Check provider settings or switch model."), trimmed
	case ErrorNetwork:
		return design.PickLocale(zh, "连接中断或超时，请检查网络与代理后重试", "Network interrupted or timed out. Check connection and retry."), trimmed
	case ErrorModel:
		return design.PickLocale(zh, "模型服务返回异常，请稍后重试或切换模型", "Model service returned an error. Retry or switch model."), trimmed
	default:
		return design.PickLocale(zh, "本轮执行中断，可点击重试或展开查看详情", "Turn interrupted. Retry or expand details."), trimmed
	}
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
	if reHighRiskPerm.MatchString(tool + " " + summary + " " + input) {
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
			return fmt.Sprintf("%s (%s)", tool, TruncateRunes(payload.Command, 48))
		}
	}
	return tool
}

// FormatUSD formats microdollars (1e-6 USD) into `$0.0123`.
func FormatUSD(micros int64) string {
	usd := float64(micros) / 1_000_000.0
	if usd < 0.01 {
		return fmt.Sprintf("$%.4f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

// FormatDuration formats milliseconds as compact h / m / s duration text (<1s returns "").
// Examples: 400ms -> "", 3500ms -> "3s", 125000ms -> "2m 5s", 783000ms -> "13m 3s", 3661000ms -> "1h 1m 1s".
func FormatDuration(ms int64) string {
	if ms < 1000 {
		return ""
	}
	totalSecs := ms / 1000
	hours := totalSecs / 3600
	mins := (totalSecs % 3600) / 60
	secs := totalSecs % 60
	switch {
	case hours > 0:
		if mins == 0 && secs == 0 {
			return fmt.Sprintf("%dh", hours)
		}
		if secs == 0 {
			return fmt.Sprintf("%dh %dm", hours, mins)
		}
		return fmt.Sprintf("%dh %dm %ds", hours, mins, secs)
	case mins > 0:
		if secs == 0 {
			return fmt.Sprintf("%dm", mins)
		}
		return fmt.Sprintf("%dm %ds", mins, secs)
	default:
		return fmt.Sprintf("%ds", secs)
	}
}

// FormatDurationLocale formats milliseconds as compact h / m / s duration text (<1s returns "").
func FormatDurationLocale(ms int64, _ bool) string {
	return FormatDuration(ms)
}

// FormatThinkingDuration formats reasoning duration as compact h / m / s text (<1s returns "").
func FormatThinkingDuration(ms int64, _ bool) string {
	return FormatDuration(ms)
}

// FormatByteSize formats a positive byte count compactly (`512 B`, `3.2 KB`, `1.4 MB`), returning "" for <= 0.
func FormatByteSize(n int) string {
	if n <= 0 {
		return ""
	}
	return design.FormatHumanBytes(int64(n))
}

// FormatEventClock formats a Unix-millisecond timestamp into `15:04`.
func FormatEventClock(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("15:04")
}

// StripANSI removes terminal ANSI color/cursor escape sequences.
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
		return TruncateRunes(path, maxRunes)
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

// RelativizeWorkspacePath strips workspaceRoot from rawPath for cleaner display while preserving
// external paths, relative paths, and non-matching prefixes intact.
func RelativizeWorkspacePath(rawPath, workspaceRoot string) string {
	cleaned := strings.TrimSpace(rawPath)
	cleaned = strings.TrimPrefix(cleaned, "file://")
	root := strings.TrimSpace(workspaceRoot)
	if cleaned == "" || root == "" {
		return cleaned
	}
	normPath := filepath.ToSlash(filepath.Clean(cleaned))
	normRoot := strings.TrimRight(filepath.ToSlash(filepath.Clean(root)), "/")
	if normRoot == "" {
		return cleaned
	}
	if normPath == normRoot {
		return filepath.Base(normRoot)
	}
	if rel, ok := strings.CutPrefix(normPath, normRoot+"/"); ok {
		if rel != "" && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return cleaned
}

// PrepareSafeDisplayText safely wraps unbroken plain ASCII tokens >72 runes while
// preserving Markdown links, URLs, paths, inline code, fenced code blocks, and CJK prose.
func PrepareSafeDisplayText(raw string, maxLines int, expanded bool) (string, int, bool) {
	rawLines := strings.Split(raw, "\n")
	wrapped := make([]string, 0, len(rawLines))
	inFence := false
	fenceChar := byte(0)
	for _, ln := range rawLines {
		trimmed := strings.TrimLeft(ln, " \t")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
				fenceChar = 0
			}
			wrapped = append(wrapped, ln)
			continue
		}
		if inFence {
			wrapped = append(wrapped, ln)
			continue
		}
		wrapped = append(wrapped, wrapUnbrokenTokens(ln, 72))
	}
	allLines := strings.Split(strings.Join(wrapped, "\n"), "\n")
	total := len(allLines)
	if maxLines > 0 && total > maxLines && !expanded {
		return strings.Join(allLines[:maxLines], "\n"), total, true
	}
	return strings.Join(allLines, "\n"), total, false
}

func wrapUnbrokenTokens(line string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(line) <= limit {
		return line
	}
	var out strings.Builder
	out.Grow(len(line) + 8)
	run := 0
	for i := 0; i < len(line); {
		if line[i] == ' ' || line[i] == '\t' {
			out.WriteByte(line[i])
			i++
			run = 0
			continue
		}
		if end, ok := scanProtectedInlineSpan(line, i); ok {
			out.WriteString(line[i:end])
			i = end
			run = 0
			continue
		}
		r, sz := utf8.DecodeRuneInString(line[i:])
		if r >= 0x2E80 {
			out.WriteString(line[i : i+sz])
			i += sz
			run = 0
			continue
		}
		if run >= limit {
			out.WriteByte('\n')
			run = 0
		}
		out.WriteString(line[i : i+sz])
		i += sz
		run++
	}
	return out.String()
}

func scanProtectedInlineSpan(line string, start int) (int, bool) {
	if line[start] == '`' {
		if closeRel := strings.IndexByte(line[start+1:], '`'); closeRel >= 0 {
			return start + 1 + closeRel + 1, true
		}
	}
	linkStart := start
	if line[start] == '!' && start+1 < len(line) && line[start+1] == '[' {
		linkStart = start + 1
	}
	if line[linkStart] == '[' {
		if closeBracket := strings.IndexByte(line[linkStart+1:], ']'); closeBracket >= 0 {
			parenStart := linkStart + 1 + closeBracket + 1
			if parenStart < len(line) && line[parenStart] == '(' {
				depth := 1
				for j := parenStart + 1; j < len(line); j++ {
					switch line[j] {
					case '(':
						depth++
					case ')':
						depth--
						if depth == 0 {
							return j + 1, true
						}
					}
				}
			}
		}
	}
	// Protect bare URLs (scheme://...) and local paths (/..., ./..., ../...) up to next space or CJK rune.
	if strings.HasPrefix(line[start:], "http://") ||
		strings.HasPrefix(line[start:], "https://") ||
		strings.HasPrefix(line[start:], "file://") ||
		strings.HasPrefix(line[start:], "./") ||
		strings.HasPrefix(line[start:], "../") ||
		(line[start] == '/' && start+1 < len(line) && line[start+1] != ' ') {
		j := start
		for j < len(line) {
			if line[j] == ' ' || line[j] == '\t' {
				break
			}
			r, sz := utf8.DecodeRuneInString(line[j:])
			if r >= 0x2E80 {
				break
			}
			j += sz
		}
		if j > start {
			return j, true
		}
	}
	return 0, false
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
			if seg := strings.TrimSpace(text[pos:span[0]]); seg != "" {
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
		if seg := strings.TrimSpace(text[pos:]); seg != "" {
			out = append(out, BoardToken{Kind: "text", Value: seg})
		}
	}
	return out
}

// ExtractCodeBlocks scans Markdown fenced code blocks for shell/diff/file-path actions.
func ExtractCodeBlocks(md string) []DetectedCodeBlock {
	if !strings.Contains(md, "```") {
		return nil
	}
	var out []DetectedCodeBlock
	inFence := false
	var lang, pathHint string
	var buf []string
	for line := range strings.SplitSeq(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if rest, ok := strings.CutPrefix(trimmed, "```"); ok {
				inFence, lang, pathHint, buf = true, "", "", nil
				if fields := strings.Fields(strings.TrimSpace(rest)); len(fields) > 0 {
					if l, fp, ok := strings.Cut(fields[0], ":"); ok && strings.Contains(fp, ".") {
						lang, pathHint = strings.ToLower(l), fp
					} else {
						lang = strings.ToLower(fields[0])
					}
					if len(fields) > 1 && pathHint == "" && strings.Contains(fields[1], "/") {
						pathHint = strings.Trim(fields[1], "`'\"()")
					}
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			code := strings.TrimSpace(strings.Join(buf, "\n"))
			if pathHint == "" && len(buf) > 0 {
				if m := reHeaderFilePath.FindStringSubmatch(strings.TrimSpace(buf[0])); len(m) == 2 {
					pathHint = m[1]
				}
			}
			isShell := lang == "bash" || lang == "sh" || lang == "zsh" || lang == "shell"
			isDiff := lang == "diff" || lang == "patch"
			if code != "" && (isShell || isDiff || pathHint != "") {
				out = append(out, DetectedCodeBlock{Index: len(out), Lang: lang, Code: code, FilePathHint: pathHint})
				if len(out) >= 4 {
					break
				}
			}
			inFence = false
			continue
		}
		buf = append(buf, line)
	}
	return out
}

// ExtractOutputFileLocations extracts deduplicated `path/to/file.ext:line` references
// and standalone image paths from tool output.
func ExtractOutputFileLocations(output string, limit int) []OutputFileLocation {
	if limit <= 0 {
		limit = 6
	}
	matches := reOutputFileLoc.FindAllStringSubmatch(output, 32)
	seen := make(map[string]bool, len(matches)+8)
	out := make([]OutputFileLocation, 0, min(limit, len(matches)+4))
	for _, m := range matches {
		if len(m) != 3 {
			continue
		}
		p := strings.TrimPrefix(m[1], "./")
		ln, err := strconv.Atoi(m[2])
		if err != nil || ln <= 0 {
			continue
		}
		key := fmt.Sprintf("%s:%d", p, ln)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, OutputFileLocation{Path: p, Line: ln, Label: fmt.Sprintf("%s:%d", filepath.Base(p), ln)})
		if len(out) >= limit {
			return out
		}
	}
	if imgMatches := reOutputImageLoc.FindAllStringSubmatch(output, 16); len(imgMatches) > 0 {
		for _, m := range imgMatches {
			if len(m) != 2 {
				continue
			}
			raw := strings.TrimSpace(m[1])
			p, _ := ParseFileLineURL(raw)
			p = strings.TrimPrefix(p, "./")
			if p == "" || strings.HasPrefix(strings.ToLower(raw), "http://") || strings.HasPrefix(strings.ToLower(raw), "https://") {
				continue
			}
			key := p + ":0"
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, OutputFileLocation{Path: p, Line: 0, Label: filepath.Base(p)})
			if len(out) >= limit {
				break
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// PermissionModeDisplay returns the icon, label, and hint for a permission mode string.
func PermissionModeDisplay(mode string, zh bool) (icon, label, hint string) {
	switch mode {
	case "", "bypass":
		if zh {
			return "bolt", "YOLO 全放行", "工具与命令默认全自动放行，仅交互提问等待回答"
		}
		return "bolt", "YOLO", "Auto-approve tools & commands by default; only questions wait"
	case "acceptEdits":
		if zh {
			return "edit", "自动改文件", "仅自动读写工作区内文件，执行命令仍需确认"
		}
		return "edit", "Accept edits", "Auto-edit workspace files only; ask before running commands"
	case "plan":
		if zh {
			return "log", "先给方案", "仅只读分析并输出方案，批准后再修改文件"
		}
		return "log", "Plan", "Analyze and propose a plan first; edit only after approval"
	default:
		if zh {
			return "lock", "询问权限", "写入文件与执行命令需逐次确认"
		}
		return "lock", "Ask", "Ask before editing files or running commands"
	}
}

// PermissionTriggerTooltip formats the permission trigger tooltip with Shift+Tab shortcut hint.
func PermissionTriggerTooltip(mode string, zh bool) string {
	_, label, hint := PermissionModeDisplay(mode, zh)
	if zh {
		return fmt.Sprintf("%s：%s（Shift+Tab 切换）", label, hint)
	}
	return fmt.Sprintf("%s: %s (Shift+Tab to switch)", label, hint)
}

// ThoughtDisplayLabel returns the compact pill label for an effort level.
func ThoughtDisplayLabel(effort string, zh bool) string {
	lbl, _, _ := ThoughtLevelMeta(effort, zh)
	return lbl
}

// ThoughtLevelMeta returns the pill label, short speed/depth subtitle, and full tooltip for an effort level.
func ThoughtLevelMeta(effort string, zh bool) (label, shortDesc, fullTip string) {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "off":
		if zh {
			return "关", "直出", "关闭深度思考：最快响应，零推理耗时"
		}
		return "Off", "Direct", "Reasoning off: instant replies, lowest cost"
	case "minimal":
		if zh {
			return "极简", "最快", "极简推理：极速响应，极低消耗"
		}
		return "Min", "Fastest", "Minimal reasoning: fastest replies, lowest cost"
	case "low":
		if zh {
			return "低", "极速响应", "低强度：极速响应，适合轻量修改与问答"
		}
		return "Low", "Fast", "Low effort: fastest replies for quick edits"
	case "high":
		if zh {
			return "高", "深度推理", "高强度：深度多步推理，耗时与消耗较高"
		}
		return "High", "Deep", "High effort: deep multi-step reasoning, higher latency"
	case "xhigh":
		if zh {
			return "极高", "深度推理", "极高推理强度 · xhigh"
		}
		return "XHigh", "Deep", "Extra high reasoning effort"
	case "ultra":
		if zh {
			return "超高", "ultra", "超高推理强度 · ultra"
		}
		return "Ultra", "Ultra", "Ultra"
	case "persistent":
		if zh {
			return "持续", "persistent", "持续 · persistent"
		}
		return "Persistent", "Persistent", "Persistent"
	case "max":
		if zh {
			return "最高", "极限推理", "极高强度：最深多步推理，耗时最高"
		}
		return "Max", "Deepest", "Max effort: deepest reasoning, highest latency"
	default:
		if effort != "" && effort != "medium" {
			return effort, "", effort
		}
		if zh {
			return "中", "默认均衡", "中强度：默认均衡，速度与质量兼顾"
		}
		return "Med", "Balanced", "Medium effort: balanced speed & quality (default)"
	}
}

// ModelTriggerTooltip formats the model+effort trigger tooltip.
func ModelTriggerTooltip(modelLabel, effort string, zh bool) string {
	if effort == "" {
		return modelLabel
	}
	_, _, tip := ThoughtLevelMeta(effort, zh)
	return modelLabel + " · " + tip
}
