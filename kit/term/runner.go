package term

import (
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/kit/pty"
	"vibevalley.dev/vibevalley/kit/termvt"
)

const (
	frameSpacing         = 8 * time.Millisecond
	maxHoldDuration      = 1 * time.Second
	exitDrainDuration    = 300 * time.Millisecond
	exitDrainMaxDuration = 3 * time.Second
)

type cmdKind uint8

const (
	cmdKey cmdKind = iota
	cmdText
	cmdPaste
	cmdMouse
	cmdResize
	cmdScrollLines
	cmdScrollToBottom
	cmdSelectionStart
	cmdSelectionExtend
	cmdSelectionClear
	cmdSelectionText
	cmdSetTheme
	cmdScrollbackText
	cmdCommandOutput
	cmdOptionAsAlt
	cmdKill
)

type optString struct {
	val string
	ok  bool
}

type cmdMsg struct {
	kind     cmdKind
	key      KeyInput
	text     string
	mouse    MouseInput
	size     TermSize
	delta    int
	point    Point
	selMode  SelectionMode
	theme    Theme
	maxLines int
	blockID  uint64
	flag     bool
	strReply chan string
	optReply chan optString
}

// Runner owns the VT engine and OS PTY on a single goroutine, processing input
// commands, PTY output, OSC marks, throttled snapshot publication, and graceful teardown.
type Runner struct {
	engine    *termvt.TermEngine
	osc       *termvt.OscScanner
	builder   *termvt.Builder
	input     *termvt.Input
	selection termvt.SelectionState
	pty       *pty.Pty
	shared    *sharedState
	onEvent   func(TermEvent)

	size        TermSize
	theme       Theme
	title       string
	hasTitle    bool
	dirty       bool
	lastPublish time.Time

	eof           bool
	childExited   bool
	childExitCode *int
	exitedAt      *time.Time
	exitDeadline  *time.Time
	shutdownStage pty.ShutdownStage
	finished      bool
}

// NewRunner constructs a Runner bound to p and shared state.
func NewRunner(opts SpawnOptions, p *pty.Pty, shared *sharedState, onEvent func(TermEvent)) *Runner {
	sz := opts.Size
	if sz.Cols < 2 {
		sz.Cols = 2
	}
	if sz.Rows < 1 {
		sz.Rows = 1
	}
	return &Runner{
		engine:      termvt.NewTermEngine(sz, opts.ScrollbackLines),
		osc:         termvt.NewOscScanner(),
		builder:     termvt.NewBuilder(),
		input:       termvt.NewInput(),
		pty:         p,
		shared:      shared,
		onEvent:     onEvent,
		size:        sz,
		theme:       opts.Theme,
		dirty:       true,
		lastPublish: time.Now().Add(-frameSpacing),
	}
}

func (r *Runner) emit(ev TermEvent) {
	if r.onEvent != nil {
		r.onEvent(ev)
	}
	if r.shared != nil {
		r.shared.emitToSubs(ev)
	}
}

func (r *Runner) feed(data []byte) {
	rest := data
	for len(rest) > 0 {
		consumed, oscEv := r.osc.NextChunk(rest)
		chunk := rest[:consumed]
		rest = rest[consumed:]
		r.engine.FeedBytes(chunk)
		r.drainEngineEvents()
		if oscEv != nil {
			r.onOscEvent(*oscEv)
		}
	}
	r.dirty = true
}

func (r *Runner) onOscEvent(ev termvt.OscEvent) {
	switch ev.Kind {
	case termvt.OscEventPwd:
		r.shared.cwdMu.Lock()
		r.shared.cwd = ev.Pwd
		r.shared.cwdMu.Unlock()
		r.emit(TermEvent{Kind: termvt.EventCwdChanged, Cwd: ev.Pwd})
	case termvt.OscEventPrompt:
		switch ev.Prompt.Kind {
		case termvt.PromptMarkStart:
			r.engine.OnPromptStart()
		case termvt.PromptMarkInputStart:
			r.engine.OnInputStart()
		case termvt.PromptMarkOutputStart:
			info := r.engine.OnOutputStart(ev.Prompt.Command)
			r.emit(TermEvent{Kind: termvt.EventCommandStarted, Command: &info})
		case termvt.PromptMarkCommandEnd:
			if info := r.engine.OnCommandEnd(ev.Prompt.ExitCode); info != nil {
				r.emit(TermEvent{Kind: termvt.EventCommandFinished, Command: info})
			}
		}
	}
}

func (r *Runner) drainEngineEvents() {
	for _, ev := range r.engine.DrainEvents() {
		switch ev.Kind {
		case termvt.EngineEventBell:
			r.emit(TermEvent{Kind: termvt.EventBell})
		case termvt.EngineEventTitle:
			r.title = ev.Text
			r.hasTitle = ev.Text != ""
			r.emit(TermEvent{Kind: termvt.EventTitleChanged, Title: ev.Text})
		case termvt.EngineEventResetTitle:
			r.title = ""
			r.hasTitle = false
			r.emit(TermEvent{Kind: termvt.EventTitleChanged, Title: ""})
		case termvt.EngineEventPtyWrite:
			if r.pty != nil {
				r.pty.Write([]byte(ev.Text))
			}
		case termvt.EngineEventColorRequest:
			if r.pty != nil {
				rgb := r.engine.ColorResponse(ev.ColorIndex, r.theme)
				resp := fmt.Sprintf("\x1b]%s;rgb:%02x%02x/%02x%02x/%02x%02x%s",
					ev.ColorPrefix, rgb.R, rgb.R, rgb.G, rgb.G, rgb.B, rgb.B, ev.Terminator)
				r.pty.Write([]byte(resp))
			}
		case termvt.EngineEventSizeRequest:
			if r.pty != nil {
				if ev.SizePixels {
					h := int(r.size.Rows) * int(r.size.CellHeightPx)
					w := int(r.size.Cols) * int(r.size.CellWidthPx)
					r.pty.Write([]byte(fmt.Sprintf("\x1b[4;%d;%dt", h, w)))
				} else {
					r.pty.Write([]byte(fmt.Sprintf("\x1b[8;%d;%dt", r.size.Rows, r.size.Cols)))
				}
			}
		}
	}
}

func (r *Runner) held(now time.Time) bool {
	return r.engine.HoldSince != nil && now.Sub(*r.engine.HoldSince) < maxHoldDuration
}

func (r *Runner) publish() {
	r.dirty = false
	r.lastPublish = time.Now()
	frame := r.builder.Build(r.engine, r.theme)
	altScreen := r.engine.IsAltScreen()
	mouseReporting := r.engine.IsMouseTracking()
	alternateScroll := altScreen && !mouseReporting && r.engine.Mode().Has(termvt.ModeAlternateScroll)

	prev := r.shared.snapshot.Load()
	next := &Snapshot{
		Seq:             prev.Seq + 1,
		Size:            r.size,
		Rows:            frame.Rows,
		Cursor:          frame.Cursor,
		Title:           r.title,
		HasTitle:        r.hasTitle,
		ScrollOffset:    r.engine.DisplayOffset(),
		ScrollbackLen:   r.engine.HistorySize(),
		Selection:       frame.Selection,
		AltScreen:       altScreen,
		MouseReporting:  mouseReporting,
		AlternateScroll: alternateScroll,
	}

	if snapshotsEqual(prev, next) {
		return
	}
	r.shared.snapshot.Store(next)
	if !r.shared.dirtyPending.Swap(true) {
		r.emit(TermEvent{Kind: termvt.EventDirty})
	}
}

func snapshotsEqual(a, b *Snapshot) bool {
	if a.Seq == 0 ||
		a.Size != b.Size ||
		a.Cursor != b.Cursor ||
		a.Title != b.Title ||
		a.HasTitle != b.HasTitle ||
		a.ScrollOffset != b.ScrollOffset ||
		a.ScrollbackLen != b.ScrollbackLen ||
		a.AltScreen != b.AltScreen ||
		a.MouseReporting != b.MouseReporting ||
		a.AlternateScroll != b.AlternateScroll ||
		len(a.Rows) != len(b.Rows) {
		return false
	}
	if (a.Selection == nil) != (b.Selection == nil) {
		return false
	}
	if a.Selection != nil && *a.Selection != *b.Selection {
		return false
	}
	for i := range a.Rows {
		if a.Rows[i] != b.Rows[i] {
			return false
		}
	}
	return true
}

func (r *Runner) writable() bool {
	return !r.childExited && !r.finished
}

func (r *Runner) followOutput() {
	if r.engine.ScrollToBottom() {
		r.dirty = true
	}
}

func (r *Runner) handleKey(key KeyInput) {
	if !r.writable() {
		return
	}
	bytes := r.input.EncodeKey(r.engine.Mode(), key)
	if len(bytes) > 0 {
		r.followOutput()
		r.pty.Write(bytes)
	}
}

func (r *Runner) handlePaste(text string) {
	if !r.writable() || text == "" {
		return
	}
	bracketed := r.engine.Mode().Has(termvt.ModeBracketedPaste)
	r.followOutput()
	r.pty.Write(termvt.EncodePaste(text, bracketed))
}

func (r *Runner) handleResize(size TermSize) {
	if size.Cols < 2 {
		size.Cols = 2
	}
	if size.Rows < 1 {
		size.Rows = 1
	}
	if size == r.size {
		return
	}
	r.size = size
	r.engine.Resize(size)
	r.drainEngineEvents()
	if r.writable() && r.pty != nil {
		r.pty.Resize(toPtySize(size))
	}
	r.dirty = true
}

func (r *Runner) handleScrollLines(delta int) {
	if delta == 0 {
		return
	}
	if r.engine.IsAltScreen() {
		mode := r.engine.Mode()
		if !r.engine.IsMouseTracking() && mode.Has(termvt.ModeAlternateScroll) && r.writable() {
			k := termvt.NamedKey(termvt.KeyDown)
			count := -delta
			if delta > 0 {
				k = termvt.NamedKey(termvt.KeyUp)
				count = delta
			}
			count = min(count, 256)
			one := r.input.EncodeKey(mode, KeyInput{Key: k})
			buf := make([]byte, 0, len(one)*count)
			for range count {
				buf = append(buf, one...)
			}
			r.pty.Write(buf)
		}
		return
	}
	r.engine.ScrollDisplay(delta)
	r.dirty = true
}

func (r *Runner) finish() {
	if r.finished {
		return
	}
	r.finished = true
	r.exitDeadline = nil
	r.shutdownStage = pty.ShutdownStage{}
	r.shared.alive.Store(false)
	r.closeMasterHandle()
	if r.pty != nil {
		r.pty.Shutdown()
	}
	r.publish()
	r.emit(TermEvent{Kind: termvt.EventExited, ExitCode: r.childExitCode})
}

func (r *Runner) closeMasterHandle() {
	r.shared.masterMu.Lock()
	m := r.shared.master
	r.shared.master = nil
	r.shared.masterMu.Unlock()
	if m != nil {
		_ = m.Close()
	}
}

func (r *Runner) onTimers(now time.Time) {
	r.shutdownStage.Advance(r.pty, r.childExited, now)
	if r.exitDeadline != nil && !now.Before(*r.exitDeadline) && r.childExited {
		r.finish()
	}
}

func (r *Runner) nextDeadline(now time.Time) (time.Time, bool) {
	var best time.Time
	hasBest := false
	consider := func(t time.Time) {
		if !hasBest || t.Before(best) {
			best = t
			hasBest = true
		}
	}
	if r.dirty {
		at := r.lastPublish.Add(frameSpacing)
		if r.engine.HoldSince != nil && r.held(now) {
			holdEnd := r.engine.HoldSince.Add(maxHoldDuration)
			if holdEnd.After(at) {
				at = holdEnd
			}
		}
		consider(at)
	}
	if r.exitDeadline != nil {
		consider(*r.exitDeadline)
	}
	if dl, ok := r.shutdownStage.StepDeadline(now); ok {
		consider(dl)
	}
	return best, hasBest
}

func (r *Runner) handlePtyEvent(ev pty.Event) {
	switch ev.Kind {
	case pty.EventData:
		if !r.finished {
			r.feed(ev.Data)
			if r.exitedAt != nil {
				now := time.Now()
				dl := now.Add(exitDrainDuration)
				maxDL := r.exitedAt.Add(exitDrainMaxDuration)
				if dl.After(maxDL) {
					dl = maxDL
				}
				r.exitDeadline = &dl
			}
		}
		if r.pty != nil {
			r.pty.Budget().Release(len(ev.Data))
		}
	case pty.EventEOF:
		r.eof = true
		if r.childExited {
			r.finish()
		}
	case pty.EventChildExited:
		r.childExited = true
		r.childExitCode = ev.ExitCode
		if r.pty != nil {
			r.pty.ReleaseSlave()
		}
		if r.eof {
			r.finish()
		} else {
			now := time.Now()
			r.exitedAt = &now
			dl := now.Add(exitDrainDuration)
			r.exitDeadline = &dl
		}
	}
}

func (r *Runner) handleCmd(msg cmdMsg) {
	switch msg.kind {
	case cmdKey:
		r.handleKey(msg.key)
	case cmdText:
		if r.writable() && msg.text != "" {
			r.followOutput()
			r.pty.Write([]byte(msg.text))
		}
	case cmdPaste:
		r.handlePaste(msg.text)
	case cmdMouse:
		bytes := r.input.EncodeMouse(r.engine.Mode(), r.size, msg.mouse)
		if r.writable() && len(bytes) > 0 {
			r.pty.Write(bytes)
		}
	case cmdResize:
		r.handleResize(msg.size)
	case cmdScrollLines:
		r.handleScrollLines(msg.delta)
	case cmdScrollToBottom:
		r.engine.ScrollToBottom()
		r.dirty = true
	case cmdSelectionStart:
		r.selection.Start(r.engine, msg.point, msg.selMode)
		r.dirty = true
	case cmdSelectionExtend:
		r.selection.Extend(r.engine, msg.point)
		r.dirty = true
	case cmdSelectionClear:
		r.selection.Clear(r.engine)
		r.dirty = true
	case cmdSelectionText:
		txt, ok := r.selection.Text(r.engine)
		msg.optReply <- optString{val: txt, ok: ok}
	case cmdSetTheme:
		r.theme = msg.theme
		r.builder.Invalidate()
		r.dirty = true
	case cmdScrollbackText:
		msg.strReply <- r.engine.ScrollbackText(msg.maxLines)
	case cmdCommandOutput:
		txt, ok := r.engine.CommandOutput(msg.blockID)
		msg.optReply <- optString{val: txt, ok: ok}
	case cmdOptionAsAlt:
		r.input.OptionAsAlt = msg.flag
	case cmdKill:
		r.shutdownStage.Start(r.pty, r.childExited, time.Now())
	}
}

// RunWithHistory pre-populates history, signals ready, runs the event loop until
// shutdownCh is closed, and performs graceful process teardown.
func (r *Runner) RunWithHistory(
	history string,
	ptyCh <-chan pty.Event,
	exitCh <-chan pty.Event,
	cmdCh <-chan cmdMsg,
	shutdownCh <-chan struct{},
	readyCh chan<- error,
) {
	if history != "" {
		text := strings.ReplaceAll(history, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\n", "\r\n")
		if !strings.HasSuffix(text, "\r\n") {
			text += "\r\n"
		}
		r.feed([]byte(text))
	}
	readyCh <- nil
	r.loop(ptyCh, exitCh, cmdCh, shutdownCh)
	r.shutdown(ptyCh, exitCh)
}

func (r *Runner) loop(
	ptyCh <-chan pty.Event,
	exitCh <-chan pty.Event,
	cmdCh <-chan cmdMsg,
	shutdownCh <-chan struct{},
) {
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	defer timer.Stop()

	for {
		now := time.Now()
		r.onTimers(now)
		if r.dirty && !r.held(now) && !now.Before(r.lastPublish.Add(frameSpacing)) {
			r.publish()
		}

		// Priority check: shutdown and UI commands never starve behind PTY floods.
		select {
		case <-shutdownCh:
			return
		default:
		}
		select {
		case msg := <-cmdCh:
			r.handleCmd(msg)
			continue
		default:
		}
		select {
		case ev := <-exitCh:
			r.handlePtyEvent(ev)
			continue
		default:
		}
		select {
		case ev := <-ptyCh:
			r.handlePtyEvent(ev)
			continue
		default:
		}

		// Idle wait with optional deadline timer.
		var timerC <-chan time.Time
		if dl, ok := r.nextDeadline(time.Now()); ok {
			wait := time.Until(dl)
			if wait <= 0 {
				continue
			}
			timer.Reset(wait)
			timerC = timer.C
		}

		select {
		case <-shutdownCh:
			return
		case msg := <-cmdCh:
			r.handleCmd(msg)
		case ev := <-exitCh:
			r.handlePtyEvent(ev)
		case ev := <-ptyCh:
			r.handlePtyEvent(ev)
		case <-timerC:
		}

		if timerC != nil && !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}
}

func (r *Runner) shutdown(ptyCh <-chan pty.Event, exitCh <-chan pty.Event) {
	if !r.childExited {
		r.shutdownStage.Start(r.pty, false, time.Now())
		for !r.childExited && r.shutdownStage.IsActive() {
			now := time.Now()
			r.shutdownStage.Advance(r.pty, false, now)
			dl, ok := r.shutdownStage.StepDeadline(now)
			if !ok {
				break
			}
			wait := time.Until(dl)
			if wait < 0 {
				wait = 0
			}
			t := time.NewTimer(wait)
			select {
			case ev := <-exitCh:
				r.childExited = true
				r.childExitCode = ev.ExitCode
			case ev := <-ptyCh:
				if ev.Kind == pty.EventData && r.pty != nil {
					r.pty.Budget().Release(len(ev.Data))
				}
			case <-t.C:
			}
			t.Stop()
		}
		if !r.childExited {
			pty.ForceKill(r.pty, false)
			reapDL := time.Now().Add(pty.ReapGrace)
			for !r.childExited {
				wait := time.Until(reapDL)
				if wait <= 0 {
					break
				}
				t := time.NewTimer(wait)
				select {
				case ev := <-exitCh:
					r.childExited = true
					r.childExitCode = ev.ExitCode
				case ev := <-ptyCh:
					if ev.Kind == pty.EventData && r.pty != nil {
						r.pty.Budget().Release(len(ev.Data))
					}
				case <-t.C:
				}
				t.Stop()
			}
		}
	}

	r.shared.alive.Store(false)
	r.closeMasterHandle()
	if r.pty != nil {
		r.pty.Shutdown()
	}
}
