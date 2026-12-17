package projects

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

const projectsSessionSwitcherLayerID = "projects-session-switcher"

// SessionSwitcherState holds reactive open/query/selection state for the Projects Ctrl+P switcher.
type SessionSwitcherState struct {
	Open     *myui.Signal[bool]
	Query    *myui.Signal[string]
	Selected *myui.Signal[int]
}

// NewSessionSwitcherState constructs initialized signals for the Projects Ctrl+P session switcher.
func NewSessionSwitcherState() *SessionSwitcherState {
	return &SessionSwitcherState{
		Open:     myui.NewSignal(false),
		Query:    myui.NewSignal(""),
		Selected: myui.NewSignal(0),
	}
}

// SessionSwitcherEntry represents one searchable session item in the Projects Ctrl+P switcher.
type SessionSwitcherEntry struct {
	Key         string
	RepoID      string
	RepoName    string
	RowKey      string
	SessionID   string
	CWD         string
	Runtime     string
	Title       string
	Branch      string
	UpdatedAtMs int64
	IsWorking   bool
	IsActive    bool
}

func (pg *Page) ensureSessionSwitcher() *SessionSwitcherState {
	if pg == nil {
		return nil
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.sessionSwitcher == nil {
		pg.sessionSwitcher = NewSessionSwitcherState()
	}
	return pg.sessionSwitcher
}

// ToggleSessionSwitcher toggles the Projects Ctrl+P session quick switcher.
func (pg *Page) ToggleSessionSwitcher() {
	st := pg.ensureSessionSwitcher()
	if st == nil {
		return
	}
	next := !st.Open.Peek()
	if next {
		st.Query.Set("")
		st.Selected.Set(0)
	}
	st.Open.Set(next)
}

// OpenSessionSwitcher opens the Projects Ctrl+P session switcher with a fresh query.
func (pg *Page) OpenSessionSwitcher() {
	st := pg.ensureSessionSwitcher()
	if st == nil {
		return
	}
	st.Query.Set("")
	st.Selected.Set(0)
	st.Open.Set(true)
}

func sessionUpdatedAtMs(sv *protocol.SessionView, events []protocol.SessionEvent) int64 {
	var best int64
	if sv != nil {
		if sv.HiredAt > best {
			best = sv.HiredAt
		}
		if sv.LastRun != nil && sv.LastRun.At > best {
			best = sv.LastRun.At
		}
		if sv.Phase.Working != nil && sv.Phase.Working.Since > best {
			best = sv.Phase.Working.Since
		}
		if sv.Phase.Closed != nil && sv.Phase.Closed.At > best {
			best = sv.Phase.Closed.At
		}
		if sv.Subagents != nil {
			for _, th := range sv.Subagents.Threads {
				if th.UpdatedAt > best {
					best = th.UpdatedAt
				}
			}
		}
	}
	if n := len(events); n > 0 {
		if ts := events[n-1].Time; ts > best {
			best = ts
		}
	}
	return best
}

func displaySessionTitle(titlePtr *string, runtime string) string {
	if titlePtr != nil && strings.TrimSpace(*titlePtr) != "" {
		return strings.TrimSpace(*titlePtr)
	}
	if IsPiRuntime(runtime) {
		return "Pi"
	}
	if IsDSHRuntime(runtime) {
		return "DeepSeek Harness"
	}
	if runtime != "" && runtime != "antigravity" && runtime != "agy" {
		return runtime
	}
	return "Antigravity"
}

// collectSessionSwitcherEntries collects every session across mounted projects sorted by most recently updated.
func collectSessionSwitcherEntries(pg *Page, s *shell.Shell) []SessionSwitcherEntry {
	if pg == nil {
		return nil
	}
	byID := make(map[string]*protocol.SessionView)
	if s != nil && s.Bridge != nil {
		if slice := s.Bridge.Sessions(); slice != nil {
			for i := range slice.Sessions {
				sv := &slice.Sessions[i]
				byID[string(sv.Id)] = sv
			}
		}
	}

	pg.mu.Lock()
	activeRepoID := pg.ActiveRepoID
	workingMap := pg.busySessionMapLocked()
	out := make([]SessionSwitcherEntry, 0, 16)
	seen := make(map[string]bool, 16)

	for _, repo := range pg.Repos {
		activeKey := ""
		if repo.ID == activeRepoID {
			if cur := repo.Layout.ActiveSessionPtr(); cur != nil {
				activeKey = cur.Key()
			}
		}
		for idx, sw := range repo.Layout.Sessions {
			sid := sw.SessionID()
			rowKey := sw.Key()
			if rowKey == "" {
				rowKey = fmt.Sprintf("%s-%d", repo.ID, idx)
			}
			uniq := sid
			if uniq == "" {
				uniq = repo.ID + "::" + rowKey
			}
			if seen[uniq] {
				continue
			}
			seen[uniq] = true

			sv := byID[sid]
			var events []protocol.SessionEvent
			if sid != "" {
				events = pg.SessionEvents[sid]
			}
			updated := sessionUpdatedAtMs(sv, events)
			title := displaySessionTitle(sw.Title, sw.Runtime)
			if sv != nil && strings.TrimSpace(sv.Name) != "" && (sw.Title == nil || strings.TrimSpace(*sw.Title) == "") {
				title = strings.TrimSpace(sv.Name)
			}
			working := workingMap[sid] || (sv != nil && sv.Phase.Tag == protocol.PhaseKindWorking)
			branch := resolveSessionDiffBranch(sw.CWD(), repo.Branch, repo.Worktrees)
			if branch == "" {
				branch = repo.Branch
			}
			out = append(out, SessionSwitcherEntry{
				Key:         uniq,
				RepoID:      repo.ID,
				RepoName:    repo.Name,
				RowKey:      rowKey,
				SessionID:   sid,
				CWD:         sw.CWD(),
				Runtime:     sw.Runtime,
				Title:       title,
				Branch:      branch,
				UpdatedAtMs: updated,
				IsWorking:   working,
				IsActive:    repo.ID == activeRepoID && activeKey != "" && rowKey == activeKey,
			})
		}
	}
	pg.mu.Unlock()

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UpdatedAtMs != out[j].UpdatedAtMs {
			return out[i].UpdatedAtMs > out[j].UpdatedAtMs
		}
		if out[i].IsWorking != out[j].IsWorking {
			return out[i].IsWorking
		}
		if out[i].IsActive != out[j].IsActive {
			return out[i].IsActive
		}
		if out[i].RepoName != out[j].RepoName {
			return out[i].RepoName < out[j].RepoName
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func scoreSessionField(rawField, query string) int {
	if rawField == "" || query == "" {
		return 0
	}
	low := strings.ToLower(rawField)
	if low == query {
		return 1000
	}
	if strings.HasPrefix(low, query) {
		return 820 - min(len(low), 120)
	}
	if idx := strings.Index(low, query); idx >= 0 {
		return 640 - min(idx*2, 160)
	}
	if pinyin.Match(rawField, query) {
		if strings.HasPrefix(pinyin.Initials(rawField), query) || strings.HasPrefix(pinyin.FullPinyin(rawField), query) {
			return 540
		}
		return 400
	}
	hi, ni := 0, 0
	score, streak := 0, 0
	for hi < len(low) && ni < len(query) {
		if low[hi] == query[ni] {
			streak++
			score += 18 + streak*6
			ni++
		} else {
			streak = 0
		}
		hi++
	}
	if ni < len(query) {
		return 0
	}
	return min(score, 340)
}

// filterSessionSwitcherEntries filters and ranks sessions by text + pinyin, preserving recent-update order on ties.
func filterSessionSwitcherEntries(items []SessionSwitcherEntry, query string) []SessionSwitcherEntry {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		out := make([]SessionSwitcherEntry, len(items))
		copy(out, items)
		return out
	}
	type scored struct {
		entry SessionSwitcherEntry
		score int
		idx   int
	}
	matches := make([]scored, 0, len(items))
	for i, it := range items {
		best := scoreSessionField(it.Title, q)
		if sc := scoreSessionField(it.RepoName, q); sc > 0 && sc-30 > best {
			best = sc - 30
		}
		if sc := scoreSessionField(it.Branch, q); sc > 0 && sc-60 > best {
			best = sc - 60
		}
		if sc := scoreSessionField(it.Runtime, q); sc > 0 && sc-70 > best {
			best = sc - 70
		}
		if sc := scoreSessionField(it.SessionID, q); sc > 0 && sc-90 > best {
			best = sc - 90
		}
		if best > 0 {
			matches = append(matches, scored{entry: it, score: best, idx: i})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].idx < matches[j].idx
	})
	out := make([]SessionSwitcherEntry, len(matches))
	for i, m := range matches {
		out[i] = m.entry
	}
	return out
}

func formatSessionSwitcherTime(updatedAtMs, nowMs int64, zh bool) string {
	if updatedAtMs <= 0 {
		return ""
	}
	diff := max(int64(0), nowMs-updatedAtMs)
	mins := diff / 60_000
	switch {
	case mins < 1:
		return design.PickLocale(zh, "刚刚", "now")
	case mins < 60:
		if zh {
			return fmt.Sprintf("%d分钟前", mins)
		}
		return fmt.Sprintf("%dm", mins)
	case mins < 24*60:
		hrs := mins / 60
		if zh {
			return fmt.Sprintf("%d小时前", hrs)
		}
		return fmt.Sprintf("%dh", hrs)
	case mins < 7*24*60:
		days := mins / (24 * 60)
		if zh {
			return fmt.Sprintf("%d天前", days)
		}
		return fmt.Sprintf("%dd", days)
	default:
		return time.UnixMilli(updatedAtMs).Local().Format("01-02")
	}
}

func renderProjectsSessionSwitcher(p design.Palette, s *shell.Shell, pg *Page) {
	st := pg.ensureSessionSwitcher()
	if st == nil || s == nil {
		return
	}
	zh := s.Locale == protocol.LocaleZh
	stack := s.Env.Layers

	myui.Shortcut(myui.Ctrl, myui.KeyP, pg.ToggleSessionSwitcher)
	myui.OnCleanup(func() {
		if stack != nil {
			stack.Remove(projectsSessionSwitcherLayerID)
		}
	})

	if stack != nil {
		myui.Watch(st.Open.Get, func(open, _ bool) {
			if !open {
				stack.Remove(projectsSessionSwitcherLayerID)
				return
			}
			if !stack.Contains(projectsSessionSwitcherLayerID) {
				stack.Push(design.LayerEntry{
					ID:             projectsSessionSwitcherLayerID,
					Kind:           design.LayerCommandPalette,
					CloseOnEscape:  true,
					CloseOnOutside: true,
					TrapFocus:      true,
					OnDismiss:      func() { st.Open.Set(false) },
				})
			}
		})
	}

	myui.DialogBase(st.Open, func(backdrop, panel myui.Element) {
		dismiss := func() {
			if stack != nil {
				stack.Remove(projectsSessionSwitcherLayerID)
			}
			st.Open.Set(false)
		}
		if stack != nil && !stack.Contains(projectsSessionSwitcherLayerID) {
			stack.Push(design.LayerEntry{
				ID:             projectsSessionSwitcherLayerID,
				Kind:           design.LayerCommandPalette,
				CloseOnEscape:  true,
				CloseOnOutside: true,
				TrapFocus:      true,
				OnDismiss:      dismiss,
			})
		}

		activate := func(item SessionSwitcherEntry) {
			dismiss()
			repo := pg.repoByID(item.RepoID)
			if repo == nil {
				return
			}
			pg.mu.Lock()
			pg.ExpandedRepos[repo.ID] = true
			pg.mu.Unlock()
			pg.activateSession(s, repo, item.RowKey, item.SessionID, item.CWD, item.Runtime, false)
		}

		filteredMemo := myui.NewMemoFunc(func() []SessionSwitcherEntry {
			shell.TrackSeqSig(s.SessionsSeq)
			if pg.domains != nil && pg.domains.NavRev != nil {
				_ = pg.domains.NavRev.Get()
			}
			all := collectSessionSwitcherEntries(pg, s)
			return filterSessionSwitcherEntries(all, st.Query.Get())
		}, nil)

		selectionKey := func(list []SessionSwitcherEntry, idx int) string {
			if len(list) == 0 {
				return ""
			}
			if idx < 0 {
				idx = 0
			} else if idx >= len(list) {
				idx = len(list) - 1
			}
			return list[idx].Key
		}
		selKey := myui.NewSignal(selectionKey(filteredMemo.Peek(), st.Selected.Peek()))
		myui.Watch(st.Query.Get, func(_, _ string) { st.Selected.Set(0) })
		myui.Watch(func() string {
			return selectionKey(filteredMemo.Get(), st.Selected.Get())
		}, func(k, _ string) { selKey.Set(k) })
		myui.Watch(selKey.Get, func(k, _ string) {
			if k == "" {
				return
			}
			for i, it := range filteredMemo.Peek() {
				if it.Key == k {
					if st.Selected.Peek() != i {
						st.Selected.Set(i)
					}
					return
				}
			}
		})

		handleNavKey := func(key myui.Key) bool {
			filtered := filteredMemo.Peek()
			switch key {
			case myui.KeyEscape:
				if stack != nil {
					return stack.HandleEscape()
				}
				dismiss()
				return true
			case myui.KeyDown:
				if len(filtered) > 0 {
					st.Selected.Set((st.Selected.Peek() + 1) % len(filtered))
				}
				return true
			case myui.KeyUp:
				if len(filtered) > 0 {
					st.Selected.Set((st.Selected.Peek() - 1 + len(filtered)) % len(filtered))
				}
				return true
			case myui.KeyEnter:
				idx := st.Selected.Peek()
				if len(filtered) > 0 && idx >= 0 && idx < len(filtered) {
					activate(filtered[idx])
					return true
				}
			}
			return false
		}

		backdrop.Label("projects-session-switcher-scrim").Style(
			style.Background(p.Scrim),
			style.PaddingTop(72),
			style.Align(style.Center),
			style.Justify(style.Start),
			design.DefaultMotion.Transition(design.MotionFast, design.DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
			}),
		)
		panel.Label("projects-session-switcher").Style(
			style.Width(540),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.XL),
			style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 32, Color: p.Float}),
			style.Overflow(style.Clip),
			design.DefaultMotion.Transition(design.MotionFast, design.DefaultMotion.Out, func(tr *myui.Transition) {
				tr.Opacity = true
				tr.Pose = true
			}),
		).OnKey(func(ev myui.KeyEvent) bool {
			return handleNavKey(ev.Key)
		})

		placeholder := design.PickLocale(zh, "搜索会话（支持标题、项目、拼音）…", "Search sessions (title, project, pinyin)…")
		emptyText := design.PickLocale(zh, "未找到匹配的会话", "No matching sessions")
		clearLbl := design.PickLocale(zh, "清空搜索", "Clear search")

		myui.Box().Style(style.Padding(10)).Children(func() {
			design.SearchFieldWithOptions(st.Query, design.SearchFieldOptions{
				Placeholder: placeholder,
				AutoFocus:   true,
				OnTextKey: func(tk myui.TextKey) bool {
					return handleNavKey(tk.Key)
				},
				Labels: design.SearchFieldLabels{ClearLabel: clearLbl},
			}, p)
		})
		design.Divider(p)

		hasFiltered := myui.NewMemo(func() bool {
			return len(filteredMemo.Get()) > 0
		})
		nowMs := time.Now().UnixMilli()
		myui.Show(hasFiltered, func() {
			myui.List(filteredMemo, func(it SessionSwitcherEntry) string {
				return it.Key
			}, func(it SessionSwitcherEntry, _ myui.ListRow) {
				item := it
				renderSessionSwitcherRow(p, item, nowMs, zh, func() { activate(item) })
			}).
				Select(selKey).
				SelectionColor(p.Selected).
				SelectionTextColor(p.Ink).
				KeepFocus().
				Overscan(8).
				OnActivate(func(item SessionSwitcherEntry) {
					activate(item)
				}).
				Style(
					style.MaxHeight(360),
					style.Width(style.Percent(100)),
					style.Padding(6),
				)
		}, func() {
			myui.Box().Style(style.Padding(24), style.Align(style.Center)).Children(func() {
				design.Text(emptyText, design.RoleMuted, p, style.TextColor(p.Faint))
			})
		})

		design.Divider(p)
		myui.Row().
			Style(
				style.Width(style.Percent(100)),
				style.Height(28),
				style.PaddingX(12),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Background(p.Side.Alpha(0.6)),
			).
			Children(func() {
				hint := design.PickLocale(zh, "按最近更新排序 · 支持全拼与首字母", "Sorted by recently updated · Pinyin supported")
				design.Text(hint, design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
				keys := design.PickLocale(zh, "Ctrl+P 切换 · Enter 打开 · Esc 关闭", "Ctrl+P Toggle · Enter Open · Esc Close")
				myui.Text(keys).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint), style.SingleLine(true))
			})
	})
}

func renderSessionSwitcherRow(p design.Palette, item SessionSwitcherEntry, nowMs int64, zh bool, onClick func()) {
	subParts := make([]string, 0, 3)
	if item.RepoName != "" {
		subParts = append(subParts, item.RepoName)
	}
	if item.Runtime != "" {
		subParts = append(subParts, item.Runtime)
	}
	if item.Branch != "" {
		subParts = append(subParts, item.Branch)
	}
	subtitle := strings.Join(subParts, " · ")
	relTime := formatSessionSwitcherTime(item.UpdatedAtMs, nowMs, zh)

	myui.ButtonBase().
		Label("projects-session-switcher-item-"+item.Key).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(46),
			style.Padding(0, 10, 0, 10),
			style.Gap(9),
			style.Align(style.Center),
			style.Radius(8),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(onClick).
		Children(func() {
			myui.Box().
				Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
				Children(func() {
					switch {
					case item.IsWorking:
						myui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(p.Water))
					case item.IsActive:
						design.Icon("check", 13, p.Accent)
					default:
						design.Icon("chat", 13.5, p.Muted)
					}
				})
			myui.Column().
				Style(style.Grow(1), style.MinWidth(0), style.Gap(2), style.Justify(style.Center)).
				Children(func() {
					design.Ellipsis(item.Title, design.RoleBody, p,
						style.FontSize(12.5),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
					if subtitle != "" {
						design.Ellipsis(subtitle, design.RoleCaption, p,
							style.FontSize(11),
							style.TextColor(p.Muted),
						)
					}
				})
			if item.IsActive {
				design.Tag(design.PickLocale(zh, "当前", "Current"), design.TagToneOk, p)
			}
			if relTime != "" {
				myui.Text(relTime).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint), style.NoShrink(true), style.SingleLine(true))
			}
		})
}
