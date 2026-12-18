package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// --- Skills Catalog ---

func (pg *Page) ensureSkillsLoaded(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	if pg.extra.skillsLoaded || pg.extra.skillsLoading {
		pg.extraMu.Unlock()
		return
	}
	pg.extra.skillsLoading = true
	pg.extraMu.Unlock()

	shell.RequestServer(s, "skill-list", 5*time.Second, protocol.EndpointSkillList, nil, func(list []protocol.Skill, err error) {
		var writes []func()
		pg.extraMu.Lock()
		pg.extra.skillsLoading = false
		pg.extra.skillsLoaded = true
		if err == nil && len(list) > 0 {
			items := make([]SkillItem, 0, len(list))
			for _, sk := range list {
				it := SkillItemFromProtocol(sk)
				if pg.extra.skillsDisabled[it.ID] {
					it.Enabled = false
				}
				items = append(items, it)
			}
			pg.extra.skills = items
			pg.attachSkillUsersLocked()
			if pg.extra.skillsSelectedID == "" && len(items) > 0 && !pg.extra.skillsCreating {
				writes = pg.selectSkillLocked(items[0].ID)
			}
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
		s.MarkDirty()
	})

	pg.ensureAgentsLoaded(s)
}

func (pg *Page) attachSkillUsersLocked() {
	ex := pg.extra
	if len(ex.skills) == 0 || len(ex.skillsAgents) == 0 {
		return
	}
	for i := range ex.skills {
		sk := &ex.skills[i]
		var users []string
		for _, ag := range ex.skillsAgents {
			if slices.Contains(ag.Skills, sk.ID) || slices.Contains(ag.Skills, sk.Name) {
				label := ag.Name
				if label == "" {
					label = ag.Id
				}
				users = append(users, label)
			}
		}
		sk.Users = users
	}
}

func (pg *Page) selectSkillLocked(id string) []func() {
	ex := pg.extra
	ex.skillsSelectedID = id
	ex.skillsCreating = false
	ex.skillsErr = ""
	ex.skillsNotice = ""
	for _, sk := range ex.skills {
		if sk.ID == id {
			n, d, b := sk.Name, sk.Description, sk.Body
			return []func(){
				func() {
					ex.strFields["skill:name"].Set(n)
					ex.strFields["skill:desc"].Set(d)
					ex.strFields["skill:body"].Set(b)
				},
			}
		}
	}
	return nil
}

func (pg *Page) saveSkill(s *shell.Shell) {
	pg.extraMu.Lock()
	ex := pg.extra
	creating := ex.skillsCreating
	selID := ex.skillsSelectedID
	name := strings.TrimSpace(ex.strFields["skill:name"].Peek())
	desc := strings.TrimSpace(ex.strFields["skill:desc"].Peek())
	body := ex.strFields["skill:body"].Peek()
	if name == "" {
		ex.skillsErr = tr(isZhLocale(s), "Skill name is required", "技能名称不能为空")
		pg.extraMu.Unlock()
		s.MarkDirty()
		return
	}
	ex.skillsBusy = true
	ex.skillsErr = ""
	ex.skillsNotice = ""
	pg.extraMu.Unlock()
	s.MarkDirty()

	if s == nil || s.Bridge == nil {
		pg.extraMu.Lock()
		ex.skillsBusy = false
		pg.extraMu.Unlock()
		return
	}

	ep := protocol.EndpointSkillUpdate
	req := protocol.Skill{Id: selID, Name: name, Description: desc, Body: body}
	if creating {
		ep = protocol.EndpointSkillCreate
		req.Id = ""
	}
	shell.RequestServer(s, "skill-save", 10*time.Second, ep, req, func(saved protocol.Skill, err error) {
		var writes []func()
		pg.extraMu.Lock()
		ex.skillsBusy = false
		if err != nil {
			ex.skillsErr = err.Error()
		} else {
			if saved.Id != "" {
				item := SkillItemFromProtocol(saved)
				if creating {
					ex.skills = append(ex.skills, item)
				} else {
					replaced := false
					for i := range ex.skills {
						if ex.skills[i].ID == item.ID {
							ex.skills[i] = item
							replaced = true
							break
						}
					}
					if !replaced {
						ex.skills = append(ex.skills, item)
					}
				}
				pg.attachSkillUsersLocked()
				writes = pg.selectSkillLocked(item.ID)
			} else if creating {
				newID := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
				item := SkillItem{ID: newID, Name: name, Description: desc, Body: body, Source: SkillSourceCustom, Enabled: true}
				ex.skills = append(ex.skills, item)
				writes = pg.selectSkillLocked(item.ID)
			} else {
				for i := range ex.skills {
					if ex.skills[i].ID == selID {
						ex.skills[i].Name = name
						ex.skills[i].Description = desc
						ex.skills[i].Body = body
						break
					}
				}
			}
			ex.skillsCreating = false
			ex.skillsNotice = tr(isZhLocale(s), "Skill saved", "技能已保存")
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
		s.MarkDirty()
	})
}

func (pg *Page) deleteSkill(s *shell.Shell, id string) {
	if id == "" || s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	ex := pg.extra
	ex.skillsBusy = true
	ex.skillsErr = ""
	ex.skillsNotice = ""
	pg.extraMu.Unlock()
	s.MarkDirty()

	s.RunServerAction("skill-delete-"+id, 10*time.Second, protocol.EndpointSkillDelete.Op(), protocol.SkillDeleteInput{Id: id}, func(_ bridge.CallReply, err error) {
		var writes []func()
		pg.extraMu.Lock()
		ex.skillsBusy = false
		if err != nil {
			ex.skillsErr = err.Error()
		} else {
			next := make([]SkillItem, 0, len(ex.skills))
			for _, sk := range ex.skills {
				if sk.ID != id {
					next = append(next, sk)
				}
			}
			ex.skills = next
			if ex.skillsSelectedID == id {
				ex.skillsSelectedID = ""
				if len(next) > 0 {
					writes = pg.selectSkillLocked(next[0].ID)
				}
			}
			ex.skillsNotice = tr(isZhLocale(s), "Skill deleted", "技能已删除")
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
		s.MarkDirty()
	})
}

func (pg *Page) renderSkillsPanel(s *shell.Shell, p design.Palette) {
	zh := isZhLocale(s)
	pg.extraMu.Lock()
	ex := pg.extra
	items := append([]SkillItem(nil), ex.skills...)
	props := SkillsCatalogPanelProps{
		Zh:         zh,
		Skills:     items,
		Filter:     ex.skillsFilter,
		Search:     ex.skillsSearch,
		SelectedID: ex.skillsSelectedID,
		Creating:   ex.skillsCreating,
		Fields:     func(k string) *myui.Signal[string] { return pg.fieldSig("skill:" + k) },
		Busy:       ex.skillsBusy,
		Error:      ex.skillsErr,
		Notice:     ex.skillsNotice,
		OnFilter: func(f string) {
			pg.extraMu.Lock()
			ex.skillsFilter = f
			pg.extraMu.Unlock()
			s.MarkDirty()
		},
		OnSelect: func(id string) {
			pg.extraMu.Lock()
			writes := pg.selectSkillLocked(id)
			pg.extraMu.Unlock()
			flushWrites(writes)
			s.MarkDirty()
		},
		OnNew: func() {
			pg.extraMu.Lock()
			ex.skillsCreating = true
			ex.skillsFilter = string(SkillSourceCustom)
			ex.skillsErr = ""
			ex.skillsNotice = ""
			pg.extraMu.Unlock()
			ex.strFields["skill:name"].Set("")
			ex.strFields["skill:desc"].Set("")
			ex.strFields["skill:body"].Set("")
			s.MarkDirty()
		},
		OnToggle: func(id string, enabled bool) {
			pg.extraMu.Lock()
			ex.skillsDisabled[id] = !enabled
			for i := range ex.skills {
				if ex.skills[i].ID == id {
					ex.skills[i].Enabled = enabled
					break
				}
			}
			pg.extraMu.Unlock()
			s.MarkDirty()
		},
		OnSave: func() { pg.saveSkill(s) },
		OnCancel: func() {
			var writes []func()
			pg.extraMu.Lock()
			ex.skillsCreating = false
			if ex.skillsSelectedID != "" {
				writes = pg.selectSkillLocked(ex.skillsSelectedID)
			}
			pg.extraMu.Unlock()
			flushWrites(writes)
			s.MarkDirty()
		},
		OnDelete: func(id string) { pg.deleteSkill(s, id) },
	}
	pg.extraMu.Unlock()
	SkillsCatalogPanel(p, props)
}

// --- Data & About Extras (CLI shim + paths) ---

func cliShimPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "/usr/local/bin/vibevalley"
	}
	return filepath.Join(home, ".local", "bin", "vibevalley")
}

func resolveCLITargetBinary() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	cliCandidate := filepath.Join(dir, "vibevalley-cli")
	if info, err := os.Stat(cliCandidate); err == nil && !info.IsDir() {
		return cliCandidate
	}
	return exe
}

func inspectCLIState() CommandLineState {
	if runtime.GOOS == "windows" {
		return CommandLineState{Supported: false}
	}
	linkPath := cliShimPath()
	target := resolveCLITargetBinary()
	st := CommandLineState{Supported: true, Path: linkPath}
	info, err := os.Lstat(linkPath)
	if err != nil {
		return st
	}
	st.Installed = true
	if info.Mode()&os.ModeSymlink != 0 {
		if dest, err := os.Readlink(linkPath); err == nil && target != "" && dest != target {
			st.Outdated = true
		}
	} else {
		st.Outdated = true
	}
	return st
}

func (pg *Page) installCLIShim(s *shell.Shell, replace bool) {
	linkPath := cliShimPath()
	target := resolveCLITargetBinary()
	var opErr error
	if target == "" {
		opErr = os.ErrNotExist
	} else if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		opErr = err
	} else {
		if replace {
			_ = os.Remove(linkPath)
		}
		opErr = os.Symlink(target, linkPath)
	}
	st := inspectCLIState()
	if opErr != nil {
		st.Error = opErr.Error()
	}
	pg.extraMu.Lock()
	pg.extra.cliState = st
	pg.extra.cliChecked = true
	pg.extraMu.Unlock()
	if s != nil {
		s.MarkDirty()
	}
}

func (pg *Page) removeCLIShim(s *shell.Shell) {
	linkPath := cliShimPath()
	opErr := os.Remove(linkPath)
	if os.IsNotExist(opErr) {
		opErr = nil
	}
	st := inspectCLIState()
	if opErr != nil {
		st.Error = opErr.Error()
	}
	pg.extraMu.Lock()
	pg.extra.cliState = st
	pg.extra.cliChecked = true
	pg.extraMu.Unlock()
	if s != nil {
		s.MarkDirty()
	}
}

func (pg *Page) buildDataAboutProps(s *shell.Shell) AboutDiagnosticsProps {
	zh := isZhLocale(s)

	pg.extraMu.Lock()
	if !pg.extra.cliChecked {
		pg.extra.cliState = inspectCLIState()
		pg.extra.cliChecked = true
	}
	cli := pg.extra.cliState
	st := pg.extra.settingsStatus
	pg.extraMu.Unlock()

	version := s.UpdateSnapshot().CurrentVersion
	if st != nil && st.Version != "" {
		version = st.Version
	}
	if version == "" {
		version = "dev"
	}

	backend := "localFs"
	homeDir := env.Home()
	settingsFile := filepath.Join(homeDir, "settings.json")
	reposDir := filepath.Join(homeDir, "repos")
	if st != nil {
		if st.StorageBackend != nil && *st.StorageBackend != "" {
			backend = *st.StorageBackend
		}
		if st.Home != "" {
			homeDir = st.Home
		}
		if st.File != "" {
			settingsFile = st.File
		}
		if st.Paths.Repos != "" {
			reposDir = st.Paths.Repos
		}
	}

	paths := []DataPath{
		{Key: "home", Label: tr(zh, "Data directory", "主数据目录"), Hint: tr(zh, "SQLite WAL store, logs and cache", "SQLite 状态、日志与缓存"), Path: homeDir},
		{Key: "settings", Label: "settings.json", Hint: tr(zh, "Providers and local preferences", "本地供应商与偏好配置"), Path: settingsFile},
		{Key: "repos", Label: tr(zh, "Repositories", "仓库目录"), Hint: tr(zh, "Managed git clones and worktrees", "托管代码仓库与工作树"), Path: reposDir},
	}
	if usrHome, err := os.UserHomeDir(); err == nil && usrHome != "" {
		paths = append(paths, DataPath{
			Key:   "movies",
			Label: tr(zh, "Video library", "视频工程库"),
			Hint:  tr(zh, "Video Studio motion projects", "Video Studio 动效工程目录"),
			Path:  filepath.Join(usrHome, "Movies", "VibeValley"),
		})
	}

	return AboutDiagnosticsProps{
		Zh:             zh,
		Version:        version,
		CLI:            cli,
		OnCLIInstall:   func() { pg.installCLIShim(s, false) },
		OnCLIReplace:   func() { pg.installCLIShim(s, true) },
		OnCLIRemove:    func() { pg.removeCLIShim(s) },
		StorageBackend: backend,
		Paths:          paths,
		OnCopy: func(path string) {
			platform.ClipboardWrite(path)
			if s != nil {
				s.NotifyInfo(tr(zh, "Copied", "已复制"), path)
			}
		},
		OnReveal: func(path string) {
			if err := platform.RevealInFileManager(path); err != nil && s != nil {
				s.NotifyError(tr(zh, "Reveal", "打开目录"), err)
			}
		},
	}
}

func (pg *Page) renderVersionCLIExtras(s *shell.Shell, p design.Palette) {
	VersionCLIPanel(p, pg.buildDataAboutProps(s))
}

func (pg *Page) renderStoragePanel(s *shell.Shell, p design.Palette) {
	StoragePanel(p, pg.buildDataAboutProps(s))
}

func (pg *Page) renderAboutDiagnostics(s *shell.Shell, p design.Palette) {
	AboutDiagnostics(p, pg.buildDataAboutProps(s))
}

// SkillSource says where a skill comes from; it decides the filter tab and whether it is editable.
type SkillSource string

const (
	SkillSourceInstalled SkillSource = "installed" // provided by an agent runtime, read-only
	SkillSourceBuiltIn   SkillSource = "builtin"   // ships with VibeValley, read-only
	SkillSourceCustom    SkillSource = "custom"    // user-authored, editable
)

// SkillItem is the light view-model of one skill row / detail.
type SkillItem struct {
	ID          string
	Name        string
	Description string
	Body        string // Markdown
	Source      SkillSource
	Enabled     bool
	Users       []string // names of agents that use the skill
}

// SkillItemFromProtocol maps a protocol.Skill: BuiltIn skills are read-only, the rest are custom.
func SkillItemFromProtocol(s protocol.Skill) SkillItem {
	src := SkillSourceCustom
	if s.BuiltIn != nil && *s.BuiltIn {
		src = SkillSourceBuiltIn
	}
	return SkillItem{ID: s.Id, Name: s.Name, Description: s.Description, Body: s.Body, Source: src, Enabled: true}
}

// SkillsCatalogPanelProps configures the pure Skills master/detail panel.
// Selection, filter, search and editor drafts are caller-owned.
type SkillsCatalogPanelProps struct {
	Zh     bool
	Skills []SkillItem

	Filter   string // "installed" | "builtin" | "custom"; defaults to "installed"
	OnFilter func(filter string)
	Search   *myui.Signal[string]

	SelectedID string
	OnSelect   func(id string)

	Creating bool // detail shows an empty custom editor
	OnNew    func()

	Fields FieldSource // custom editor drafts: "name", "desc", "body"

	Busy   bool
	Error  string
	Notice string

	OnToggle func(id string, enabled bool)
	OnSave   func()
	OnCancel func() // leaves the "new skill" editor
	OnDelete func(id string)

	PreviewWidth float32 // markdown wrap width of the detail; defaults to 560
}

func skillSourceLabel(zh bool, s SkillSource) string {
	switch s {
	case SkillSourceBuiltIn:
		return tr(zh, "Built-in", "内置")
	case SkillSourceCustom:
		return tr(zh, "Custom", "自定义")
	default:
		return tr(zh, "Installed", "已安装")
	}
}

func skillMatches(s SkillItem, filter, query string) bool {
	if s.Source != SkillSource(filter) {
		return false
	}
	if query == "" {
		return true
	}
	hay := strings.ToLower(s.Name + "\n" + s.Description + "\n" + s.ID)
	return strings.Contains(hay, query)
}

func vmsSkillRow(p design.Palette, s SkillItem, selected bool, onSelect func(string)) {
	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	id := s.ID
	myui.ButtonBase().
		Label("skill-row-"+s.ID).
		Style(
			style.Direction(style.Vertical),
			style.Width(style.Percent(100)),
			style.Padding(7, 10, 7, 10),
			style.Gap(1),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(func() {
			if onSelect != nil {
				onSelect(id)
			}
		}).
		Children(func() {
			design.Ellipsis(s.Name, design.RoleBody, p, style.Width(style.Percent(100)))
			if s.Description != "" {
				design.Ellipsis(s.Description, design.RoleMuted, p, style.Width(style.Percent(100)))
			}
		})
}

func vmsSkillsBook(p design.Palette, props SkillsCatalogPanelProps, filter string) {
	zh := props.Zh
	counts := map[SkillSource]int{}
	for _, s := range props.Skills {
		counts[s.Source]++
	}
	myui.Column().
		Label("skills-book").
		Style(
			style.Width(280),
			style.NoShrink(true),
			style.Padding(10),
			style.Gap(8),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.SegmentedControlBlock([]design.SegmentedOption{
				{ID: "installed", TestLabel: "skills-filter-installed", Label: tr(zh, "Installed", "已安装"), Count: counts[SkillSourceInstalled]},
				{ID: "builtin", TestLabel: "skills-filter-builtin", Label: tr(zh, "Built-in", "内置"), Count: counts[SkillSourceBuiltIn]},
				{ID: "custom", TestLabel: "skills-filter-custom", Label: tr(zh, "Custom", "自定义"), Count: counts[SkillSourceCustom]},
			}, filter, func(id string) {
				if props.OnFilter != nil {
					props.OnFilter(id)
				}
			}, p)
			if props.Search != nil {
				design.SearchField(props.Search, tr(zh, "Search skills", "搜索技能"), p)
			}
			myui.Dynamic(func() {
				query := ""
				if props.Search != nil {
					query = strings.ToLower(strings.TrimSpace(props.Search.Get()))
				}
				shown := 0
				myui.Column().Label("skills-list").Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
					for _, s := range props.Skills {
						if !skillMatches(s, filter, query) {
							continue
						}
						shown++
						vmsSkillRow(p, s, !props.Creating && s.ID == props.SelectedID, props.OnSelect)
					}
					if shown == 0 {
						caption(p, tr(zh, "No skills here", "这里还没有技能"), 12, 400, p.Faint).Label("skills-empty")
					}
				})
			})
			design.ActionButtonWithIcon("add", tr(zh, "New skill", "新建技能"), design.ButtonPrimary, p).
				Label("skill-new").
				OnClick(func() {
					if props.OnNew != nil {
						props.OnNew()
					}
				})
		})
}

func vmsSkillPreview(p design.Palette, props SkillsCatalogPanelProps, source string) {
	w := props.PreviewWidth
	if w <= 0 {
		w = 560
	}
	myui.Column().
		Label("skill-preview").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 14, 12, 14),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			if strings.TrimSpace(source) == "" {
				caption(p, tr(props.Zh, "Nothing to preview yet", "暂无可预览内容"), 12, 400, p.Faint)
				return
			}
			rich.VvMarkdown(p, rich.VvMarkdownProps{Source: source, Width: w})
		})
}

func vmsSkillHeader(p design.Palette, props SkillsCatalogPanelProps, s SkillItem) {
	zh := props.Zh
	myui.Row().
		Style(style.Width(style.Percent(100)), style.Gap(10), style.Align(style.Center), style.Padding(12, 16, 12, 16), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				caption(p, s.Name, 15, design.FontWeightMedium, p.Ink).Label("skill-title")
				if s.Description != "" {
					caption(p, s.Description, 12, 400, p.Muted).Label("skill-description")
				}
			})
			design.Tag(skillSourceLabel(zh, s.Source), design.TagToneNeutral, p).Label("skill-source")
			design.ToggleSwitch(s.Enabled, tr(zh, "Enable skill", "启用技能"), func() {
				if props.OnToggle != nil {
					props.OnToggle(s.ID, !s.Enabled)
				}
			}, p).Label("skill-enable")
		})
}

func vmsSkillReadOnly(p design.Palette, props SkillsCatalogPanelProps, s SkillItem) {
	zh := props.Zh
	myui.Column().Label("skill-detail").Style(style.Width(style.Percent(100))).Children(func() {
		Group(p, tr(zh, "Skill", "技能"), skillSourceLabel(zh, s.Source), func() {
			vmsSkillHeader(p, props, s)
			note := tr(zh, "Ships with VibeValley and changes with it.", "随 VibeValley 发布，并随之更新。")
			if s.Source == SkillSourceInstalled {
				note = tr(zh, "Lives with the agent runtime; managed there.", "由智能体运行时提供，在运行时中管理。")
			}
			FormBlock(p, "", note, false, func() {
				vmsSkillPreview(p, props, s.Body)
			})
			FormBlock(p, tr(zh, "Used by", "使用者"), "", true, func() {
				myui.Row().Label("skill-users").Style(style.Gap(6), style.Wrap(true)).Children(func() {
					if len(s.Users) == 0 {
						caption(p, tr(zh, "Nobody uses this skill yet", "还没有人使用这个技能"), 12, 400, p.Muted)
					}
					for _, u := range s.Users {
						design.Tag(u, design.TagToneInfo, p)
					}
				})
			})
		})
	})
}

func vmsSkillEditor(p design.Palette, props SkillsCatalogPanelProps, s SkillItem) {
	zh := props.Zh
	title := tr(zh, "New skill", "新建技能")
	if !props.Creating {
		title = s.Name
	}
	myui.Column().Label("skill-editor").Style(style.Width(style.Percent(100)), style.Gap(12)).Children(func() {
		Group(p, tr(zh, "Custom skill", "自定义技能"), title, func() {
			if !props.Creating {
				vmsSkillHeader(p, props, s)
			}
			InputRow(p, tr(zh, "Name", "名称"), "", tr(zh, "e.g. Release checklist", "例如：发布检查清单"), "skill-name", props.Fields.Bind("name"), false)
			InputRow(p, tr(zh, "Description", "描述"), tr(zh, "One line shown in the list.", "列表里展示的一句话。"), "", "skill-desc", props.Fields.Bind("desc"), false)
			FormBlock(p, tr(zh, "Body", "正文"), tr(zh, "Markdown instructions the agent follows.", "智能体遵循的 Markdown 指令。"), false, func() {
				vmsTextArea(p, props.Fields.Bind("body"), "", "skill-body", 8, 18)
			})
			FormBlock(p, tr(zh, "Preview", "预览"), "", true, func() {
				body := props.Fields.Bind("body")
				myui.Dynamic(func() {
					src := ""
					if body != nil {
						src = body.Get()
					}
					vmsSkillPreview(p, props, src)
				})
			})
		})
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				switch {
				case props.Error != "":
					caption(p, props.Error, 12, 400, p.Berry).Label("skill-error")
				case props.Notice != "":
					caption(p, props.Notice, 12, 400, p.Leaf).Label("skill-notice")
				}
			})
			myui.Row().Style(style.Gap(8), style.NoShrink(true)).Children(func() {
				if props.Creating {
					design.ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).
						Label("skill-cancel").
						OnClick(func() {
							if props.OnCancel != nil {
								props.OnCancel()
							}
						})
				} else {
					id := s.ID
					design.ActionButton(locales.CommonDelete(), design.ButtonDanger, p).
						Label("skill-delete").
						OnClick(func() {
							if props.OnDelete != nil && !props.Busy {
								props.OnDelete(id)
							}
						})
				}
				label := locales.CommonSave()
				if props.Busy {
					label = tr(zh, "Saving…", "保存中…")
				}
				design.ActionButton(label, design.ButtonPrimary, p).
					Label("skill-save").
					OnClick(func() {
						if props.OnSave != nil && !props.Busy {
							props.OnSave()
						}
					})
			})
		})
	})
}

func vmsSkillEmpty(p design.Palette, props SkillsCatalogPanelProps) {
	zh := props.Zh
	myui.Column().
		Label("skill-detail-empty").
		Style(style.Width(style.Percent(100)), style.Padding(40, 16, 40, 16), style.Gap(10), style.Align(style.Center)).
		Children(func() {
			design.Icon("skill", 28, p.Faint)
			caption(p, tr(zh, "Pick a skill to read it, or write your own.", "选择一个技能查看，或自己写一个。"), 13, 400, p.Muted)
		})
}

// SkillsCatalogPanel renders the Skills page: a filterable list on the left and, on the right,
// a read-only Markdown preview for installed / built-in skills or an editor for custom ones.
func SkillsCatalogPanel(p design.Palette, props SkillsCatalogPanelProps) {
	filter := props.Filter
	if filter == "" {
		filter = string(SkillSourceInstalled)
	}
	var selected *SkillItem
	for i := range props.Skills {
		if props.Skills[i].ID == props.SelectedID {
			selected = &props.Skills[i]
			break
		}
	}
	myui.Row().
		Label("settings-skills-panel").
		Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).
		Children(func() {
			vmsSkillsBook(p, props, filter)
			myui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				switch {
				case props.Creating:
					vmsSkillEditor(p, props, SkillItem{Source: SkillSourceCustom})
				case selected != nil && selected.Source == SkillSourceCustom:
					vmsSkillEditor(p, props, *selected)
				case selected != nil:
					vmsSkillReadOnly(p, props, *selected)
				default:
					vmsSkillEmpty(p, props)
				}
			})
		})
}
