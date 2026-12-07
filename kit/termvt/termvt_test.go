package termvt

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rivo/uniseg"
)

func testTheme() Theme {
	var ansiColors [16]Rgb
	for i := range 16 {
		ansiColors[i] = Rgb{R: uint8(i + 1), G: 100, B: 100}
	}
	return Theme{
		Foreground: Rgb{R: 200, G: 200, B: 200},
		Background: Rgb{R: 10, G: 10, B: 10},
		Cursor:     Rgb{R: 255, G: 255, B: 255},
		Selection:  Rgb{R: 50, G: 80, B: 120},
		Ansi:       ansiColors,
	}
}

func frameLines(f Frame) []string {
	out := make([]string, len(f.Rows))
	for i, row := range f.Rows {
		var b strings.Builder
		col := uint16(0)
		for _, run := range row.Runs {
			for col < run.StartCol {
				b.WriteByte(' ')
				col++
			}
			b.WriteString(run.Text)
			col += run.Cols
		}
		out[i] = b.String()
	}
	return out
}

func TestBytesInCellsOutAndRowSharing(t *testing.T) {
	engine := NewTermEngine(TermSize{Cols: 20, Rows: 4}, 100)
	builder := NewBuilder()
	theme := testTheme()

	first := builder.Build(engine, theme)
	if !reflect.DeepEqual(frameLines(first), []string{"", "", "", ""}) {
		t.Fatalf("unexpected initial lines: %q", frameLines(first))
	}

	engine.FeedBytes([]byte("hello\r\n"))
	second := builder.Build(engine, theme)
	lines := frameLines(second)
	if lines[0] != "hello" {
		t.Fatalf("row 0 = %q, want hello", lines[0])
	}
	if first.Rows[3] != second.Rows[3] {
		t.Fatal("unchanged row 3 pointer should be reused")
	}
	if second.Cursor.Row != 1 || second.Cursor.Col != 0 {
		t.Fatalf("unexpected cursor: %+v", second.Cursor)
	}
}

func TestColorsAttributesWideCharsAndHyperlinks(t *testing.T) {
	engine := NewTermEngine(TermSize{Cols: 40, Rows: 4}, 100)
	builder := NewBuilder()
	theme := testTheme()

	engine.FeedBytes([]byte(
		"\x1b[1;31mR\x1b[0m" +
			"\x1b[4;38;2;1;2;3mT\x1b[0m" +
			"\x1b[7mI\x1b[0m" +
			"\x1b[44m \x1b[0m" +
			"\x1b[2;3;9mD\x1b[0m" +
			"\x1b[38;5;196mP\x1b[0mn\r\n" +
			"中文😀a\r\n" +
			"\x1b[31me\u0301x\x1b[0m\r\n" +
			"\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\ plain",
	))
	f := builder.Build(engine, theme)

	runs0 := f.Rows[0].Runs
	if frameLines(f)[0] != "RTI DPn" || len(runs0) != 7 {
		t.Fatalf("unexpected row 0: %q runs=%d", frameLines(f)[0], len(runs0))
	}
	if runs0[0].Style.Fg != theme.Ansi[1] || !runs0[0].Style.Bold || runs0[0].Style.HasBg {
		t.Fatalf("run 0 style mismatch: %+v", runs0[0].Style)
	}
	if runs0[1].Style.Fg != (Rgb{1, 2, 3}) || !runs0[1].Style.Underline || runs0[1].Style.Bold {
		t.Fatalf("run 1 style mismatch: %+v", runs0[1].Style)
	}
	if runs0[2].Style.Fg != theme.Background || !runs0[2].Style.HasBg || runs0[2].Style.Bg != theme.Foreground {
		t.Fatalf("run 2 inverse mismatch: %+v", runs0[2].Style)
	}
	if runs0[3].Text != " " || !runs0[3].Style.HasBg || runs0[3].Style.Bg != theme.Ansi[4] {
		t.Fatalf("run 3 bg space mismatch: %+v", runs0[3])
	}
	if !runs0[4].Style.Dim || !runs0[4].Style.Italic || !runs0[4].Style.Strikethrough {
		t.Fatalf("run 4 attrs mismatch: %+v", runs0[4].Style)
	}
	if runs0[5].Style.Fg != (Rgb{255, 0, 0}) {
		t.Fatalf("run 5 256-color red mismatch: %+v", runs0[5].Style)
	}
	if runs0[6].StartCol != 6 || runs0[6].Cols != 1 || runs0[6].Style.Fg != theme.Foreground {
		t.Fatalf("run 6 mismatch: %+v", runs0[6])
	}

	// Wide chars
	r1 := f.Rows[1].Runs[0]
	if r1.Text != "中文😀a" || r1.StartCol != 0 || r1.Cols != 7 {
		t.Fatalf("wide char run mismatch: %+v", r1)
	}
	// Combining accent
	r2 := f.Rows[2].Runs[0]
	if r2.Text != "e\u0301x" || r2.Cols != 2 {
		t.Fatalf("combining mark run mismatch: %+v", r2)
	}
	// OSC 8 hyperlink
	runs3 := f.Rows[3].Runs
	if len(runs3) != 2 || runs3[0].Text != "link" || runs3[0].Hyperlink != "https://example.com" || runs3[1].Text != " plain" || runs3[1].Hyperlink != "" {
		t.Fatalf("hyperlink runs mismatch: %+v", runs3)
	}
}

func TestAltScreenReflowScrollbackAndSelection(t *testing.T) {
	engine := NewTermEngine(TermSize{Cols: 40, Rows: 10}, 500)
	builder := NewBuilder()
	theme := testTheme()

	engine.FeedBytes([]byte("abcdefghijklmnopqrstuvwxyz0123"))
	f := builder.Build(engine, theme)
	if frameLines(f)[0] != "abcdefghijklmnopqrstuvwxyz0123" || f.Rows[0].Wrapped {
		t.Fatalf("unexpected before reflow: %q wrapped=%v", frameLines(f)[0], f.Rows[0].Wrapped)
	}
	engine.Resize(TermSize{Cols: 20, Rows: 8})
	f = builder.Build(engine, theme)
	if frameLines(f)[0] != "abcdefghijklmnopqrst" || !f.Rows[0].Wrapped {
		t.Fatalf("row 0 after reflow: %q wrapped=%v", frameLines(f)[0], f.Rows[0].Wrapped)
	}
	if frameLines(f)[1] != "uvwxyz0123" || f.Rows[1].Wrapped {
		t.Fatalf("row 1 after reflow: %q wrapped=%v", frameLines(f)[1], f.Rows[1].Wrapped)
	}

	// Alt screen enter/leave
	engine.FeedBytes([]byte("\x1b[?1049h\x1b[Halt"))
	if !engine.IsAltScreen() || engine.HistorySize() != 0 {
		t.Fatalf("expected alt screen with 0 history, alt=%v hist=%d", engine.IsAltScreen(), engine.HistorySize())
	}
	f = builder.Build(engine, theme)
	if frameLines(f)[0] != "alt" {
		t.Fatalf("alt row 0 = %q", frameLines(f)[0])
	}
	engine.FeedBytes([]byte("\x1b[?1049l"))
	if engine.IsAltScreen() {
		t.Fatal("expected back on primary screen")
	}
	f = builder.Build(engine, theme)
	if frameLines(f)[0] != "abcdefghijklmnopqrst" {
		t.Fatalf("primary screen lost: %q", frameLines(f)[0])
	}

	// Selection modes
	selEngine := NewTermEngine(TermSize{Cols: 40, Rows: 10}, 100)
	selEngine.FeedBytes([]byte("hello world foo\r\nsecond line"))
	var sel SelectionState
	sel.Start(selEngine, Point{Row: 0, Col: 0}, SelectionCell)
	sel.Extend(selEngine, Point{Row: 0, Col: 4})
	if txt, ok := sel.Text(selEngine); !ok || txt != "hello" {
		t.Fatalf("cell sel = %q (%v)", txt, ok)
	}
	sel.Start(selEngine, Point{Row: 1, Col: 5}, SelectionCell)
	sel.Extend(selEngine, Point{Row: 0, Col: 12})
	if txt, ok := sel.Text(selEngine); !ok || txt != "foo\nsecond" {
		t.Fatalf("backward multiline sel = %q (%v)", txt, ok)
	}
	sel.Start(selEngine, Point{Row: 0, Col: 7}, SelectionWord)
	if txt, ok := sel.Text(selEngine); !ok || txt != "world" {
		t.Fatalf("word sel = %q (%v)", txt, ok)
	}
	sel.Extend(selEngine, Point{Row: 0, Col: 13})
	if txt, ok := sel.Text(selEngine); !ok || txt != "world foo" {
		t.Fatalf("word extend right = %q (%v)", txt, ok)
	}
	sel.Extend(selEngine, Point{Row: 0, Col: 1})
	if txt, ok := sel.Text(selEngine); !ok || txt != "hello world" {
		t.Fatalf("word extend left = %q (%v)", txt, ok)
	}
	sel.Start(selEngine, Point{Row: 0, Col: 3}, SelectionLine)
	if txt, ok := sel.Text(selEngine); !ok || txt != "hello world foo" {
		t.Fatalf("line sel = %q (%v)", txt, ok)
	}
	sel.Extend(selEngine, Point{Row: 1, Col: 0})
	if txt, ok := sel.Text(selEngine); !ok || txt != "hello world foo\nsecond line" {
		t.Fatalf("line extend = %q (%v)", txt, ok)
	}
	sel.Clear(selEngine)
	if _, ok := sel.Text(selEngine); ok {
		t.Fatal("expected cleared selection")
	}
}

func TestKeyAndMouseEncoders(t *testing.T) {
	in := NewInput()
	none := Mods{}
	ctrl := Mods{Ctrl: true}
	alt := Mods{Alt: true}
	shift := Mods{Shift: true}

	assertBytes := func(got []byte, want string) {
		t.Helper()
		if string(got) != want {
			t.Fatalf("got %q, want %q", string(got), want)
		}
	}

	assertBytes(in.EncodeKey(ModeNone, KeyInput{Key: NamedKey(KeyUp), Mods: none}), "\x1b[A")
	assertBytes(in.EncodeKey(ModeAppCursor, KeyInput{Key: NamedKey(KeyUp), Mods: none}), "\x1bOA")
	assertBytes(in.EncodeKey(ModeAppCursor, KeyInput{Key: NamedKey(KeyHome), Mods: none}), "\x1bOH")
	assertBytes(in.EncodeKey(ModeNone, KeyInput{Key: NamedKey(KeyRight), Mods: ctrl}), "\x1b[1;5C")
	assertBytes(in.EncodeKey(ModeNone, KeyInput{Key: CharKey("c"), Mods: ctrl}), "\x03")
	assertBytes(in.EncodeKey(ModeNone, KeyInput{Key: CharKey("b"), Mods: alt, Text: "∫"}), "\x1bb")
	assertBytes(in.EncodeKey(ModeNone, KeyInput{Key: NamedKey(KeyTab), Mods: shift}), "\x1b[Z")
	assertBytes(in.EncodeKey(ModeNone, KeyInput{Key: FuncKey(5), Mods: none}), "\x1b[15~")

	in.OptionAsAlt = false
	assertBytes(in.EncodeKey(ModeNone, KeyInput{Key: CharKey("b"), Mods: alt, Text: "∫"}), "∫")
	in.OptionAsAlt = true

	// Kitty disambiguate
	assertBytes(in.EncodeKey(ModeDisambiguateEscCodes, KeyInput{Key: NamedKey(KeyEscape)}), "\x1b[27u")
	assertBytes(in.EncodeKey(ModeDisambiguateEscCodes, KeyInput{Key: CharKey("c"), Mods: ctrl}), "\x1b[99;5u")

	// SGR mouse
	sz := TermSize{Cols: 40, Rows: 10, CellWidthPx: 8, CellHeightPx: 16}
	mode := ModeMouseReportClick | ModeSGRMouse
	at := Point{Row: 2, Col: 3}
	assertBytes(in.EncodeMouse(mode, sz, MouseInput{Kind: MousePress, Button: MouseLeft, At: at}), "\x1b[<0;4;3M")
	assertBytes(in.EncodeMouse(mode, sz, MouseInput{Kind: MouseRelease, Button: MouseLeft, At: at}), "\x1b[<0;4;3m")
	assertBytes(in.EncodeMouse(mode, sz, MouseInput{Kind: MouseWheel, WheelLines: 1, At: at}), "\x1b[<64;4;3M")
	if b := in.EncodeMouse(ModeNone, sz, MouseInput{Kind: MousePress, Button: MouseLeft, At: at}); len(b) != 0 {
		t.Fatalf("expected no mouse bytes when tracking off, got %q", b)
	}
}

func TestOscScannerAcrossChunkBoundaries(t *testing.T) {
	scanner := NewOscScanner()
	stream := []byte("hi\x1b]7;file://localhost/tmp/a%20b\x07\x1b]133;A\x07$ \x1b]133;B\x1b\\ls\r\n\x1b]133;C;cmdline_url=ls%20-la\x07out\r\n\x1b]133;D;7\x07")
	var events []OscEvent
	for off := 0; off < len(stream); off += 5 {
		rest := stream[off:min(off+5, len(stream))]
		for len(rest) > 0 {
			n, ev := scanner.NextChunk(rest)
			rest = rest[n:]
			if ev != nil {
				events = append(events, *ev)
			}
		}
	}
	if len(events) != 5 {
		t.Fatalf("expected 5 osc events, got %d: %+v", len(events), events)
	}
	if events[0].Kind != OscEventPwd || events[0].Pwd != "/tmp/a b" {
		t.Fatalf("event 0 mismatch: %+v", events[0])
	}
	if events[1].Prompt.Kind != PromptMarkStart || events[2].Prompt.Kind != PromptMarkInputStart {
		t.Fatalf("prompt A/B mismatch: %+v %+v", events[1], events[2])
	}
	if events[3].Prompt.Kind != PromptMarkOutputStart || events[3].Prompt.Command != "ls -la" {
		t.Fatalf("prompt C mismatch: %+v", events[3])
	}
	if events[4].Prompt.Kind != PromptMarkCommandEnd || events[4].Prompt.ExitCode == nil || *events[4].Prompt.ExitCode != 7 {
		t.Fatalf("prompt D mismatch: %+v", events[4])
	}

	if pwd, ok := ParsePwd([]byte("kitty-shell-cwd://host/tmp/my%20dir")); !ok || pwd != "/tmp/my%20dir" {
		t.Fatalf("kitty pwd mismatch: %q %v", pwd, ok)
	}
	if pwd, ok := ParsePwd([]byte("/var/tmp")); !ok || pwd != "/var/tmp" {
		t.Fatalf("bare pwd mismatch: %q %v", pwd, ok)
	}
}

func TestTitleAndStatusHeuristics(t *testing.T) {
	for _, def := range []string{
		"lucasay@Caos-MacBook-Pro:~/farm",
		"lucasay@mac",
		"zsh — lucasay@mac: ~/orca/projects/vibevalley",
		"~/orca/projects/vibevalley",
		"/Users/lucasay/orca/projects/vibevalley",
		"-zsh",
		"me@host",
	} {
		if !IsDefaultTitle(def) {
			t.Errorf("expected default title for %q", def)
		}
	}
	if IsDefaultTitle("vim notes.md") || IsDefaultTitle("@team") {
		t.Fatal("non-default titles misclassified")
	}

	agy := TerminalStatus{State: StateWorking, Agent: "antigravity", Label: "antigravity"}
	if got := ResolveTerminalName("  Release Worker  ", "✳ Other Title", "agy", agy, "zsh"); got != "Release Worker" {
		t.Fatalf("got %q", got)
	}
	if got := ResolveTerminalName("", "✳ Fix terminal titles", "agy", agy, "zsh"); got != "Fix terminal titles" {
		t.Fatalf("got %q", got)
	}
	if got := ResolveTerminalName("", "Antigravity CLI · Swarm V1", "agy", agy, "zsh"); got != "Swarm V1" {
		t.Fatalf("got %q", got)
	}
	if got := ResolveTerminalName("", "agy --resume", "agy --resume abc", agy, "zsh"); got != "Antigravity" {
		t.Fatalf("got %q", got)
	}

	cargo := TerminalStatus{State: StateWorking, Agent: "cmd", Label: "cargo"}
	if got := ResolveTerminalName("", "cargo test", "cargo test", cargo, "zsh"); got != "zsh" {
		t.Fatalf("got %q", got)
	}
	if got := ResolveTerminalName("", "API Server", "", IdleStatus(), "zsh"); got != "API Server" {
		t.Fatalf("got %q", got)
	}

	// AgentTurnTracker
	var tracker AgentTurnTracker
	now := time.Now()
	tracker.OnInput(true, now)
	tracker.OnOutput(agy, now.Add(time.Second))
	readyAgy := TerminalStatus{State: StateReady, Agent: "antigravity", Label: "antigravity"}
	notice := tracker.OnSettled(agy, readyAgy)
	if notice == nil || notice.Agent != "antigravity" {
		t.Fatalf("expected turn settled notice, got %+v", notice)
	}
	if tracker.OnSettled(agy, readyAgy) != nil {
		t.Fatal("duplicate turn notice should not fire")
	}
}

func makeTestRow(text string, wrapped bool) *Row {
	cols := uint16(0)
	gr := uniseg.NewGraphemes(text)
	for gr.Next() {
		cols += graphemeCols(gr.Str())
	}
	return &Row{
		Runs: []Run{{
			StartCol: 0,
			Cols:     cols,
			Text:     text,
			Style:    CellStyle{Fg: Rgb{220, 220, 220}},
		}},
		Wrapped: wrapped,
	}
}

func colOf(line, needle string) uint16 {
	idx := strings.Index(line, needle)
	cols := uint16(0)
	gr := uniseg.NewGraphemes(line[:idx])
	for gr.Next() {
		cols += graphemeCols(gr.Str())
	}
	return cols
}

func TestLinksURLFileWrappedOSC8AndLazyResolver(t *testing.T) {
	ctx := LinkResolveContext{}
	line := "see (https://en.wikipedia.org/wiki/Rust_(programming_language)), http://127.0.0.1:8787/api/v1/slice/board?foo=1&bar=2#top; [http://[::1]:8080/a[0]]. \"https://example.com/path!\""
	rows := []*Row{makeTestRow(line, false)}

	wikiCol := colOf(line, "https://en.wikipedia")
	wiki := LinkAtRows(rows, 240, Point{Row: 0, Col: wikiCol + 10}, ctx)
	if wiki == nil || wiki.Target.URL != "https://en.wikipedia.org/wiki/Rust_(programming_language)" {
		t.Fatalf("wiki mismatch: %+v", wiki)
	}
	if LinkAtRows(rows, 240, Point{Row: 0, Col: wiki.Spans[0].EndCol}, ctx) != nil {
		t.Fatal("trailing punctuation should not match")
	}

	ipv6Col := colOf(line, "http://[::1]")
	ipv6 := LinkAtRows(rows, 240, Point{Row: 0, Col: ipv6Col + 4}, ctx)
	if ipv6 == nil || ipv6.Target.URL != "http://[::1]:8080/a[0]" {
		t.Fatalf("ipv6 mismatch: %+v", ipv6)
	}

	// CJK wrapping + empty host rejection
	cjkLine := "请打开（https://example.com/docs），或者 http:// 与 https://. 结束"
	cjkRows := []*Row{makeTestRow(cjkLine, false)}
	urlCol := colOf(cjkLine, "https://example.com")
	hit := LinkAtRows(cjkRows, 120, Point{Row: 0, Col: urlCol + 3}, ctx)
	if hit == nil || hit.Target.URL != "https://example.com/docs" {
		t.Fatalf("cjk url mismatch: %+v", hit)
	}
	if LinkAtRows(cjkRows, 120, Point{Row: 0, Col: colOf(cjkLine, "http://") + 2}, ctx) != nil {
		t.Fatal("empty http:// host should not match")
	}

	// File resolution (relative, wrapped, (line, col), #Lline, git diff b/..., quoted, CJK, extensionless)
	dir := t.TempDir()
	nested := filepath.Join(dir, "crates", "demo", "src")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	modFile := filepath.Join(nested, "very_long_module.rs")
	if err := os.WriteFile(modFile, []byte("fn main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	canonMod := canonicalOrKeep(modFile)

	fileCtx := LinkResolveContext{Cwd: dir}
	frows := []*Row{
		makeTestRow("--> crates/demo/src/very", true),
		makeTestRow("_long_module.rs:42:7 err", false),
	}
	fhit := LinkAtRows(frows, 24, Point{Row: 1, Col: 16}, fileCtx)
	if fhit == nil || fhit.Target.Kind != LinkTargetFile || fhit.Target.Path != canonMod ||
		fhit.Target.Line == nil || *fhit.Target.Line != 42 || fhit.Target.Col == nil || *fhit.Target.Col != 7 {
		t.Fatalf("wrapped file hit mismatch: %+v", fhit)
	}

	// Quoted path with spaces
	spaced := filepath.Join(dir, "My Notes", "hello world.md")
	if err := os.MkdirAll(filepath.Dir(spaced), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spaced, []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	quotedLine := `File "` + spaced + `" line 1`
	qhit := LinkAtRows([]*Row{makeTestRow(quotedLine, false)}, 240, Point{Row: 0, Col: colOf(quotedLine, "hello")}, fileCtx)
	if qhit == nil || qhit.Target.Path != canonicalOrKeep(spaced) {
		t.Fatalf("quoted path mismatch: %+v", qhit)
	}

	// Lazy resolver must not fire on URLs or plain words
	called := 0
	lazyRows := []*Row{makeTestRow("hello https://example.com world", false)}
	lhit := LinkAtRowsWith(lazyRows, 80, Point{Row: 0, Col: 10}, func() LinkResolveContext {
		called++
		return LinkResolveContext{}
	})
	if lhit == nil || lhit.Target.URL != "https://example.com" || called != 0 {
		t.Fatalf("lazy resolver URL failed: hit=%+v called=%d", lhit, called)
	}
	if LinkAtRowsWith(lazyRows, 80, Point{Row: 0, Col: 1}, func() LinkResolveContext {
		called++
		return LinkResolveContext{}
	}) != nil || called != 0 {
		t.Fatalf("lazy resolver plain word failed: called=%d", called)
	}
}
