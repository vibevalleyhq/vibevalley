package termvt

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

const maxCommandBlocks = 64

// Damage tracks which viewport rows need re-rendering since the previous snapshot.
type Damage struct {
	Full bool
	Rows []bool
}

func newDamage(rows int) Damage {
	return Damage{
		Full: true,
		Rows: make([]bool, rows),
	}
}

// MarkFull marks the entire viewport dirty.
func (d *Damage) MarkFull() {
	d.Full = true
}

// MarkRow marks a single viewport row dirty.
func (d *Damage) MarkRow(row int) {
	if d.Full || row < 0 || row >= len(d.Rows) {
		return
	}
	d.Rows[row] = true
}

// Reset clears all dirty flags for the next frame.
func (d *Damage) Reset(rows int) {
	d.Full = false
	if len(d.Rows) != rows {
		d.Rows = make([]bool, rows)
		return
	}
	clear(d.Rows)
}

// EngineEventKind identifies side-effect events produced while advancing the VT parser.
type EngineEventKind uint8

const (
	EngineEventBell EngineEventKind = iota
	EngineEventTitle
	EngineEventResetTitle
	EngineEventPtyWrite
	EngineEventColorRequest
	EngineEventSizeRequest
)

// EngineEvent is emitted by TermEngine during FeedBytes and drained by the session runner.
type EngineEvent struct {
	Kind        EngineEventKind
	Text        string
	ColorIndex  int
	Terminator  string
	SizePixels  bool
	ColorPrefix string
}

// TrackedPoint pins a position to a primary-screen line via monotonic scrollEpoch.
type TrackedPoint struct {
	AbsLine int64
	Col     int
}

type commandBlockRecord struct {
	info        CommandBlock
	started     time.Time
	outputStart *TrackedPoint
	outputEnd   *TrackedPoint
}

type savedCursorState struct {
	line        int
	col         int
	template    Cell
	originMode  bool
	pendingWrap bool
	charset     int
	charsets    [4]byte
}

// TermEngine is the pure synchronous VT/ANSI terminal state machine.
type TermEngine struct {
	parser *ansi.Parser

	primary *Grid
	alt     *Grid
	active  *Grid

	cursorLine  int
	cursorCol   int
	pendingWrap bool
	template    Cell

	cursorShape    CursorShape
	cursorBlinking bool

	savedPrimary savedCursorState
	savedAlt     savedCursorState

	mode         TermMode
	scrollTop    int // inclusive
	scrollBottom int // exclusive
	tabStops     []bool

	activeCharset int
	charsets      [4]byte // 'B' = ASCII, '0' = DEC Special Graphics

	// Dynamic color overrides: 0..255 = palette, 256 = fg, 257 = bg, 258 = cursor.
	colorOverrides [259]*Rgb

	kittyStackPrimary []uint32
	kittyStackAlt     []uint32

	titleStack []string
	lastRune   rune

	damage Damage
	events []EngineEvent

	// Mode 2026 synchronized output hold start timestamp (nil when not held).
	HoldSince *time.Time

	// Selection managed by SelectionState.
	selection *gridSelection

	maxScrollback int
	scrollEpoch   int64
	blocks        []commandBlockRecord
	nextBlockID   uint64
	inputStart    *TrackedPoint
}

// NewTermEngine constructs a TermEngine at size with up to scrollbackLines of history.
func NewTermEngine(size TermSize, scrollbackLines int) *TermEngine {
	cols := max(int(size.Cols), 2)
	rows := max(int(size.Rows), 1)
	primary := newGrid(cols, rows, scrollbackLines)
	alt := newGrid(cols, rows, 0)

	e := &TermEngine{
		primary:        primary,
		alt:            alt,
		active:         primary,
		template:       blankCell(),
		cursorShape:    CursorBlock,
		cursorBlinking: true,
		mode:           ModeDefault,
		scrollTop:      0,
		scrollBottom:   rows,
		charsets:       [4]byte{'B', 'B', 'B', 'B'},
		damage:         newDamage(rows),
		maxScrollback:  scrollbackLines,
		nextBlockID:    1,
	}
	e.resetTabStops(cols)
	e.initParser()
	return e
}

func (e *TermEngine) initParser() {
	p := ansi.NewParser()
	p.SetHandler(ansi.Handler{
		Print:     e.onPrint,
		Execute:   e.onExecute,
		HandleCsi: e.onCsi,
		HandleEsc: e.onEsc,
		HandleOsc: e.onOsc,
	})
	e.parser = p
}

func (e *TermEngine) resetTabStops(cols int) {
	e.tabStops = make([]bool, cols)
	for i := 8; i < cols; i += 8 {
		e.tabStops[i] = true
	}
}

// FeedBytes advances the VT state machine with raw PTY output bytes.
func (e *TermEngine) FeedBytes(data []byte) {
	if len(data) == 0 {
		return
	}
	e.parser.Parse(data)
}

// DrainEvents returns and clears all pending EngineEvents.
func (e *TermEngine) DrainEvents() []EngineEvent {
	if len(e.events) == 0 {
		return nil
	}
	out := e.events
	e.events = nil
	return out
}

func (e *TermEngine) emit(ev EngineEvent) {
	e.events = append(e.events, ev)
}

// Cols returns the current grid width in columns.
func (e *TermEngine) Cols() int { return e.active.cols }

// Rows returns the current visible grid height in rows.
func (e *TermEngine) Rows() int { return e.active.rows }

// Mode returns the active TermMode bitset.
func (e *TermEngine) Mode() TermMode { return e.mode }

// IsAltScreen reports whether the alternate screen buffer is active.
func (e *TermEngine) IsAltScreen() bool { return e.mode.Has(ModeAltScreen) }

// IsMouseTracking reports whether any mouse reporting mode is enabled.
func (e *TermEngine) IsMouseTracking() bool { return e.mode.Any(ModeMouseMask) }

// DisplayOffset returns how many lines the viewport is scrolled up into scrollback.
func (e *TermEngine) DisplayOffset() int { return e.active.displayOffset }

// HistorySize returns the number of lines currently stored in scrollback.
func (e *TermEngine) HistorySize() int { return e.active.historyLen }

// DamageState returns the current viewport Damage tracker.
func (e *TermEngine) DamageState() Damage { return e.damage }

// ResetDamage clears dirty row flags after rendering a frame.
func (e *TermEngine) ResetDamage() { e.damage.Reset(e.active.rows) }

// ScrollDisplay scrolls the primary viewport by delta lines (+ = older, - = newer).
func (e *TermEngine) ScrollDisplay(delta int) {
	before := e.active.displayOffset
	e.active.scrollDisplay(delta)
	if e.active.displayOffset != before {
		e.damage.MarkFull()
	}
}

// ScrollToBottom resets display scroll offset to 0, reporting whether it changed.
func (e *TermEngine) ScrollToBottom() bool {
	if e.active.scrollToBottom() {
		e.damage.MarkFull()
		return true
	}
	return false
}

// Resize resizes both primary and alternate screen buffers, reflowing primary
// lines and pulling wrapped lines back into empty rows below the cursor when narrowing.
func (e *TermEngine) Resize(size TermSize) {
	newCols := max(int(size.Cols), 2)
	newRows := max(int(size.Rows), 1)
	oldCols := e.active.cols
	oldRows := e.active.rows
	if newCols == oldCols && newRows == oldRows {
		return
	}

	initialHist := e.primary.historyLen
	cur := GridPoint{Line: e.cursorLine, Col: e.cursorCol}

	if e.IsAltScreen() {
		cur = e.alt.resize(newCols, newRows, cur, false)
		e.primary.resize(newCols, newRows, GridPoint{Line: e.savedPrimary.line, Col: e.savedPrimary.col}, true)
	} else {
		if newRows != oldRows {
			cur = e.primary.resize(oldCols, newRows, cur, true)
		}
		histBeforeWidth := e.primary.historyLen
		if newCols != oldCols {
			cur = e.primary.resize(newCols, newRows, cur, true)
		}
		// When narrowing columns causes rows to wrap, pull lines pushed into
		// scrollback back into unused empty rows below the cursor.
		if newCols < oldCols {
			pushed := max(e.primary.historyLen-histBeforeWidth, 0)
			emptyBelow := e.emptyRowsBelowCursor(cur.Line)
			pull := min(pushed, min(emptyBelow, max(newRows-1, 0)))
			if pull > 0 {
				cur = e.primary.resize(newCols, newRows-pull, cur, true)
				cur = e.primary.resize(newCols, newRows, cur, true)
			}
		}
		e.alt.resize(newCols, newRows, GridPoint{}, false)
	}

	e.cursorLine = clampInt(cur.Line, 0, newRows-1)
	e.cursorCol = clampInt(cur.Col, 0, newCols-1)
	e.pendingWrap = false
	e.scrollTop = 0
	e.scrollBottom = newRows
	e.resetTabStops(newCols)
	e.scrollEpoch += int64(e.primary.historyLen - initialHist)
	e.selection = nil
	e.damage.MarkFull()
}

func (e *TermEngine) emptyRowsBelowCursor(cursorRow int) int {
	count := 0
	for y := e.primary.rows - 1; y > cursorRow; y-- {
		if e.primary.lineAt(y).isEmpty() {
			count++
		} else {
			break
		}
	}
	return count
}

// ColorResponse resolves a dynamic color query (0..255, 256=fg, 257=bg, 258=cursor) against theme.
func (e *TermEngine) ColorResponse(index int, theme Theme) Rgb {
	return ResolveColorIndex(index, e.colorOverrides[:], theme)
}

// TrackCursor returns the current cursor pinned to a monotonic primary-screen line,
// or nil on the alternate screen.
func (e *TermEngine) TrackCursor() *TrackedPoint {
	if e.IsAltScreen() {
		return nil
	}
	return &TrackedPoint{
		AbsLine: e.scrollEpoch + int64(e.cursorLine),
		Col:     e.cursorCol,
	}
}

func (e *TermEngine) resolvePoint(pt TrackedPoint) (GridPoint, bool) {
	line := int(pt.AbsLine - e.scrollEpoch)
	if line < e.primary.topmostLine() || line > e.primary.bottommostLine() {
		return GridPoint{}, false
	}
	col := clampInt(pt.Col, 0, e.primary.cols-1)
	return GridPoint{Line: line, Col: col}, true
}

func (e *TermEngine) previousCell(pt GridPoint) (GridPoint, bool) {
	if pt.Col > 0 {
		return GridPoint{Line: pt.Line, Col: pt.Col - 1}, true
	}
	if pt.Line > e.primary.topmostLine() {
		return GridPoint{Line: pt.Line - 1, Col: e.primary.cols - 1}, true
	}
	return GridPoint{}, false
}

// OnPromptStart handles OSC 133;A.
func (e *TermEngine) OnPromptStart() {
	e.inputStart = nil
}

// OnInputStart handles OSC 133;B.
func (e *TermEngine) OnInputStart() {
	e.inputStart = e.TrackCursor()
}

// OnOutputStart handles OSC 133;C and returns the newly started CommandBlock.
func (e *TermEngine) OnOutputStart(command string) CommandBlock {
	outputStart := e.TrackCursor()
	if strings.TrimSpace(command) == "" {
		command = e.typedCommand(outputStart)
	}
	e.inputStart = nil
	info := CommandBlock{
		ID:      e.nextBlockID,
		Command: strings.TrimSpace(command),
	}
	e.nextBlockID++
	if len(e.blocks) >= maxCommandBlocks {
		e.blocks = e.blocks[1:]
	}
	e.blocks = append(e.blocks, commandBlockRecord{
		info:        info,
		started:     time.Now(),
		outputStart: outputStart,
	})
	return info
}

// OnCommandEnd handles OSC 133;D and returns the finished CommandBlock, if one was active.
func (e *TermEngine) OnCommandEnd(exitCode *int) *CommandBlock {
	outputEnd := e.TrackCursor()
	if len(e.blocks) == 0 {
		return nil
	}
	block := &e.blocks[len(e.blocks)-1]
	if block.outputEnd != nil || block.info.DurationMS != nil {
		return nil
	}
	block.outputEnd = outputEnd
	if exitCode != nil {
		c := *exitCode
		block.info.ExitCode = &c
	}
	dur := uint64(time.Since(block.started).Milliseconds())
	block.info.DurationMS = &dur
	cp := block.info
	return &cp
}

func (e *TermEngine) typedCommand(outputStart *TrackedPoint) string {
	if e.inputStart == nil || outputStart == nil {
		return ""
	}
	start, ok := e.resolvePoint(*e.inputStart)
	if !ok {
		return ""
	}
	end, ok := e.resolvePoint(*outputStart)
	if !ok {
		return ""
	}
	prev, ok := e.previousCell(end)
	if !ok || prev.Less(start) {
		return ""
	}
	return e.primary.boundsToString(start, prev)
}

// CommandOutput returns the captured plain-text output of a finished OSC 133 command block.
func (e *TermEngine) CommandOutput(id uint64) (string, bool) {
	if e.IsAltScreen() {
		return "", false
	}
	var rec *commandBlockRecord
	for i := range e.blocks {
		if e.blocks[i].info.ID == id {
			rec = &e.blocks[i]
			break
		}
	}
	if rec == nil || rec.outputStart == nil || rec.outputEnd == nil {
		return "", false
	}
	start, ok := e.resolvePoint(*rec.outputStart)
	if !ok {
		return "", false
	}
	end, ok := e.resolvePoint(*rec.outputEnd)
	if !ok {
		return "", false
	}
	prev, ok := e.previousCell(end)
	if !ok {
		return "", true
	}
	if prev.Less(start) {
		return "", true
	}
	text := e.primary.boundsToString(start, prev)
	return strings.TrimRight(text, "\r\n"), true
}

// ScrollbackText returns plain UTF-8 text of the last maxLines lines of scrollback + screen.
func (e *TermEngine) ScrollbackText(maxLines int) string {
	total := e.active.totalLines()
	if total == 0 || maxLines <= 0 {
		return ""
	}
	kept := min(maxLines, total)
	bottom := e.active.bottommostLine()
	first := bottom + 1 - kept
	return e.active.boundsToString(
		GridPoint{Line: first, Col: 0},
		GridPoint{Line: bottom, Col: e.active.cols - 1},
	)
}

// EncodePaste encodes pasted text for bracketed paste mode (?2004) or plain mode.
func EncodePaste(text string, bracketed bool) []byte {
	if bracketed {
		sanitized := strings.ReplaceAll(text, "\x1b[201~", "")
		out := make([]byte, 0, len(sanitized)+12)
		out = append(out, "\x1b[200~"...)
		out = append(out, sanitized...)
		out = append(out, "\x1b[201~"...)
		return out
	}
	replaced := strings.ReplaceAll(text, "\r\n", "\r")
	replaced = strings.ReplaceAll(replaced, "\n", "\r")
	return []byte(replaced)
}

// --- Parser callbacks ---

func (e *TermEngine) scrollUpTracked(top, bottom, count int) {
	saveScrollback := !e.IsAltScreen() && top == 0 && bottom == e.active.rows
	beforeHist := e.primary.historyLen
	template := blankCellWithBg(e.template.Bg)
	e.active.scrollUp(top, bottom, count, template, saveScrollback)
	if saveScrollback {
		afterHist := e.primary.historyLen
		delta := count
		if beforeHist < e.maxScrollback {
			delta = max(afterHist-beforeHist, 0)
		}
		e.scrollEpoch += int64(delta)
	}
	e.damage.MarkFull()
}

func (e *TermEngine) mapCharset(r rune) rune {
	if e.charsets[e.activeCharset] != '0' {
		return r
	}
	// DEC Special Graphics box-drawing translation table (0x5F..0x7E).
	switch r {
	case '_':
		return ' '
	case '`':
		return '◆'
	case 'a':
		return '▒'
	case 'b':
		return '\u2409'
	case 'c':
		return '\u240c'
	case 'd':
		return '\u240d'
	case 'e':
		return '\u240a'
	case 'f':
		return '°'
	case 'g':
		return '±'
	case 'h':
		return '\u2424'
	case 'i':
		return '\u240b'
	case 'j':
		return '┘'
	case 'k':
		return '┐'
	case 'l':
		return '┌'
	case 'm':
		return '└'
	case 'n':
		return '┼'
	case 'o':
		return '⎺'
	case 'p':
		return '⎻'
	case 'q':
		return '─'
	case 'r':
		return '⎼'
	case 's':
		return '⎽'
	case 't':
		return '├'
	case 'u':
		return '┤'
	case 'v':
		return '┴'
	case 'w':
		return '┬'
	case 'x':
		return '│'
	case 'y':
		return '≤'
	case 'z':
		return '≥'
	case '{':
		return 'π'
	case '|':
		return '≠'
	case '}':
		return '£'
	case '~':
		return '·'
	default:
		return r
	}
}

func runeDisplayWidth(r rune) int {
	if r < 0x20 || r == 0x7f {
		return 0
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x200d || (r >= 0xfe00 && r <= 0xfe0f) {
		return 0
	}
	w := uniseg.StringWidth(string(r))
	if w > 2 {
		return 2
	}
	return w
}

func (e *TermEngine) onPrint(r rune) {
	r = e.mapCharset(r)
	w := runeDisplayWidth(r)

	// Zero-width combining mark: attach to the previous cell.
	if w == 0 {
		row := e.active.lineAt(e.cursorLine)
		col := e.cursorCol
		if !e.pendingWrap && col > 0 {
			col--
		}
		if col < len(row.Cells) && row.Cells[col].Flags.Has(FlagWideCharSpacer) && col > 0 {
			col--
		}
		if col >= 0 && col < len(row.Cells) {
			row.Cells[col].Combining = append(row.Cells[col].Combining, r)
			e.damage.MarkRow(e.cursorLine)
		}
		return
	}

	e.lastRune = r
	cols := e.active.cols

	// Handle deferred wrap or wide character not fitting on the last column.
	if e.pendingWrap || (w == 2 && e.cursorCol+1 >= cols) {
		if e.mode.Has(ModeLineWrap) {
			row := e.active.lineAt(e.cursorLine)
			if w == 2 && !e.pendingWrap && e.cursorCol == cols-1 {
				// Clear orphaned last column before wrapping wide char.
				row.Cells[cols-1] = blankCellWithBg(e.template.Bg)
			}
			row.Cells[cols-1].Flags |= FlagWrapLine
			e.damage.MarkRow(e.cursorLine)
			e.cursorCol = 0
			e.pendingWrap = false
			e.linefeed()
		} else {
			e.pendingWrap = false
			e.cursorCol = cols - w
		}
	}

	row := e.active.lineAt(e.cursorLine)

	// Insert mode (IRM): shift cells right.
	if e.mode.Has(ModeInsert) {
		e.insertBlankInRow(row, e.cursorCol, w)
	}

	// Overwriting part of an existing wide char clears its partner cell.
	e.clearWideOverlap(row, e.cursorCol)
	if w == 2 && e.cursorCol+1 < cols {
		e.clearWideOverlap(row, e.cursorCol+1)
	}

	cell := e.template
	cell.Rune = r
	cell.Combining = nil
	cell.Flags &^= FlagWideChar | FlagWideCharSpacer | FlagWrapLine
	if w == 2 {
		cell.Flags |= FlagWideChar
	}
	row.Cells[e.cursorCol] = cell

	if w == 2 && e.cursorCol+1 < cols {
		spacer := blankCellWithBg(e.template.Bg)
		spacer.Flags = FlagWideCharSpacer
		spacer.Hyperlink = e.template.Hyperlink
		row.Cells[e.cursorCol+1] = spacer
	}
	e.damage.MarkRow(e.cursorLine)

	if e.cursorCol+w >= cols {
		e.cursorCol = cols - 1
		e.pendingWrap = e.mode.Has(ModeLineWrap)
	} else {
		e.cursorCol += w
	}
}

func (e *TermEngine) clearWideOverlap(row *GridLine, col int) {
	if col < 0 || col >= len(row.Cells) {
		return
	}
	if row.Cells[col].Flags.Has(FlagWideCharSpacer) && col > 0 {
		row.Cells[col-1] = blankCellWithBg(e.template.Bg)
	} else if row.Cells[col].Flags.Has(FlagWideChar) && col+1 < len(row.Cells) {
		row.Cells[col+1] = blankCellWithBg(e.template.Bg)
	}
}

func (e *TermEngine) insertBlankInRow(row *GridLine, col, count int) {
	cols := len(row.Cells)
	if col >= cols || count <= 0 {
		return
	}
	count = min(count, cols-col)
	copy(row.Cells[col+count:], row.Cells[col:cols-count])
	tmpl := blankCellWithBg(e.template.Bg)
	for i := col; i < col+count; i++ {
		row.Cells[i] = tmpl
	}
	row.Cells[cols-1].Flags &^= FlagWrapLine
}

func (e *TermEngine) linefeed() {
	if e.cursorLine+1 == e.scrollBottom {
		e.scrollUpTracked(e.scrollTop, e.scrollBottom, 1)
	} else if e.cursorLine+1 < e.active.rows {
		e.cursorLine++
	}
}

func (e *TermEngine) reverseIndex() {
	if e.cursorLine == e.scrollTop {
		e.active.scrollDown(e.scrollTop, e.scrollBottom, 1, blankCellWithBg(e.template.Bg))
		e.damage.MarkFull()
	} else if e.cursorLine > 0 {
		e.cursorLine--
	}
}

func (e *TermEngine) onExecute(b byte) {
	switch b {
	case 0x07: // BEL
		e.emit(EngineEvent{Kind: EngineEventBell})
	case 0x08: // BS
		e.pendingWrap = false
		if e.cursorCol > 0 {
			e.cursorCol--
		}
	case 0x09: // HT
		e.putTab(1)
	case 0x0a, 0x0b, 0x0c: // LF, VT, FF
		e.pendingWrap = false
		e.linefeed()
		if e.mode.Has(ModeLNM) {
			e.cursorCol = 0
		}
	case 0x0d: // CR
		e.pendingWrap = false
		e.cursorCol = 0
	case 0x0e: // SO
		e.activeCharset = 1
	case 0x0f: // SI
		e.activeCharset = 0
	}
}

func (e *TermEngine) putTab(count int) {
	if count <= 0 {
		count = 1
	}
	e.pendingWrap = false
	cols := e.active.cols
	for range count {
		next := cols - 1
		for c := e.cursorCol + 1; c < cols; c++ {
			if c < len(e.tabStops) && e.tabStops[c] {
				next = c
				break
			}
		}
		e.cursorCol = next
	}
}

func (e *TermEngine) onEsc(cmd ansi.Cmd) {
	final := cmd.Final()
	inter := cmd.Intermediate()
	switch inter {
	case 0:
		switch final {
		case 'c': // RIS full reset
			e.resetState()
		case 'D': // IND
			e.pendingWrap = false
			e.linefeed()
		case 'E': // NEL
			e.pendingWrap = false
			e.cursorCol = 0
			e.linefeed()
		case 'H': // HTS
			if e.cursorCol < len(e.tabStops) {
				e.tabStops[e.cursorCol] = true
			}
		case 'M': // RI
			e.pendingWrap = false
			e.reverseIndex()
		case '7': // DECSC
			e.saveCursor()
		case '8': // DECRC
			e.restoreCursor()
		case '=': // DECKPAM
			e.mode |= ModeAppKeypad
		case '>': // DECKPNM
			e.mode &^= ModeAppKeypad
		}
	case '#':
		if final == '8' { // DECALN
			e.decaln()
		}
	case '(':
		e.charsets[0] = final
	case ')':
		e.charsets[1] = final
	case '*':
		e.charsets[2] = final
	case '+':
		e.charsets[3] = final
	}
}

func (e *TermEngine) saveCursor() {
	st := savedCursorState{
		line:        e.cursorLine,
		col:         e.cursorCol,
		template:    e.template,
		originMode:  e.mode.Has(ModeOrigin),
		pendingWrap: e.pendingWrap,
		charset:     e.activeCharset,
		charsets:    e.charsets,
	}
	if e.IsAltScreen() {
		e.savedAlt = st
	} else {
		e.savedPrimary = st
	}
}

func (e *TermEngine) restoreCursor() {
	st := e.savedPrimary
	if e.IsAltScreen() {
		st = e.savedAlt
	}
	e.cursorLine = clampInt(st.line, 0, e.active.rows-1)
	e.cursorCol = clampInt(st.col, 0, e.active.cols-1)
	e.template = st.template
	e.pendingWrap = st.pendingWrap
	e.activeCharset = st.charset
	e.charsets = st.charsets
	if st.originMode {
		e.mode |= ModeOrigin
	} else {
		e.mode &^= ModeOrigin
	}
}

func (e *TermEngine) decaln() {
	e.scrollTop = 0
	e.scrollBottom = e.active.rows
	e.cursorLine = 0
	e.cursorCol = 0
	e.pendingWrap = false
	for y := range e.active.rows {
		row := e.active.lineAt(y)
		for x := range row.Cells {
			row.Cells[x] = Cell{Rune: 'E'}
		}
	}
	e.damage.MarkFull()
}

func (e *TermEngine) resetState() {
	cols, rows := e.active.cols, e.active.rows
	e.primary = newGrid(cols, rows, e.maxScrollback)
	e.alt = newGrid(cols, rows, 0)
	e.active = e.primary
	e.cursorLine = 0
	e.cursorCol = 0
	e.pendingWrap = false
	e.template = blankCell()
	e.cursorShape = CursorBlock
	e.cursorBlinking = true
	e.savedPrimary = savedCursorState{}
	e.savedAlt = savedCursorState{}
	e.mode = ModeDefault
	e.scrollTop = 0
	e.scrollBottom = rows
	e.activeCharset = 0
	e.charsets = [4]byte{'B', 'B', 'B', 'B'}
	e.colorOverrides = [259]*Rgb{}
	e.kittyStackPrimary = nil
	e.kittyStackAlt = nil
	e.HoldSince = nil
	e.inputStart = nil
	e.selection = nil
	e.resetTabStops(cols)
	e.damage.MarkFull()
}

func paramAt(params ansi.Params, idx, def int) int {
	v, _, ok := params.Param(idx, def)
	if !ok || v <= 0 {
		return def
	}
	return v
}

func paramRaw(params ansi.Params, idx, def int) int {
	v, _, ok := params.Param(idx, def)
	if !ok {
		return def
	}
	return v
}

func (e *TermEngine) onCsi(cmd ansi.Cmd, params ansi.Params) {
	prefix := cmd.Prefix()
	inter := cmd.Intermediate()
	final := cmd.Final()

	// Private mode CSI ? ...
	if prefix == '?' {
		switch {
		case inter == 0 && final == 'h':
			for i := 0; i < len(params); i++ {
				e.setPrivateMode(paramRaw(params, i, 0))
			}
		case inter == 0 && final == 'l':
			for i := 0; i < len(params); i++ {
				e.unsetPrivateMode(paramRaw(params, i, 0))
			}
		case inter == '$' && final == 'p':
			e.reportPrivateMode(paramRaw(params, 0, 0))
		case inter == 0 && final == 'u':
			// Kitty keyboard query CSI ? u
			flags := e.currentKittyFlags()
			e.emit(EngineEvent{Kind: EngineEventPtyWrite, Text: fmt.Sprintf("\x1b[?%du", flags)})
		}
		return
	}

	// Kitty keyboard protocol CSI > / < / = ... u
	if inter == 0 && final == 'u' {
		switch prefix {
		case '>':
			flags := uint32(paramRaw(params, 0, 0))
			e.pushKittyMode(flags)
			return
		case '<':
			n := paramAt(params, 0, 1)
			e.popKittyModes(n)
			return
		case '=':
			flags := uint32(paramRaw(params, 0, 0))
			behavior := paramRaw(params, 1, 1)
			e.setKittyMode(flags, behavior)
			return
		}
	}

	// Secondary DA (CSI > c)
	if prefix == '>' && inter == 0 && final == 'c' {
		e.emit(EngineEvent{Kind: EngineEventPtyWrite, Text: "\x1b[>0;10;1c"})
		return
	}

	// DECSCUSR cursor style (CSI Ps SP q)
	if prefix == 0 && inter == ' ' && final == 'q' {
		e.setCursorStyle(paramRaw(params, 0, 0))
		return
	}

	if prefix != 0 || inter != 0 {
		return
	}

	switch final {
	case '@': // ICH
		n := paramAt(params, 0, 1)
		row := e.active.lineAt(e.cursorLine)
		e.insertBlankInRow(row, e.cursorCol, n)
		e.damage.MarkRow(e.cursorLine)
	case 'A': // CUU
		n := paramAt(params, 0, 1)
		e.pendingWrap = false
		top := 0
		if e.cursorLine >= e.scrollTop {
			top = e.scrollTop
		}
		e.cursorLine = max(e.cursorLine-n, top)
	case 'B', 'e': // CUD / VPR
		n := paramAt(params, 0, 1)
		e.pendingWrap = false
		bot := e.active.rows - 1
		if e.cursorLine < e.scrollBottom {
			bot = e.scrollBottom - 1
		}
		e.cursorLine = min(e.cursorLine+n, bot)
	case 'C', 'a': // CUF / HPR
		n := paramAt(params, 0, 1)
		e.pendingWrap = false
		e.cursorCol = min(e.cursorCol+n, e.active.cols-1)
	case 'D': // CUB
		n := paramAt(params, 0, 1)
		e.pendingWrap = false
		e.cursorCol = max(e.cursorCol-n, 0)
	case 'E': // CNL
		n := paramAt(params, 0, 1)
		e.pendingWrap = false
		e.cursorLine = min(e.cursorLine+n, e.active.rows-1)
		e.cursorCol = 0
	case 'F': // CPL
		n := paramAt(params, 0, 1)
		e.pendingWrap = false
		e.cursorLine = max(e.cursorLine-n, 0)
		e.cursorCol = 0
	case 'G', '`': // CHA / HPA
		col := paramAt(params, 0, 1) - 1
		e.pendingWrap = false
		e.cursorCol = clampInt(col, 0, e.active.cols-1)
	case 'H', 'f': // CUP / HVP
		row := paramAt(params, 0, 1) - 1
		col := paramAt(params, 1, 1) - 1
		e.gotoPos(row, col)
	case 'I': // CHT
		e.putTab(paramAt(params, 0, 1))
	case 'J': // ED
		e.eraseDisplay(paramRaw(params, 0, 0))
	case 'K': // EL
		e.eraseLine(paramRaw(params, 0, 0))
	case 'L': // IL
		if e.cursorLine >= e.scrollTop && e.cursorLine < e.scrollBottom {
			n := paramAt(params, 0, 1)
			e.pendingWrap = false
			e.cursorCol = 0
			e.active.scrollDown(e.cursorLine, e.scrollBottom, n, blankCellWithBg(e.template.Bg))
			e.damage.MarkFull()
		}
	case 'M': // DL
		if e.cursorLine >= e.scrollTop && e.cursorLine < e.scrollBottom {
			n := paramAt(params, 0, 1)
			e.pendingWrap = false
			e.cursorCol = 0
			e.scrollUpTracked(e.cursorLine, e.scrollBottom, n)
		}
	case 'P': // DCH
		n := paramAt(params, 0, 1)
		row := e.active.lineAt(e.cursorLine)
		cols := len(row.Cells)
		n = min(n, cols-e.cursorCol)
		copy(row.Cells[e.cursorCol:], row.Cells[e.cursorCol+n:])
		tmpl := blankCellWithBg(e.template.Bg)
		for i := cols - n; i < cols; i++ {
			row.Cells[i] = tmpl
		}
		row.Cells[cols-1].Flags &^= FlagWrapLine
		e.damage.MarkRow(e.cursorLine)
	case 'S': // SU
		n := paramAt(params, 0, 1)
		e.scrollUpTracked(e.scrollTop, e.scrollBottom, n)
	case 'T': // SD
		n := paramAt(params, 0, 1)
		e.active.scrollDown(e.scrollTop, e.scrollBottom, n, blankCellWithBg(e.template.Bg))
		e.damage.MarkFull()
	case 'X': // ECH
		n := paramAt(params, 0, 1)
		row := e.active.lineAt(e.cursorLine)
		tmpl := blankCellWithBg(e.template.Bg)
		end := min(e.cursorCol+n, len(row.Cells))
		for i := e.cursorCol; i < end; i++ {
			row.Cells[i] = tmpl
		}
		e.damage.MarkRow(e.cursorLine)
	case 'Z': // CBT
		n := paramAt(params, 0, 1)
		e.pendingWrap = false
		for range n {
			prev := 0
			for c := e.cursorCol - 1; c >= 0; c-- {
				if c < len(e.tabStops) && e.tabStops[c] {
					prev = c
					break
				}
			}
			e.cursorCol = prev
		}
	case 'b': // REP
		if e.lastRune != 0 {
			n := min(paramAt(params, 0, 1), 65535)
			for range n {
				e.onPrint(e.lastRune)
			}
		}
	case 'c': // DA1
		if paramRaw(params, 0, 0) == 0 {
			e.emit(EngineEvent{Kind: EngineEventPtyWrite, Text: "\x1b[?6c"})
		}
	case 'd': // VPA
		row := paramAt(params, 0, 1) - 1
		e.pendingWrap = false
		if e.mode.Has(ModeOrigin) {
			e.cursorLine = clampInt(e.scrollTop+row, e.scrollTop, e.scrollBottom-1)
		} else {
			e.cursorLine = clampInt(row, 0, e.active.rows-1)
		}
	case 'g': // TBC
		switch paramRaw(params, 0, 0) {
		case 0:
			if e.cursorCol < len(e.tabStops) {
				e.tabStops[e.cursorCol] = false
			}
		case 3:
			clear(e.tabStops)
		}
	case 'h': // SM
		for i := 0; i < len(params); i++ {
			switch paramRaw(params, i, 0) {
			case 4:
				e.mode |= ModeInsert
			case 20:
				e.mode |= ModeLNM
			}
		}
	case 'l': // RM
		for i := 0; i < len(params); i++ {
			switch paramRaw(params, i, 0) {
			case 4:
				e.mode &^= ModeInsert
			case 20:
				e.mode &^= ModeLNM
			}
		}
	case 'm': // SGR
		e.handleSGR(params)
	case 'n': // DSR
		switch paramRaw(params, 0, 0) {
		case 5:
			e.emit(EngineEvent{Kind: EngineEventPtyWrite, Text: "\x1b[0n"})
		case 6:
			r := e.cursorLine + 1
			if e.mode.Has(ModeOrigin) {
				r = e.cursorLine - e.scrollTop + 1
			}
			e.emit(EngineEvent{
				Kind: EngineEventPtyWrite,
				Text: fmt.Sprintf("\x1b[%d;%dR", r, e.cursorCol+1),
			})
		}
	case 'r': // DECSTBM
		top := paramAt(params, 0, 1)
		bot := paramRaw(params, 1, e.active.rows)
		if bot <= 0 {
			bot = e.active.rows
		}
		if top < bot && top >= 1 && bot <= e.active.rows {
			e.scrollTop = top - 1
			e.scrollBottom = bot
			e.gotoPos(0, 0)
		}
	case 's': // SCOSC
		e.saveCursor()
	case 'u': // SCORC
		e.restoreCursor()
	case 't': // XTWINOPS
		switch paramRaw(params, 0, 0) {
		case 14:
			e.emit(EngineEvent{Kind: EngineEventSizeRequest, SizePixels: true})
		case 18:
			e.emit(EngineEvent{Kind: EngineEventSizeRequest, SizePixels: false})
		}
	}
}

func (e *TermEngine) gotoPos(row, col int) {
	e.pendingWrap = false
	if e.mode.Has(ModeOrigin) {
		e.cursorLine = clampInt(e.scrollTop+row, e.scrollTop, e.scrollBottom-1)
	} else {
		e.cursorLine = clampInt(row, 0, e.active.rows-1)
	}
	e.cursorCol = clampInt(col, 0, e.active.cols-1)
}

func (e *TermEngine) eraseDisplay(mode int) {
	tmpl := blankCellWithBg(e.template.Bg)
	switch mode {
	case 0: // cursor to end
		e.eraseLine(0)
		for y := e.cursorLine + 1; y < e.active.rows; y++ {
			e.active.lineAt(y).reset(tmpl)
			e.damage.MarkRow(y)
		}
	case 1: // start to cursor
		for y := 0; y < e.cursorLine; y++ {
			e.active.lineAt(y).reset(tmpl)
			e.damage.MarkRow(y)
		}
		e.eraseLine(1)
	case 2: // whole screen
		if !e.IsAltScreen() {
			used := e.viewportClearScrollLines()
			if used > 0 {
				e.scrollUpTracked(0, e.active.rows, used)
			}
		}
		for y := 0; y < e.active.rows; y++ {
			e.active.lineAt(y).reset(tmpl)
		}
		e.damage.MarkFull()
	case 3: // scrollback
		if !e.IsAltScreen() {
			e.primary.historyLen = 0
			e.primary.displayOffset = 0
			e.damage.MarkFull()
		}
	}
}

func (e *TermEngine) viewportClearScrollLines() int {
	for y := e.active.rows - 1; y >= 0; y-- {
		if !e.active.lineAt(y).isEmpty() {
			return y + 1
		}
	}
	return 0
}

func (e *TermEngine) eraseLine(mode int) {
	row := e.active.lineAt(e.cursorLine)
	tmpl := blankCellWithBg(e.template.Bg)
	switch mode {
	case 0: // cursor to end of line
		for x := e.cursorCol; x < len(row.Cells); x++ {
			row.Cells[x] = tmpl
		}
	case 1: // start of line to cursor
		end := min(e.cursorCol+1, len(row.Cells))
		for x := 0; x < end; x++ {
			row.Cells[x] = tmpl
		}
	case 2: // whole line
		row.reset(tmpl)
	}
	e.damage.MarkRow(e.cursorLine)
}

func (e *TermEngine) setCursorStyle(ps int) {
	switch ps {
	case 0, 1:
		e.cursorShape = CursorBlock
		e.cursorBlinking = true
	case 2:
		e.cursorShape = CursorBlock
		e.cursorBlinking = false
	case 3:
		e.cursorShape = CursorUnderline
		e.cursorBlinking = true
	case 4:
		e.cursorShape = CursorUnderline
		e.cursorBlinking = false
	case 5:
		e.cursorShape = CursorBar
		e.cursorBlinking = true
	case 6:
		e.cursorShape = CursorBar
		e.cursorBlinking = false
	}
}

func (e *TermEngine) setPrivateMode(mode int) {
	switch mode {
	case 1:
		e.mode |= ModeAppCursor
	case 6:
		e.mode |= ModeOrigin
		e.gotoPos(0, 0)
	case 7:
		e.mode |= ModeLineWrap
	case 12:
		e.cursorBlinking = true
	case 25:
		e.mode |= ModeShowCursor
	case 47, 1047:
		e.enterAltScreen(false)
	case 1000:
		e.mode &^= ModeMouseMask
		e.mode |= ModeMouseReportClick
	case 1002:
		e.mode &^= ModeMouseMask
		e.mode |= ModeMouseDrag
	case 1003:
		e.mode &^= ModeMouseMask
		e.mode |= ModeMouseMotion
	case 1004:
		e.mode |= ModeFocusInOut
	case 1005:
		e.mode |= ModeUTF8Mouse
	case 1006:
		e.mode |= ModeSGRMouse
	case 1007:
		e.mode |= ModeAlternateScroll
	case 1048:
		e.saveCursor()
	case 1049:
		e.saveCursor()
		e.enterAltScreen(true)
	case 2004:
		e.mode |= ModeBracketedPaste
	case 2026:
		now := time.Now()
		e.HoldSince = &now
		e.mode |= ModeSyncUpdate
	}
}

func (e *TermEngine) unsetPrivateMode(mode int) {
	switch mode {
	case 1:
		e.mode &^= ModeAppCursor
	case 6:
		e.mode &^= ModeOrigin
		e.gotoPos(0, 0)
	case 7:
		e.mode &^= ModeLineWrap
	case 12:
		e.cursorBlinking = false
	case 25:
		e.mode &^= ModeShowCursor
	case 47, 1047:
		e.leaveAltScreen(false)
	case 1000, 1002, 1003:
		e.mode &^= ModeMouseMask
	case 1004:
		e.mode &^= ModeFocusInOut
	case 1005:
		e.mode &^= ModeUTF8Mouse
	case 1006:
		e.mode &^= ModeSGRMouse
	case 1007:
		e.mode &^= ModeAlternateScroll
	case 1048:
		e.restoreCursor()
	case 1049:
		e.leaveAltScreen(true)
	case 2004:
		e.mode &^= ModeBracketedPaste
	case 2026:
		e.HoldSince = nil
		e.mode &^= ModeSyncUpdate
	}
}

func (e *TermEngine) reportPrivateMode(mode int) {
	state := 0 // not recognized
	switch mode {
	case 2026:
		if e.HoldSince != nil {
			state = 1
		} else {
			state = 2
		}
	case 1:
		state = boolModeState(e.mode.Has(ModeAppCursor))
	case 7:
		state = boolModeState(e.mode.Has(ModeLineWrap))
	case 25:
		state = boolModeState(e.mode.Has(ModeShowCursor))
	case 1004:
		state = boolModeState(e.mode.Has(ModeFocusInOut))
	case 1006:
		state = boolModeState(e.mode.Has(ModeSGRMouse))
	case 1049:
		state = boolModeState(e.IsAltScreen())
	case 2004:
		state = boolModeState(e.mode.Has(ModeBracketedPaste))
	}
	e.emit(EngineEvent{
		Kind: EngineEventPtyWrite,
		Text: fmt.Sprintf("\x1b[?%d;%d$y", mode, state),
	})
}

func boolModeState(on bool) int {
	if on {
		return 1
	}
	return 2
}

func (e *TermEngine) enterAltScreen(clearAlt bool) {
	if e.IsAltScreen() {
		return
	}
	e.mode |= ModeAltScreen
	e.active = e.alt
	if clearAlt {
		tmpl := blankCell()
		for y := range e.alt.rows {
			e.alt.lineAt(y).reset(tmpl)
		}
	}
	e.scrollTop = 0
	e.scrollBottom = e.alt.rows
	e.pendingWrap = false
	e.selection = nil
	e.applyKittyFlags(e.currentKittyFlags())
	e.damage.MarkFull()
}

func (e *TermEngine) leaveAltScreen(restore bool) {
	if !e.IsAltScreen() {
		return
	}
	e.mode &^= ModeAltScreen
	e.active = e.primary
	e.scrollTop = 0
	e.scrollBottom = e.primary.rows
	e.pendingWrap = false
	if restore {
		e.restoreCursor()
	}
	e.selection = nil
	e.applyKittyFlags(e.currentKittyFlags())
	e.damage.MarkFull()
}

func (e *TermEngine) kittyStack() *[]uint32 {
	if e.IsAltScreen() {
		return &e.kittyStackAlt
	}
	return &e.kittyStackPrimary
}

func (e *TermEngine) currentKittyFlags() uint32 {
	st := *e.kittyStack()
	if len(st) == 0 {
		return 0
	}
	return st[len(st)-1]
}

func (e *TermEngine) applyKittyFlags(flags uint32) {
	e.mode &^= ModeDisambiguateEscCodes | ModeReportAllKeysAsEsc
	if flags&1 != 0 {
		e.mode |= ModeDisambiguateEscCodes
	}
	if flags&8 != 0 {
		e.mode |= ModeReportAllKeysAsEsc
	}
}

func (e *TermEngine) pushKittyMode(flags uint32) {
	st := e.kittyStack()
	if len(*st) >= 16 {
		*st = (*st)[1:]
	}
	*st = append(*st, flags)
	e.applyKittyFlags(flags)
}

func (e *TermEngine) popKittyModes(n int) {
	st := e.kittyStack()
	if n >= len(*st) {
		*st = nil
	} else {
		*st = (*st)[:len(*st)-n]
	}
	e.applyKittyFlags(e.currentKittyFlags())
}

func (e *TermEngine) setKittyMode(flags uint32, behavior int) {
	st := e.kittyStack()
	cur := e.currentKittyFlags()
	var next uint32
	switch behavior {
	case 2:
		next = cur | flags
	case 3:
		next = cur &^ flags
	default:
		next = flags
	}
	if len(*st) == 0 {
		*st = append(*st, next)
	} else {
		(*st)[len(*st)-1] = next
	}
	e.applyKittyFlags(next)
}

func (e *TermEngine) handleSGR(params ansi.Params) {
	if len(params) == 0 {
		e.resetSGR()
		return
	}
	for i := 0; i < len(params); i++ {
		p, hasMore, _ := params.Param(i, 0)
		switch {
		case p == 0:
			e.resetSGR()
		case p == 1:
			e.template.Flags |= FlagBold
		case p == 2:
			e.template.Flags |= FlagDim
		case p == 3:
			e.template.Flags |= FlagItalic
		case p == 4:
			if hasMore {
				sub, _, _ := params.Param(i+1, 1)
				i++
				if sub == 0 {
					e.template.Flags &^= FlagUnderline
				} else {
					e.template.Flags |= FlagUnderline
				}
			} else {
				e.template.Flags |= FlagUnderline
			}
		case p == 7:
			e.template.Flags |= FlagInverse
		case p == 8:
			e.template.Flags |= FlagHidden
		case p == 9:
			e.template.Flags |= FlagStrikethrough
		case p == 21:
			e.template.Flags |= FlagUnderline
		case p == 22:
			e.template.Flags &^= FlagBold | FlagDim
		case p == 23:
			e.template.Flags &^= FlagItalic
		case p == 24:
			e.template.Flags &^= FlagUnderline
		case p == 27:
			e.template.Flags &^= FlagInverse
		case p == 28:
			e.template.Flags &^= FlagHidden
		case p == 29:
			e.template.Flags &^= FlagStrikethrough
		case p >= 30 && p <= 37:
			e.template.Fg = CellColor{Kind: ColorIndexed, Index: uint8(p - 30)}
		case p == 38:
			color, consumed := parseExtendedColor(params, i)
			if consumed > 0 {
				e.template.Fg = color
				i += consumed
			}
		case p == 39:
			e.template.Fg = CellColor{Kind: ColorDefault}
		case p >= 40 && p <= 47:
			e.template.Bg = CellColor{Kind: ColorIndexed, Index: uint8(p - 40)}
		case p == 48:
			color, consumed := parseExtendedColor(params, i)
			if consumed > 0 {
				e.template.Bg = color
				i += consumed
			}
		case p == 49:
			e.template.Bg = CellColor{Kind: ColorDefault}
		case p >= 90 && p <= 97:
			e.template.Fg = CellColor{Kind: ColorIndexed, Index: uint8(p - 90 + 8)}
		case p >= 100 && p <= 107:
			e.template.Bg = CellColor{Kind: ColorIndexed, Index: uint8(p - 100 + 8)}
		}
	}
}

func (e *TermEngine) resetSGR() {
	link := e.template.Hyperlink
	e.template = blankCell()
	e.template.Hyperlink = link
}

func parseExtendedColor(params ansi.Params, idx int) (CellColor, int) {
	if idx+1 >= len(params) {
		return CellColor{}, 0
	}
	mode, hasMore, _ := params.Param(idx+1, 0)
	switch mode {
	case 5:
		if idx+2 >= len(params) {
			return CellColor{}, 0
		}
		c, _, _ := params.Param(idx+2, 0)
		return CellColor{Kind: ColorIndexed, Index: uint8(clampInt(c, 0, 255))}, 2
	case 2:
		// Support both `38;2;r;g;b` and ITU colon subparam `38:2:cs:r:g:b`.
		if hasMore && idx+5 < len(params) {
			r, _, _ := params.Param(idx+3, 0)
			g, _, _ := params.Param(idx+4, 0)
			b, _, _ := params.Param(idx+5, 0)
			return CellColor{
				Kind: ColorRGB,
				RGB:  Rgb{R: uint8(clampInt(r, 0, 255)), G: uint8(clampInt(g, 0, 255)), B: uint8(clampInt(b, 0, 255))},
			}, 5
		}
		if idx+4 >= len(params) {
			return CellColor{}, 0
		}
		r, _, _ := params.Param(idx+2, 0)
		g, _, _ := params.Param(idx+3, 0)
		b, _, _ := params.Param(idx+4, 0)
		return CellColor{
			Kind: ColorRGB,
			RGB:  Rgb{R: uint8(clampInt(r, 0, 255)), G: uint8(clampInt(g, 0, 255)), B: uint8(clampInt(b, 0, 255))},
		}, 4
	default:
		return CellColor{}, 0
	}
}

func (e *TermEngine) onOsc(cmd int, data []byte) {
	// charmbracelet/x/ansi puts the full OSC string including "<cmd>;" in data.
	body := data
	if semi := bytes.IndexByte(data, ';'); semi >= 0 {
		body = data[semi+1:]
	} else {
		body = nil
	}

	switch cmd {
	case 0, 2: // Set window title
		title := string(body)
		if title == "" {
			e.emit(EngineEvent{Kind: EngineEventResetTitle})
		} else {
			e.emit(EngineEvent{Kind: EngineEventTitle, Text: title})
		}
	case 4: // Dynamic palette color
		parts := strings.Split(string(body), ";")
		for i := 0; i+1 < len(parts); i += 2 {
			idx, err := strconv.Atoi(parts[i])
			if err != nil || idx < 0 || idx > 255 {
				continue
			}
			val := parts[i+1]
			if val == "?" {
				e.emit(EngineEvent{
					Kind:        EngineEventColorRequest,
					ColorIndex:  idx,
					ColorPrefix: fmt.Sprintf("4;%d", idx),
					Terminator:  "\x07",
				})
			} else if rgb, ok := parseXColor(val); ok {
				cp := rgb
				e.colorOverrides[idx] = &cp
				e.damage.MarkFull()
			}
		}
	case 8: // OSC 8 hyperlink: 8;params;uri
		if semi := bytes.IndexByte(body, ';'); semi >= 0 {
			uri := string(body[semi+1:])
			e.template.Hyperlink = uri
		} else {
			e.template.Hyperlink = ""
		}
	case 10, 11, 12: // Foreground / Background / Cursor color
		idx := 256 + (cmd - 10)
		val := string(body)
		if val == "?" {
			e.emit(EngineEvent{
				Kind:        EngineEventColorRequest,
				ColorIndex:  idx,
				ColorPrefix: strconv.Itoa(cmd),
				Terminator:  "\x07",
			})
		} else if rgb, ok := parseXColor(val); ok {
			cp := rgb
			e.colorOverrides[idx] = &cp
			e.damage.MarkFull()
		}
	case 104:
		if len(body) == 0 {
			for i := range 256 {
				e.colorOverrides[i] = nil
			}
			e.damage.MarkFull()
		} else {
			for _, part := range strings.Split(string(body), ";") {
				if idx, err := strconv.Atoi(part); err == nil && idx >= 0 && idx < 256 {
					e.colorOverrides[idx] = nil
					e.damage.MarkFull()
				}
			}
		}
	case 110:
		e.colorOverrides[256] = nil
		e.damage.MarkFull()
	case 111:
		e.colorOverrides[257] = nil
		e.damage.MarkFull()
	case 112:
		e.colorOverrides[258] = nil
		e.damage.MarkFull()
	}
}

func parseXColor(s string) (Rgb, bool) {
	if rest, ok := strings.CutPrefix(s, "rgb:"); ok {
		parts := strings.Split(rest, "/")
		if len(parts) != 3 {
			return Rgb{}, false
		}
		r, ok1 := parseHexComponent(parts[0])
		g, ok2 := parseHexComponent(parts[1])
		b, ok3 := parseHexComponent(parts[2])
		if ok1 && ok2 && ok3 {
			return Rgb{R: r, G: g, B: b}, true
		}
		return Rgb{}, false
	}
	if rest, ok := strings.CutPrefix(s, "#"); ok && len(rest) == 6 {
		r, err1 := strconv.ParseUint(rest[0:2], 16, 8)
		g, err2 := strconv.ParseUint(rest[2:4], 16, 8)
		b, err3 := strconv.ParseUint(rest[4:6], 16, 8)
		if err1 == nil && err2 == nil && err3 == nil {
			return Rgb{R: uint8(r), G: uint8(g), B: uint8(b)}, true
		}
	}
	return Rgb{}, false
}

func parseHexComponent(h string) (uint8, bool) {
	if len(h) == 0 || len(h) > 4 {
		return 0, false
	}
	v, err := strconv.ParseUint(h, 16, 16)
	if err != nil {
		return 0, false
	}
	switch len(h) {
	case 1:
		return uint8(v * 0x11), true
	case 2:
		return uint8(v), true
	case 3:
		return uint8(v >> 4), true
	case 4:
		return uint8(v >> 8), true
	default:
		return 0, false
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
