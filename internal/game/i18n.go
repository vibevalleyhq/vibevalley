package game

import (
	"strings"
	"sync"
	"unicode/utf16"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

var (
	localeMu  sync.RWMutex
	curLocale = "zh-Hans"
)

// SetLocale updates the active locale used by game/farm text projections.
func SetLocale(locale string) {
	tag := strings.TrimSpace(locale)
	switch {
	case strings.HasPrefix(strings.ToLower(tag), "en"):
		tag = "en"
	default:
		tag = "zh-Hans"
	}
	localeMu.Lock()
	curLocale = tag
	localeMu.Unlock()
}

// Locale returns the normalized active locale ("en" or "zh-Hans").
func Locale() string {
	localeMu.RLock()
	l := curLocale
	localeMu.RUnlock()
	return l
}

func coreMsgs() locales.Messages {
	return locales.In(Locale())
}

func openFindings(t *protocol.Issue) int {
	n := 0
	for _, f := range t.Findings {
		if !f.Resolved {
			n++
		}
	}
	return n
}

func jsLen(s string) int {
	n := 0
	for _, r := range s {
		u := utf16.RuneLen(r)
		if u < 0 {
			u = 1
		}
		n += u
	}
	return n
}

func SharedActionText(action string) string {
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
