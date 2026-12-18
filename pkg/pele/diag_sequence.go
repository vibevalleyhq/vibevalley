package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func registerDiag_sequence() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramSequence,
		Section: "sequence",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseSequence(src, ctx)
		},
	})
}

type SeqArrowStyle uint8

const (
	SeqSolidArrow SeqArrowStyle = iota
	SeqDottedArrow
	SeqSolidLine
	SeqDottedLine
	SeqSolidCross
	SeqDottedCross
	SeqSolidOpen
	SeqDottedOpen
	SeqBidirSolid
	SeqBidirDotted
)

type SeqItemKind uint8

const (
	SeqItemMessage SeqItemKind = iota
	SeqItemNote
	SeqItemBlockStart
	SeqItemBlockBranch
	SeqItemBlockEnd
	SeqItemActivate
	SeqItemDeactivate
	SeqItemDestroy
	SeqItemAutonumber
)

type SeqNotePlacement uint8

const (
	SeqNoteLeft SeqNotePlacement = iota
	SeqNoteRight
	SeqNoteOver
)

type SeqActor struct {
	ID          string
	Description string
	ActorType   string // participant, actor, boundary, control, entity, database, collections, queue
	BoxIndex    int    // -1 if none
	CreatedAt   int    // -1 if declared at top
	DestroyedAt int    // -1 if never destroyed
}

type SeqBox struct {
	Label  string
	Color  string
	Actors []string
}

type SeqItem struct {
	Kind       SeqItemKind
	ID         string
	From       string
	To         string
	Text       string
	Arrow      SeqArrowStyle
	Activate   bool
	Deactivate bool
	Placement  SeqNotePlacement
	BlockKind  string // loop, alt, opt, par, critical, break, rect
	BlockColor string
	NumStart   int
	NumStep    int
	NumVisible bool
}

type SeqDb struct {
	Title      string
	AccTitle   string
	AccDescr   string
	Actors     []*SeqActor
	ActorByID  map[string]*SeqActor
	Boxes      []*SeqBox
	Items      []SeqItem
	Autonumber bool
}

func (db *SeqDb) DiagramType() DiagramType {
	return DiagramSequence
}

func (db *SeqDb) ensureActor(id string) *SeqActor {
	if a, ok := db.ActorByID[id]; ok {
		return a
	}
	a := &SeqActor{
		ID:          id,
		Description: id,
		ActorType:   "participant",
		BoxIndex:    -1,
		CreatedAt:   -1,
		DestroyedAt: -1,
	}
	db.Actors = append(db.Actors, a)
	db.ActorByID[id] = a
	return a
}

func (db *SeqDb) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(db.Actors))
	for _, a := range db.Actors {
		nodes[a.ID] = ModelNodeMeta{ID: a.ID, Label: a.Description}
	}
	var edges []ModelEdgeMeta
	for _, item := range db.Items {
		if item.Kind == SeqItemMessage && item.From != "" && item.To != "" {
			edges = append(edges, ModelEdgeMeta{
				ID:     item.ID,
				FromID: item.From,
				ToID:   item.To,
				Label:  item.Text,
			})
		}
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

type seqParser struct {
	db            *SeqDb
	activeBox     int
	pendingCreate bool
	msgCount      int
}

func (p *seqParser) handleMeta(line string) bool {
	if strings.HasPrefix(line, "title") {
		if v := TitleValue(line); v != "" {
			p.db.Title = v
		}
		return true
	}
	if strings.HasPrefix(line, "accTitle") {
		if v := AccTitleValue(line); v != "" {
			p.db.AccTitle = v
		}
		return true
	}
	if strings.HasPrefix(line, "accDescr") {
		if v := AccDescrValue(line); v != "" {
			p.db.AccDescr = v
		}
		return true
	}
	if strings.EqualFold(line, "autonumber") || strings.HasPrefix(strings.ToLower(line), "autonumber ") {
		parts := strings.Fields(line)
		item := SeqItem{Kind: SeqItemAutonumber, NumStart: 1, NumStep: 1, NumVisible: true}
		if len(parts) >= 2 && strings.EqualFold(parts[1], "off") {
			item.NumVisible = false
		} else {
			p.db.Autonumber = true
			if len(parts) >= 2 {
				if n, err := strconv.Atoi(parts[1]); err == nil {
					item.NumStart = n
				}
			}
			if len(parts) >= 3 {
				if n, err := strconv.Atoi(parts[2]); err == nil {
					item.NumStep = n
				}
			}
		}
		p.db.Items = append(p.db.Items, item)
		return true
	}
	return false
}

func (p *seqParser) handleActorOrBox(line string) (string, bool) {
	if rest, ok := cutKeywordCI(line, "box"); ok {
		color, label := parseSeqBoxHeader(strings.TrimSpace(rest))
		p.activeBox = len(p.db.Boxes)
		p.db.Boxes = append(p.db.Boxes, &SeqBox{Label: label, Color: color})
		return line, true
	}
	if strings.EqualFold(line, "end") {
		if p.activeBox >= 0 {
			p.activeBox = -1
		} else {
			p.db.Items = append(p.db.Items, SeqItem{Kind: SeqItemBlockEnd})
		}
		return line, true
	}
	if rest, ok := cutKeywordCI(line, "create"); ok {
		p.pendingCreate = true
		line = strings.TrimSpace(rest)
	}
	if actorType, rest, ok := cutSeqActorDecl(line); ok {
		id, desc := parseSeqActorSpec(strings.TrimSpace(rest))
		if id != "" {
			a := p.db.ensureActor(id)
			a.ActorType = actorType
			if desc != "" {
				a.Description = desc
			}
			if p.activeBox >= 0 && a.BoxIndex < 0 {
				a.BoxIndex = p.activeBox
				p.db.Boxes[p.activeBox].Actors = append(p.db.Boxes[p.activeBox].Actors, id)
			}
			if p.pendingCreate {
				a.CreatedAt = len(p.db.Items)
				p.pendingCreate = false
			}
		}
		return line, true
	}
	p.pendingCreate = false
	return line, false
}

func (p *seqParser) handleLifecycle(line string) bool {
	if rest, ok := cutKeywordCI(line, "destroy"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			a := p.db.ensureActor(id)
			a.DestroyedAt = len(p.db.Items)
			p.db.Items = append(p.db.Items, SeqItem{Kind: SeqItemDestroy, From: id})
		}
		return true
	}
	if rest, ok := cutKeywordCI(line, "activate"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			p.db.ensureActor(id)
			p.db.Items = append(p.db.Items, SeqItem{Kind: SeqItemActivate, From: id})
		}
		return true
	}
	if rest, ok := cutKeywordCI(line, "deactivate"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			p.db.ensureActor(id)
			p.db.Items = append(p.db.Items, SeqItem{Kind: SeqItemDeactivate, From: id})
		}
		return true
	}
	return false
}

func (p *seqParser) handleStatement(line string) {
	if p.handleLifecycle(line) {
		return
	}
	if rest, ok := cutKeywordCI(line, "note"); ok {
		if item, ok := parseSeqNote(strings.TrimSpace(rest), p.db); ok {
			p.db.Items = append(p.db.Items, item)
		}
		return
	}
	if blockKind, rest, ok := cutSeqBlockStart(line); ok {
		item := SeqItem{Kind: SeqItemBlockStart, BlockKind: blockKind, Text: strings.TrimSpace(rest)}
		if blockKind == "rect" {
			item.BlockColor = strings.TrimSpace(rest)
			item.Text = ""
		}
		p.db.Items = append(p.db.Items, item)
		return
	}
	if blockKind, rest, ok := cutSeqBlockBranch(line); ok {
		p.db.Items = append(p.db.Items, SeqItem{Kind: SeqItemBlockBranch, BlockKind: blockKind, Text: strings.TrimSpace(rest)})
		return
	}
	low := strings.ToLower(line)
	if strings.HasPrefix(low, "link ") || strings.HasPrefix(low, "links ") || strings.HasPrefix(low, "properties ") {
		return
	}
	if item, ok := parseSeqMessage(line, p.db, &p.msgCount); ok {
		p.db.Items = append(p.db.Items, item)
	}
}

func parseSequence(src string, ctx *ParseContext) (*SeqDb, *PeleError) {
	db := &SeqDb{
		Title:     ctx.Title,
		ActorByID: make(map[string]*SeqActor),
	}
	p := &seqParser{db: db, activeBox: -1}
	rawLines := strings.Split(src, "\n")
	started := false

	for li := range rawLines {
		line := strings.TrimSpace(rawLines[li])
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(line, "sequenceDiagram") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramSequence, src, 0, "Expected sequenceDiagram header", false, ctx.Origin)
		}
		if p.handleMeta(line) {
			continue
		}
		if _, consumed := p.handleActorOrBox(line); consumed {
			continue
		}
		p.handleStatement(line)
	}
	return db, nil
}

func cutKeywordCI(line, kw string) (string, bool) {
	if len(line) < len(kw) || !strings.EqualFold(line[:len(kw)], kw) {
		return "", false
	}
	if len(line) == len(kw) {
		return "", true
	}
	if line[len(kw)] == ' ' || line[len(kw)] == '\t' {
		return line[len(kw)+1:], true
	}
	return "", false
}

func parseSeqBoxHeader(rest string) (string, string) {
	if rest == "" {
		return "", ""
	}
	if strings.HasPrefix(rest, "rgb(") || strings.HasPrefix(rest, "rgba(") || strings.HasPrefix(rest, "hsl(") {
		if closeIdx := strings.IndexByte(rest, ')'); closeIdx > 0 {
			return strings.TrimSpace(rest[:closeIdx+1]), strings.TrimSpace(rest[closeIdx+1:])
		}
	}
	fields := strings.Fields(rest)
	if len(fields) > 0 && (PlainColor(fields[0]) || strings.EqualFold(fields[0], "transparent")) {
		return fields[0], strings.TrimSpace(strings.TrimPrefix(rest, fields[0]))
	}
	return "", rest
}

func cutSeqActorDecl(line string) (string, string, bool) {
	for _, kw := range []string{"participant", "actor", "boundary", "control", "entity", "database", "collections", "queue"} {
		if rest, ok := cutKeywordCI(line, kw); ok {
			return kw, rest, true
		}
	}
	return "", "", false
}

func parseSeqActorSpec(rest string) (string, string) {
	// Support `A as Alice` or `A@{ "type": "actor" }`
	if idx := strings.Index(rest, " as "); idx > 0 {
		return strings.TrimSpace(rest[:idx]), strings.TrimSpace(rest[idx+4:])
	}
	if idx := strings.Index(rest, "@{"); idx > 0 {
		id := strings.TrimSpace(rest[:idx])
		return id, id
	}
	return strings.TrimSpace(rest), ""
}

func cutSeqBlockStart(line string) (string, string, bool) {
	for _, kw := range []string{"loop", "alt", "opt", "par", "critical", "break", "rect"} {
		if rest, ok := cutKeywordCI(line, kw); ok {
			return kw, rest, true
		}
	}
	return "", "", false
}

func cutSeqBlockBranch(line string) (string, string, bool) {
	for _, kw := range []string{"else", "and", "option"} {
		if rest, ok := cutKeywordCI(line, kw); ok {
			return kw, rest, true
		}
	}
	return "", "", false
}

func parseSeqNote(rest string, db *SeqDb) (SeqItem, bool) {
	before, after, ok := strings.Cut(rest, ":")
	if !ok {
		return SeqItem{}, false
	}
	head := strings.TrimSpace(before)
	msg := strings.TrimSpace(after)
	lower := strings.ToLower(head)
	item := SeqItem{Kind: SeqItemNote, Text: msg}
	var target string
	switch {
	case strings.HasPrefix(lower, "left of "):
		item.Placement = SeqNoteLeft
		target = strings.TrimSpace(head[8:])
	case strings.HasPrefix(lower, "right of "):
		item.Placement = SeqNoteRight
		target = strings.TrimSpace(head[9:])
	case strings.HasPrefix(lower, "over "):
		item.Placement = SeqNoteOver
		target = strings.TrimSpace(head[5:])
	default:
		return SeqItem{}, false
	}
	if a, b, ok := strings.Cut(target, ","); ok {
		item.From = strings.TrimSpace(a)
		item.To = strings.TrimSpace(b)
		db.ensureActor(item.From)
		db.ensureActor(item.To)
	} else {
		item.From = target
		item.To = target
		db.ensureActor(item.From)
	}
	return item, true
}

type seqArrowToken struct {
	sym   string
	style SeqArrowStyle
}

var seqArrowTokens = []seqArrowToken{
	{"<<-->>", SeqBidirDotted},
	{"<<->>", SeqBidirSolid},
	{"-->>", SeqDottedArrow},
	{"->>", SeqSolidArrow},
	{"--x", SeqDottedCross},
	{"-x", SeqSolidCross},
	{"--)", SeqDottedOpen},
	{"-)", SeqSolidOpen},
	{"-->", SeqDottedLine},
	{"->", SeqSolidLine},
}

func parseSeqMessage(line string, db *SeqDb, msgCount *int) (SeqItem, bool) {
	before, after, ok := strings.Cut(line, ":")
	head := line
	msg := ""
	if ok {
		head = before
		msg = strings.TrimSpace(after)
	}
	for _, tok := range seqArrowTokens {
		idx := strings.Index(head, tok.sym)
		if idx <= 0 {
			continue
		}
		from := strings.TrimSpace(head[:idx])
		toRaw := strings.TrimSpace(head[idx+len(tok.sym):])
		if from == "" || toRaw == "" {
			continue
		}
		act := false
		deact := false
		if strings.HasPrefix(toRaw, "+") {
			act = true
			toRaw = strings.TrimSpace(toRaw[1:])
		} else if strings.HasPrefix(toRaw, "-") {
			deact = true
			toRaw = strings.TrimSpace(toRaw[1:])
		}
		if toRaw == "" {
			continue
		}
		db.ensureActor(from)
		db.ensureActor(toRaw)
		*msgCount++
		return SeqItem{
			Kind:       SeqItemMessage,
			ID:         fmt.Sprintf("seq-msg-%d", *msgCount),
			From:       from,
			To:         toRaw,
			Text:       msg,
			Arrow:      tok.style,
			Activate:   act,
			Deactivate: deact,
		}, true
	}
	return SeqItem{}, false
}

// --- Sequence Renderer ---

type seqActiveBar struct {
	actor  int
	depth  int
	startY float64
	endY   float64
}

type seqBlockDivider struct {
	y     float64
	label string
}

type seqBlockBox struct {
	kind     string
	label    string
	color    string
	startY   float64
	endY     float64
	dividers []seqBlockDivider
	depth    int
}

type seqLayoutState struct {
	db             *SeqDb
	ctx            *RenderContext
	size           float64
	pad            float64
	actorH         float64
	msgMargin      float64
	msgMeasurer    TextMeasurer
	actorIdx       map[string]int
	actorLabels    []Label
	actorWidths    []float64
	actorX         []float64
	rightMost      float64
	titleLbl       Label
	topActorY      float64
	boxHeaderRoom  float64
	y              float64
	activeStacks   [][]seqActiveBar
	finishedBars   []seqActiveBar
	blockStack     []*seqBlockBox
	finishedBlocks []*seqBlockBox
	msgSVG         strings.Builder
	noteSVG        strings.Builder
	seqNum         int
	seqStep        int
	numberingOn    bool
}

func newSeqLayoutState(db *SeqDb, ctx *RenderContext) *seqLayoutState {
	size := 14.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	pad := 16.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	actorH := ClampPositiveOpt(ctx.Config.Sequence.Height, 44.0)
	msgMeasurer := ctx.Measurer
	if ctx.Options != nil && ctx.Options.HasMonospace(MonoMessages) {
		msgMeasurer = MonoMeasurer{Inner: ctx.Measurer}
	}
	return &seqLayoutState{
		db: db, ctx: ctx, size: size, pad: pad, actorH: actorH,
		msgMargin:   ClampPositiveOpt(ctx.Config.Sequence.MessageMargin, 38.0),
		msgMeasurer: msgMeasurer, actorIdx: make(map[string]int, len(db.Actors)),
		seqNum: 1, seqStep: 1,
		numberingOn: ctx.Config.Sequence.ShowSequenceNumbers || db.Autonumber,
	}
}

func (s *seqLayoutState) layoutActorPositions() {
	db, ctx := s.db, s.ctx
	actorMargin := ClampPositiveOpt(ctx.Config.Sequence.ActorMargin, 50.0)
	actorWDefault := ClampPositiveOpt(ctx.Config.Sequence.Width, 120.0)
	nActors := len(db.Actors)
	s.actorLabels = make([]Label, nActors)
	s.actorWidths = make([]float64, nActors)
	for i, a := range db.Actors {
		s.actorIdx[a.ID] = i
		lbl := LayoutLabel(a.Description, false, ctx.Measurer, s.size, 240.0, TextStyleNone, ctx.Icons, ctx.Math)
		s.actorLabels[i] = lbl
		w := math.Max(actorWDefault, lbl.Width+28.0)
		if a.ActorType == "actor" {
			w = math.Max(w, 60.0)
		}
		s.actorWidths[i] = w
	}
	gaps := make([]float64, nActors)
	for i := 1; i < nActors; i++ {
		gaps[i] = s.actorWidths[i-1]/2.0 + actorMargin + s.actorWidths[i]/2.0
	}
	s.widenGapsForMessages(gaps)
	s.actorX = make([]float64, nActors)
	curX := s.pad + s.actorWidths[0]/2.0 + 20.0
	s.actorX[0] = curX
	for i := 1; i < nActors; i++ {
		curX += gaps[i]
		s.actorX[i] = curX
	}
	s.rightMost = s.actorX[nActors-1] + s.actorWidths[nActors-1]/2.0 + 30.0
	s.titleLbl = TitleLabel(db.Title, ctx.Measurer, s.size+2.0, 4000.0)
	s.y = s.pad
	if s.titleLbl.Height > 0 {
		s.y += s.titleLbl.Height + 16.0
	}
	if len(db.Boxes) > 0 {
		s.boxHeaderRoom = 26.0
		s.y += s.boxHeaderRoom
	}
	s.topActorY = s.y
	s.y += s.actorH + 20.0
}

func (s *seqLayoutState) widenGapsForMessages(gaps []float64) {
	for _, item := range s.db.Items {
		if item.Kind != SeqItemMessage || item.From == item.To {
			continue
		}
		fi, ok1 := s.actorIdx[item.From]
		ti, ok2 := s.actorIdx[item.To]
		if !ok1 || !ok2 {
			continue
		}
		lo, hi := min(fi, ti), max(fi, ti)
		lbl := LayoutLabel(item.Text, false, s.msgMeasurer, s.size, 320.0, TextStyleNone, s.ctx.Icons, s.ctx.Math)
		need := lbl.Width + 44.0
		span := 0.0
		for k := lo + 1; k <= hi; k++ {
			span += gaps[k]
		}
		if need > span {
			extra := (need - span) / float64(hi-lo)
			for k := lo + 1; k <= hi; k++ {
				gaps[k] += extra
			}
		}
	}
}

func (s *seqLayoutState) popActiveBar(ai int, endY float64) {
	stack := s.activeStacks[ai]
	if len(stack) == 0 {
		return
	}
	bar := stack[len(stack)-1]
	s.activeStacks[ai] = stack[:len(stack)-1]
	bar.endY = endY
	s.finishedBars = append(s.finishedBars, bar)
}

func (s *seqLayoutState) layoutNote(item SeqItem) {
	lbl := LayoutLabel(item.Text, false, s.ctx.Measurer, s.size-1.0, 220.0, TextStyleNone, s.ctx.Icons, s.ctx.Math)
	nw := math.Max(lbl.Width+20.0, 60.0)
	nh := math.Max(lbl.Height+14.0, 28.0)
	fi := s.actorIdx[item.From]
	ti := s.actorIdx[item.To]
	var nx float64
	switch item.Placement {
	case SeqNoteLeft:
		nx = s.actorX[fi] - nw - 14.0
	case SeqNoteRight:
		nx = s.actorX[fi] + 14.0
	case SeqNoteOver:
		loX, hiX := math.Min(s.actorX[fi], s.actorX[ti]), math.Max(s.actorX[fi], s.actorX[ti])
		if fi != ti {
			nw = math.Max(nw, (hiX-loX)+60.0)
		}
		nx = (loX+hiX)/2.0 - nw/2.0
	}
	if nx+nw+s.pad > s.rightMost {
		s.rightMost = nx + nw + s.pad
	}
	fmt.Fprintf(&s.noteSVG, `<g class="pele-note"><rect %s rx="3" fill="%s" stroke="%s"/>%s</g>`,
		RectBox(nx, s.y, nw, nh), s.ctx.Theme.SurfaceAlt(), s.ctx.Theme.Border(),
		LabelSVG(&lbl, nx+nw/2.0, s.y+nh/2.0, "", s.ctx.Theme, s.ctx.Icons))
	s.y += nh + 14.0
}

func isDottedSeqArrow(a SeqArrowStyle) bool {
	switch a {
	case SeqDottedArrow, SeqDottedLine, SeqDottedCross, SeqDottedOpen, SeqBidirDotted:
		return true
	}
	return false
}

func (s *seqLayoutState) layoutSelfMessage(item SeqItem, lbl Label, x1 float64, dashAttr string) {
	loopW := 42.0
	loopH := 28.0
	lblY := s.y + lbl.Height/2.0
	s.y += math.Max(lbl.Height+6.0, 18.0)
	d := fmt.Sprintf("M%s,%sH%sV%sH%s", Num(x1), Num(s.y), Num(x1+loopW), Num(s.y+loopH), Num(x1))
	mk := Marker(seqEndMarker(item.Arrow), x1, s.y+loopH, -1, 0, s.ctx.Theme.Line(), s.ctx.Theme.Bg())
	fmt.Fprintf(&s.msgSVG, `<g class="pele-edge" data-id="%s"><path d="%s" fill="none" stroke="%s"%s/>%s%s</g>`,
		EscText(item.ID), d, s.ctx.Theme.Line(), dashAttr, mk,
		LabelSVG(&lbl, x1+loopW/2.0, lblY, "", s.ctx.Theme, s.ctx.Icons))
	if x1+loopW+lbl.Width/2.0+s.pad > s.rightMost {
		s.rightMost = x1 + loopW + lbl.Width/2.0 + s.pad
	}
	s.y += loopH + 16.0
}

func (s *seqLayoutState) layoutPeerMessage(item SeqItem, lbl Label, x1, x2 float64, dashAttr string) {
	lblY := s.y + lbl.Height/2.0
	lineY := s.y + math.Max(lbl.Height+8.0, 18.0)
	dx := 1.0
	if x2 < x1 {
		dx = -1.0
	}
	d := fmt.Sprintf("M%s,%sL%s,%s", Num(x1), Num(lineY), Num(x2), Num(lineY))
	endMk := Marker(seqEndMarker(item.Arrow), x2, lineY, dx, 0, s.ctx.Theme.Line(), s.ctx.Theme.Bg())
	startMk := ""
	if item.Arrow == SeqBidirSolid || item.Arrow == SeqBidirDotted {
		startMk = Marker("arrow_point", x1, lineY, -dx, 0, s.ctx.Theme.Line(), s.ctx.Theme.Bg())
	}
	fmt.Fprintf(&s.msgSVG, `<g class="pele-edge" data-id="%s"><path d="%s" fill="none" stroke="%s"%s/>%s%s%s</g>`,
		EscText(item.ID), d, s.ctx.Theme.Line(), dashAttr, startMk, endMk,
		LabelSVG(&lbl, (x1+x2)/2.0, lblY, "", s.ctx.Theme, s.ctx.Icons))
	s.y = lineY + s.msgMargin*0.55
}

func (s *seqLayoutState) layoutMessage(item SeqItem) {
	fi, ti := s.actorIdx[item.From], s.actorIdx[item.To]
	displayText := item.Text
	if s.numberingOn {
		displayText = fmt.Sprintf("%d. %s", s.seqNum, item.Text)
		s.seqNum += s.seqStep
	}
	lbl := LayoutLabel(displayText, false, s.msgMeasurer, s.size, 320.0, TextStyleNone, s.ctx.Icons, s.ctx.Math)
	x1, x2 := s.actorX[fi], s.actorX[ti]
	dashAttr := ""
	if isDottedSeqArrow(item.Arrow) {
		dashAttr = ` stroke-dasharray="4 3"`
	}
	if fi == ti {
		s.layoutSelfMessage(item, lbl, x1, dashAttr)
	} else {
		s.layoutPeerMessage(item, lbl, x1, x2, dashAttr)
	}
	if item.Activate {
		s.activeStacks[ti] = append(s.activeStacks[ti], seqActiveBar{actor: ti, depth: len(s.activeStacks[ti]), startY: s.y - 12.0})
	}
	if item.Deactivate {
		s.popActiveBar(fi, s.y-12.0)
	}
}

func (s *seqLayoutState) layoutItems() {
	for _, item := range s.db.Items {
		switch item.Kind {
		case SeqItemAutonumber:
			s.numberingOn = item.NumVisible
			if item.NumStart > 0 {
				s.seqNum = item.NumStart
			}
			if item.NumStep > 0 {
				s.seqStep = item.NumStep
			}
		case SeqItemActivate:
			if ai, ok := s.actorIdx[item.From]; ok {
				s.activeStacks[ai] = append(s.activeStacks[ai], seqActiveBar{actor: ai, depth: len(s.activeStacks[ai]), startY: s.y})
			}
		case SeqItemDeactivate:
			if ai, ok := s.actorIdx[item.From]; ok {
				s.popActiveBar(ai, s.y)
			}
		case SeqItemBlockStart:
			s.blockStack = append(s.blockStack, &seqBlockBox{kind: item.BlockKind, label: item.Text, color: item.BlockColor, startY: s.y, depth: len(s.blockStack)})
			s.y += 28.0
		case SeqItemBlockBranch:
			if len(s.blockStack) > 0 {
				top := s.blockStack[len(s.blockStack)-1]
				top.dividers = append(top.dividers, seqBlockDivider{y: s.y, label: item.Text})
				s.y += 26.0
			}
		case SeqItemBlockEnd:
			if len(s.blockStack) > 0 {
				top := s.blockStack[len(s.blockStack)-1]
				s.blockStack = s.blockStack[:len(s.blockStack)-1]
				top.endY = s.y + 8.0
				s.finishedBlocks = append(s.finishedBlocks, top)
				s.y += 18.0
			}
		case SeqItemNote:
			s.layoutNote(item)
		case SeqItemMessage:
			s.layoutMessage(item)
		}
	}
	for ai := range s.activeStacks {
		for _, bar := range s.activeStacks[ai] {
			bar.endY = s.y
			s.finishedBars = append(s.finishedBars, bar)
		}
	}
	for len(s.blockStack) > 0 {
		top := s.blockStack[len(s.blockStack)-1]
		s.blockStack = s.blockStack[:len(s.blockStack)-1]
		top.endY = s.y
		s.finishedBlocks = append(s.finishedBlocks, top)
	}
}

func (s *seqLayoutState) mirrorActors() bool {
	mirrorActors := true
	if s.ctx.Config.Sequence.MirrorActors != nil {
		mirrorActors = *s.ctx.Config.Sequence.MirrorActors
	}
	return mirrorActors
}

func (s *seqLayoutState) lifelineBottom() float64 {
	return s.y + 12.0
}

func (s *seqLayoutState) bottomY() float64 {
	bottomY := s.lifelineBottom()
	if s.mirrorActors() {
		bottomY += s.actorH
	}
	return bottomY
}

func (s *seqLayoutState) writeBoxes(content *strings.Builder, bottomY float64) {
	for _, box := range s.db.Boxes {
		if len(box.Actors) == 0 {
			continue
		}
		minX, maxX := math.Inf(1), math.Inf(-1)
		for _, id := range box.Actors {
			if i, ok := s.actorIdx[id]; ok {
				minX = math.Min(minX, s.actorX[i]-s.actorWidths[i]/2.0-8.0)
				maxX = math.Max(maxX, s.actorX[i]+s.actorWidths[i]/2.0+8.0)
			}
		}
		fill := s.ctx.Theme.SurfaceAlt()
		if box.Color != "" && !strings.EqualFold(box.Color, "transparent") {
			fill = Esc(box.Color)
		}
		fmt.Fprintf(content, `<g class="pele-seq-box"><rect %s rx="4" fill="%s" fill-opacity="0.35" stroke="%s"/>`,
			RectBox(minX, s.topActorY-s.boxHeaderRoom, maxX-minX, bottomY-s.topActorY+s.boxHeaderRoom+6.0), fill, s.ctx.Theme.Border())
		if box.Label != "" {
			bl := LayoutLabel(box.Label, false, s.ctx.Measurer, s.size-1.0, maxX-minX-12.0, TextStyleBold, s.ctx.Icons, s.ctx.Math)
			content.WriteString(LabelSVG(&bl, (minX+maxX)/2.0, s.topActorY-s.boxHeaderRoom/2.0, "", s.ctx.Theme, s.ctx.Icons))
		}
		content.WriteString("</g>")
	}
}

func (s *seqLayoutState) writeBlocks(content *strings.Builder, totalW float64) {
	for _, b := range s.finishedBlocks {
		inset := float64(b.depth) * 8.0
		bx := s.pad + inset
		bw := totalW - 2.0*s.pad - 2.0*inset
		if b.kind == "rect" {
			fill := s.ctx.Theme.SurfaceAlt()
			if b.color != "" {
				fill = Esc(b.color)
			}
			fmt.Fprintf(content, `<rect class="pele-seq-rect" %s fill="%s" fill-opacity="0.25"/>`,
				RectBox(bx, b.startY, bw, b.endY-b.startY), fill)
			continue
		}
		s.writeBlockFrame(content, b, bx, bw)
	}
}

func (s *seqLayoutState) writeBlockFrame(content *strings.Builder, b *seqBlockBox, bx, bw float64) {
	ctx := s.ctx
	fmt.Fprintf(content, `<g class="pele-seq-block"><rect %s rx="3" fill="none" stroke="%s"/>`,
		RectBox(bx, b.startY, bw, b.endY-b.startY), ctx.Theme.Border())
	tagW := math.Max(46.0, ctx.Measurer.Width(b.kind, s.size-2.0, TextStyleBold)+16.0)
	fmt.Fprintf(content, `<rect %s fill="%s" stroke="%s"/>`, RectBox(bx, b.startY, tagW, 20.0), ctx.Theme.SurfaceAlt(), ctx.Theme.Border())
	kl := LayoutLabel(b.kind, false, ctx.Measurer, s.size-2.0, tagW, TextStyleBold, nil, nil)
	content.WriteString(LabelSVG(&kl, bx+tagW/2.0, b.startY+10.0, "", ctx.Theme, ctx.Icons))
	if b.label != "" {
		bl := LayoutLabel("["+b.label+"]", false, ctx.Measurer, s.size-2.0, bw-tagW-20.0, TextStyleNone, ctx.Icons, ctx.Math)
		content.WriteString(LabelSVG(&bl, bx+tagW+bl.Width/2.0+10.0, b.startY+10.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, ctx.Icons))
	}
	for _, div := range b.dividers {
		fmt.Fprintf(content, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 3"/>`,
			Num(bx), Num(div.y), Num(bx+bw), Num(div.y), ctx.Theme.Border())
		if div.label != "" {
			dl := LayoutLabel("["+div.label+"]", false, ctx.Measurer, s.size-2.0, bw-20.0, TextStyleNone, ctx.Icons, ctx.Math)
			content.WriteString(LabelSVG(&dl, bx+dl.Width/2.0+10.0, div.y+12.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, ctx.Icons))
		}
	}
	content.WriteString("</g>")
}

func (s *seqLayoutState) writeActor(content *strings.Builder, i int, ay float64, top bool) {
	a := s.db.Actors[i]
	w := s.actorWidths[i]
	cx := s.actorX[i]
	cls := "pele-actor"
	if top {
		cls = "pele-node pele-actor"
	}
	actorH := s.actorH
	fmt.Fprintf(content, `<g class="%s" data-id="%s" %s>`, cls, EscText(a.ID), TranslateAttr(cx, ay+actorH/2.0))
	if a.ActorType == "actor" {
		fmt.Fprintf(content, `<rect %s fill="none" stroke="none"/>`, RectBox(-w/2.0, -actorH/2.0, w, actorH))
		fmt.Fprintf(content, `<circle cx="0" cy="%s" r="7" fill="%s" stroke="%s"/>`, Num(-actorH/2.0+9.0), s.ctx.Theme.Surface(), s.ctx.Theme.Border())
		fmt.Fprintf(content, `<path d="M0,%sV%sM-10,%sH10M0,%sL-8,%sM0,%sL8,%s" fill="none" stroke="%s"/>`,
			Num(-actorH/2.0+16.0), Num(-actorH/2.0+27.0), Num(-actorH/2.0+20.0),
			Num(-actorH/2.0+27.0), Num(-actorH/2.0+35.0), Num(-actorH/2.0+27.0), Num(-actorH/2.0+35.0), s.ctx.Theme.Border())
		content.WriteString(LabelSVG(&s.actorLabels[i], 0, actorH/2.0-4.0, "", s.ctx.Theme, s.ctx.Icons))
	} else {
		fmt.Fprintf(content, `<rect %s%s fill="%s" stroke="%s"/>`,
			RectBox(-w/2.0, -actorH/2.0, w, actorH), s.ctx.Theme.RoundedStandalone(), s.ctx.Theme.Surface(), s.ctx.Theme.Border())
		content.WriteString(LabelSVG(&s.actorLabels[i], 0, 0, "", s.ctx.Theme, s.ctx.Icons))
	}
	content.WriteString("</g>")
}

func (db *SeqDb) Render(ctx *RenderContext) (Rendered, *PeleError) {
	s := newSeqLayoutState(db, ctx)
	if len(db.Actors) == 0 {
		return ctx.FinishPlain("sequence", 200.0, 80.0, s.size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, ""), nil
	}
	s.layoutActorPositions()
	s.activeStacks = make([][]seqActiveBar, len(db.Actors))
	s.layoutItems()

	lifelineBottom := s.lifelineBottom()
	bottomY := s.bottomY()
	totalW := math.Ceil(s.rightMost + s.pad)
	totalH := math.Ceil(bottomY + s.pad)

	var content strings.Builder
	if s.titleLbl.Height > 0 {
		content.WriteString(TitleSVG(&s.titleLbl, totalW/2.0, s.pad+s.titleLbl.Height/2.0, ctx.Theme, ctx.Icons))
	}
	s.writeBoxes(&content, bottomY)
	for i := range db.Actors {
		fmt.Fprintf(&content, `<line class="pele-lifeline" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 4"/>`,
			Num(s.actorX[i]), Num(s.topActorY+s.actorH), Num(s.actorX[i]), Num(lifelineBottom), ctx.Theme.Border())
	}
	s.writeBlocks(&content, totalW)
	for _, bar := range s.finishedBars {
		bx := s.actorX[bar.actor] - 5.0 + float64(bar.depth)*4.0
		bh := math.Max(bar.endY-bar.startY, 12.0)
		fmt.Fprintf(&content, `<rect class="pele-activation" %s fill="%s" stroke="%s"/>`,
			RectBox(bx, bar.startY, 10.0, bh), ctx.Theme.SurfaceAlt(), ctx.Theme.Border())
	}
	content.WriteString(s.msgSVG.String())
	content.WriteString(s.noteSVG.String())
	for i := range db.Actors {
		s.writeActor(&content, i, s.topActorY, true)
		if s.mirrorActors() {
			s.writeActor(&content, i, lifelineBottom, false)
		}
	}

	return ctx.FinishPlain("sequence", totalW, totalH, s.size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String()), nil
}

func seqEndMarker(style SeqArrowStyle) string {
	switch style {
	case SeqSolidCross, SeqDottedCross:
		return "arrow_cross"
	case SeqSolidLine, SeqDottedLine:
		return ""
	default:
		return "arrow_point"
	}
}
