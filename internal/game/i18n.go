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

// IsHired reports whether session is an issue-board worker.
func IsHired(session protocol.Session) bool {
	return session.IsBoardWorker()
}

// IsFarmWorker reports whether session occupies a farm station/plot.
func IsFarmWorker(session protocol.Session) bool {
	return session.IsBoardWorker() || session.IsDirectTalker()
}

// FarmOf returns the farm/repo bucket key for a Session.
func FarmOf(h protocol.Session) string {
	if r, ok := h.RepoName(); ok {
		return r
	}
	return ""
}

func plotKeyOf(h protocol.Session, issue *protocol.Issue) string {
	if issue != nil {
		return issue.Id
	}
	return h.Id
}

func sessionIssuesMap(issues []protocol.Issue) map[string]*protocol.Issue {
	m := make(map[string]*protocol.Issue, len(issues))
	for i := range issues {
		iss := &issues[i]
		for _, a := range iss.Assignments {
			for _, exec := range a.Executions {
				if _, exists := m[exec.Session]; !exists {
					m[exec.Session] = iss
				}
			}
		}
	}
	return m
}

func sessionOf(state *protocol.SpaceState, id string) *protocol.Session {
	for i := range state.Sessions {
		if state.Sessions[i].Id == id {
			return &state.Sessions[i]
		}
	}
	return nil
}

func sessionOnIssue(state *protocol.SpaceState, issueId string) *protocol.Session {
	var item *protocol.Issue
	for i := range state.Issues {
		if state.Issues[i].Id == issueId {
			item = &state.Issues[i]
			break
		}
	}
	if item == nil {
		return nil
	}
	var on *protocol.Session
	for _, a := range item.Assignments {
		for _, exec := range a.Executions {
			if h := sessionOf(state, exec.Session); h != nil && !h.IsReadonlyIssueHelper() {
				if on == nil || h.HiredAt >= on.HiredAt {
					on = h
				}
			}
		}
	}
	return on
}

func ActorRoleOf(actor protocol.Actor) *protocol.AgentRole {
	if actor.Kind == protocol.ActorKindAgent && actor.Role != nil {
		r := *actor.Role
		return &r
	}
	return nil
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

type DagNode struct {
	Id    string
	After []string
}

func dagLayers(nodes []DagNode) [][]string {
	known := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		known[n.Id] = true
	}
	depth := make(map[string]int, len(nodes))
	changed := true
	for pass := 0; changed && pass <= len(nodes); pass++ {
		changed = false
		for _, n := range nodes {
			if _, ok := depth[n.Id]; ok {
				continue
			}
			d := 0
			ready := true
			for _, x := range n.After {
				if !known[x] || x == n.Id {
					continue
				}
				nd, ok := depth[x]
				if !ok {
					ready = false
					break
				}
				if nd+1 > d {
					d = nd + 1
				}
			}
			if ready {
				depth[n.Id] = d
				changed = true
			}
		}
	}
	var layers [][]string
	for _, n := range nodes {
		d, ok := depth[n.Id]
		if !ok {
			continue
		}
		for len(layers) <= d {
			layers = append(layers, nil)
		}
		layers[d] = append(layers[d], n.Id)
	}
	var out [][]string
	for _, l := range layers {
		if len(l) > 0 {
			out = append(out, l)
		}
	}
	return out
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
