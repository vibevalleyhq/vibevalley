package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// --- Skills Catalog ---

func (pg *Page) buildSkillItems(data skillsAsyncData) []SkillItem {
	items := make([]SkillItem, 0, len(data.skills))
	for _, sk := range data.skills {
		it := SkillItemFromProtocol(sk)
		if pg.extra.skillsDisabled[it.ID] {
			it.Enabled = false
		}
		if len(data.agents) > 0 {
			var users []string
			for _, ag := range data.agents {
				if slices.Contains(ag.Skills, it.ID) || slices.Contains(ag.Skills, it.Name) {
					label := ag.Name
					if label == "" {
						label = ag.Id
					}
					users = append(users, label)
				}
			}
			it.Users = users
		}
		items = append(items, it)
	}
	return items
}

func (pg *Page) selectSkillItem(sk SkillItem) {
	ex := pg.extra
	ex.skillsSelectedID = sk.ID
	ex.skillsCreating = false
	ex.skillsErr = ""
	ex.skillsNotice = ""
	ex.strFields["skill:name"].Set(sk.Name)
	ex.strFields["skill:desc"].Set(sk.Description)
	ex.strFields["skill:body"].Set(sk.Body)
}

func (pg *Page) saveSkill(s *state.App) {
	ex := pg.extra
	creating := ex.skillsCreating
	selID := ex.skillsSelectedID
	name := strings.TrimSpace(ex.strFields["skill:name"].Peek())
	desc := strings.TrimSpace(ex.strFields["skill:desc"].Peek())
	body := ex.strFields["skill:body"].Peek()
	if name == "" {
		ex.skillsErr = tr(isZhLocale(s), "Skill name is required", "技能名称不能为空")
		pg.bump(s)
		return
	}
	ex.skillsBusy = true
	ex.skillsErr = ""
	ex.skillsNotice = ""
	pg.bump(s)

	if s == nil || s.Bridge == nil {
		ex.skillsBusy = false
		return
	}

	op := protocol.OpSkillUpdate
	req := protocol.Skill{Id: selID, Name: name, Description: desc, Body: body}
	if creating {
		op = protocol.OpSkillCreate
		req.Id = ""
	}
	s.CallOp(pg.ensureTasks(), "settings-skill-save", 10*time.Second, op, req, func(saved protocol.Skill, err error) {
		ex.skillsBusy = false
		if err != nil {
			ex.skillsErr = err.Error()
		} else {
			if saved.Id != "" {
				pg.selectSkillItem(SkillItemFromProtocol(saved))
			} else if creating {
				ex.skillsSelectedID = strings.ToLower(strings.ReplaceAll(name, " ", "-"))
			}
			ex.skillsCreating = false
			ex.skillsNotice = tr(isZhLocale(s), "Skill saved", "技能已保存")
			bumpRev(ex.skillsReloadRev)
		}
		pg.bump(s)
	})
}

func (pg *Page) deleteSkill(s *state.App, id string) {
	if id == "" || s == nil || s.Bridge == nil {
		return
	}
	ex := pg.extra
	ex.skillsBusy = true
	ex.skillsErr = ""
	ex.skillsNotice = ""
	pg.bump(s)

	s.CallOpVoid(pg.ensureTasks(), "settings-skill-delete-"+id, 10*time.Second, protocol.OpSkillDelete, protocol.SkillDeleteInput{Id: id}, func(err error) {
		ex.skillsBusy = false
		if err != nil {
			ex.skillsErr = err.Error()
		} else {
			if ex.skillsSelectedID == id {
				ex.skillsSelectedID = ""
			}
			ex.skillsNotice = tr(isZhLocale(s), "Skill deleted", "技能已删除")
			bumpRev(ex.skillsReloadRev)
		}
		pg.bump(s)
	})
}

func (pg *Page) renderSkillsPanelAsync(s *state.App, p design.Palette, skillsAsync *myui.Async[skillsAsyncData]) {
	ex := pg.extra
	renderAsyncPanel(pg, s, p, "skills", skillsAsync, func(data skillsAsyncData) {
		if ex.skillsSelectedID == "" && len(data.skills) > 0 && !ex.skillsCreating {
			pg.selectSkillItem(SkillItemFromProtocol(data.skills[0]))
		}
	}, func(data skillsAsyncData) {
		zh := isZhLocale(s)
		items := pg.buildSkillItems(data)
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
				ex.skillsFilter = f
				pg.bump(s)
			},
			OnSelect: func(id string) {
				for _, sk := range items {
					if sk.ID == id {
						pg.selectSkillItem(sk)
						break
					}
				}
				pg.bump(s)
			},
			OnNew: func() {
				ex.skillsCreating = true
				ex.skillsFilter = string(SkillSourceCustom)
				ex.skillsErr = ""
				ex.skillsNotice = ""
				ex.strFields["skill:name"].Set("")
				ex.strFields["skill:desc"].Set("")
				ex.strFields["skill:body"].Set("")
				pg.bump(s)
			},
			OnToggle: func(id string, enabled bool) {
				ex.skillsDisabled[id] = !enabled
				pg.bump(s)
			},
			OnSave: func() { pg.saveSkill(s) },
			OnCancel: func() {
				ex.skillsCreating = false
				for _, sk := range items {
					if sk.ID == ex.skillsSelectedID {
						pg.selectSkillItem(sk)
						break
					}
				}
				pg.bump(s)
			},
			OnDelete: func(id string) { pg.deleteSkill(s, id) },
		}
		SkillsCatalogPanel(p, props)
	})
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

func (pg *Page) installCLIShim(s *state.App, replace bool) {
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
	pg.extra.cliState = st
	pg.extra.cliChecked = true
	pg.bump(s)
}

func (pg *Page) removeCLIShim(s *state.App) {
	linkPath := cliShimPath()
	opErr := os.Remove(linkPath)
	if os.IsNotExist(opErr) {
		opErr = nil
	}
	st := inspectCLIState()
	if opErr != nil {
		st.Error = opErr.Error()
	}
	pg.extra.cliState = st
	pg.extra.cliChecked = true
	pg.bump(s)
}

func (pg *Page) buildDataAboutProps(s *state.App) DataAboutExtrasProps {
	zh := isZhLocale(s)

	if !pg.extra.cliChecked {
		pg.extra.cliState = inspectCLIState()
		pg.extra.cliChecked = true
	}
	cli := pg.extra.cliState
	st := pg.extra.settingsStore.Get()
	hasSettings := pg.extra.settingsHasData

	version := s.UpdateSnapshot().CurrentVersion
	if hasSettings && st.Version != "" {
		version = st.Version
	}
	if version == "" {
		version = "dev"
	}

	backend := "localFs"
	homeDir := env.Home()
	settingsFile := filepath.Join(homeDir, "settings.json")
	reposDir := filepath.Join(homeDir, "repos")
	if hasSettings {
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

	return DataAboutExtrasProps{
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

func (pg *Page) renderVersionCLIExtras(s *state.App, p design.Palette) {
	VersionCLIPanel(p, pg.buildDataAboutProps(s))
}

func (pg *Page) renderStoragePanel(s *state.App, p design.Palette) {
	StoragePanel(p, pg.buildDataAboutProps(s))
}

func (pg *Page) renderDataAboutExtras(s *state.App, p design.Palette) {
	DataAboutExtras(p, pg.buildDataAboutProps(s))
}
