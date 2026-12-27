package chat_test

import (
	"testing"

	"github.com/egoist/mygo/i18n"

	"vibevalley.dev/vibevalley/gui/components/chat"
)

func TestControlToolSummary(t *testing.T) {
	for _, tc := range []struct{ tool, input, zh, en string }{
		{"computer_windows", "{}", "桌面 · 读取窗口", "Desktop · Read windows"},
		{"computer_click", `{"x":521,"y":200}`, "桌面 · 点击", "Desktop · Click"},
		{"vv_call_tool", `{"namespace":"browser","tool":"browser_snapshot","args":{}}`, "浏览器 · 检查页面", "Browser · Inspect page"},
		{"mcp__vv__vv_call_tool", `{"namespace":"computer","tool":"computer_type","args":{"text":"private"}}`, "桌面 · 输入文字", "Desktop · Type text"},
	} {
		pv := chat.BuildToolPreview(chat.ToolStepInput{Tool: tc.tool, Input: tc.input, ActionText: "private", Output: "step result"})
		i18n.SetLocaleFunc(func() string { return "zh-Hans" })
		zh, _ := chat.FormatToolNaturalSummary("private", pv)
		i18n.SetLocaleFunc(func() string { return "en" })
		en, _ := chat.FormatToolNaturalSummary("private", pv)
		if zh != tc.zh || en != tc.en || pv.Title != "" || len(pv.Params) != 0 || pv.Output != "step result" {
			t.Errorf("%s: got %q %q %+v", tc.tool, zh, en, pv)
		}
	}
}
