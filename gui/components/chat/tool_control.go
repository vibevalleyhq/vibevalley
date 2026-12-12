package chat

import (
	"strings"

	"vibevalley.dev/vibevalley/gui/design"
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

var controlActions = map[string]struct{ zh, en string }{
	"computer_permissions": {"检查权限", "Check permissions"},
	"computer_displays":    {"读取显示器", "Read displays"},
	"computer_windows":     {"读取窗口", "Read windows"},
	"computer_ax_snapshot": {"检查控件", "Inspect controls"},
	"computer_screenshot":  {"截取屏幕", "Capture screen"},
	"computer_click":       {"点击", "Click"},
	"computer_move":        {"移动指针", "Move pointer"},
	"computer_scroll":      {"滚动", "Scroll"},
	"computer_type":        {"输入文字", "Type text"},
	"computer_key":         {"按键", "Press key"},
	"computer_kill_switch": {"桌面急停开关", "Emergency stop control"},
	"browser_navigate":     {"打开网页", "Navigate"},
	"browser_snapshot":     {"检查页面", "Inspect page"},
	"browser_click":        {"点击", "Click"},
	"browser_type":         {"输入文字", "Type text"},
	"browser_select":       {"选择选项", "Select option"},
	"browser_scroll":       {"滚动", "Scroll"},
	"browser_press":        {"按键", "Press key"},
	"browser_screenshot":   {"网页截图", "Capture page"},
	"browser_tabs":         {"查看标签页", "List tabs"},
	"browser_tab_open":     {"新建标签页", "Open tab"},
	"browser_tab_switch":   {"切换标签页", "Switch tab"},
	"browser_tab_close":    {"关闭标签页", "Close tab"},
	"browser_console":      {"查看控制台", "Read console"},
	"browser_network":      {"查看网络请求", "Read network requests"},
	"browser_wait":         {"等待页面", "Wait for page"},
}

func controlSummary(name string, zh bool) string {
	scope := design.PickLocale(zh, "桌面", "Desktop")
	if strings.HasPrefix(name, "browser_") {
		scope = design.PickLocale(zh, "浏览器", "Browser")
	}
	action := controlActions[name]
	return scope + " · " + design.PickLocale(zh, action.zh, action.en)
}
