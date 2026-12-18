package farm

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// The picker stays above the current shop until a repository is explicitly
// chosen or mounted. Only the mount response identifies the new repository.
func (pg *Page) templatePicker(s *shell.Shell, p design.Palette) func() {
	open, busy := myui.NewSignal(false), myui.NewSignal(false)
	notice, path := myui.NewSignal(""), myui.NewSignal("")
	repos := myui.NewSignalFunc([]protocol.RepoSummary{}, nil)
	load := func(id string) {
		if pg.LoadRepoTemplates(s, id) {
			open.Set(false)
		}
	}
	mount := func() {
		raw := strings.TrimSpace(path.Peek())
		if busy.Peek() || !filepath.IsAbs(raw) {
			return
		}
		busy.Set(true)
		notice.Set("")
		clean := filepath.Clean(raw)
		req := protocol.MountRepo{Path: clean, Name: new(filepath.Base(clean))}
		shell.RequestServer(s, "farm-mount", 10*time.Second, protocol.EndpointRepoMount, req, func(repo protocol.RepoSummary, err error) {
			busy.Set(false)
			if err != nil || repo.Name == "" {
				notice.Set(locales.MobileActionFailed())
				return
			}
			if s.Store != nil && s.Store.Catalog != nil {
				s.Store.Catalog.Invalidate(state.CatalogRepos)
			}
			if open.Peek() {
				load(repo.Name)
			}
		})
	}
	design.Dialog(open, design.DialogOptions{ID: "farm-template-picker", Title: locales.FarmSelectRepo(), CloseLabel: locales.CommonClose(),
		Body: func() {
			myui.Dynamic(func() {
				list := repos.Get()
				if len(list) == 0 {
					if !busy.Get() {
						design.Text(locales.FarmAttachRepo(), design.RoleHeading, p)
					}
					return
				}
				design.ScrollContainer(p, func() {
					for _, repo := range list {
						design.ActionButton(repo.Name, design.ButtonSecondary, p).Disabled(busy).OnClick(func() { load(repo.Name) })
					}
				}).TrackScroll(s.ScrollState("farm:template-picker")).Style(style.Grow(0), style.MaxHeight(140), style.Gap(5))
			})
			if s.Bridge.RemoteURL() == "" {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					design.TextField(path, locales.ProjectsAbsolutePathToRepo(), p).Label(locales.ProjectsAbsolutePathToRepo()).Style(style.MinWidth(0), style.Grow(1))
					design.ActionButton(locales.ProjectsBrowseFolder(), design.ButtonSecondary, p).Disabled(busy).OnClick(func() {
						picked, err := platform.PickFolder(locales.ProjectsSelectLocalGitRepository())
						if err != nil {
							notice.Set(locales.MobileActionFailed())
						} else if picked != "" {
							path.Set(picked)
						}
					})
				})
			}
			myui.Dynamic(func() {
				if busy.Get() {
					design.Text(locales.MobileLoading(), design.RoleMuted, p)
				} else if msg := notice.Get(); msg != "" {
					design.Text(msg, design.RoleBody, p, style.TextColor(p.Berry))
				}
			})
		},
		Footer: func() {
			design.ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).OnClick(func() { open.Set(false) })
			if s.Bridge.RemoteURL() == "" {
				design.ActionButton(locales.ProjectsMountLocalRepo(), design.ButtonPrimary, p).Disabled(func() bool { return busy.Get() || !filepath.IsAbs(strings.TrimSpace(path.Get())) }).OnClick(mount)
			}
		},
	}, p)
	return func() {
		if open.Peek() || busy.Peek() {
			return
		}
		path.Set("")
		notice.Set("")
		repos.Set(nil)
		open.Set(true)
		busy.Set(true)
		shell.RequestServer(s, "farm-repos", 10*time.Second, protocol.EndpointRepoList, nil, func(list []protocol.RepoSummary, err error) {
			busy.Set(false)
			if err != nil {
				notice.Set(locales.MobileActionFailed())
				return
			}
			repos.Set(list)
		})
	}
}
