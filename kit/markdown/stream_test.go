package markdown

import "testing"

func TestScanSafeBoundaryCommitsBeforeOpenFenceAndAdvancesCursorInODelta(t *testing.T) {
	prefix := "# Heading\n\nIntro paragraph.\n\n```mermaid\nflowchart LR\n  A --> B"
	scan := ScanSafeBoundary(prefix, 0)
	if scan.OpenFence == nil || scan.Cursor == nil {
		t.Fatalf("expected open mermaid fence")
	}
	if scan.OpenFence.Language != "mermaid" {
		t.Fatalf("expected language mermaid, got %q", scan.OpenFence.Language)
	}
	if scan.OpenFence.Body != "flowchart LR\n  A --> B" {
		t.Fatalf("unexpected open fence body: %q", scan.OpenFence.Body)
	}
	if got := prefix[:scan.CommitRel]; got != "# Heading\n\nIntro paragraph.\n\n" {
		t.Fatalf("unexpected committed prefix: %q", got)
	}

	grown := prefix + "\n  B --> C\n``"
	adv := scan.Cursor.Advance(grown)
	if adv.Closed || adv.Open == nil {
		t.Fatalf("partial closer must not close fence")
	}
	if adv.Open.Body != "flowchart LR\n  A --> B\n  B --> C\n" {
		t.Fatalf("partial closing backticks leaked into body: %q", adv.Open.Body)
	}

	closed := prefix + "\n  B --> C\n```\nAfter"
	advClosed := scan.Cursor.Advance(closed)
	if !advClosed.Closed {
		t.Fatalf("expected fence to close")
	}
}

func TestStreamScannerHandlesAllBlockConstructs(t *testing.T) {
	scanner := NewStreamScanner()

	// 1. Streaming paragraph followed by heading commits paragraph.
	s1 := scanner.Update("First para\n# Second\n")
	if s1.Stable != "First para\n" || s1.Unstable != "# Second\n" || !s1.StableChanged {
		t.Fatalf("unexpected split s1: %+v", s1)
	}

	// 2. Display math block stays unstable until closing $$ arrives.
	doc2 := "First para\n# Second\n\n$$\nx^2 + y^2\n\n= z^2\n"
	s2 := scanner.Update(doc2)
	if s2.Stable != "First para\n# Second\n\n" {
		t.Fatalf("math block committed prematurely: stable=%q", s2.Stable)
	}

	doc3 := doc2 + "$$\n"
	s3 := scanner.Update(doc3)
	if s3.Stable != doc3 || s3.Unstable != "" {
		t.Fatalf("closed math block should commit: stable=%q unstable=%q", s3.Stable, s3.Unstable)
	}

	// 3. HTML comment with internal blank line stays unstable until --> closes.
	doc4 := doc3 + "<!--\nmulti\n\nline comment\n"
	s4 := scanner.Update(doc4)
	if s4.Stable != doc3 {
		t.Fatalf("open HTML block committed prematurely: stable=%q", s4.Stable)
	}
	doc5 := doc4 + "-->\n"
	s5 := scanner.Update(doc5)
	if s5.Stable != doc5 {
		t.Fatalf("closed HTML block should commit: stable=%q unstable=%q", s5.Stable, s5.Unstable)
	}

	// 4. List / blockquote / table continuation after blank line stays in tail.
	doc6 := doc5 + "- item 1\n\n- item 2\n"
	s6 := scanner.Update(doc6)
	if s6.Stable != doc5 {
		t.Fatalf("list continuation should stay in tail: stable=%q", s6.Stable)
	}

	// Non-continuation paragraph after blank line commits the list.
	doc7 := doc6 + "\nAfter list\n"
	s7 := scanner.Update(doc7)
	if s7.Stable != doc6+"\n" || s7.Unstable != "After list\n" {
		t.Fatalf("list should commit before paragraph: stable=%q unstable=%q", s7.Stable, s7.Unstable)
	}

	// 5. Finalize flushes remaining tail.
	fin := scanner.Finalize(doc7)
	if fin.Stable != doc7 || fin.Unstable != "" {
		t.Fatalf("finalize failed: %+v", fin)
	}
}

func TestStreamScannerHandlesTildeFenceOpenAndCloseAndReset(t *testing.T) {
	scanner := NewStreamScanner()

	s1 := scanner.Update("Intro\n\n~~~go title=\"main.go\"\npackage main\n")
	if s1.OpenFence == nil {
		t.Fatalf("expected open tilde fence")
	}
	if s1.OpenFence.Language != "go" || s1.OpenFence.Info != `go title="main.go"` {
		t.Fatalf("unexpected fence meta: %+v", s1.OpenFence)
	}
	if s1.OpenFence.Body != "package main\n" {
		t.Fatalf("unexpected body: %q", s1.OpenFence.Body)
	}

	// Append inside open fence uses fast cursor path.
	s2 := scanner.Update("Intro\n\n~~~go title=\"main.go\"\npackage main\nfunc main() {}\n~~")
	if s2.OpenFence == nil || s2.OpenFence.Body != "package main\nfunc main() {}\n" {
		t.Fatalf("partial tilde closer leaked: %+v", s2.OpenFence)
	}

	// Close fence -> commits entire fence block.
	full := "Intro\n\n~~~go title=\"main.go\"\npackage main\nfunc main() {}\n~~~\n"
	s3 := scanner.Update(full)
	if s3.OpenFence != nil || s3.Stable != full || s3.Unstable != "" {
		t.Fatalf("expected closed fence to commit: %+v", s3)
	}

	// Non-append edit resets cleanly.
	s4 := scanner.Update("Completely rewritten\n\nNext paragraph\n")
	if s4.Stable != "Completely rewritten\n\n" || s4.Unstable != "Next paragraph\n" || !s4.StableChanged {
		t.Fatalf("unexpected reset split: %+v", s4)
	}
}

func TestSplitStableAndDeferredRefDefs(t *testing.T) {
	stable, unstable, open := SplitStable("Para 1\n\n[vv]: https://vibevalley.dev\n\nPara 2")
	if open != nil {
		t.Fatalf("expected no open fence")
	}
	if stable != "Para 1\n\n[vv]: https://vibevalley.dev\n\n" || unstable != "Para 2" {
		t.Fatalf("unexpected SplitStable: stable=%q unstable=%q", stable, unstable)
	}
	if !ContainsDeferredRefDef("[vv]: https://vibevalley.dev") {
		t.Fatalf("expected deferred ref def detection")
	}
	if ContainsDeferredRefDef("Normal paragraph [not a ref].") {
		t.Fatalf("unexpected false positive for deferred ref def")
	}
}

func TestFenceHelpers(t *testing.T) {
	ch, n, lang, ok := ParseOpeningFence("   ````Rust extra")
	if !ok || ch != '`' || n != 4 || lang != "rust" {
		t.Fatalf("unexpected ParseOpeningFence: %c %d %q %v", ch, n, lang, ok)
	}
	// Backtick info string cannot contain backticks per CommonMark.
	if _, _, _, ok := ParseOpeningFence("```go `bad`"); ok {
		t.Fatalf("backtick info containing backtick must be rejected")
	}
	// 4 spaces is indented code block, not fence.
	if _, _, _, ok := ParseOpeningFence("    ```go"); ok {
		t.Fatalf("4-space indent must not parse as opening fence")
	}
	if !IsClosingFence("  ````  ", '`', 4) {
		t.Fatalf("expected valid closing fence")
	}
	if IsClosingFence("```", '`', 4) {
		t.Fatalf("shorter closing fence must not match")
	}
}
