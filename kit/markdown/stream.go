package markdown

import "strings"

// TrailingOpenFence holds metadata for a fenced code block whose opening fence
// arrived at FenceStart and is currently unclosed in a streaming Markdown buffer.
type TrailingOpenFence struct {
	// FenceStart is the byte offset of the opening fence in the full Markdown source
	// (stable key for this block across incremental chunks).
	FenceStart int
	// Language is the normalized fence info language (first whitespace-delimited token, lowercase),
	// or empty if no language was specified.
	Language string
	// Info is the trimmed full info string after the opening fence characters.
	Info string
	// Body is the current body text inside the open fence (excluding opening line and any partial closer).
	Body string
	// FenceChar is '`' or '~'.
	FenceChar byte
	// FenceLen is the number of fence characters (>= 3).
	FenceLen int
}

// FenceAdvance is the result of advancing an ActiveFenceCursor over newly appended bytes.
type FenceAdvance struct {
	// Closed is true when a valid closing fence line arrived; caller should fall through to normal boundary commit.
	Closed bool
	// Open is non-nil when the fence is still open, carrying the latest body snapshot.
	Open *TrailingOpenFence
}

// ActiveFenceCursor tracks an active unclosed fenced block so subsequent appended chunks
// scan only bytes past ScanPos (O(delta)).
type ActiveFenceCursor struct {
	fenceChar  byte
	fenceLen   int
	fenceStart int
	bodyStart  int
	// scanPos is the byte offset inside the full source where the last complete '\n' inside this fence ended.
	scanPos  int
	language string
	info     string
}

// ScanPos returns the byte offset where incremental line scanning will resume on the next append.
func (c *ActiveFenceCursor) ScanPos() int {
	return c.scanPos
}

// FenceStart returns the byte offset of the opening fence line.
func (c *ActiveFenceCursor) FenceStart() int {
	return c.fenceStart
}

// Language returns the normalized lowercase fence language, or empty string if none.
func (c *ActiveFenceCursor) Language() string {
	return c.language
}

// Advance scans only bytes at or after c.ScanPos() in text to check whether the fence closed.
func (c *ActiveFenceCursor) Advance(text string) FenceAdvance {
	pos := c.scanPos
	if pos > len(text) {
		pos = len(text)
	}
	for pos < len(text) {
		relNL := strings.IndexByte(text[pos:], '\n')
		if relNL >= 0 {
			line := stripTrailingCR(text[pos : pos+relNL])
			if IsClosingFence(line, c.fenceChar, c.fenceLen) {
				return FenceAdvance{Closed: true}
			}
			pos += relNL + 1
			continue
		}
		line := stripTrailingCR(text[pos:])
		bodyEnd := len(text)
		if IsPartialClosingFence(line, c.fenceChar, c.fenceLen) {
			bodyEnd = pos
		}
		c.scanPos = pos
		start := min(c.bodyStart, bodyEnd)
		return FenceAdvance{
			Closed: false,
			Open: &TrailingOpenFence{
				FenceStart: c.fenceStart,
				Language:   c.language,
				Info:       c.info,
				Body:       text[start:bodyEnd],
				FenceChar:  c.fenceChar,
				FenceLen:   c.fenceLen,
			},
		}
	}
	c.scanPos = pos
	start := min(c.bodyStart, len(text))
	return FenceAdvance{
		Closed: false,
		Open: &TrailingOpenFence{
			FenceStart: c.fenceStart,
			Language:   c.language,
			Info:       c.info,
			Body:       text[start:],
			FenceChar:  c.fenceChar,
			FenceLen:   c.fenceLen,
		},
	}
}

// BoundaryScan is the output of ScanSafeBoundary over the uncommitted tail of a Markdown stream.
type BoundaryScan struct {
	// CommitRel is the relative byte offset inside rem up to which content is safely complete and freezeable.
	CommitRel int
	// OpenFence is non-nil when rem ends inside an unclosed top-level fenced code block.
	OpenFence *TrailingOpenFence
	// Cursor tracks OpenFence for O(delta) subsequent appends when OpenFence is non-nil.
	Cursor *ActiveFenceCursor
}

type fenceState struct {
	ch        byte
	length    int
	fstart    int
	bodyStart int
	lang      string
	info      string
}

type htmlBlockKind uint8

const (
	htmlBlockNone  htmlBlockKind = iota
	htmlBlockType1               // <pre>, <script>, <style>, <textarea> -> closes on </tag>
	htmlBlockType2               // <!-- -> closes on -->
	htmlBlockType3               // <? -> closes on ?>
	htmlBlockType4               // <![A-Z] -> closes on >
	htmlBlockType5               // <![CDATA[ -> closes on ]]>
)

// ScanSafeBoundary scans rem (which starts at absolute offset baseOffset) in O(len(rem))
// to find the furthest safe top-level block commit boundary and detect any trailing unclosed fenced block.
//
// It cleanly handles fenced code blocks (backtick/tilde), display math blocks ($$), CommonMark HTML blocks
// (types 1–5 that may contain internal blank lines), tables, lists, blockquotes, setext underlines,
// ATX headings, and incomplete trailing constructs.
func ScanSafeBoundary(rem string, baseOffset int) BoundaryScan {
	commitRel := 0
	pos := 0
	var inFence *fenceState
	inMath := false
	inHTML := htmlBlockNone
	inBlock := false
	pendingBlankEnd := -1

	for pos < len(rem) {
		relNL := strings.IndexByte(rem[pos:], '\n')
		var lineEnd, nextPos int
		var hasNL bool
		if relNL >= 0 {
			lineEnd = pos + relNL
			nextPos = pos + relNL + 1
			hasNL = true
		} else {
			lineEnd = len(rem)
			nextPos = len(rem)
			hasNL = false
		}
		line := stripTrailingCR(rem[pos:lineEnd])

		if inFence != nil {
			if hasNL && IsClosingFence(line, inFence.ch, inFence.length) {
				inFence = nil
				inBlock = false
				pendingBlankEnd = -1
				commitRel = nextPos
			} else if !hasNL {
				bodyEnd := len(rem)
				if IsPartialClosingFence(line, inFence.ch, inFence.length) {
					bodyEnd = pos
				}
				bodyStart := min(inFence.bodyStart, bodyEnd)
				body := rem[bodyStart:bodyEnd]
				cursor := &ActiveFenceCursor{
					fenceChar:  inFence.ch,
					fenceLen:   inFence.length,
					fenceStart: baseOffset + inFence.fstart,
					bodyStart:  baseOffset + inFence.bodyStart,
					scanPos:    baseOffset + pos,
					language:   inFence.lang,
					info:       inFence.info,
				}
				return BoundaryScan{
					CommitRel: max(commitRel, inFence.fstart),
					OpenFence: &TrailingOpenFence{
						FenceStart: baseOffset + inFence.fstart,
						Language:   inFence.lang,
						Info:       inFence.info,
						Body:       body,
						FenceChar:  inFence.ch,
						FenceLen:   inFence.length,
					},
					Cursor: cursor,
				}
			}
			pos = nextPos
			continue
		}

		if inMath {
			if hasNL && strings.TrimSpace(line) == "$$" {
				inMath = false
				inBlock = false
				pendingBlankEnd = -1
				commitRel = nextPos
			}
			pos = nextPos
			continue
		}

		if inHTML != htmlBlockNone {
			if hasNL && closesHTMLBlock(line, inHTML) {
				inHTML = htmlBlockNone
				inBlock = false
				pendingBlankEnd = -1
				commitRel = nextPos
			}
			pos = nextPos
			continue
		}

		// Blank line check.
		if strings.TrimSpace(line) == "" {
			if hasNL && inBlock {
				pendingBlankEnd = nextPos
			} else if hasNL && !inBlock {
				// Leading blank lines between blocks can advance commitRel safely.
				commitRel = nextPos
			}
			pos = nextPos
			continue
		}

		// Opening display math `$$`.
		if hasNL && strings.TrimSpace(line) == "$$" {
			if pendingBlankEnd >= 0 {
				commitRel = pendingBlankEnd
				pendingBlankEnd = -1
			} else if inBlock {
				commitRel = pos
			}
			inMath = true
			inBlock = true
			pos = nextPos
			continue
		}

		// Opening fenced code block (0-3 leading spaces + >=3 backticks or tildes).
		if fch, flen, lang, info, ok := parseOpeningFenceWithInfo(line); ok {
			if !hasNL {
				// Opening fence line itself is still being typed; hold it in tail without creating an open fence yet.
				if pendingBlankEnd >= 0 {
					commitRel = pendingBlankEnd
					pendingBlankEnd = -1
				}
				break
			}
			if pendingBlankEnd >= 0 {
				commitRel = pendingBlankEnd
				pendingBlankEnd = -1
			} else if inBlock {
				commitRel = pos
			}
			inFence = &fenceState{
				ch:        fch,
				length:    flen,
				fstart:    pos,
				bodyStart: nextPos,
				lang:      lang,
				info:      info,
			}
			inBlock = true
			pos = nextPos
			continue
		}

		// Opening CommonMark HTML block types 1–5 (which can contain internal blank lines).
		if htmlKind := opensHTMLBlock(line); htmlKind != htmlBlockNone {
			if pendingBlankEnd >= 0 {
				commitRel = pendingBlankEnd
				pendingBlankEnd = -1
			} else if inBlock {
				commitRel = pos
			}
			if hasNL && closesHTMLBlock(line, htmlKind) {
				// Single-line HTML block (e.g. `<!-- comment -->\n`).
				inBlock = false
				commitRel = nextPos
			} else {
				inHTML = htmlKind
				inBlock = true
			}
			pos = nextPos
			continue
		}

		// A blank line followed by a non-continuation top-level line commits everything before the blank line.
		if pendingBlankEnd >= 0 {
			blankEnd := pendingBlankEnd
			pendingBlankEnd = -1
			if !couldContinuePreviousBlock(line) {
				commitRel = blankEnd
			}
		} else if inBlock && hasNL && isATXHeading(line) {
			// ATX heading cleanly terminates a preceding paragraph/table/blockquote/list.
			commitRel = pos
		}

		inBlock = true
		pos = nextPos
	}

	// If loop finished on '\n' while inside an open fence (e.g. "```mermaid\n").
	if inFence != nil {
		bodyStart := min(inFence.bodyStart, len(rem))
		body := rem[bodyStart:]
		cursor := &ActiveFenceCursor{
			fenceChar:  inFence.ch,
			fenceLen:   inFence.length,
			fenceStart: baseOffset + inFence.fstart,
			bodyStart:  baseOffset + inFence.bodyStart,
			scanPos:    baseOffset + len(rem),
			language:   inFence.lang,
			info:       inFence.info,
		}
		return BoundaryScan{
			CommitRel: max(commitRel, inFence.fstart),
			OpenFence: &TrailingOpenFence{
				FenceStart: baseOffset + inFence.fstart,
				Language:   inFence.lang,
				Info:       inFence.info,
				Body:       body,
				FenceChar:  inFence.ch,
				FenceLen:   inFence.length,
			},
			Cursor: cursor,
		}
	}

	return BoundaryScan{CommitRel: commitRel}
}

// SplitStable splits src in O(len(src)) into its finalized stable prefix and unstable streaming tail,
// plus any trailing open fenced code block metadata.
func SplitStable(src string) (stable string, unstable string, openFence *TrailingOpenFence) {
	scan := ScanSafeBoundary(src, 0)
	return src[:scan.CommitRel], src[scan.CommitRel:], scan.OpenFence
}

// StreamSplit is the incremental split snapshot produced by StreamScanner.
type StreamSplit struct {
	// Stable is the finalized prefix safe to cache/freeze.
	Stable string
	// Unstable is the remaining live streaming tail.
	Unstable string
	// CommittedOffset is len(Stable).
	CommittedOffset int
	// StableChanged is true when CommittedOffset advanced or reset on this Update.
	StableChanged bool
	// OpenFence is non-nil when Unstable currently ends inside an unclosed fenced code block.
	OpenFence *TrailingOpenFence
	// HasDeferredRefDef is true if a newly committed chunk introduced a link/footnote reference definition.
	HasDeferredRefDef bool
}

// StreamScanner is an incremental O(delta) streaming Markdown boundary scanner.
//
// It remembers the furthest committed offset and active open-fence cursor across streaming
// appends so previously finalized blocks are never re-scanned. If the input stops being an
// append-only extension (e.g., an edit/reset), it cleanly resets and rescans.
type StreamScanner struct {
	committedPrefix string
	committedOffset int
	cursor          *ActiveFenceCursor
}

// NewStreamScanner creates a fresh StreamScanner.
func NewStreamScanner() *StreamScanner {
	return &StreamScanner{}
}

// Reset clears all incremental state.
func (s *StreamScanner) Reset() {
	s.committedPrefix = ""
	s.committedOffset = 0
	s.cursor = nil
}

// CommittedOffset returns the current finalized prefix byte length.
func (s *StreamScanner) CommittedOffset() int {
	return s.committedOffset
}

// Update advances the scanner with the latest full Markdown source buffer.
func (s *StreamScanner) Update(fullText string) StreamSplit {
	prevOffset := s.committedOffset
	resetOccurred := false

	// If fullText no longer starts with committedPrefix, reset safely.
	if len(fullText) < s.committedOffset || !strings.HasPrefix(fullText, s.committedPrefix) {
		s.Reset()
		resetOccurred = prevOffset > 0
	}

	// Fast O(delta) path when currently inside an open fenced code block.
	if s.cursor != nil {
		adv := s.cursor.Advance(fullText)
		if !adv.Closed {
			return StreamSplit{
				Stable:          fullText[:s.committedOffset],
				Unstable:        fullText[s.committedOffset:],
				CommittedOffset: s.committedOffset,
				StableChanged:   resetOccurred,
				OpenFence:       adv.Open,
			}
		}
		// Fence closed; drop cursor and fall through to normal boundary commit over uncommitted tail.
		s.cursor = nil
	}

	rem := fullText[s.committedOffset:]
	scan := ScanSafeBoundary(rem, s.committedOffset)
	newOffset := s.committedOffset + scan.CommitRel
	hasRefDef := false
	if scan.CommitRel > 0 {
		hasRefDef = ContainsDeferredRefDef(rem[:scan.CommitRel])
		s.committedOffset = newOffset
		s.committedPrefix = fullText[:newOffset]
	}
	s.cursor = scan.Cursor

	return StreamSplit{
		Stable:            fullText[:s.committedOffset],
		Unstable:          fullText[s.committedOffset:],
		CommittedOffset:   s.committedOffset,
		StableChanged:     resetOccurred || s.committedOffset != prevOffset,
		OpenFence:         scan.OpenFence,
		HasDeferredRefDef: hasRefDef,
	}
}

// Finalize flushes the entire fullText into Stable and clears any active fence cursor.
func (s *StreamScanner) Finalize(fullText string) StreamSplit {
	prevOffset := s.committedOffset
	hasRefDef := false
	if len(fullText) >= s.committedOffset && strings.HasPrefix(fullText, s.committedPrefix) {
		hasRefDef = ContainsDeferredRefDef(fullText[s.committedOffset:])
	} else {
		hasRefDef = ContainsDeferredRefDef(fullText)
	}
	s.committedPrefix = fullText
	s.committedOffset = len(fullText)
	s.cursor = nil
	return StreamSplit{
		Stable:            fullText,
		Unstable:          "",
		CommittedOffset:   len(fullText),
		StableChanged:     s.committedOffset != prevOffset,
		HasDeferredRefDef: hasRefDef,
	}
}

func stripTrailingCR(line string) string {
	return strings.TrimSuffix(line, "\r")
}

func leadingSpaces(line string) (int, string) {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	return n, line[n:]
}

func parseOpeningFenceWithInfo(line string) (fenceChar byte, fenceLen int, lang string, info string, ok bool) {
	indent, rest := leadingSpaces(line)
	if indent > 3 || len(rest) == 0 {
		return 0, 0, "", "", false
	}
	first := rest[0]
	if first != '`' && first != '~' {
		return 0, 0, "", "", false
	}
	n := 0
	for n < len(rest) && rest[n] == first {
		n++
	}
	if n < 3 {
		return 0, 0, "", "", false
	}
	info = strings.TrimSpace(rest[n:])
	// Per CommonMark, backtick info strings cannot contain backticks.
	if first == '`' && strings.IndexByte(info, '`') >= 0 {
		return 0, 0, "", "", false
	}
	if info != "" {
		fields := strings.Fields(info)
		if len(fields) > 0 {
			lang = strings.ToLower(fields[0])
		}
	}
	return first, n, lang, info, true
}

// ParseOpeningFence parses an opening Markdown fenced code block delimiter line
// (0–3 leading spaces + >=3 backticks or tildes).
func ParseOpeningFence(line string) (fenceChar byte, fenceLen int, lang string, ok bool) {
	ch, n, l, _, matched := parseOpeningFenceWithInfo(line)
	return ch, n, l, matched
}

// IsClosingFence reports whether line is a valid closing fence for (ch, minLen).
func IsClosingFence(line string, ch byte, minLen int) bool {
	indent, rest := leadingSpaces(line)
	if indent > 3 {
		return false
	}
	count := 0
	for count < len(rest) && rest[count] == ch {
		count++
	}
	return count >= minLen && strings.TrimSpace(rest[count:]) == ""
}

// IsPartialClosingFence reports whether an incomplete trailing line looks like a partial
// closing fence (e.g. "“" for a "```" fence).
func IsPartialClosingFence(line string, ch byte, minLen int) bool {
	indent, rest := leadingSpaces(line)
	if indent > 3 || len(rest) == 0 {
		return false
	}
	count := 0
	for count < len(rest) && rest[count] == ch {
		count++
	}
	return count > 0 && count <= minLen && len(rest[count:]) == 0
}

func isATXHeading(line string) bool {
	indent, rest := leadingSpaces(line)
	if indent > 3 {
		return false
	}
	hashes := 0
	for hashes < len(rest) && rest[hashes] == '#' {
		hashes++
	}
	if hashes < 1 || hashes > 6 {
		return false
	}
	return hashes == len(rest) || rest[hashes] == ' ' || rest[hashes] == '\t'
}

func couldContinuePreviousBlock(line string) bool {
	if len(line) == 0 {
		return true
	}
	// Indented continuation of a list item or indented code block.
	if line[0] == ' ' || line[0] == '\t' {
		return true
	}
	// List markers (`- `, `* `, `+ `), blockquotes (`>`), table rows (`|`), setext underlines (`===`/`---`).
	switch line[0] {
	case '-', '*', '+', '>', '|', '=':
		return true
	}
	// Ordered list marker `digits.` or `digits)`.
	digits := 0
	for digits < len(line) && line[digits] >= '0' && line[digits] <= '9' {
		digits++
	}
	if digits > 0 && digits < len(line) && (line[digits] == '.' || line[digits] == ')') {
		return true
	}
	// Reference link or footnote definition.
	if line[0] == '[' {
		return true
	}
	return false
}

func opensHTMLBlock(line string) htmlBlockKind {
	indent, rest := leadingSpaces(line)
	if indent > 3 || len(rest) < 2 || rest[0] != '<' {
		return htmlBlockNone
	}
	if strings.HasPrefix(rest, "<!--") {
		return htmlBlockType2
	}
	if strings.HasPrefix(rest, "<?") {
		return htmlBlockType3
	}
	if strings.HasPrefix(rest, "<![CDATA[") {
		return htmlBlockType5
	}
	if len(rest) >= 3 && rest[1] == '!' && rest[2] >= 'A' && rest[2] <= 'Z' {
		return htmlBlockType4
	}
	lower := strings.ToLower(rest)
	for _, tag := range []string{"<pre", "<script", "<style", "<textarea"} {
		if strings.HasPrefix(lower, tag) {
			if len(lower) == len(tag) {
				return htmlBlockType1
			}
			next := lower[len(tag)]
			if next == ' ' || next == '\t' || next == '>' {
				return htmlBlockType1
			}
		}
	}
	return htmlBlockNone
}

func closesHTMLBlock(line string, kind htmlBlockKind) bool {
	switch kind {
	case htmlBlockType1:
		lower := strings.ToLower(line)
		return strings.Contains(lower, "</pre>") ||
			strings.Contains(lower, "</script>") ||
			strings.Contains(lower, "</style>") ||
			strings.Contains(lower, "</textarea>")
	case htmlBlockType2:
		return strings.Contains(line, "-->")
	case htmlBlockType3:
		return strings.Contains(line, "?>")
	case htmlBlockType4:
		return strings.IndexByte(line, '>') >= 0
	case htmlBlockType5:
		return strings.Contains(line, "]]>")
	default:
		return true
	}
}

// ContainsDeferredRefDef reports whether slice contains a Markdown link reference
// or footnote definition (`[id]: ...`).
func ContainsDeferredRefDef(slice string) bool {
	for _, rawLine := range strings.Split(slice, "\n") {
		line := stripTrailingCR(rawLine)
		indent, rest := leadingSpaces(line)
		if indent <= 3 && strings.HasPrefix(rest, "[") {
			closeIdx := strings.Index(rest, "]:")
			if closeIdx > 1 {
				return true
			}
		}
	}
	return false
}
