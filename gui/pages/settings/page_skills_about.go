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
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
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

	shell.CallRPCAsync(s, "skill-list", 5*time.Second, protocol.EndpointSkillList, nil, func(list []protocol.Skill, err error) {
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
		s.Bump()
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
		s.Bump()
		return
	}
	ex.skillsBusy = true
	ex.skillsErr = ""
	ex.skillsNotice = ""
	pg.extraMu.Unlock()
	s.Bump()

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
	shell.CallRPCAsync(s, "skill-save", 10*time.Second, ep, req, func(saved protocol.Skill, err error) {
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
		s.Bump()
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
	s.Bump()

	s.RunRPCAsync("skill-delete-"+id, 10*time.Second, protocol.EndpointSkillDelete.Op(), protocol.SkillDeleteInput{Id: id}, func(_ bridge.CallReply, err error) {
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
		s.Bump()
	})
}

func (pg *Page) renderSkillsPanel(s *shell.Shell, p design.Palette) {
	pg.ensureSkillsLoaded(s)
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
			s.Bump()
		},
		OnSelect: func(id string) {
			pg.extraMu.Lock()
			writes := pg.selectSkillLocked(id)
			pg.extraMu.Unlock()
			flushWrites(writes)
			s.Bump()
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
			s.Bump()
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
			s.Bump()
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
			s.Bump()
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
		s.Bump()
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
		s.Bump()
	}
}

func (pg *Page) buildDataAboutProps(s *shell.Shell) DataAboutExtrasProps {
	pg.ensureSettingsStatusLoaded(s)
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

func (pg *Page) renderVersionCLIExtras(s *shell.Shell, p design.Palette) {
	VersionCLIPanel(p, pg.buildDataAboutProps(s))
}

func (pg *Page) renderStoragePanel(s *shell.Shell, p design.Palette) {
	StoragePanel(p, pg.buildDataAboutProps(s))
}

func (pg *Page) renderDataAboutExtras(s *shell.Shell, p design.Palette) {
	DataAboutExtras(p, pg.buildDataAboutProps(s))
}
