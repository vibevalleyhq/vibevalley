package termvt

import (
	"strings"
	"time"
	"unicode"
)

// RunningState classifies how actively a terminal is executing work.
type RunningState uint8

const (
	StateIdle RunningState = iota
	StateReady
	StateWorking
)

// TerminalStatus summarizes detected activity and coding-agent identity.
type TerminalStatus struct {
	State RunningState
	Agent string
	Label string
}

// IdleStatus returns an idle TerminalStatus.
func IdleStatus() TerminalStatus {
	return TerminalStatus{State: StateIdle}
}

// IsCodingAgent reports whether the detected agent is a coding agent (non-empty and != "cmd").
func (s TerminalStatus) IsCodingAgent() bool {
	return s.Agent != "" && s.Agent != "cmd"
}

// AgentDisplayName returns the canonical display name for a coding agent identifier.
func AgentDisplayName(agent, label string) string {
	switch agent {
	case "antigravity":
		return "Antigravity"
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "opencode":
		return "OpenCode"
	case "cursor":
		return "Cursor"
	case "kimi":
		return "Kimi"
	case "pi":
		return "Pi"
	case "grok":
		return "Grok"
	default:
		if trimmed := strings.TrimSpace(label); trimmed != "" {
			return trimmed
		}
		return agent
	}
}

// ActiveOutputWindow is the window during which PTY output treats an interactive
// agent/TUI as actively working rather than sitting idle at its input prompt.
const ActiveOutputWindow = 3 * time.Second

const keystrokeEchoWindow = 300 * time.Millisecond

// AgentTurnNotice identifies a completed coding-agent turn.
type AgentTurnNotice struct {
	Agent string
	Label string
}

// AgentTurnTracker tracks coding-agent turn boundaries from input, output, bell,
// idle settlement, and OSC 133 command completion.
type AgentTurnTracker struct {
	turnActive           bool
	lastNonSubmitInputAt *time.Time
	notifiedForTurn      bool
}

// OnInput records user keystroke or submission input at timestamp now.
func (t *AgentTurnTracker) OnInput(isSubmit bool, now time.Time) {
	if isSubmit {
		t.lastNonSubmitInputAt = nil
		t.notifiedForTurn = false
	} else {
		ts := now
		t.lastNonSubmitInputAt = &ts
	}
}

// OnOutput updates turn activity upon PTY output at timestamp now.
func (t *AgentTurnTracker) OnOutput(status TerminalStatus, now time.Time) {
	if !status.IsCodingAgent() {
		t.turnActive = false
		t.notifiedForTurn = false
		return
	}
	if status.State == StateWorking {
		isLocalEcho := !t.turnActive &&
			t.lastNonSubmitInputAt != nil &&
			now.Sub(*t.lastNonSubmitInputAt) < keystrokeEchoWindow
		if !isLocalEcho {
			t.turnActive = true
			t.notifiedForTurn = false
		}
	}
}

// OnBell emits a turn completion notice if a coding agent rang the bell while working.
func (t *AgentTurnTracker) OnBell(status TerminalStatus) *AgentTurnNotice {
	if status.IsCodingAgent() && (t.turnActive || status.State == StateWorking) && !t.notifiedForTurn {
		t.notifiedForTurn = true
		t.turnActive = false
		return turnNotice(status)
	}
	return nil
}

// OnSettled emits a notice when a coding agent transitions from Working to Ready.
func (t *AgentTurnTracker) OnSettled(previous, current TerminalStatus) *AgentTurnNotice {
	if !current.IsCodingAgent() {
		t.turnActive = false
		t.notifiedForTurn = false
		return nil
	}
	if previous.State == StateWorking && current.State == StateReady && t.turnActive && !t.notifiedForTurn {
		t.notifiedForTurn = true
		t.turnActive = false
		return turnNotice(current)
	}
	return nil
}

// OnCommandFinished emits a notice if an active coding-agent command finished.
func (t *AgentTurnTracker) OnCommandFinished(previous TerminalStatus) *AgentTurnNotice {
	var notice *AgentTurnNotice
	if previous.IsCodingAgent() && t.turnActive && !t.notifiedForTurn {
		notice = turnNotice(previous)
	}
	t.turnActive = false
	t.notifiedForTurn = notice != nil
	return notice
}

// Reset clears tracker state.
func (t *AgentTurnTracker) Reset() {
	t.turnActive = false
	t.lastNonSubmitInputAt = nil
	t.notifiedForTurn = false
}

func turnNotice(status TerminalStatus) *AgentTurnNotice {
	if status.Agent == "" {
		return nil
	}
	label := status.Label
	if label == "" {
		label = status.Agent
	}
	return &AgentTurnNotice{Agent: status.Agent, Label: label}
}

// CoalesceTermEvents collapses redundant EventDirty frames in a burst into at
// most one EventDirty at the end while preserving semantic events in order.
func CoalesceTermEvents(events []TermEvent) []TermEvent {
	out := make([]TermEvent, 0, len(events))
	sawDirty := false
	for _, ev := range events {
		if ev.Kind == EventDirty {
			sawDirty = true
		} else {
			out = append(out, ev)
		}
	}
	if sawDirty {
		out = append(out, TermEvent{Kind: EventDirty})
	}
	return out
}

// FirstCommandToken returns the first non-wrapper executable basename of cmd.
func FirstCommandToken(cmd string) string {
	for _, tok := range strings.Fields(cmd) {
		if strings.Contains(tok, "=") || tok == "sudo" || tok == "env" || tok == "npx" {
			continue
		}
		if idx := strings.LastIndexByte(tok, '/'); idx >= 0 {
			return tok[idx+1:]
		}
		return tok
	}
	return ""
}

// LooksLikeShellPrompt reports whether line ends with a common shell prompt glyph.
func LooksLikeShellPrompt(line string) bool {
	return strings.HasSuffix(line, "%") ||
		strings.HasSuffix(line, "$") ||
		strings.HasSuffix(line, "#") ||
		strings.HasSuffix(line, "❯") ||
		strings.HasSuffix(line, "➜")
}

// DetectAgentToken detects a known coding-agent identifier token in text.
func DetectAgentToken(text string) string {
	lower := strings.ToLower(text)
	words := strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
	})
	for _, word := range words {
		switch word {
		case "antigravity", "antigravity-cli", "agy":
			return "antigravity"
		case "codex", "codex-cli":
			return "codex"
		case "claude", "claude-code":
			return "claude"
		case "opencode":
			return "opencode"
		case "gemini", "gemini-cli":
			return "gemini"
		case "cursor", "cursor-agent":
			return "cursor"
		case "kimi", "kimi-cli":
			return "kimi"
		case "pi", "pi-cli":
			return "pi"
		case "grok", "grok-cli":
			return "grok"
		}
	}
	return ""
}

func matchesInlineCLI(line, cli string) bool {
	if line == cli {
		return true
	}
	if strings.HasPrefix(line, cli) && len(line) > len(cli) && isASCIIWhitespace(line[len(cli)]) {
		return true
	}
	for _, prefix := range []string{"% ", "$ ", "❯ ", "➜ "} {
		if pos := strings.Index(line, prefix); pos >= 0 {
			rest := line[pos+len(prefix):]
			if rest == cli || (strings.HasPrefix(rest, cli) && len(rest) > len(cli) && isASCIIWhitespace(rest[len(cli)])) {
				return true
			}
		}
	}
	return false
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

// DetectInlineAgent scans lowercased inline terminal lines for known agent banners/CLIs.
func DetectInlineAgent(lines []string) string {
	for _, line := range lines {
		if strings.Contains(line, "antigravity") || matchesInlineCLI(line, "agy") {
			return "antigravity"
		}
		if strings.Contains(line, "openai codex") || matchesInlineCLI(line, "codex") {
			return "codex"
		}
		if strings.Contains(line, "claude code") || matchesInlineCLI(line, "claude") {
			return "claude"
		}
		if strings.Contains(line, "opencode") {
			return "opencode"
		}
		if strings.Contains(line, "cursor-agent") || matchesInlineCLI(line, "cursor") {
			return "cursor"
		}
		if strings.Contains(line, "kimi-cli") || matchesInlineCLI(line, "kimi") {
			return "kimi"
		}
		if matchesInlineCLI(line, "pi") {
			return "pi"
		}
		if matchesInlineCLI(line, "grok") {
			return "grok"
		}
	}
	return ""
}

// ClassifyTerminalStatus infers TerminalStatus from process, OSC title, alt screen, and output recency.
func ClassifyTerminalStatus(
	exited bool,
	runningCommand string,
	program string,
	title string,
	altScreen bool,
	altLines []string,
	inlineLines []string,
	isIdlePrompt bool,
	recentOutput bool,
) TerminalStatus {
	if exited {
		return IdleStatus()
	}
	interactiveState := StateReady
	if recentOutput {
		interactiveState = StateWorking
	}

	if runningCommand != "" {
		if agent := DetectAgentToken(runningCommand); agent != "" {
			return TerminalStatus{State: interactiveState, Agent: agent, Label: agent}
		}
		head := FirstCommandToken(runningCommand)
		if head == "" {
			head = runningCommand
		}
		state := StateWorking
		if altScreen {
			state = interactiveState
		}
		return TerminalStatus{State: state, Agent: "cmd", Label: head}
	}

	if program != "" {
		if agent := DetectAgentToken(program); agent != "" {
			return TerminalStatus{State: interactiveState, Agent: agent, Label: agent}
		}
	}

	if title != "" {
		if agent := DetectAgentToken(title); agent != "" {
			return TerminalStatus{State: interactiveState, Agent: agent, Label: agent}
		}
	}

	if altScreen {
		for _, line := range altLines {
			if agent := DetectAgentToken(line); agent != "" {
				return TerminalStatus{State: interactiveState, Agent: agent, Label: agent}
			}
		}
		label := "running"
		if trimmed := strings.TrimSpace(title); trimmed != "" && !IsDefaultTitle(trimmed) {
			label = trimmed
		}
		return TerminalStatus{State: interactiveState, Agent: "cmd", Label: label}
	}

	if !isIdlePrompt {
		if agent := DetectInlineAgent(inlineLines); agent != "" {
			return TerminalStatus{State: interactiveState, Agent: agent, Label: agent}
		}
	}

	return IdleStatus()
}

// ClassifyBusyLabel computes a human-readable busy indicator label for tab close guards.
func ClassifyBusyLabel(
	alive bool,
	hasForegroundProcess bool,
	runningCommand string,
	status TerminalStatus,
	oscTitle string,
	fallbackLabel string,
) (string, bool) {
	if !alive {
		return "", false
	}
	trimmedCmd := strings.TrimSpace(runningCommand)
	activeStatus := status.State != StateIdle
	if !hasForegroundProcess && trimmedCmd == "" && !activeStatus {
		return "", false
	}
	if status.IsCodingAgent() && status.Agent != "" {
		lbl := status.Label
		if lbl == "" {
			lbl = status.Agent
		}
		return AgentDisplayName(status.Agent, lbl), true
	}
	if trimmedCmd != "" {
		return trimmedCmd, true
	}
	if t := strings.TrimSpace(oscTitle); t != "" && !IsDefaultTitle(t) {
		return t, true
	}
	if l := strings.TrimSpace(status.Label); l != "" && l != "running" {
		return l, true
	}
	if fb := strings.TrimSpace(fallbackLabel); fb != "" {
		return fb, true
	}
	return "shell", true
}
