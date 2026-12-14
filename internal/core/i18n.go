package core

import (
	"strings"

	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/locales"
)

// NormalizeLocaleTag canonicalizes "zh"/"zh-CN"/"zh-Hans" -> "zh-Hans" and "en*" -> "en".
func NormalizeLocaleTag(loc string) string {
	low := strings.ToLower(strings.TrimSpace(loc))
	if strings.HasPrefix(low, "en") {
		return "en"
	}
	return "zh-Hans"
}

// SetLocale sets the process-wide default locale ("zh"/"zh-Hans" or "en") used by core projections.
func SetLocale(locale string) {
	game.SetLocale(NormalizeLocaleTag(locale))
}

// Locale returns the current default locale tag ("zh-Hans" or "en").
func Locale() string {
	return game.Locale()
}

func coreMsgs() locales.Messages {
	return locales.In(Locale())
}

func i18nBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// I18nList joins items using the active locale's list separator.
func I18nList(items []string) string {
	return strings.Join(items, coreMsgs().SharedJoinSeparator())
}

func lookInText(key string) string {
	m := coreMsgs()
	switch key {
	case "agent":
		return m.ServerLookInAgent()
	case "channel":
		return m.ServerLookInChannel()
	case "cron":
		return m.ServerLookInCron()
	case "graph":
		return m.ServerLookInGraph()
	case "issue":
		return m.ServerLookInIssue()
	case "library":
		return m.ServerLookInLibrary()
	case "memories":
		return m.ServerLookInMemories()
	case "note":
		return m.ServerLookInNote()
	case "repo":
		return m.ServerLookInRepo()
	case "runtime":
		return m.ServerLookInRuntime()
	case "session":
		return m.ServerLookInSession()
	case "skill":
		return m.ServerLookInSkill()
	case "template":
		return m.ServerLookInTemplate()
	default:
		return key
	}
}

func cronExprFieldText(fieldKey string) string {
	m := coreMsgs()
	switch fieldKey {
	case "0":
		return m.ServerCronExprFields0()
	case "1":
		return m.ServerCronExprFields1()
	case "2":
		return m.ServerCronExprFields2()
	case "3":
		return m.ServerCronExprFields3()
	case "4":
		return m.ServerCronExprFields4()
	default:
		return fieldKey
	}
}

func cronWeekdayText(day int) string {
	m := coreMsgs()
	switch day {
	case 0:
		return m.ServerCronWeekdays0()
	case 1:
		return m.ServerCronWeekdays1()
	case 2:
		return m.ServerCronWeekdays2()
	case 3:
		return m.ServerCronWeekdays3()
	case 4:
		return m.ServerCronWeekdays4()
	case 5:
		return m.ServerCronWeekdays5()
	case 6:
		return m.ServerCronWeekdays6()
	default:
		return ""
	}
}

func sharedStatusText(status string) string {
	m := coreMsgs()
	switch status {
	case "backlog":
		return m.SharedStatusBacklog()
	case "todo":
		return m.SharedStatusTodo()
	case "in_progress":
		return m.SharedStatusInProgress()
	case "in_review":
		return m.SharedStatusInReview()
	case "done":
		return m.SharedStatusDone()
	case "canceled":
		return m.SharedStatusCanceled()
	default:
		return status
	}
}

func sharedPriorityText(priority string) string {
	m := coreMsgs()
	switch priority {
	case "urgent":
		return m.SharedPriorityUrgent()
	case "high":
		return m.SharedPriorityHigh()
	case "medium":
		return m.SharedPriorityMedium()
	case "low":
		return m.SharedPriorityLow()
	default:
		return priority
	}
}

func sharedActionText(action string) string {
	return game.SharedActionText(action)
}

func sharedOutcomeText(outcome string) string {
	m := coreMsgs()
	switch outcome {
	case "completed":
		return m.SharedOutcomeCompleted()
	case "failed":
		return m.SharedOutcomeFailed()
	case "interrupted":
		return m.SharedOutcomeInterrupted()
	default:
		return outcome
	}
}

func sharedDeliveredText(delivered string) string {
	m := coreMsgs()
	switch delivered {
	case "kept":
		return m.SharedDeliveredKept()
	case "merged":
		return m.SharedDeliveredMerged()
	case "none":
		return m.SharedDeliveredNone()
	case "pull_request":
		return m.SharedDeliveredPullRequest()
	case "submitted":
		return m.SharedDeliveredSubmitted()
	default:
		return delivered
	}
}

func sharedCanceledText(canceled string) string {
	m := coreMsgs()
	switch canceled {
	case "dismissed":
		return m.SharedCanceledDismissed()
	case "lost":
		return m.SharedCanceledLost()
	default:
		return canceled
	}
}
