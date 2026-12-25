package pele

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

func (m *gnModel) Render(ctx *renderContext) (intRendered, *Error) {
	return gnRender(m, ctx)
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
			if m.resolveTaskStep(tasks, &tasks[i], baseDay) {
				changed = true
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

func (m *gnModel) resolveTaskStep(tasks []gnTask, t *gnTask, baseDay time.Time) bool {
	changed := false
	if !t.hasStart {
		if len(t.afterIDs) > 0 {
			if latest, ok := m.latestDepEnd(tasks, t.afterIDs); ok {
				t.start, t.hasStart, changed = latest, true, true
			}
		} else if t.prevTaskID != "" {
			if idx, ok := m.byID[t.prevTaskID]; ok && tasks[idx].hasEnd {
				t.start, t.hasStart, changed = tasks[idx].end, true, true
			}
		} else {
			t.start, t.hasStart, changed = baseDay, true, true
		}
	}
	if !t.hasStart || t.hasEnd {
		return changed
	}
	if len(t.untilIDs) > 0 {
		if earliest, ok := m.earliestDepStart(tasks, t.untilIDs); ok {
			t.end, t.hasEnd, changed = earliest, true, true
		}
		return changed
	}
	if t.hasDuration {
		if t.durationDays > 0 && (m.excludeWeekends || len(m.excludes) > 0 || len(m.excludeDays) > 0) {
			t.end = m.addWorkingDays(t.start, t.durationDays)
		} else {
			t.end = t.start.Add(t.duration)
		}
		t.hasEnd, changed = true, true
	}
	return changed
}

func (m *gnModel) latestDepEnd(tasks []gnTask, deps []string) (time.Time, bool) {
	var latest time.Time
	for _, dep := range deps {
		idx, exists := m.byID[dep]
		if !exists || !tasks[idx].hasEnd {
			return time.Time{}, false
		}
		if tasks[idx].end.After(latest) {
			latest = tasks[idx].end
		}
	}
	return latest, true
}

func (m *gnModel) earliestDepStart(tasks []gnTask, deps []string) (time.Time, bool) {
	var earliest time.Time
	for _, dep := range deps {
		idx, exists := m.byID[dep]
		if !exists || !tasks[idx].hasStart {
			return time.Time{}, false
		}
		if earliest.IsZero() || tasks[idx].start.Before(earliest) {
			earliest = tasks[idx].start
		}
	}
	return earliest, true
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

func gnRender(m *gnModel, ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	now := time.Now().UTC()
	if ctx.Options != nil && ctx.Options.NowMs != nil {
		now = time.UnixMilli(*ctx.Options.NowMs).UTC()
	}
	tasks := m.schedule(now)
	acc := accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}
	if len(tasks) == 0 {
		title := layoutLabel(m.title, false, ctx.Measurer, size, 4000.0, TextStyleBold, nil, nil)
		w := math.Ceil(math.Max(title.Width, 1.0) + 2*pad)
		h := math.Ceil(math.Max(title.Height, 1.0) + 2*pad)
		return ctx.FinishPlain("gantt", w, h, size, acc, titleSVG(&title, w/2, pad+title.Height/2, ctx.Theme, nil)), nil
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
	titleLbl := titleLabel(m.title, ctx.Measurer, size, titleRoom(ctx.Options))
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

	res := fitWidth(ctx.Options, 680.0, 240.0, func(plotW float64, _ bool) intRendered {
		totalW := math.Ceil(leftMargin + plotW + rightMargin)
		xAt := func(t time.Time) float64 {
			return leftMargin + (t.Sub(minT).Seconds()/spanSec)*plotW
		}

		var body strings.Builder
		var links []LinkInfo
		if titleLbl.Height > 0 {
			body.WriteString(titleSVG(&titleLbl, totalW/2, pad+titleLbl.Height/2, ctx.Theme, ctx.Icons))
		}

		// Alternating section stripes & labels
		for bi, b := range bands {
			by := topY + float64(b.startRow)*rowH
			bh := float64(b.rows)*rowH + barGap
			if bi%2 == 1 {
				body.WriteString(fmt.Sprintf(`<rect class="pele-section-bg" x="%s" y="%s" width="%s" height="%s" fill="%s" fill-opacity="0.35"/>`,
					intNum(pad), intNum(by), intNum(totalW-2*pad), intNum(bh), ctx.Theme.SurfaceAlt()))
			}
			if b.name != "" {
				body.WriteString(fmt.Sprintf(`<text class="pele-section" x="%s" y="%s" font-size="%s" font-weight="%s" fill="%s">%s</text>`,
					intNum(pad+4), intNum(by+bh/2+labelSize*0.35), intNum(labelSize), ctx.Theme.BoldWeight(), ctx.Theme.Fg(), escText(b.name)))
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
						intNum(ex0), intNum(topY), intNum(ex1-ex0), intNum(plotH), ctx.Theme.Muted()))
				}
			}
			dayCursor = nextDay
		}

		// Grid & axis ticks
		for tick := minT; !tick.After(maxT); tick = tick.Add(tickStep) {
			tx := xAt(tick)
			lbl := tick.Format(axisLayout)
			body.WriteString(fmt.Sprintf(`<line class="pele-grid" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.25"/>`,
				intNum(tx), intNum(topY), intNum(tx), intNum(bottomAxisY), ctx.Theme.Border()))
			body.WriteString(fmt.Sprintf(`<text class="pele-tick" x="%s" y="%s" font-size="%s" text-anchor="middle" fill="%s">%s</text>`,
				intNum(tx), intNum(bottomAxisY+tickSize+4), intNum(tickSize), ctx.Theme.Muted(), escText(lbl)))
			if m.topAxis {
				body.WriteString(fmt.Sprintf(`<text class="pele-tick" x="%s" y="%s" font-size="%s" text-anchor="middle" fill="%s">%s</text>`,
					intNum(tx), intNum(topY-6), intNum(tickSize), ctx.Theme.Muted(), escText(lbl)))
			}
		}

		// Tasks: bars, milestones, vertical markers
		for i, t := range tasks {
			ry := topY + float64(rowOf[i])*rowH + barGap/2
			x0, x1 := xAt(t.start), xAt(t.end)
			if t.vert {
				body.WriteString(fmt.Sprintf(`<line class="pele-vert" x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="4 3" stroke-width="1.5"/>`,
					intNum(x0), intNum(topY), intNum(x0), intNum(bottomAxisY), ctx.Theme.Accent()))
				body.WriteString(fmt.Sprintf(`<text class="pele-vert-label" x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
					intNum(x0+4), intNum(ry+barH*0.7), intNum(labelSize), ctx.Theme.Accent(), escText(t.title)))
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
					intNum(x0), intNum(cy-r), intNum(x0+r), intNum(cy), intNum(x0), intNum(cy+r), intNum(x0-r), intNum(cy),
					fill, stroke))
				elem.WriteString(fmt.Sprintf(`<text class="pele-task-label" x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
					intNum(x0+r+6), intNum(cy+labelSize*0.35), intNum(labelSize), ctx.Theme.Fg(), escText(t.title)))
			} else {
				bw := math.Max(4.0, x1-x0)
				elem.WriteString(fmt.Sprintf(`<rect class="%s" x="%s" y="%s" width="%s" height="%s" rx="3" fill="%s" stroke="%s" stroke-width="1.2"/>`,
					strings.Join(cls, " "), intNum(x0), intNum(ry), intNum(bw), intNum(barH), fill, stroke))
				lblW := ctx.Measurer.Width(t.title, labelSize, TextStyleNone)
				textFill := ctx.Theme.Fg()
				if t.active {
					textFill = ctx.Theme.OnDark()
				}
				if lblW+10 <= bw {
					elem.WriteString(fmt.Sprintf(`<text class="pele-task-label" x="%s" y="%s" font-size="%s" text-anchor="middle" fill="%s">%s</text>`,
						intNum(x0+bw/2), intNum(ry+barH/2+labelSize*0.35), intNum(labelSize), textFill, escText(t.title)))
				} else {
					elem.WriteString(fmt.Sprintf(`<text class="pele-task-label" x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
						intNum(x0+bw+6), intNum(ry+barH/2+labelSize*0.35), intNum(labelSize), ctx.Theme.Fg(), escText(t.title)))
				}
			}

			out := elem.String()
			if href != "" && ctx.Options.LinksEnabled() {
				out = linked(out, href, t.id, &links, ctx.Options, "")
			}
			body.WriteString(out)
		}

		// Today marker
		if !strings.EqualFold(strings.TrimSpace(m.todayMarker), "off") && !now.Before(minT) && !now.After(maxT) {
			tx := xAt(now)
			styleAttr := fmt.Sprintf(` stroke="%s" stroke-width="2"`, ctx.Theme.Critical())
			if m.todayMarker != "" {
				styleAttr = fmt.Sprintf(` style="%s"`, intEsc(strings.ReplaceAll(m.todayMarker, ",", ";")))
			}
			body.WriteString(fmt.Sprintf(`<line class="pele-today" x1="%s" y1="%s" x2="%s" y2="%s"%s/>`,
				intNum(tx), intNum(topY), intNum(tx), intNum(bottomAxisY), styleAttr))
		}

		return ctx.Finish("gantt", totalW, totalH, size, acc, body.String(), links)
	})
	return res, nil
}
