package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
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

func parseSequence(src string, ctx *ParseContext) (*SeqDb, *PeleError) {
	db := &SeqDb{
		Title:     ctx.Title,
		ActorByID: make(map[string]*SeqActor),
	}
	rawLines := strings.Split(src, "\n")
	started := false
	activeBox := -1
	pendingCreate := false
	msgCount := 0

	for li := 0; li < len(rawLines); li++ {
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
		if strings.HasPrefix(line, "title") {
			if v := TitleValue(line); v != "" {
				db.Title = v
			}
			continue
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				db.AccTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				db.AccDescr = v
			}
			continue
		}
		if strings.EqualFold(line, "autonumber") || strings.HasPrefix(strings.ToLower(line), "autonumber ") {
			parts := strings.Fields(line)
			item := SeqItem{Kind: SeqItemAutonumber, NumStart: 1, NumStep: 1, NumVisible: true}
			if len(parts) >= 2 && strings.EqualFold(parts[1], "off") {
				item.NumVisible = false
			} else {
				db.Autonumber = true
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
			db.Items = append(db.Items, item)
			continue
		}
		if rest, ok := cutKeywordCI(line, "box"); ok {
			color, label := parseSeqBoxHeader(strings.TrimSpace(rest))
			activeBox = len(db.Boxes)
			db.Boxes = append(db.Boxes, &SeqBox{Label: label, Color: color})
			continue
		}
		if strings.EqualFold(line, "end") {
			if activeBox >= 0 {
				activeBox = -1
			} else {
				db.Items = append(db.Items, SeqItem{Kind: SeqItemBlockEnd})
			}
			continue
		}
		if rest, ok := cutKeywordCI(line, "create"); ok {
			pendingCreate = true
			line = strings.TrimSpace(rest)
		}
		if actorType, rest, ok := cutSeqActorDecl(line); ok {
			id, desc := parseSeqActorSpec(strings.TrimSpace(rest))
			if id != "" {
				a := db.ensureActor(id)
				a.ActorType = actorType
				if desc != "" {
					a.Description = desc
				}
				if activeBox >= 0 && a.BoxIndex < 0 {
					a.BoxIndex = activeBox
					db.Boxes[activeBox].Actors = append(db.Boxes[activeBox].Actors, id)
				}
				if pendingCreate {
					a.CreatedAt = len(db.Items)
					pendingCreate = false
				}
			}
			continue
		}
		pendingCreate = false

		if rest, ok := cutKeywordCI(line, "destroy"); ok {
			id := strings.TrimSpace(rest)
			if id != "" {
				a := db.ensureActor(id)
				a.DestroyedAt = len(db.Items)
				db.Items = append(db.Items, SeqItem{Kind: SeqItemDestroy, From: id})
			}
			continue
		}
		if rest, ok := cutKeywordCI(line, "activate"); ok {
			id := strings.TrimSpace(rest)
			if id != "" {
				db.ensureActor(id)
				db.Items = append(db.Items, SeqItem{Kind: SeqItemActivate, From: id})
			}
			continue
		}
		if rest, ok := cutKeywordCI(line, "deactivate"); ok {
			id := strings.TrimSpace(rest)
			if id != "" {
				db.ensureActor(id)
				db.Items = append(db.Items, SeqItem{Kind: SeqItemDeactivate, From: id})
			}
			continue
		}
		if rest, ok := cutKeywordCI(line, "note"); ok {
			if item, ok := parseSeqNote(strings.TrimSpace(rest), db); ok {
				db.Items = append(db.Items, item)
			}
			continue
		}
		if blockKind, rest, ok := cutSeqBlockStart(line); ok {
			item := SeqItem{Kind: SeqItemBlockStart, BlockKind: blockKind, Text: strings.TrimSpace(rest)}
			if blockKind == "rect" {
				item.BlockColor = strings.TrimSpace(rest)
				item.Text = ""
			}
			db.Items = append(db.Items, item)
			continue
		}
		if blockKind, rest, ok := cutSeqBlockBranch(line); ok {
			db.Items = append(db.Items, SeqItem{Kind: SeqItemBlockBranch, BlockKind: blockKind, Text: strings.TrimSpace(rest)})
			continue
		}
		// Links / properties lines ignored gracefully
		if strings.HasPrefix(strings.ToLower(line), "link ") || strings.HasPrefix(strings.ToLower(line), "links ") || strings.HasPrefix(strings.ToLower(line), "properties ") {
			continue
		}
		// Message line: From ->> To : Message
		if item, ok := parseSeqMessage(line, db, &msgCount); ok {
			db.Items = append(db.Items, item)
			continue
		}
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
	colon := strings.IndexByte(rest, ':')
	if colon < 0 {
		return SeqItem{}, false
	}
	head := strings.TrimSpace(rest[:colon])
	msg := strings.TrimSpace(rest[colon+1:])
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
	colon := strings.IndexByte(line, ':')
	head := line
	msg := ""
	if colon >= 0 {
		head = line[:colon]
		msg = strings.TrimSpace(line[colon+1:])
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

func (db *SeqDb) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := 14.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	pad := 16.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	actorMargin := ClampPositiveOpt(ctx.Config.Sequence.ActorMargin, 50.0)
	actorWDefault := ClampPositiveOpt(ctx.Config.Sequence.Width, 120.0)
	actorH := ClampPositiveOpt(ctx.Config.Sequence.Height, 44.0)
	msgMargin := ClampPositiveOpt(ctx.Config.Sequence.MessageMargin, 38.0)
	mirrorActors := true
	if ctx.Config.Sequence.MirrorActors != nil {
		mirrorActors = *ctx.Config.Sequence.MirrorActors
	}
	showSeqNums := ctx.Config.Sequence.ShowSequenceNumbers || db.Autonumber
	msgMeasurer := ctx.Measurer
	if ctx.Options != nil && ctx.Options.HasMonospace(MonoMessages) {
		msgMeasurer = MonoMeasurer{Inner: ctx.Measurer}
	}

	if len(db.Actors) == 0 {
		w := 200.0
		h := 80.0
		return ctx.FinishPlain("sequence", w, h, size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, ""), nil
	}

	// Measure actor widths.
	nActors := len(db.Actors)
	actorIdx := make(map[string]int, nActors)
	actorLabels := make([]Label, nActors)
	actorWidths := make([]float64, nActors)
	for i, a := range db.Actors {
		actorIdx[a.ID] = i
		lbl := LayoutLabel(a.Description, false, ctx.Measurer, size, 240.0, TextStyleNone, ctx.Icons, ctx.Math)
		actorLabels[i] = lbl
		w := math.Max(actorWDefault, lbl.Width+28.0)
		if a.ActorType == "actor" {
			w = math.Max(w, 60.0)
		}
		actorWidths[i] = w
	}

	// Compute actor X centers, respecting minimum message widths between adjacent actors.
	gaps := make([]float64, nActors)
	for i := 1; i < nActors; i++ {
		gaps[i] = actorWidths[i-1]/2.0 + actorMargin + actorWidths[i]/2.0
	}
	for _, item := range db.Items {
		if item.Kind == SeqItemMessage && item.From != item.To {
			fi, ok1 := actorIdx[item.From]
			ti, ok2 := actorIdx[item.To]
			if ok1 && ok2 {
				lo, hi := fi, ti
				if lo > hi {
					lo, hi = hi, lo
				}
				lbl := LayoutLabel(item.Text, false, msgMeasurer, size, 320.0, TextStyleNone, ctx.Icons, ctx.Math)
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
	}

	actorX := make([]float64, nActors)
	curX := pad + actorWidths[0]/2.0 + 20.0
	actorX[0] = curX
	for i := 1; i < nActors; i++ {
		curX += gaps[i]
		actorX[i] = curX
	}
	rightMost := actorX[nActors-1] + actorWidths[nActors-1]/2.0 + 30.0

	titleLbl := TitleLabel(db.Title, ctx.Measurer, size+2.0, 4000.0)
	y := pad
	if titleLbl.Height > 0 {
		y += titleLbl.Height + 16.0
	}
	boxHeaderRoom := 0.0
	if len(db.Boxes) > 0 {
		boxHeaderRoom = 26.0
		y += boxHeaderRoom
	}

	topActorY := y
	y += actorH + 20.0

	// Walk items to lay out Y coordinates, activations, blocks, messages, notes.
	type activeBar struct {
		actor  int
		depth  int
		startY float64
		endY   float64
	}
	type blockBox struct {
		kind     string
		label    string
		color    string
		startY   float64
		endY     float64
		dividers []struct {
			y     float64
			label string
		}
		depth int
	}

	var activeStacks = make([][]activeBar, nActors)
	var finishedBars []activeBar
	var blockStack []*blockBox
	var finishedBlocks []*blockBox

	var msgSVG, noteSVG strings.Builder
	seqNum := 1
	seqStep := 1
	numberingOn := showSeqNums

	for _, item := range db.Items {
		switch item.Kind {
		case SeqItemAutonumber:
			numberingOn = item.NumVisible
			if item.NumStart > 0 {
				seqNum = item.NumStart
			}
			if item.NumStep > 0 {
				seqStep = item.NumStep
			}
		case SeqItemActivate:
			if ai, ok := actorIdx[item.From]; ok {
				activeStacks[ai] = append(activeStacks[ai], activeBar{actor: ai, depth: len(activeStacks[ai]), startY: y})
			}
		case SeqItemDeactivate:
			if ai, ok := actorIdx[item.From]; ok && len(activeStacks[ai]) > 0 {
				bar := activeStacks[ai][len(activeStacks[ai])-1]
				activeStacks[ai] = activeStacks[ai][:len(activeStacks[ai])-1]
				bar.endY = y
				finishedBars = append(finishedBars, bar)
			}
		case SeqItemBlockStart:
			b := &blockBox{kind: item.BlockKind, label: item.Text, color: item.BlockColor, startY: y, depth: len(blockStack)}
			blockStack = append(blockStack, b)
			y += 28.0
		case SeqItemBlockBranch:
			if len(blockStack) > 0 {
				top := blockStack[len(blockStack)-1]
				top.dividers = append(top.dividers, struct {
					y     float64
					label string
				}{y: y, label: item.Text})
				y += 26.0
			}
		case SeqItemBlockEnd:
			if len(blockStack) > 0 {
				top := blockStack[len(blockStack)-1]
				blockStack = blockStack[:len(blockStack)-1]
				top.endY = y + 8.0
				finishedBlocks = append(finishedBlocks, top)
				y += 18.0
			}
		case SeqItemNote:
			lbl := LayoutLabel(item.Text, false, ctx.Measurer, size-1.0, 220.0, TextStyleNone, ctx.Icons, ctx.Math)
			nw := math.Max(lbl.Width+20.0, 60.0)
			nh := math.Max(lbl.Height+14.0, 28.0)
			fi := actorIdx[item.From]
			ti := actorIdx[item.To]
			var nx float64
			switch item.Placement {
			case SeqNoteLeft:
				nx = actorX[fi] - nw - 14.0
			case SeqNoteRight:
				nx = actorX[fi] + 14.0
			case SeqNoteOver:
				loX := math.Min(actorX[fi], actorX[ti])
				hiX := math.Max(actorX[fi], actorX[ti])
				if fi != ti {
					nw = math.Max(nw, (hiX-loX)+60.0)
				}
				nx = (loX+hiX)/2.0 - nw/2.0
			}
			if nx+nw+pad > rightMost {
				rightMost = nx + nw + pad
			}
			noteSVG.WriteString(fmt.Sprintf(
				`<g class="pele-note"><rect %s rx="3" fill="%s" stroke="%s"/>%s</g>`,
				RectBox(nx, y, nw, nh), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(),
				LabelSVG(&lbl, nx+nw/2.0, y+nh/2.0, "", ctx.Theme, ctx.Icons),
			))
			y += nh + 14.0
		case SeqItemMessage:
			fi := actorIdx[item.From]
			ti := actorIdx[item.To]
			displayText := item.Text
			if numberingOn {
				displayText = fmt.Sprintf("%d. %s", seqNum, item.Text)
				seqNum += seqStep
			}
			lbl := LayoutLabel(displayText, false, msgMeasurer, size, 320.0, TextStyleNone, ctx.Icons, ctx.Math)
			x1 := actorX[fi]
			x2 := actorX[ti]
			dashed := item.Arrow == SeqDottedArrow || item.Arrow == SeqDottedLine || item.Arrow == SeqDottedCross || item.Arrow == SeqDottedOpen || item.Arrow == SeqBidirDotted
			dashAttr := ""
			if dashed {
				dashAttr = ` stroke-dasharray="4 3"`
			}
			if fi == ti {
				// Self message loop
				loopW := 42.0
				loopH := 28.0
				lblY := y + lbl.Height/2.0
				y += math.Max(lbl.Height+6.0, 18.0)
				d := fmt.Sprintf("M%s,%sH%sV%sH%s", Num(x1), Num(y), Num(x1+loopW), Num(y+loopH), Num(x1))
				arrowEnd := seqEndMarker(item.Arrow)
				mk := Marker(arrowEnd, x1, y+loopH, -1, 0, ctx.Theme.Line(), ctx.Theme.Bg())
				msgSVG.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="%s"><path d="%s" fill="none" stroke="%s"%s/>%s%s</g>`,
					EscText(item.ID), d, ctx.Theme.Line(), dashAttr, mk,
					LabelSVG(&lbl, x1+loopW/2.0, lblY, "", ctx.Theme, ctx.Icons)))
				if x1+loopW+lbl.Width/2.0+pad > rightMost {
					rightMost = x1 + loopW + lbl.Width/2.0 + pad
				}
				y += loopH + 16.0
			} else {
				lblY := y + lbl.Height/2.0
				lineY := y + math.Max(lbl.Height+8.0, 18.0)
				dx := 1.0
				if x2 < x1 {
					dx = -1.0
				}
				d := fmt.Sprintf("M%s,%sL%s,%s", Num(x1), Num(lineY), Num(x2), Num(lineY))
				endMk := Marker(seqEndMarker(item.Arrow), x2, lineY, dx, 0, ctx.Theme.Line(), ctx.Theme.Bg())
				startMk := ""
				if item.Arrow == SeqBidirSolid || item.Arrow == SeqBidirDotted {
					startMk = Marker("arrow_point", x1, lineY, -dx, 0, ctx.Theme.Line(), ctx.Theme.Bg())
				}
				msgSVG.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="%s"><path d="%s" fill="none" stroke="%s"%s/>%s%s%s</g>`,
					EscText(item.ID), d, ctx.Theme.Line(), dashAttr, startMk, endMk,
					LabelSVG(&lbl, (x1+x2)/2.0, lblY, "", ctx.Theme, ctx.Icons)))
				y = lineY + msgMargin*0.55
			}
			if item.Activate {
				activeStacks[ti] = append(activeStacks[ti], activeBar{actor: ti, depth: len(activeStacks[ti]), startY: y - 12.0})
			}
			if item.Deactivate && len(activeStacks[fi]) > 0 {
				bar := activeStacks[fi][len(activeStacks[fi])-1]
				activeStacks[fi] = activeStacks[fi][:len(activeStacks[fi])-1]
				bar.endY = y - 12.0
				finishedBars = append(finishedBars, bar)
			}
		}
	}

	// Close any unclosed activation bars or blocks.
	for ai := 0; ai < nActors; ai++ {
		for _, bar := range activeStacks[ai] {
			bar.endY = y
			finishedBars = append(finishedBars, bar)
		}
	}
	for len(blockStack) > 0 {
		top := blockStack[len(blockStack)-1]
		blockStack = blockStack[:len(blockStack)-1]
		top.endY = y
		finishedBlocks = append(finishedBlocks, top)
	}

	lifelineBottom := y + 12.0
	bottomY := lifelineBottom
	if mirrorActors {
		bottomY += actorH
	}
	totalW := math.Ceil(rightMost + pad)
	totalH := math.Ceil(bottomY + pad)

	var content strings.Builder
	if titleLbl.Height > 0 {
		content.WriteString(TitleSVG(&titleLbl, totalW/2.0, pad+titleLbl.Height/2.0, ctx.Theme, ctx.Icons))
	}

	// Boxes behind lifelines
	for _, box := range db.Boxes {
		if len(box.Actors) == 0 {
			continue
		}
		minX, maxX := math.Inf(1), math.Inf(-1)
		for _, id := range box.Actors {
			if i, ok := actorIdx[id]; ok {
				minX = math.Min(minX, actorX[i]-actorWidths[i]/2.0-8.0)
				maxX = math.Max(maxX, actorX[i]+actorWidths[i]/2.0+8.0)
			}
		}
		fill := ctx.Theme.SurfaceAlt()
		if box.Color != "" && !strings.EqualFold(box.Color, "transparent") {
			fill = Esc(box.Color)
		}
		content.WriteString(fmt.Sprintf(`<g class="pele-seq-box"><rect %s rx="4" fill="%s" fill-opacity="0.35" stroke="%s"/>`,
			RectBox(minX, topActorY-boxHeaderRoom, maxX-minX, bottomY-topActorY+boxHeaderRoom+6.0), fill, ctx.Theme.Border()))
		if box.Label != "" {
			bl := LayoutLabel(box.Label, false, ctx.Measurer, size-1.0, maxX-minX-12.0, TextStyleBold, ctx.Icons, ctx.Math)
			content.WriteString(LabelSVG(&bl, (minX+maxX)/2.0, topActorY-boxHeaderRoom/2.0, "", ctx.Theme, ctx.Icons))
		}
		content.WriteString("</g>")
	}

	// Lifelines
	for i := range db.Actors {
		content.WriteString(fmt.Sprintf(`<line class="pele-lifeline" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 4"/>`,
			Num(actorX[i]), Num(topActorY+actorH), Num(actorX[i]), Num(lifelineBottom), ctx.Theme.Border()))
	}

	// Blocks (loop, alt, opt, par, rect)
	for _, b := range finishedBlocks {
		inset := float64(b.depth) * 8.0
		bx := pad + inset
		bw := totalW - 2.0*pad - 2.0*inset
		if b.kind == "rect" {
			fill := ctx.Theme.SurfaceAlt()
			if b.color != "" {
				fill = Esc(b.color)
			}
			content.WriteString(fmt.Sprintf(`<rect class="pele-seq-rect" %s fill="%s" fill-opacity="0.25"/>`,
				RectBox(bx, b.startY, bw, b.endY-b.startY), fill))
		} else {
			content.WriteString(fmt.Sprintf(`<g class="pele-seq-block"><rect %s rx="3" fill="none" stroke="%s"/>`,
				RectBox(bx, b.startY, bw, b.endY-b.startY), ctx.Theme.Border()))
			tagW := math.Max(46.0, ctx.Measurer.Width(b.kind, size-2.0, TextStyleBold)+16.0)
			content.WriteString(fmt.Sprintf(`<rect %s fill="%s" stroke="%s"/>`, RectBox(bx, b.startY, tagW, 20.0), ctx.Theme.SurfaceAlt(), ctx.Theme.Border()))
			kl := LayoutLabel(b.kind, false, ctx.Measurer, size-2.0, tagW, TextStyleBold, nil, nil)
			content.WriteString(LabelSVG(&kl, bx+tagW/2.0, b.startY+10.0, "", ctx.Theme, nil))
			if b.label != "" {
				bl := LayoutLabel("["+b.label+"]", false, ctx.Measurer, size-2.0, bw-tagW-20.0, TextStyleNone, ctx.Icons, ctx.Math)
				content.WriteString(LabelSVG(&bl, bx+tagW+bl.Width/2.0+10.0, b.startY+10.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, ctx.Icons))
			}
			for _, div := range b.dividers {
				content.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 3"/>`,
					Num(bx), Num(div.y), Num(bx+bw), Num(div.y), ctx.Theme.Border()))
				if div.label != "" {
					dl := LayoutLabel("["+div.label+"]", false, ctx.Measurer, size-2.0, bw-20.0, TextStyleNone, ctx.Icons, ctx.Math)
					content.WriteString(LabelSVG(&dl, bx+dl.Width/2.0+10.0, div.y+12.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, ctx.Icons))
				}
			}
			content.WriteString("</g>")
		}
	}

	// Activation bars
	for _, bar := range finishedBars {
		bx := actorX[bar.actor] - 5.0 + float64(bar.depth)*4.0
		bh := math.Max(bar.endY-bar.startY, 12.0)
		content.WriteString(fmt.Sprintf(`<rect class="pele-activation" %s fill="%s" stroke="%s"/>`,
			RectBox(bx, bar.startY, 10.0, bh), ctx.Theme.SurfaceAlt(), ctx.Theme.Border()))
	}

	// Messages & Notes
	content.WriteString(msgSVG.String())
	content.WriteString(noteSVG.String())

	// Top (and optional mirrored bottom) Actor boxes
	drawActor := func(i int, ay float64, top bool) {
		a := db.Actors[i]
		w := actorWidths[i]
		cx := actorX[i]
		cls := "pele-actor"
		if top {
			cls = "pele-node pele-actor"
		}
		content.WriteString(fmt.Sprintf(`<g class="%s" data-id="%s" %s>`, cls, EscText(a.ID), TranslateAttr(cx, ay+actorH/2.0)))
		if a.ActorType == "actor" {
			content.WriteString(fmt.Sprintf(`<rect %s fill="none" stroke="none"/>`, RectBox(-w/2.0, -actorH/2.0, w, actorH)))
			content.WriteString(fmt.Sprintf(`<circle cx="0" cy="%s" r="7" fill="%s" stroke="%s"/>`, Num(-actorH/2.0+9.0), ctx.Theme.Surface(), ctx.Theme.Border()))
			content.WriteString(fmt.Sprintf(`<path d="M0,%sV%sM-10,%sH10M0,%sL-8,%sM0,%sL8,%s" fill="none" stroke="%s"/>`,
				Num(-actorH/2.0+16.0), Num(-actorH/2.0+27.0), Num(-actorH/2.0+20.0),
				Num(-actorH/2.0+27.0), Num(-actorH/2.0+35.0), Num(-actorH/2.0+27.0), Num(-actorH/2.0+35.0), ctx.Theme.Border()))
			content.WriteString(LabelSVG(&actorLabels[i], 0, actorH/2.0-4.0, "", ctx.Theme, ctx.Icons))
		} else {
			content.WriteString(fmt.Sprintf(`<rect %s%s fill="%s" stroke="%s"/>`,
				RectBox(-w/2.0, -actorH/2.0, w, actorH), ctx.Theme.RoundedStandalone(), ctx.Theme.Surface(), ctx.Theme.Border()))
			content.WriteString(LabelSVG(&actorLabels[i], 0, 0, "", ctx.Theme, ctx.Icons))
		}
		content.WriteString("</g>")
	}
	for i := range db.Actors {
		drawActor(i, topActorY, true)
		if mirrorActors {
			drawActor(i, lifelineBottom, false)
		}
	}

	return ctx.FinishPlain("sequence", totalW, totalH, size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String()), nil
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
