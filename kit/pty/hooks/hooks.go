// Package hooks provides declarative, opt-in scoped terminal hooks (all OFF by
// default) and non-invasive shell integration scripts for zsh, bash, fish, and
// PowerShell (OSC 133 semantic prompt marks & OSC 7 CWD reporting).
package hooks

import (
	"fmt"
	"strings"
)

// HookBadgeItem is a lightweight badge entry for rendering active/desired hooks.
type HookBadgeItem struct {
	ID     string
	Label  string
	Source HookSource
}

// BadgeItemFromInfo converts ActiveHookInfo into a HookBadgeItem.
func BadgeItemFromInfo(info ActiveHookInfo) HookBadgeItem {
	return HookBadgeItem{
		ID:     info.ID,
		Label:  info.Label,
		Source: info.Source,
	}
}

// TerminalHookStatus summarizes active vs desired hooks for a terminal tab.
type TerminalHookStatus struct {
	ActiveHooks    []HookBadgeItem
	DesiredHooks   []HookBadgeItem
	PendingRestart bool
}

// StatusFromResolved builds a TerminalHookStatus comparing active and desired hooks.
func StatusFromResolved(active, desired ResolvedTerminalHooks) TerminalHookStatus {
	activeItems := make([]HookBadgeItem, len(active.Active))
	for i, info := range active.Active {
		activeItems[i] = BadgeItemFromInfo(info)
	}
	desiredItems := make([]HookBadgeItem, len(desired.Active))
	for i, info := range desired.Active {
		desiredItems[i] = BadgeItemFromInfo(info)
	}
	pending := active.WorkspaceRoot != desired.WorkspaceRoot || !templatesEqual(active.Templates, desired.Templates)
	return TerminalHookStatus{
		ActiveHooks:    activeItems,
		DesiredHooks:   desiredItems,
		PendingRestart: pending,
	}
}

func templatesEqual(a, b []TerminalHookTemplate) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Equal(b[i]) {
			return false
		}
	}
	return true
}

// HookToggleAction describes what should happen when a user toggles a hook on a tab.
type HookToggleAction uint8

const (
	HookActionRespawnNow HookToggleAction = iota
	HookActionPendingRestart
)

// ClassifyHookToggleAction returns PendingRestart when a foreground process is
// currently running in an alive terminal, else RespawnNow.
func ClassifyHookToggleAction(alive, hasForegroundProcess bool) HookToggleAction {
	if alive && hasForegroundProcess {
		return HookActionPendingRestart
	}
	return HookActionRespawnNow
}

// HookBadgeLabel formats a compact badge label such as "idegraph" or "idegraph +1".
func HookBadgeLabel(status TerminalHookStatus) (string, bool) {
	var items []HookBadgeItem
	switch {
	case len(status.ActiveHooks) > 0:
		items = status.ActiveHooks
	case status.PendingRestart && len(status.DesiredHooks) > 0:
		items = status.DesiredHooks
	default:
		return "", false
	}
	if len(items) == 0 {
		return "", false
	}
	if len(items) == 1 {
		return items[0].Label, true
	}
	return fmt.Sprintf("%s +%d", items[0].Label, len(items)-1), true
}

// HookNamesCSV formats a comma-separated list of hook labels.
func HookNamesCSV(items []HookBadgeItem) string {
	labels := make([]string, len(items))
	for i, item := range items {
		labels[i] = item.Label
	}
	return strings.Join(labels, ", ")
}
