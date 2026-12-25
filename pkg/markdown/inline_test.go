package markdown

import (
	"encoding/json"
	"reflect"
	"testing"
)

func textSpan(s string, marks ...InlineMark) InlineSpan {
	return InlineSpan{Kind: SpanText, Text: s, Marks: marks}
}

func plainSpan(s string) InlineSpan {
	return InlineSpan{Kind: SpanText, Text: s}
}

func TestInlineHandlesEmptyPlainAndHardBreaks(t *testing.T) {
	if got := ParseInlineSpans(""); len(got) != 0 {
		t.Fatalf("expected empty, got %+v", got)
	}
	if got := ParseInlineSpans("Hello VibeValley"); !reflect.DeepEqual(got, []InlineSpan{plainSpan("Hello VibeValley")}) {
		t.Fatalf("unexpected plain: %+v", got)
	}
	wantBreaks := []InlineSpan{plainSpan("a"), {Kind: SpanHardBreak}, {Kind: SpanHardBreak}, plainSpan("b")}
	if got := ParseInlineSpans("a\n\nb"); !reflect.DeepEqual(got, wantBreaks) {
		t.Fatalf("unexpected breaks: %+v", got)
	}
	wantCRLF := []InlineSpan{plainSpan("line1"), {Kind: SpanHardBreak}, plainSpan("line2")}
	if got := ParseInlineSpans("line1\r\nline2"); !reflect.DeepEqual(got, wantCRLF) {
		t.Fatalf("unexpected crlf: %+v", got)
	}
}

func TestInlineIssue333UnclosedBoldWithNestedItalicAndBold(t *testing.T) {
	src := "**未闭合的粗体、*斜体里有 **粗体** 嵌套*"
	spans := ParseInlineSpans(src)
	want := []InlineSpan{
		plainSpan("**未闭合的粗体、"),
		textSpan("斜体里有 ", italicMark()),
		textSpan("粗体", boldMark(), italicMark()),
		textSpan(" 嵌套", italicMark()),
	}
	if !reflect.DeepEqual(spans, want) {
		t.Fatalf("got %+v\nwant %+v", spans, want)
	}
	if got := spansPlainText(spans); got != "**未闭合的粗体、斜体里有 粗体 嵌套" {
		t.Fatalf("unexpected plain text: %q", got)
	}
}

func TestInlineNestedBoldItalicTripleAndStrike(t *testing.T) {
	cases := []struct {
		src  string
		want []InlineSpan
	}{
		{
			"**bold *nested italic* end**",
			[]InlineSpan{
				textSpan("bold ", boldMark()),
				textSpan("nested italic", boldMark(), italicMark()),
				textSpan(" end", boldMark()),
			},
		},
		{
			"*italic **nested bold** end*",
			[]InlineSpan{
				textSpan("italic ", italicMark()),
				textSpan("nested bold", boldMark(), italicMark()),
				textSpan(" end", italicMark()),
			},
		},
		{
			"***bold and italic***",
			[]InlineSpan{textSpan("bold and italic", boldMark(), italicMark())},
		},
		{
			"***bold** and italic*",
			[]InlineSpan{
				textSpan("bold", boldMark(), italicMark()),
				textSpan(" and italic", italicMark()),
			},
		},
		{
			"***italic* and bold**",
			[]InlineSpan{
				textSpan("italic", boldMark(), italicMark()),
				textSpan(" and bold", boldMark()),
			},
		},
		{
			"~~strike **bold** and *em*~~",
			[]InlineSpan{
				textSpan("strike ", strikeMark()),
				textSpan("bold", boldMark(), strikeMark()),
				textSpan(" and ", strikeMark()),
				textSpan("em", strikeMark(), italicMark()),
			},
		},
		{
			"takes ~5ms (10~20MB)",
			[]InlineSpan{plainSpan("takes ~5ms (10~20MB)")},
		},
	}

	for _, tc := range cases {
		if got := ParseInlineSpans(tc.src); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("ParseInlineSpans(%q):\ngot  %+v\nwant %+v", tc.src, got, tc.want)
		}
	}
}

func TestInlineCodeProtectsInnerSyntaxAndNestsInsideMarks(t *testing.T) {
	src := "Use `[[note:id|title]]`, `#99`, and `**not bold**` inside **code**."
	want := []InlineSpan{
		plainSpan("Use "),
		textSpan("[[note:id|title]]", codeMark()),
		plainSpan(", "),
		textSpan("#99", codeMark()),
		plainSpan(", and "),
		textSpan("**not bold**", codeMark()),
		plainSpan(" inside "),
		textSpan("code", boldMark()),
		plainSpan("."),
	}
	if got := ParseInlineSpans(src); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	boldCode := "**机器 1 条命令退出码 `0`**：`build`"
	wantBoldCode := []InlineSpan{
		textSpan("机器 1 条命令退出码 ", boldMark()),
		textSpan("0", boldMark(), codeMark()),
		plainSpan("："),
		textSpan("build", codeMark()),
	}
	if got := ParseInlineSpans(boldCode); !reflect.DeepEqual(got, wantBoldCode) {
		t.Fatalf("boldCode got %+v\nwant %+v", got, wantBoldCode)
	}

	if got := ParseInlineSpans("Run ``a ` b`` now"); !reflect.DeepEqual(got, []InlineSpan{plainSpan("Run "), textSpan("a ` b", codeMark()), plainSpan(" now")}) {
		t.Fatalf("multi-backtick got %+v", got)
	}
	if got := ParseInlineSpans("unclosed `` ticks"); !reflect.DeepEqual(got, []InlineSpan{plainSpan("unclosed `` ticks")}) {
		t.Fatalf("unclosed ticks got %+v", got)
	}
}

func TestInlineLinksMathImagesWikilinksAndRefs(t *testing.T) {
	linkSpans := ParseInlineSpans("Read [**bold** `api`](https://vibevalley.dev/docs#top) today")
	href := "https://vibevalley.dev/docs#top"
	wantLink := []InlineSpan{
		plainSpan("Read "),
		textSpan("bold", linkMark(href), boldMark()),
		textSpan(" ", linkMark(href)),
		textSpan("api", linkMark(href), codeMark()),
		plainSpan(" today"),
	}
	if !reflect.DeepEqual(linkSpans, wantLink) {
		t.Fatalf("linkSpans got %+v\nwant %+v", linkSpans, wantLink)
	}

	wikiHref := "https://en.wikipedia.org/wiki/Rust_(programming_language)"
	if got := ParseInlineSpans("[Rust](" + wikiHref + ")"); !reflect.DeepEqual(got, []InlineSpan{textSpan("Rust", linkMark(wikiHref))}) {
		t.Fatalf("balanced parens link got %+v", got)
	}

	// Inline math + currency protection + inline images.
	mathSpans := ParseInlineSpans("Energy $E = mc^2$ costs $5 and $10, display $$a+b$$, pic ![Logo](https://x.dev/a.png)")
	wantMath := []InlineSpan{
		plainSpan("Energy "),
		{Kind: SpanMath, Text: "E = mc^2", Display: false},
		plainSpan(" costs $5 and $10, display "),
		{Kind: SpanMath, Text: "a+b", Display: true},
		plainSpan(", pic "),
		{Kind: SpanImage, Alt: "Logo", URL: "https://x.dev/a.png"},
	}
	if !reflect.DeepEqual(mathSpans, wantMath) {
		t.Fatalf("math/image got %+v\nwant %+v", mathSpans, wantMath)
	}
	if rt := spansToMarkdown(mathSpans); rt != "Energy $E = mc^2$ costs $5 and $10, display $$a+b$$, pic ![Logo](https://x.dev/a.png)" {
		t.Fatalf("math/image roundtrip mismatch: %q", rt)
	}

	// Wikilinks and #123 boundaries.
	refSrc := "Open [[note:n1|Spec]], ![[issue:i2|Bug]], [[#42]], （#54）, #166/#169, #172、#173, 中文后紧跟#1, and https://x.dev/#99."
	spans := ParseInlineSpans(refSrc)
	var refs []InlineRef
	for _, s := range spans {
		if s.Kind == SpanRef && s.Target != nil {
			refs = append(refs, *s.Target)
		}
	}
	wantRefs := []InlineRef{
		{Kind: RefNote, ID: "n1", Label: "Spec", Raw: "[[note:n1|Spec]]"},
		{Kind: RefIssue, ID: "i2", Label: "Bug", Embed: true, Raw: "![[issue:i2|Bug]]"},
		{Kind: RefIssueNumber, ID: "42", Label: "#42", Raw: "[[#42]]"},
		{Kind: RefIssueNumber, ID: "54", Label: "#54", Raw: "#54"},
		{Kind: RefIssueNumber, ID: "166", Label: "#166", Raw: "#166"},
		{Kind: RefIssueNumber, ID: "169", Label: "#169", Raw: "#169"},
		{Kind: RefIssueNumber, ID: "172", Label: "#172", Raw: "#172"},
		{Kind: RefIssueNumber, ID: "173", Label: "#173", Raw: "#173"},
	}
	if !reflect.DeepEqual(refs, wantRefs) {
		t.Fatalf("refs got %+v\nwant %+v", refs, wantRefs)
	}
	if got := spansToMarkdown(spans); got != refSrc {
		t.Fatalf("roundtrip mismatch:\ngot  %q\nwant %q", got, refSrc)
	}
}

func TestInlineCrossingDelimitersEscapesAndJSONRoundTrip(t *testing.T) {
	if got := ParseInlineSpans("**a ~~b** c~~"); !reflect.DeepEqual(got, []InlineSpan{textSpan("a ~~b", boldMark()), plainSpan(" c~~")}) {
		t.Fatalf("crossing delimiters got %+v", got)
	}
	if got := ParseInlineSpans("**a *b**"); !reflect.DeepEqual(got, []InlineSpan{plainSpan("*"), textSpan("a b", italicMark())}) {
		t.Fatalf("delimiter split got %+v", got)
	}
	if got := ParseInlineSpans("a*b**c*"); !reflect.DeepEqual(got, []InlineSpan{plainSpan("a"), textSpan("b**c", italicMark())}) {
		t.Fatalf("rule of three got %+v", got)
	}
	if got := ParseInlineSpans(`\*literal\* and \` + "`not code" + `\` + "`"); !reflect.DeepEqual(got, []InlineSpan{plainSpan("*literal* and `not code`")}) {
		t.Fatalf("escapes got %+v", got)
	}
	if got := ParseInlineSpans(`C:\Users\demo`); !reflect.DeepEqual(got, []InlineSpan{plainSpan(`C:\Users\demo`)}) {
		t.Fatalf("non-punct backslash got %+v", got)
	}

	samples := []string{
		"统一 **Block Doc** 与 `bg-page` 及 ~~旧版~~ 和 *斜体*",
		"**bold *nested italic* end**",
		"Read [design doc](https://vibevalley.dev/docs#top) before shipping",
		"Keep **[[note:n1|Spec]]** bold",
		"Run ``a ` b`` now",
		"Line 1\nLine 2\n\nLine 4",
	}
	for _, sample := range samples {
		spans := ParseInlineSpans(sample)
		if rt := spansToMarkdown(spans); rt != sample {
			t.Fatalf("roundtrip failed for %q: got %q", sample, rt)
		}
		raw, err := json.Marshal(spans)
		if err != nil {
			t.Fatalf("json.Marshal(%q): %v", sample, err)
		}
		var decoded []InlineSpan
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("json.Unmarshal(%q): %v", sample, err)
		}
		if !reflect.DeepEqual(decoded, spans) {
			t.Fatalf("json roundtrip mismatch for %q:\ngot  %+v\nwant %+v", sample, decoded, spans)
		}
	}

	synthetic := InlineRef{Kind: RefNote, ID: "n7", Label: "Architecture"}
	if got := synthetic.ToMarkdown(); got != "[[note:n7|Architecture]]" {
		t.Fatalf("synthetic ToMarkdown: %q", got)
	}
}
