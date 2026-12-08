package core

import (
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/locales"
)

var (
	localeMu  sync.RWMutex
	curLocale = "zh-Hans"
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
	tag := NormalizeLocaleTag(locale)
	localeMu.Lock()
	curLocale = tag
	localeMu.Unlock()
}

// Locale returns the current default locale tag ("zh-Hans" or "en").
func Locale() string {
	localeMu.RLock()
	l := curLocale
	localeMu.RUnlock()
	return l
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
	m := coreMsgs()
	switch action {
	case "edit_file":
		return m.SharedActionEditFile()
	case "mcp":
		return m.SharedActionMcp()
	case "none":
		return m.SharedActionNone()
	case "other":
		return m.SharedActionOther()
	case "read_file":
		return m.SharedActionReadFile()
	case "run_command":
		return m.SharedActionRunCommand()
	case "search":
		return m.SharedActionSearch()
	case "speaking_text":
		return m.SharedActionSpeakingText()
	case "thinking":
		return m.SharedActionThinking()
	case "wait":
		return m.SharedActionWait()
	case "web":
		return m.SharedActionWeb()
	default:
		return action
	}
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

func gameDailyTexts(key string) (title, detail string) {
	m := coreMsgs()
	switch key {
	case "clean_harvest":
		return m.ServerGameDailyCleanHarvestTitle(), m.ServerGameDailyCleanHarvestDetail()
	case "milestone_done":
		return m.ServerGameDailyMilestoneDoneTitle(), m.ServerGameDailyMilestoneDoneDetail()
	case "reviews_completed":
		return m.ServerGameDailyReviewsCompletedTitle(), m.ServerGameDailyReviewsCompletedDetail()
	case "tests_passed":
		return m.ServerGameDailyTestsPassedTitle(), m.ServerGameDailyTestsPassedDetail()
	default:
		return key, key
	}
}

func gameShopItemTitle(id string) string {
	m := coreMsgs()
	switch id {
	case "deco_bamboo_grove":
		return m.ServerGameShopItemsDecoBambooGroveTitle()
	case "deco_flower_border":
		return m.ServerGameShopItemsDecoFlowerBorderTitle()
	case "deco_painted_boat":
		return m.ServerGameShopItemsDecoPaintedBoatTitle()
	case "deco_rockery":
		return m.ServerGameShopItemsDecoRockeryTitle()
	case "deco_stone_lantern":
		return m.ServerGameShopItemsDecoStoneLanternTitle()
	case "deco_weeping_willow":
		return m.ServerGameShopItemsDecoWeepingWillowTitle()
	case "tmpl_edge_hardening":
		return m.ServerGameShopItemsTmplEdgeHardeningTitle()
	case "tmpl_perf_profile":
		return m.ServerGameShopItemsTmplPerfProfileTitle()
	case "tmpl_regression_guard":
		return m.ServerGameShopItemsTmplRegressionGuardTitle()
	case "tmpl_security_audit":
		return m.ServerGameShopItemsTmplSecurityAuditTitle()
	case "tmpl_subsystem_docs":
		return m.ServerGameShopItemsTmplSubsystemDocsTitle()
	default:
		return id
	}
}

func gameShopItemDetail(id string) string {
	m := coreMsgs()
	switch id {
	case "deco_bamboo_grove":
		return m.ServerGameShopItemsDecoBambooGroveDetail()
	case "deco_flower_border":
		return m.ServerGameShopItemsDecoFlowerBorderDetail()
	case "deco_painted_boat":
		return m.ServerGameShopItemsDecoPaintedBoatDetail()
	case "deco_rockery":
		return m.ServerGameShopItemsDecoRockeryDetail()
	case "deco_stone_lantern":
		return m.ServerGameShopItemsDecoStoneLanternDetail()
	case "deco_weeping_willow":
		return m.ServerGameShopItemsDecoWeepingWillowDetail()
	case "tmpl_edge_hardening":
		return m.ServerGameShopItemsTmplEdgeHardeningDetail()
	case "tmpl_perf_profile":
		return m.ServerGameShopItemsTmplPerfProfileDetail()
	case "tmpl_regression_guard":
		return m.ServerGameShopItemsTmplRegressionGuardDetail()
	case "tmpl_security_audit":
		return m.ServerGameShopItemsTmplSecurityAuditDetail()
	case "tmpl_subsystem_docs":
		return m.ServerGameShopItemsTmplSubsystemDocsDetail()
	default:
		return id
	}
}

func gameShopItemDoneRaw(id string) string {
	m := coreMsgs()
	switch id {
	case "tmpl_edge_hardening":
		return m.ServerGameShopItemsTmplEdgeHardeningDone("{test}", "{lint}")
	case "tmpl_perf_profile":
		return m.ServerGameShopItemsTmplPerfProfileDone("{test}")
	case "tmpl_regression_guard":
		return m.ServerGameShopItemsTmplRegressionGuardDone("{test}", "{lint}")
	case "tmpl_security_audit":
		return m.ServerGameShopItemsTmplSecurityAuditDone("{test}")
	case "tmpl_subsystem_docs":
		return m.ServerGameShopItemsTmplSubsystemDocsDone()
	default:
		return ""
	}
}

func templateCommandFallback(name string) (string, bool) {
	m := coreMsgs()
	switch name {
	case "test":
		return m.ServerIssueTemplateCommandsTest(), true
	case "lint":
		return m.ServerIssueTemplateCommandsLint(), true
	case "build":
		return m.ServerIssueTemplateCommandsBuild(), true
	default:
		return "", false
	}
}
