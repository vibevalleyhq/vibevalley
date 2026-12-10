package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const usageTimeout = 20 * time.Second

// ---- Account usage / quota probing (`agy usage --json`) ---------------------

type wireUsageOutput struct {
	Status   *string           `json:"status"`
	Response *string           `json:"response"`
	Error    json.RawMessage   `json:"error"`
	Command  *wireUsageCommand `json:"command"`
}

type wireUsageCommand struct {
	Name *string        `json:"name"`
	Data *wireUsageData `json:"data"`
}

type wireUsageData struct {
	Groups []wireUsageGroup `json:"groups"`
}

type wireUsageGroup struct {
	Name    *string           `json:"name"`
	Buckets []wireUsageBucket `json:"buckets"`
}

type wireUsageBucket struct {
	ID                *string  `json:"id"`
	Name              *string  `json:"name"`
	Window            *string  `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         *string  `json:"reset_time"`
}

func wireUsageErrorText(raw json.RawMessage) string {
	if isJSONNull(raw) {
		return ""
	}
	if s, ok := decodeJSONString(raw); ok {
		return s
	}
	if s, ok := strOf(raw, "message"); ok {
		return s
	}
	return ""
}

func hasAuthHint(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "open the following link to authenticate") ||
		strings.Contains(lower, "not logged in") ||
		strings.Contains(lower, "not authenticated") ||
		strings.Contains(lower, "authentication required") ||
		strings.Contains(lower, "login required") ||
		strings.Contains(lower, "unauthenticated") ||
		strings.Contains(lower, "please log in") ||
		strings.Contains(lower, "please sign in")
}

func isNonSuccessAuthHint(status, detail, raw string) bool {
	if hasAuthHint(raw) || hasAuthHint(detail) {
		return true
	}
	statusLower := strings.ToLower(status)
	detailLower := strings.ToLower(detail)
	return strings.Contains(statusLower, "auth") ||
		strings.Contains(statusLower, "login") ||
		strings.Contains(detailLower, "authenticate") ||
		strings.Contains(detailLower, "login")
}

func normalizeGroupName(raw *string) string {
	if raw == nil {
		return ""
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if lower == "gemini models" || lower == "gemini" {
		return "Gemini"
	}
	if lower == "claude and gpt models" || lower == "claude and gpt" || lower == "claude/gpt" {
		return "Claude/GPT"
	}
	stripped := trimmed
	if s, ok := strings.CutSuffix(trimmed, " Models"); ok {
		stripped = s
	} else if s, ok := strings.CutSuffix(trimmed, " models"); ok {
		stripped = s
	}
	return strings.TrimSpace(stripped)
}

func normalizeUsageWindow(window, fallbackName, fallbackID *string) (string, *uint64, uint8) {
	const hourMs uint64 = 3_600_000
	const dayMs uint64 = 24 * hourMs
	u64 := func(v uint64) *uint64 { return &v }
	if window != nil {
		if raw := strings.TrimSpace(*window); raw != "" {
			switch strings.ToLower(raw) {
			case "5h", "5_hour", "five_hour":
				return "5h", u64(5 * hourMs), 0
			case "daily", "1d", "24h":
				return "24h", u64(dayMs), 1
			case "weekly", "7d", "seven_day", "1w":
				return "7d", u64(7 * dayMs), 2
			case "monthly", "30d":
				return "30d", u64(30 * dayMs), 3
			default:
				return raw, nil, 4
			}
		}
	}
	if fallbackName != nil {
		if name := strings.TrimSpace(*fallbackName); name != "" {
			lower := strings.ToLower(name)
			if strings.Contains(lower, "five hour") || strings.Contains(lower, "5h") || strings.Contains(lower, "5-hour") {
				return "5h", u64(5 * hourMs), 0
			}
			if strings.Contains(lower, "weekly") || strings.Contains(lower, "7d") || strings.Contains(lower, "7-day") {
				return "7d", u64(7 * dayMs), 2
			}
			return name, nil, 4
		}
	}
	if fallbackID != nil {
		if id := strings.TrimSpace(*fallbackID); id != "" {
			return id, nil, 5
		}
	}
	return "limit", nil, 5
}

func parseUsageJSON(raw string) (wireUsageOutput, error) {
	trimmed := strings.TrimSpace(raw)
	var out wireUsageOutput
	firstErr := json.Unmarshal([]byte(trimmed), &out)
	if firstErr == nil {
		return out, nil
	}
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start >= 0 && end > start && (start > 0 || end+1 < len(trimmed)) {
		var nested wireUsageOutput
		if err := json.Unmarshal([]byte(trimmed[start:end+1]), &nested); err == nil {
			return nested, nil
		}
	}
	return wireUsageOutput{}, firstErr
}

// UsageOf parses the JSON (or auth banner text) emitted by `agy usage --json`.
func UsageOf(raw string) (core.AccountUsage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "quota_unavailable",
		}, nil
	}
	parsed, err := parseUsageJSON(trimmed)
	if err != nil {
		if hasAuthHint(trimmed) {
			return core.AccountUsage{
				Kind:   core.AccountUsageReauthRequired,
				Reason: "not_authenticated",
			}, nil
		}
		return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("could not parse antigravity usage output: %v", err))
	}

	if parsed.Status != nil && !strings.EqualFold(*parsed.Status, "SUCCESS") {
		detail := strings.TrimSpace(wireUsageErrorText(parsed.Error))
		if detail == "" && parsed.Response != nil {
			detail = strings.TrimSpace(*parsed.Response)
		}
		if isNonSuccessAuthHint(*parsed.Status, detail, trimmed) {
			return core.AccountUsage{
				Kind:   core.AccountUsageReauthRequired,
				Reason: "not_authenticated",
			}, nil
		}
		if detail == "" {
			return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query returned status `%s`", *parsed.Status))
		}
		return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query failed (%s): %s", *parsed.Status, detail))
	}

	if parsed.Command == nil || parsed.Command.Name == nil || *parsed.Command.Name != "usage" {
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "quota_unavailable",
		}, nil
	}
	if parsed.Command.Data == nil || len(parsed.Command.Data.Groups) == 0 {
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "quota_unavailable",
		}, nil
	}

	type rankedWindow struct {
		rank uint8
		idx  int
		win  core.UsageWindow
	}
	var windows []core.UsageWindow
	nonEmptyGroups := 0
	exhaustedGroups := 0

	for _, group := range parsed.Command.Data.Groups {
		prefix := normalizeGroupName(group.Name)
		var groupWins []rankedWindow
		for idx, bucket := range group.Buckets {
			if bucket.RemainingFraction == nil || math.IsNaN(*bucket.RemainingFraction) || math.IsInf(*bucket.RemainingFraction, 0) {
				continue
			}
			remaining := *bucket.RemainingFraction
			winLabel, durMs, rank := normalizeUsageWindow(bucket.Window, bucket.Name, bucket.ID)
			label := winLabel
			if prefix != "" {
				label = prefix + " · " + winLabel
			}
			clamped := 1.0 - remaining
			if clamped < 0.0 {
				clamped = 0.0
			} else if clamped > 1.0 {
				clamped = 1.0
			}
			usedRatio := math.Round(clamped*1e6) / 1e6
			var resetsAt *string
			if bucket.ResetTime != nil {
				if s := strings.TrimSpace(*bucket.ResetTime); s != "" {
					resetsAt = &s
				}
			}
			var id *string
			if bucket.ID != nil {
				if s := strings.TrimSpace(*bucket.ID); s != "" {
					id = &s
				}
			}
			groupWins = append(groupWins, rankedWindow{
				rank: rank,
				idx:  idx,
				win: core.UsageWindow{
					Label:      label,
					UsedRatio:  usedRatio,
					ResetsAt:   resetsAt,
					ID:         id,
					DurationMs: durMs,
				},
			})
		}
		if len(groupWins) == 0 {
			continue
		}
		slices.SortFunc(groupWins, func(a, b rankedWindow) int {
			if a.rank != b.rank {
				if a.rank < b.rank {
					return -1
				}
				return 1
			}
			return a.idx - b.idx
		})
		nonEmptyGroups++
		exhausted := false
		for _, rw := range groupWins {
			if rw.win.UsedRatio >= 1.0 {
				exhausted = true
			}
			windows = append(windows, rw.win)
		}
		if exhausted {
			exhaustedGroups++
		}
	}

	if len(windows) == 0 {
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "quota_unavailable",
		}, nil
	}

	return core.AccountUsage{
		Kind:        core.AccountUsageAvailable,
		RateLimited: nonEmptyGroups > 0 && exhaustedGroups == nonEmptyGroups,
		Windows:     windows,
	}, nil
}

// ReadAccountUsage runs `agy usage --json` in a clean temp directory with
// auto-update disabled and a bounded timeout + process-group reaper.
func ReadAccountUsage(ctx context.Context, binary string) (core.AccountUsage, error) {
	cmd := exec.Command(binary, "usage", "--json")
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), "AGY_CLI_DISABLE_AUTO_UPDATE=1")
	out, err := core.RunOutputWithTimeout(ctx, cmd, usageTimeout, -1)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
			return core.AccountUsage{}, core.NotAvailableError(fmt.Sprintf("cannot start %s: %v", binary, err))
		}
		return core.AccountUsage{}, core.IoError(fmt.Sprintf("failed waiting for antigravity usage query: %v", err))
	}
	if out.TimedOut {
		return core.AccountUsage{}, core.IoError("antigravity did not answer the usage query in time")
	}

	stdout := out.StdoutLossy()
	stderr := out.StderrLossy()
	code, hasCode := out.Code()
	codeDesc := "None"
	if hasCode {
		codeDesc = fmt.Sprintf("Some(%d)", code)
	}

	if strings.TrimSpace(stdout) != "" {
		usage, parseErr := UsageOf(stdout)
		if parseErr == nil {
			if usage.Kind == core.AccountUsageUnsupported && hasAuthHint(stderr) {
				return core.AccountUsage{
					Kind:   core.AccountUsageReauthRequired,
					Reason: "not_authenticated",
				}, nil
			}
			return usage, nil
		}
		if hasAuthHint(stderr) {
			return core.AccountUsage{
				Kind:   core.AccountUsageReauthRequired,
				Reason: "not_authenticated",
			}, nil
		}
		if !out.Success() {
			detail := strings.TrimSpace(stderr)
			if detail == "" {
				return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query failed (exit %s): %v", codeDesc, parseErr))
			}
			return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query failed (exit %s): %s", codeDesc, detail))
		}
		return core.AccountUsage{}, parseErr
	}

	if hasAuthHint(stderr) {
		return core.AccountUsage{
			Kind:   core.AccountUsageReauthRequired,
			Reason: "not_authenticated",
		}, nil
	}
	if !out.Success() {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = "no output"
		}
		return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("antigravity usage query failed (exit %s): %s", codeDesc, detail))
	}
	return core.AccountUsage{
		Kind:   core.AccountUsageUnsupported,
		Reason: "quota_unavailable",
	}, nil
}
