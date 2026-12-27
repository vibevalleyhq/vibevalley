package chat

import (
	"strings"

	"vibevalley.dev/vibevalley/locales"
)

// The same operation can arrive as a direct tool, Vivian call or namespaced
// MCP call. Never turn gateway arguments or free-form action text into labels.
func controlTool(name string, payload *toolInputPayload) string {
	if name == "vv_call_tool" || strings.HasSuffix(name, "__vv_call_tool") {
		if payload.Namespace != "computer" && payload.Namespace != "browser" {
			return ""
		}
		name = payload.Tool
		if !strings.HasPrefix(name, payload.Namespace+"_") {
			return ""
		}
	}
	if _, ok := controlActions[name]; ok {
		return name
	}
	return ""
}

var controlActions = map[string]func() string{
	"computer_permissions": locales.ChatControlComputerPermissions,
	"computer_displays":    locales.ChatControlComputerDisplays,
	"computer_windows":     locales.ChatControlComputerWindows,
	"computer_ax_snapshot": locales.ChatControlComputerAxSnapshot,
	"computer_screenshot":  locales.ChatControlComputerScreenshot,
	"computer_click":       locales.ChatControlComputerClick,
	"computer_move":        locales.ChatControlComputerMove,
	"computer_scroll":      locales.ChatControlComputerScroll,
	"computer_type":        locales.ChatControlComputerType,
	"computer_key":         locales.ChatControlComputerKey,
	"computer_kill_switch": locales.ChatControlComputerKillSwitch,
	"browser_navigate":     locales.ChatControlBrowserNavigate,
	"browser_snapshot":     locales.ChatControlBrowserSnapshot,
	"browser_click":        locales.ChatControlBrowserClick,
	"browser_type":         locales.ChatControlBrowserType,
	"browser_select":       locales.ChatControlBrowserSelect,
	"browser_scroll":       locales.ChatControlBrowserScroll,
	"browser_press":        locales.ChatControlBrowserPress,
	"browser_screenshot":   locales.ChatControlBrowserScreenshot,
	"browser_tabs":         locales.ChatControlBrowserTabs,
	"browser_tab_open":     locales.ChatControlBrowserTabOpen,
	"browser_tab_switch":   locales.ChatControlBrowserTabSwitch,
	"browser_tab_close":    locales.ChatControlBrowserTabClose,
	"browser_console":      locales.ChatControlBrowserConsole,
	"browser_network":      locales.ChatControlBrowserNetwork,
	"browser_wait":         locales.ChatControlBrowserWait,
}

func controlSummary(name string) string {
	scope := locales.ChatDesktop()
	if strings.HasPrefix(name, "browser_") {
		scope = locales.ChatBrowser()
	}
	return scope + " · " + controlActions[name]()
}
