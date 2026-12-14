package pele

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

func registerDiag_gantt() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramGantt,
		Section: "gantt",
		ParseFn: parseGanttModel,
	})
}

type gnTask struct {
	id            string
	title         string
	section       string
	order         int
	active, done  bool
	crit          bool
	milestone     bool
	vert          bool
	rawStart      string
	rawEnd        string
	start, end    time.Time
	hasStart      bool
	hasEnd        bool
	prevTaskID    string
	afterIDs      []string
	untilIDs      []string
	duration      time.Duration
	hasDuration   bool
	durationDays  int
}

type gnModel struct {
	title             string
	accTitle          string
	accDescr          string
	dateFormat        string
	axisFormat        string
	tickInterval      string
	todayMarker       string
	weekday           time.Weekday
	weekendStart      time.Weekday // Saturday (Sat+Sun) or Friday (Fri+Sat)
	includes          map[string]bool
	excludes          map[string]bool
	excludeWeekends   bool
	excludeDays       map[time.Weekday]bool
	inclusiveEndDates bool
	topAxis           bool
	compact           bool
	sections          []string
	links             map[string]string
	tasks             []gnTask
	byID              map[string]int
}

func (m *gnModel) DiagramType() DiagramType { return DiagramGantt }

func (m *gnModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return gnRender(m, ctx)
}

var (
	gnDayjsReplacer = strings.NewReplacer(
		"YYYY", "2006", "YY", "06", "MMMM", "January", "MMM", "Jan", "MM", "01", "M", "1",
		"DD", "02", "D", "2", "HH", "15", "H", "15", "hh", "03", "h", "3",
		"mm", "04", "m", "4", "ss", "05", "s", "5", "A", "PM", "a", "pm",
	)
	gnStrftimeReplacer = strings.NewReplacer(
		"%Y", "2006", "%y", "06", "%B", "January", "%b", "Jan", "%m", "01", "%d", "02",
		"%e", "2", "%H", "15", "%I", "03", "%M", "04", "%S", "05", "%A", "Monday", "%a", "Mon", "%p", "PM",
	)
	gnWeekdays = map[string]time.Weekday{
		"sunday": time.Sunday, "sun": time.Sunday, "monday": time.Monday, "mon": time.Monday,
		"tuesday": time.Tuesday, "tue": time.Tuesday, "wednesday": time.Wednesday, "wed": time.Wednesday,
		"thursday": time.Thursday, "thu": time.Thursday, "friday": time.Friday, "fri": time.Friday,
		"saturday": time.Saturday, "sat": time.Saturday,
	}
)

func gnParseDate(raw, dateFormat string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	if dateFormat != "" {
		if t, err := time.Parse(gnDayjsReplacer.Replace(dateFormat), raw); err == nil {
			return t.UTC(), true
		}
	}
	for _, layout := range []string{"2006-01-02", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02T15:04:05", "2006/01/02", "01/02/2006"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func gnParseDuration(raw string) (time.Duration, int, bool) {
	s := strings.TrimSpace(raw)
	i := 0
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == '.') {
		i++
	}
	if i == 0 || i == len(s) {
		return 0, 0, false
	}
	val, err := strconv.ParseFloat(s[:i], 64)
	if err != nil || val < 0 {
		return 0, 0, false
	}
	switch strings.ToLower(strings.TrimSpace(s[i:])) {
	case "ms", "millisecond", "milliseconds":
		return time.Duration(val * float64(time.Millisecond)), 0, true
	case "s", "sec", "second", "seconds":
		return time.Duration(val * float64(time.Second)), 0, true
	case "m", "min", "minute", "minutes":
		return time.Duration(val * float64(time.Minute)), 0, true
	case "h", "hr", "hour", "hours":
		return time.Duration(val * float64(time.Hour)), 0, true
	case "d", "day", "days":
		return time.Duration(val * float64(24*time.Hour)), int(math.Round(val)), true
	case "w", "wk", "week", "weeks":
		return time.Duration(val * float64(7*24*time.Hour)), int(math.Round(val * 7)), true
	case "y", "yr", "year", "years":
		return time.Duration(val * float64(365*24*time.Hour)), int(math.Round(val * 365)), true
	}
	return 0, 0, false
}

func gnParseWeekday(s string) (time.Weekday, bool) {
	wd, ok := gnWeekdays[strings.ToLower(strings.TrimSpace(s))]
	return wd, ok
}

func parseGanttModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &gnModel{
		title:        ctx.Title,
		dateFormat:   "YYYY-MM-DD",
		axisFormat:   "%Y-%m-%d",
		weekendStart: time.Saturday,
		includes:     map[string]bool{},
		excludes:     map[string]bool{},
		excludeDays:  map[time.Weekday]bool{},
		links:        map[string]string{},
		byID:         map[string]int{},
	}
	if ctx.Config != nil && ctx.Config.Gantt.DisplayMode != nil && strings.EqualFold(*ctx.Config.Gantt.DisplayMode, "compact") {
		m.compact = true
	}

	lines := strings.Split(src, "\n")
	started := false
	curSection := ""
	lastID := ""

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.EqualFold(line, "gantt") || strings.HasPrefix(strings.ToLower(line), "gantt ") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramGantt, src, 0, "Expected gantt header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				m.accDescr = v
			}
			continue
		}

		fields := strings.Fields(line)
		kw := strings.ToLower(fields[0])
		rest := strings.TrimSpace(line[len(fields[0]):])

		switch kw {
		case "title":
			m.title = rest
			continue
		case "dateformat":
			m.dateFormat = rest
			continue
		case "axisformat":
			m.axisFormat = rest
			continue
		case "tickinterval":
			m.tickInterval = rest
			continue
		case "todaymarker":
			m.todayMarker = rest
			continue
		case "inclusiveenddates":
			m.inclusiveEndDates = true
			continue
		case "topaxis":
			m.topAxis = true
			continue
		case "weekday":
			if wd, ok := gnParseWeekday(rest); ok {
				m.weekday = wd
			}
			continue
		case "weekend":
			if strings.EqualFold(rest, "friday") {
				m.weekendStart = time.Friday
			} else {
				m.weekendStart = time.Saturday
			}
			continue
		case "excludes":
			for item := range strings.SplitSeq(rest, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				if strings.EqualFold(item, "weekends") {
					m.excludeWeekends = true
				} else if wd, ok := gnParseWeekday(item); ok {
					m.excludeDays[wd] = true
				} else if d, ok := gnParseDate(item, m.dateFormat); ok {
					m.excludes[d.Format("2006-01-02")] = true
				}
			}
			continue
		case "includes":
			for item := range strings.SplitSeq(rest, ",") {
				item = strings.TrimSpace(item)
				if d, ok := gnParseDate(item, m.dateFormat); ok {
					m.includes[d.Format("2006-01-02")] = true
				}
			}
			continue
		case "section":
			curSection = rest
			if !slices.Contains(m.sections, curSection) {
				m.sections = append(m.sections, curSection)
			}
			continue
		case "click":
			// click <id> href "<url>"
			if len(fields) >= 4 && strings.EqualFold(fields[2], "href") {
				id := fields[1]
				hrefPart := strings.TrimSpace(line[strings.Index(strings.ToLower(line), "href")+4:])
				href := strings.Trim(hrefPart, `"' `)
				if idx := strings.IndexByte(href, ' '); idx > 0 {
					href = href[:idx]
				}
				m.links[id] = strings.Trim(href, `"'`)
			}
			continue
		}

		// Task line: Title : meta1, meta2, ...
		titlePart, metaPart, hasColon := strings.Cut(line, ":")
		if !hasColon {
			continue
		}
		task, err := m.parseTask(strings.TrimSpace(titlePart), strings.TrimSpace(metaPart), curSection, lastID)
		if err != nil {
			return nil, err
		}
		m.byID[task.id] = len(m.tasks)
		m.tasks = append(m.tasks, task)
		lastID = task.id
	}

	if !started {
		return nil, SyntaxError(DiagramGantt, src, 0, "Expected gantt header", false, ctx.Origin)
	}
	if len(m.sections) == 0 && len(m.tasks) > 0 {
		m.sections = []string{""}
	}
	return m, nil
}

func (m *gnModel) parseTask(title, meta, section, prevID string) (gnTask, *PeleError) {
	t := gnTask{
		title:      title,
		section:    section,
		order:      len(m.tasks),
		prevTaskID: prevID,
	}
	var parts []string
	for p := range strings.SplitSeq(meta, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			parts = append(parts, p)
		}
	}
	// Strip leading status tags
	for len(parts) > 0 {
		switch strings.ToLower(parts[0]) {
		case "active":
			t.active = true
		case "done":
			t.done = true
		case "crit":
			t.crit = true
		case "milestone":
			t.milestone = true
		case "vert":
			t.vert = true
		default:
			goto doneTags
		}
		parts = parts[1:]
	}
doneTags:
	if len(parts) == 0 {
		return t, NewPeleError(fmt.Sprintf("gantt task %q missing start/duration", title), ErrorSemantic).WithDiagramType(DiagramGantt)
	}
	if len(parts) > 3 {
		return t, NewPeleError(fmt.Sprintf("gantt task %q has too many metadata fields (%d)", title, len(parts)), ErrorSemantic).WithDiagramType(DiagramGantt)
	}

	switch len(parts) {
	case 1:
		t.id = fmt.Sprintf("task%d", len(m.tasks)+1)
		t.rawEnd = parts[0]
	case 2:
		if gnLooksLikeStart(parts[0], m.dateFormat) {
			t.id = fmt.Sprintf("task%d", len(m.tasks)+1)
			t.rawStart = parts[0]
			t.rawEnd = parts[1]
		} else {
			t.id = parts[0]
			t.rawEnd = parts[1]
		}
	case 3:
		t.id = parts[0]
		t.rawStart = parts[1]
		t.rawEnd = parts[2]
	}

	// Validate start token if given
	if t.rawStart != "" {
		if strings.HasPrefix(strings.ToLower(t.rawStart), "after ") {
			t.afterIDs = strings.Fields(t.rawStart[6:])
		} else if d, ok := gnParseDate(t.rawStart, m.dateFormat); ok {
			t.start = d
			t.hasStart = true
		} else {
			return t, NewPeleError(fmt.Sprintf("gantt task %q has invalid start date %q", title, t.rawStart), ErrorSemantic).WithDiagramType(DiagramGantt)
		}
	}
	// Validate end/duration token
	if strings.HasPrefix(strings.ToLower(t.rawEnd), "until ") {
		t.untilIDs = strings.Fields(t.rawEnd[6:])
	} else if dur, days, ok := gnParseDuration(t.rawEnd); ok {
		t.duration = dur
		t.durationDays = days
		t.hasDuration = true
	} else if d, ok := gnParseDate(t.rawEnd, m.dateFormat); ok {
		if m.inclusiveEndDates {
			d = d.AddDate(0, 0, 1)
		}
		t.end = d
		t.hasEnd = true
	} else {
		return t, NewPeleError(fmt.Sprintf("gantt task %q has invalid end/duration %q", title, t.rawEnd), ErrorSemantic).WithDiagramType(DiagramGantt)
	}
	return t, nil
}

func gnLooksLikeStart(s, dateFormat string) bool {
	if strings.HasPrefix(strings.ToLower(s), "after ") {
		return true
	}
	_, ok := gnParseDate(s, dateFormat)
	return ok
}

func (m *gnModel) isExcludedDay(d time.Time) bool {
	key := d.Format("2006-01-02")
	if m.includes[key] {
		return false
	}
	if m.excludes[key] {
		return true
	}
	wd := d.Weekday()
	if m.excludeDays[wd] {
		return true
	}
	if m.excludeWeekends {
		if m.weekendStart == time.Friday {
			return wd == time.Friday || wd == time.Saturday
		}
		return wd == time.Saturday || wd == time.Sunday
	}
	return false
}

func (m *gnModel) addWorkingDays(start time.Time, days int) time.Time {
	cur := start
	if days <= 0 {
		return cur
	}
	added := 0
	for added < days {
		cur = cur.AddDate(0, 0, 1)
		if !m.isExcludedDay(cur.AddDate(0, 0, -1)) {
			added++
		}
	}
	return cur
}

func (m *gnModel) schedule(now time.Time) []gnTask {
	tasks := slices.Clone(m.tasks)
	baseDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	// Iterative resolution for `after` and `until` dependencies.
	for range len(tasks) + 2 {
		changed := false
		for i := range tasks {
			t := &tasks[i]
			if !t.hasStart {
				if len(t.afterIDs) > 0 {
					var latest time.Time
					okAll := true
					for _, dep := range t.afterIDs {
						idx, exists := m.byID[dep]
						if !exists || !tasks[idx].hasEnd {
							okAll = false
							break
						}
						if tasks[idx].end.After(latest) {
							latest = tasks[idx].end
						}
					}
					if okAll {
						t.start = latest
						t.hasStart = true
						changed = true
					}
				} else if t.prevTaskID != "" {
					if idx, ok := m.byID[t.prevTaskID]; ok && tasks[idx].hasEnd {
						t.start = tasks[idx].end
						t.hasStart = true
						changed = true
					}
				} else {
					t.start = baseDay
					t.hasStart = true
					changed = true
				}
			}
			if t.hasStart && !t.hasEnd {
				if len(t.untilIDs) > 0 {
					var earliest time.Time
					okAll := true
					for _, dep := range t.untilIDs {
						idx, exists := m.byID[dep]
						if !exists || !tasks[idx].hasStart {
							okAll = false
							break
						}
						if earliest.IsZero() || tasks[idx].start.Before(earliest) {
							earliest = tasks[idx].start
						}
					}
					if okAll {
						t.end = earliest
						t.hasEnd = true
						changed = true
					}
				} else if t.hasDuration {
					if t.durationDays > 0 && (m.excludeWeekends || len(m.excludes) > 0 || len(m.excludeDays) > 0) {
						t.end = m.addWorkingDays(t.start, t.durationDays)
					} else {
						t.end = t.start.Add(t.duration)
					}
					t.hasEnd = true
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	for i := range tasks {
		if !tasks[i].hasStart {
			tasks[i].start = baseDay
			tasks[i].hasStart = true
		}
		if !tasks[i].hasEnd {
			tasks[i].end = tasks[i].start.Add(24 * time.Hour)
			tasks[i].hasEnd = true
		}
		if tasks[i].end.Before(tasks[i].start) {
			tasks[i].end = tasks[i].start
		}
	}
	return tasks
}

func gnPackSectionRows(indices []int, tasks []gnTask, offset int, rowOf []int) int {
	sorted := slices.Clone(indices)
	slices.SortFunc(sorted, func(a, b int) int {
		if c := tasks[a].start.Compare(tasks[b].start); c != 0 {
			return c
		}
		return cmp.Compare(tasks[a].order, tasks[b].order)
	})
	var free []time.Time
	for _, idx := range sorted {
		r := 0
		for r < len(free) && tasks[idx].start.Before(free[r]) {
			r++
		}
		if r == len(free) {
			free = append(free, tasks[idx].end)
		} else {
			free[r] = tasks[idx].end
		}
		rowOf[idx] = offset + r
	}
	return max(len(free), 1)
}

func gnTickStep(span time.Duration, intervalSpec string) time.Duration {
	if dur, _, ok := gnParseDuration(intervalSpec); ok && dur > 0 {
		return dur
	}
	days := span.Hours() / 24.0
	switch {
	case days <= 2:
		return 6 * time.Hour
	case days <= 10:
		return 24 * time.Hour
	case days <= 35:
		return 3 * 24 * time.Hour
	case days <= 120:
		return 7 * 24 * time.Hour
	default:
		return 30 * 24 * time.Hour
	}
}

func gnRender(m *gnModel, ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	now := time.Now().UTC()
	if ctx.Options != nil && ctx.Options.NowMs != nil {
		now = time.UnixMilli(*ctx.Options.NowMs).UTC()
	}
	tasks := m.schedule(now)
	acc := Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}
	if len(tasks) == 0 {
		title := LayoutLabel(m.title, false, ctx.Measurer, size, 4000.0, TextStyleBold, nil, nil)
		w := math.Ceil(math.Max(title.Width, 1.0) + 2*pad)
		h := math.Ceil(math.Max(title.Height, 1.0) + 2*pad)
		return ctx.FinishPlain("gantt", w, h, size, acc, TitleSVG(&title, w/2, pad+title.Height/2, ctx.Theme, nil)), nil
	}

	minT, maxT := tasks[0].start, tasks[0].end
	for _, t := range tasks[1:] {
		if t.start.Before(minT) {
			minT = t.start
		}
		if t.end.After(maxT) {
			maxT = t.end
		}
	}
	if !maxT.After(minT) {
		maxT = minT.Add(24 * time.Hour)
	}

	labelSize := math.Round(size * 0.8125)
	tickSize := math.Round(size * 0.75)
	barH := math.Round(labelSize * 1.85)
	barGap := 6.0
	rowH := barH + barGap

	// Group tasks into sections & assign row numbers
	sectionOrder := m.sections
	if len(sectionOrder) == 0 {
		sectionOrder = []string{""}
	}
	secTasks := make(map[string][]int, len(sectionOrder))
	for i, t := range tasks {
		if !slices.Contains(sectionOrder, t.section) {
			sectionOrder = append(sectionOrder, t.section)
		}
		secTasks[t.section] = append(secTasks[t.section], i)
	}

	type secBand struct {
		name     string
		startRow int
		rows     int
	}
	rowOf := make([]int, len(tasks))
	var bands []secBand
	totalRows := 0
	maxSecW := 0.0
	for _, sec := range sectionOrder {
		idxs := secTasks[sec]
		if len(idxs) == 0 {
			continue
		}
		var rows int
		if m.compact {
			rows = gnPackSectionRows(idxs, tasks, totalRows, rowOf)
		} else {
			for k, idx := range idxs {
				rowOf[idx] = totalRows + k
			}
			rows = len(idxs)
		}
		bands = append(bands, secBand{name: sec, startRow: totalRows, rows: rows})
		totalRows += rows
		if sec != "" {
			maxSecW = math.Max(maxSecW, ctx.Measurer.Width(sec, labelSize, TextStyleBold))
		}
	}

	leftMargin := pad
	if maxSecW > 0 {
		leftMargin = pad + maxSecW + 20.0
	}
	rightMargin := pad + 24.0
	axisH := tickSize + 14.0
	titleLbl := TitleLabel(m.title, ctx.Measurer, size, TitleRoom(ctx.Options))
	topY := pad
	if titleLbl.Height > 0 {
		topY += titleLbl.Height + 12.0
	}
	if m.topAxis {
		topY += axisH
	}
	plotH := float64(totalRows)*rowH + barGap
	bottomAxisY := topY + plotH
	totalH := math.Ceil(bottomAxisY + axisH + pad)

	spanSec := maxT.Sub(minT).Seconds()
	axisLayout := gnStrftimeReplacer.Replace(m.axisFormat)
	tickStep := gnTickStep(maxT.Sub(minT), m.tickInterval)

	res := FitWidth(ctx.Options, 680.0, 240.0, func(plotW float64, _ bool) Rendered {
		totalW := math.Ceil(leftMargin + plotW + rightMargin)
		xAt := func(t time.Time) float64 {
			return leftMargin + (t.Sub(minT).Seconds()/spanSec)*plotW
		}

		var body strings.Builder
		var links []LinkInfo
		if titleLbl.Height > 0 {
			body.WriteString(TitleSVG(&titleLbl, totalW/2, pad+titleLbl.Height/2, ctx.Theme, ctx.Icons))
		}

		// Alternating section stripes & labels
		for bi, b := range bands {
			by := topY + float64(b.startRow)*rowH
			bh := float64(b.rows)*rowH + barGap
			if bi%2 == 1 {
				body.WriteString(fmt.Sprintf(`<rect class="pele-section-bg" x="%s" y="%s" width="%s" height="%s" fill="%s" fill-opacity="0.35"/>`,
					Num(pad), Num(by), Num(totalW-2*pad), Num(bh), ctx.Theme.SurfaceAlt()))
			}
			if b.name != "" {
				body.WriteString(fmt.Sprintf(`<text class="pele-section" x="%s" y="%s" font-size="%s" font-weight="%s" fill="%s">%s</text>`,
					Num(pad+4), Num(by+bh/2+labelSize*0.35), Num(labelSize), ctx.Theme.BoldWeight(), ctx.Theme.Fg(), EscText(b.name)))
			}
		}

		// Excluded day bands
		dayCursor := time.Date(minT.Year(), minT.Month(), minT.Day(), 0, 0, 0, 0, time.UTC)
		for dayCursor.Before(maxT) {
			nextDay := dayCursor.AddDate(0, 0, 1)
			if m.isExcludedDay(dayCursor) {
				ex0 := math.Max(leftMargin, xAt(dayCursor))
				ex1 := math.Min(leftMargin+plotW, xAt(nextDay))
				if ex1 > ex0 {
					body.WriteString(fmt.Sprintf(`<rect class="pele-excluded" x="%s" y="%s" width="%s" height="%s" fill="%s" fill-opacity="0.18"/>`,
						Num(ex0), Num(topY), Num(ex1-ex0), Num(plotH), ctx.Theme.Muted()))
				}
			}
			dayCursor = nextDay
		}

		// Grid & axis ticks
		for tick := minT; !tick.After(maxT); tick = tick.Add(tickStep) {
			tx := xAt(tick)
			lbl := tick.Format(axisLayout)
			body.WriteString(fmt.Sprintf(`<line class="pele-grid" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.25"/>`,
				Num(tx), Num(topY), Num(tx), Num(bottomAxisY), ctx.Theme.Border()))
			body.WriteString(fmt.Sprintf(`<text class="pele-tick" x="%s" y="%s" font-size="%s" text-anchor="middle" fill="%s">%s</text>`,
				Num(tx), Num(bottomAxisY+tickSize+4), Num(tickSize), ctx.Theme.Muted(), EscText(lbl)))
			if m.topAxis {
				body.WriteString(fmt.Sprintf(`<text class="pele-tick" x="%s" y="%s" font-size="%s" text-anchor="middle" fill="%s">%s</text>`,
					Num(tx), Num(topY-6), Num(tickSize), ctx.Theme.Muted(), EscText(lbl)))
			}
		}

		// Tasks: bars, milestones, vertical markers
		for i, t := range tasks {
			ry := topY + float64(rowOf[i])*rowH + barGap/2
			x0, x1 := xAt(t.start), xAt(t.end)
			if t.vert {
				body.WriteString(fmt.Sprintf(`<line class="pele-vert" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 3" stroke-width="1.5"/>`,
					Num(x0), Num(topY), Num(x0), Num(bottomAxisY), ctx.Theme.Accent()))
				body.WriteString(fmt.Sprintf(`<text class="pele-vert-label" x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
					Num(x0+4), Num(ry+barH*0.7), Num(labelSize), ctx.Theme.Accent(), EscText(t.title)))
				continue
			}

			var cls []string
			cls = append(cls, "pele-task")
			fill := ctx.Theme.Surface()
			stroke := ctx.Theme.Border()
			if t.done {
				cls = append(cls, "pele-done")
				fill = ctx.Theme.SurfaceAlt()
			}
			if t.active {
				cls = append(cls, "pele-active")
				fill = ctx.Theme.Accent()
			}
			if t.crit {
				cls = append(cls, "pele-crit")
				stroke = ctx.Theme.Critical()
			}
			href := m.links[t.id]
			if href != "" {
				cls = append(cls, "pele-clickable")
			}

			var elem strings.Builder
			if t.milestone {
				cls = append(cls, "pele-milestone")
				r := barH * 0.42
				cy := ry + barH/2
				elem.WriteString(fmt.Sprintf(`<polygon class="%s" points="%s,%s %s,%s %s,%s %s,%s" fill="%s" stroke="%s" stroke-width="1.5"/>`,
					strings.Join(cls, " "),
					Num(x0), Num(cy-r), Num(x0+r), Num(cy), Num(x0), Num(cy+r), Num(x0-r), Num(cy),
					fill, stroke))
				elem.WriteString(fmt.Sprintf(`<text class="pele-task-label" x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
					Num(x0+r+6), Num(cy+labelSize*0.35), Num(labelSize), ctx.Theme.Fg(), EscText(t.title)))
			} else {
				bw := math.Max(4.0, x1-x0)
				elem.WriteString(fmt.Sprintf(`<rect class="%s" x="%s" y="%s" width="%s" height="%s" rx="3" fill="%s" stroke="%s" stroke-width="1.2"/>`,
					strings.Join(cls, " "), Num(x0), Num(ry), Num(bw), Num(barH), fill, stroke))
				lblW := ctx.Measurer.Width(t.title, labelSize, TextStyleNone)
				textFill := ctx.Theme.Fg()
				if t.active {
					textFill = ctx.Theme.OnDark()
				}
				if lblW+10 <= bw {
					elem.WriteString(fmt.Sprintf(`<text class="pele-task-label" x="%s" y="%s" font-size="%s" text-anchor="middle" fill="%s">%s</text>`,
						Num(x0+bw/2), Num(ry+barH/2+labelSize*0.35), Num(labelSize), textFill, EscText(t.title)))
				} else {
					elem.WriteString(fmt.Sprintf(`<text class="pele-task-label" x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
						Num(x0+bw+6), Num(ry+barH/2+labelSize*0.35), Num(labelSize), ctx.Theme.Fg(), EscText(t.title)))
				}
			}

			out := elem.String()
			if href != "" && ctx.Options.LinksEnabled() {
				out = Linked(out, href, t.id, &links, ctx.Options, "")
			}
			body.WriteString(out)
		}

		// Today marker
		if !strings.EqualFold(strings.TrimSpace(m.todayMarker), "off") && !now.Before(minT) && !now.After(maxT) {
			tx := xAt(now)
			styleAttr := fmt.Sprintf(` stroke="%s" stroke-width="2"`, ctx.Theme.Critical())
			if m.todayMarker != "" {
				styleAttr = fmt.Sprintf(` style="%s"`, Esc(strings.ReplaceAll(m.todayMarker, ",", ";")))
			}
			body.WriteString(fmt.Sprintf(`<line class="pele-today" x1="%s" y1="%s" x2="%s" y2="%s"%s/>`,
				Num(tx), Num(topY), Num(tx), Num(bottomAxisY), styleAttr))
		}

		return ctx.Finish("gantt", totalW, totalH, size, acc, body.String(), links)
	})
	return res, nil
}
