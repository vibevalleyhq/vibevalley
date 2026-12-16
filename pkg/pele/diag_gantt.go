package pele

import (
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
	id           string
	title        string
	section      string
	order        int
	active, done bool
	crit         bool
	milestone    bool
	vert         bool
	rawStart     string
	rawEnd       string
	start, end   time.Time
	hasStart     bool
	hasEnd       bool
	prevTaskID   string
	afterIDs     []string
	untilIDs     []string
	duration     time.Duration
	hasDuration  bool
	durationDays int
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
