package pinyin

import (
	"strings"
	"testing"
)

func TestPinyinReadingsAndLookup(t *testing.T) {
	// Direct CJK table lookup (polyphone primary-first order).
	rd := LookupReadings('重')
	if rd.IsEmpty() || rd.Len() < 2 {
		t.Fatalf("expected polyphone readings for '重', got %v", rd.Slice())
	}
	first, ok := rd.First()
	if !ok || first != "zhong" {
		t.Fatalf("expected primary reading 'zhong' for '重', got %q (%v)", first, ok)
	}
	if !rd.Contains("chong") {
		t.Fatalf("expected 'chong' in readings for '重', got %v", rd.Slice())
	}

	// Supplementary ideograph `〇` (U+3007).
	ling := LookupReadings('〇')
	if !ling.Contains("ling") {
		t.Fatalf("expected 'ling' for '〇', got %v", ling.Slice())
	}

	// ü -> v normalization in table (`绿` -> lv/lu, `女` -> nv).
	if !LookupReadings('女').Contains("nv") {
		t.Fatalf("expected 'nv' for '女', got %v", LookupReadings('女').Slice())
	}

	// Non-CJK returns empty.
	if HasPinyin('A') || !LookupReadings('A').IsEmpty() {
		t.Fatalf("expected ASCII 'A' to have no pinyin")
	}
}

func TestPinyinInitialsFullAndNormalize(t *testing.T) {
	if got := Initials("中文测试"); got != "zwcs" {
		t.Fatalf("Initials(中文测试) = %q, want zwcs", got)
	}
	if got := Initials("AI 帮工"); got != "aibg" {
		t.Fatalf("Initials(AI 帮工) = %q, want aibg", got)
	}
	if got := FullPinyin("中文"); got != "zhongwen" {
		t.Fatalf("FullPinyin(中文) = %q, want zhongwen", got)
	}
	if got := FullPinyin("VibeValley 工单"); got != "vibevalleygongdan" {
		t.Fatalf("FullPinyin(VibeValley 工单) = %q, want vibevalleygongdan", got)
	}
	if got := NormalizeQuery(" Lǚ Yóu "); got != "lvyou" {
		t.Fatalf("NormalizeQuery(' Lǚ Yóu ') = %q, want lvyou", got)
	}
}

func TestMatchPinyinSemantics(t *testing.T) {
	m := NewMatcher()

	cases := []struct {
		text  string
		query string
		want  bool
	}{
		{"中文测试", "", true},
		{"", "a", false},
		{"Hello World", "world", true},
		{"中文 测试", "zwcs", true},
		{"中文", "zw", true},
		{"中文", "zh", true},
		{"中文", "zhongw", true},
		{"中文", "zhongwen", true},
		{"工单列表", "gongd", true},
		{"AI帮工", "ai帮g", true},
		{"重启服务", "chongqi", true},
		{"重要任务", "zhongyao", true},
		{"银行账户", "yinhang", true},
		{"行动计划", "xingdong", true},
		{"绿色森林", "lvse", true},
		{"绿色森林", "lǜsè", true},
		{"二〇二六", "erling", true},
		{"中文测试", "xyz", false},
		{"pure ascii", "xyz", false},
		// Long query (>64 runes) exercising heap DP allocation path.
		{strings.Repeat("中", 70), strings.Repeat("z", 70), true},
		{strings.Repeat("中", 70), strings.Repeat("z", 69) + "x", false},
	}

	for _, tc := range cases {
		if got := m.Match(tc.text, tc.query); got != tc.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tc.text, tc.query, got, tc.want)
		}
	}

	if !m.MatchAny([]string{"登录页", "设置中心"}, "szzx") {
		t.Fatalf("expected MatchAny to match '设置中心' with 'szzx'")
	}
	if m.MatchAny([]string{"登录页", "设置中心"}, "nomatch") {
		t.Fatalf("expected MatchAny not to match 'nomatch'")
	}
}

func TestPinyinBoundaryRunesAndMultiReadingDisambiguation(t *testing.T) {
	if !Match("成长记录", "chengzhang") || !Match("长城", "changcheng") {
		t.Fatalf("polyphone 长 failed disambiguation")
	}
	if !Match("绿茶", "lǜ chá") {
		t.Fatalf("tone-marked pinyin query failed")
	}
	if !Match("", "") || Match("", "a") {
		t.Fatalf("empty string semantics violated")
	}
}
